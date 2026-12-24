package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/Mohith-c7/quittance/internal/testutil"
)

func loadContract(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("openapi.yaml is not valid: %v", err)
	}
	return doc
}

// validateResponse checks status, headers and body against one operation of the contract.
func validateResponse(doc *openapi3.T, method, path string, status int, header http.Header, body []byte) error {
	item := doc.Paths.Value(path)
	req, err := http.NewRequest(method, path, nil)
	if err != nil {
		return err
	}
	return openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req,
			Route:   &routers.Route{Spec: doc, Path: path, PathItem: item, Method: method, Operation: item.GetOperation(method)},
		},
		Status:  status,
		Header:  header,
		Body:    io.NopCloser(bytes.NewReader(body)),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	})
}

// Building the table panics if two patterns conflict, so this test finds conflicts before a release does.
func TestRouteTableMatchesTheContract(t *testing.T) {
	routes := newRouter(slog.New(slog.DiscardHandler), nil).Patterns()
	var documented []string
	for path, item := range loadContract(t).Paths.Map() {
		for method := range item.Operations() {
			documented = append(documented, method+" "+path)
		}
	}
	slices.Sort(routes)
	slices.Sort(documented)
	if !slices.Equal(routes, documented) {
		t.Errorf("routes and openapi.yaml differ\nroutes:     %q\ndocumented: %q", routes, documented)
	}
}

func TestResponsesMatchTheContract(t *testing.T) {
	doc, db := loadContract(t), testutil.NewDB(t)
	s := startServer(t, db.RuntimeURL)

	check := func(method, target, operationPath string, wantStatus int) {
		t.Helper()
		// The problem responses to unsupported methods and unknown paths are checked against the
		// "default" response of a documented GET operation.
		req, err := http.NewRequest(method, s.url+target, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != wantStatus {
			t.Errorf("%s %s = %d, want %d", method, target, res.StatusCode, wantStatus)
		}
		if err := validateResponse(doc, http.MethodGet, operationPath, res.StatusCode, res.Header, body); err != nil {
			t.Errorf("%s %s: %v\nbody: %s", method, target, err, body)
		}
		if wantStatus == http.StatusMethodNotAllowed && res.Header.Get("Allow") != "GET, HEAD" {
			t.Errorf("%s %s: Allow = %q", method, target, res.Header.Get("Allow"))
		}
	}
	for path := range doc.Paths.Map() {
		check(http.MethodGet, path, path, http.StatusOK)
		check(http.MethodPost, path, path, http.StatusMethodNotAllowed)
	}
	check(http.MethodGet, "/api/v1/unknown", "/api/v1/meta", http.StatusNotFound)
	check(http.MethodGet, "/vantage/v1/unknown", "/api/v1/meta", http.StatusNotFound)

	db.Exec(t, `delete from schema_migrations`)
	check(http.MethodGet, "/readyz", "/readyz", http.StatusServiceUnavailable)
}

// The contract test is only worth something if the validator really applies the OpenAPI 3.1 schemas.
func TestContractValidatorRejectsWrongResponses(t *testing.T) {
	doc := loadContract(t)
	const okHealth, okProblem = `{"status":"ok"}`, `{"type":"about:blank","title":"x","status":404,"code":"not_found"}`
	tests := []struct {
		name, path, contentType, body string
		status                        int
		omitRequestID, valid          bool
	}{
		{name: "valid", path: "/healthz", status: 200, body: okHealth, valid: true},
		{name: "valid problem", path: "/healthz", status: 404, contentType: "application/problem+json", body: okProblem, valid: true},
		{name: "const violated", path: "/healthz", status: 200, body: `{"status":"fine"}`},
		{name: "missing property", path: "/api/v1/meta", status: 200, body: `{"version":"v1"}`},
		{name: "wrong type", path: "/api/v1/meta", status: 200, body: `{"version":1,"goVersion":"go"}`},
		{name: "null", path: "/api/v1/meta", status: 200, body: `{"version":"v1","goVersion":null}`},
		{name: "undocumented property", path: "/healthz", status: 200, body: `{"status":"ok","x":1}`},
		{name: "enum behind a reference", path: "/readyz", status: 200, body: `{"status":"ready","checks":{"database":"up","migrations":"ok","role":"ok"}}`},
		{name: "pattern", path: "/healthz", status: 404, contentType: "application/problem+json", body: strings.Replace(okProblem, "not_found", "Not Found", 1)},
		{name: "numeric bound", path: "/healthz", status: 404, contentType: "application/problem+json", body: strings.Replace(okProblem, "404", "200", 1)},
		{name: "content type", path: "/healthz", status: 200, contentType: "text/html", body: okHealth},
		{name: "missing header", path: "/healthz", status: 200, body: okHealth, omitRequestID: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"x"}}
			if tt.contentType != "" {
				header.Set("Content-Type", tt.contentType)
			}
			if tt.omitRequestID {
				header.Del("X-Request-ID")
			}
			err := validateResponse(doc, http.MethodGet, tt.path, tt.status, header, []byte(tt.body))
			if (err == nil) != tt.valid {
				t.Errorf("err = %v, want valid = %v", err, tt.valid)
			}
		})
	}
}
