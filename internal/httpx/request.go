package httpx

import (
	"bytes"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"
)

// Limits of the `limit` parameter of lists.
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// DecodeJSON reads the request body into dst. It accepts exactly one JSON value of type application/json
// and rejects unknown and duplicate members, and null: the API gives it no meaning, and a decoded null looks like
// an absent member, so a mistake would be taken for another request. If it returns false it has already written
// the response.
//
// Insisting on the content type also means that another site's HTML form cannot produce an acceptable
// request, because a form cannot send this type.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != contentTypeJSON {
		WriteProblem(w, r, http.StatusUnsupportedMediaType, CodeUnsupportedMediaType, "The request body must have the content type application/json.")
		return false
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok {
			w.Header().Set("Connection", "close")
			WriteProblem(w, r, http.StatusRequestEntityTooLarge, CodeBodyTooLarge,
				fmt.Sprintf("The request body must not exceed %d bytes.", tooLarge.Limit))
			return false
		}
		WriteProblem(w, r, http.StatusBadRequest, CodeInvalidJSON, "The request body could not be read.")
		return false
	}
	if err := json.Unmarshal(body, dst, json.RejectUnknownMembers(true)); err != nil || containsNull(body) {
		// The decoder's own message can quote the input, which may contain a password.
		WriteProblem(w, r, http.StatusBadRequest, CodeInvalidJSON,
			"The request body is not valid JSON, or has a member that is unknown, repeated, null or of the wrong type.")
		return false
	}
	return true
}

// containsNull reports whether null is anywhere in a valid JSON text.
func containsNull(body []byte) bool {
	for d := jsontext.NewDecoder(bytes.NewReader(body)); ; {
		token, err := d.ReadToken()
		if err != nil {
			return false // The end of the text.
		}
		if token.Kind() == 'n' {
			return true
		}
	}
}

// Validator collects what is wrong with a request.
type Validator struct{ errors []FieldError }

// Check records message for field unless ok.
func (v *Validator) Check(ok bool, field, message string) {
	if !ok {
		v.errors = append(v.errors, FieldError{Field: field, Message: message})
	}
}

// Text records an error unless s has 1 to maxChars characters, none of them a control character, and does
// not begin or end with a space. PostgreSQL cannot store U+0000, so this also keeps that from becoming an
// internal error.
func (v *Validator) Text(s, field string, maxChars int) {
	n := utf8.RuneCountInString(s)
	v.Check(n >= 1 && n <= maxChars && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl) && strings.TrimSpace(s) == s,
		field, fmt.Sprintf("Must have 1 to %d characters, without control characters or surrounding spaces.", maxChars))
}

// Valid returns true if nothing was recorded. Otherwise it writes the response and returns false.
func (v *Validator) Valid(w http.ResponseWriter, r *http.Request) bool {
	if len(v.errors) == 0 {
		return true
	}
	writeProblem(w, r, http.StatusUnprocessableEntity, CodeValidationFailed, "The request is not valid.", v.errors)
	return false
}

// ServerError logs err and writes a response that says nothing about it.
func ServerError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	logger.LogAttrs(r.Context(), slog.LevelError, "request failed",
		slog.String("request_id", RequestID(r.Context())),
		slog.String("error", err.Error()),
	)
	WriteProblem(w, r, http.StatusInternalServerError, CodeInternal, "An unexpected error occurred. Quote the request id when reporting it.")
}

// PathID returns the UUID in a path parameter. For anything else no resource can exist, so it writes a 404.
func PathID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		WriteNotFound(w, r)
		return uuid.UUID{}, false
	}
	return id, true
}

// WriteNotFound writes the response for a resource that does not exist or that the caller may not know of.
func WriteNotFound(w http.ResponseWriter, r *http.Request) {
	WriteProblem(w, r, http.StatusNotFound, CodeNotFound, "The resource does not exist.")
}

// Position is a place in a list that is ordered by a time and, for equal times, an id.
type Position struct {
	Time time.Time
	ID   uuid.UUID
}

// Page is the part of a list that a request asks for.
type Page struct {
	Limit int
	// After is the last item of the previous page, or nil for the first page.
	After *Position
}

// ParseQuery returns the query parameters. A part that cannot be read is an error, because url.URL.Query would
// drop it, and with it perhaps a filter.
func ParseQuery(v *Validator, r *http.Request) url.Values {
	q, err := url.ParseQuery(r.URL.RawQuery)
	v.Check(err == nil, "query", "Must be parameters of the form name=value, separated by & and percent-encoded.")
	return q
}

// ParsePage reads `limit` and `cursor` and rejects parameters that are neither these nor in filters: a
// misspelt filter must not return an unfiltered list.
func ParsePage(v *Validator, q url.Values, filters ...string) Page {
	page := Page{Limit: DefaultPageSize}
	for name, values := range q {
		known := name == "limit" || name == "cursor" || slices.Contains(filters, name)
		v.Check(known, name, "Unknown parameter.")
		v.Check(!known || len(values) == 1, name, "Must be given once.")
	}
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		v.Check(err == nil && n >= 1 && n <= MaxPageSize, "limit", fmt.Sprintf("Must be a number from 1 to %d.", MaxPageSize))
		page.Limit = n
	}
	if q.Has("cursor") {
		after, err := decodeCursor(q.Get("cursor"))
		v.Check(err == nil, "cursor", "Must be a value of nextCursor from an earlier response.")
		page.After = &after
	}
	return page
}

// List is the body of a list response.
type List[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
}

// NewList makes a page from rows, of which the query fetched one more than the limit in order to learn
// whether there is another page.
func NewList[T any](rows []T, limit int, position func(T) Position) List[T] {
	if len(rows) <= limit {
		if rows == nil {
			rows = []T{} // Not null.
		}
		return List[T]{Items: rows}
	}
	rows = rows[:limit]
	return List[T]{Items: rows, NextCursor: encodeCursor(position(rows[limit-1]))}
}

// The database keeps microseconds, so these identify a stored time exactly.
func encodeCursor(p Position) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(p.Time.UnixMicro(), 10) + " " + p.ID.String()))
}

func decodeCursor(s string) (Position, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Position{}, err
	}
	micros, id, _ := strings.Cut(string(b), " ")
	n, err := strconv.ParseInt(micros, 10, 64)
	if err != nil {
		return Position{}, err
	}
	// Years 1970 to 9999. Times outside the range of the database type would fail in the query.
	if n < 0 || n > 253402300799999999 {
		return Position{}, errors.New("time out of range")
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return Position{}, err
	}
	return Position{Time: time.UnixMicro(n).UTC(), ID: parsed}, nil
}
