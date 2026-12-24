// Package httpx contains the HTTP building blocks shared by every handler: the router, middleware and
// response encoding.
package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
)

// ErrBusy is wrapped by errors of requests that found no room to be worked on. ServerError answers 503 to them.
var ErrBusy = errors.New("the server is busy")

// Stable values of the `code` member of a problem document. Clients branch on these, so an existing
// value never changes meaning.
const (
	CodeNotFound         = "not_found"
	CodeMethodNotAllowed = "method_not_allowed"
	CodeBodyTooLarge     = "body_too_large"
	CodeInternal         = "internal_error"
	CodeBusy             = "busy"
	CodeWebAppNotBuilt   = "web_app_not_built"

	CodeUnsupportedMediaType = "unsupported_media_type"
	CodeInvalidJSON          = "invalid_json"
	CodeValidationFailed     = "validation_failed"
)

const (
	contentTypeJSON    = "application/json"
	contentTypeProblem = "application/problem+json"
)

// Problem is an RFC 9457 problem document. `type` is always "about:blank", for which the RFC asks that
// the title be the status phrase; `code` is the extension member that identifies the error.
type Problem struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Code      string `json:"code"`
	Detail    string `json:"detail,omitempty"`
	RequestID string `json:"requestId,omitempty"`
	// Errors lists what is wrong with each field when the code is validation_failed.
	Errors []FieldError `json:"errors,omitempty"`
}

// FieldError says what is wrong with one member of the request body or one query parameter.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// WriteProblem writes a problem document. detail is shown to the client, so it must never contain the
// text of an internal error; log that instead.
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	writeProblem(w, r, status, code, detail, nil)
}

func writeProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string, fields []FieldError) {
	writeJSON(w, status, contentTypeProblem, Problem{
		Type:      "about:blank",
		Title:     http.StatusText(status),
		Status:    status,
		Code:      code,
		Detail:    detail,
		RequestID: RequestID(r.Context()),
		Errors:    fields,
	})
}

// WriteJSON writes v as the JSON response body.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	writeJSON(w, status, contentTypeJSON, v)
}

// WriteFile sends a JSON document, byte for byte, as a file to save. The name must consist of characters that need no
// quoting.
func WriteFile(w http.ResponseWriter, name string, content []byte) {
	SetFileHeader(w, name)
	_, _ = w.Write(content) // As in writeJSON.
}

// SetFileHeader sets the header of WriteFile, for a document that the caller writes itself.
func SetFileHeader(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", contentTypeJSON)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
}

func writeJSON(w http.ResponseWriter, status int, contentType string, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		// Only a programming error gets here. Nothing has been written yet, so the recovery middleware
		// can still turn it into a proper 500 response.
		panic("httpx: response is not encodable: " + err.Error())
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	// A write error means the client is gone; there is no one left to report it to.
	_, _ = w.Write(append(body, '\n'))
}
