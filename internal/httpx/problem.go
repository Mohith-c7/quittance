// Package httpx contains the HTTP building blocks shared by every handler: the router, middleware and
// response encoding.
package httpx

import (
	"encoding/json"
	"net/http"
)

// Stable values of the `code` member of a problem document. Clients branch on these, so an existing
// value never changes meaning.
const (
	CodeNotFound         = "not_found"
	CodeMethodNotAllowed = "method_not_allowed"
	CodeBodyTooLarge     = "body_too_large"
	CodeInternal         = "internal_error"
	CodeWebAppNotBuilt   = "web_app_not_built"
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
}

// WriteProblem writes a problem document. detail is shown to the client, so it must never contain the
// text of an internal error; log that instead.
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	writeJSON(w, status, contentTypeProblem, Problem{
		Type:      "about:blank",
		Title:     http.StatusText(status),
		Status:    status,
		Code:      code,
		Detail:    detail,
		RequestID: RequestID(r.Context()),
	})
}

// WriteJSON writes v as the JSON response body.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	writeJSON(w, status, contentTypeJSON, v)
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
