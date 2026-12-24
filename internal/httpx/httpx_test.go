package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/clock"
)

func text(s string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, s) })
}

func do(h http.Handler, method, target string, body io.Reader) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, target, body))
	return w
}

// stack returns h behind the standard middleware and the buffer its logs go to.
func stack(h http.Handler) (http.Handler, *bytes.Buffer) {
	var logs bytes.Buffer
	return Standard(h, Options{
		Logger:       slog.New(slog.NewJSONHandler(&logs, nil)),
		Clock:        clock.NewFake(time.Unix(0, 0)),
		MaxBodyBytes: 16,
	}), &logs
}

func wantProblem(t *testing.T, w *httptest.ResponseRecorder, status int, code string) Problem {
	t.Helper()
	if w.Code != status {
		t.Errorf("status = %d, want %d", w.Code, status)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var p Problem
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	if p.Status != status || p.Code != code || p.Type != "about:blank" || p.Title != http.StatusText(status) {
		t.Errorf("problem = %+v, want status %d code %q", p, status, code)
	}
	return p
}

func testRouter() *Router {
	rt := NewRouter()
	rt.Handle("GET /api/v1/things/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "thing "+r.PathValue("id"))
	}))
	rt.Handle("DELETE /api/v1/things/{id}", text("deleted"))
	// With the pattern above, a method-less catch-all per path would be a ServeMux conflict.
	rt.Handle("POST /api/v1/things/import", text("imported"))
	rt.Handle("GET /api/v1/tree/", text("tree"))
	return rt
}

func TestRouterDispatch(t *testing.T) {
	rt := testRouter()
	rt.SetFallback(text("web page"))
	tests := []struct{ method, target, want string }{
		{"GET", "/api/v1/things/42", "thing 42"},
		{"HEAD", "/api/v1/things/42", "thing 42"}, // The server, not the handler, drops the body.
		{"POST", "/api/v1/things/import", "imported"},
		{"GET", "/", "web page"},
		{"GET", "/cases/1", "web page"},
		{"GET", "/apiary", "web page"},
		{"GET", "/readyzx", "web page"},
		{"GET", "/vantages", "web page"},
	}
	for _, tt := range tests {
		if w := do(rt, tt.method, tt.target, nil); w.Code != 200 || w.Body.String() != tt.want {
			t.Errorf("%s %s = %d %q, want %q", tt.method, tt.target, w.Code, w.Body, tt.want)
		}
	}
}

func TestRouterUnknownPaths(t *testing.T) {
	for _, withFallback := range []bool{false, true} {
		rt := testRouter()
		if withFallback {
			rt.SetFallback(text("web page"))
		}
		for _, target := range []string{
			"/api/v1/nope", "/api/v1/", "/api/v1", "/api/v2/things/1", "/vantage/v1/nope", "/vantage/v1/", "/vantage/v1",
			"/api/v1/things", "/api/v1/no%2Fpe",
			"/healthz/", "/readyz/", "/readyz/x", "/readyz%2Fx",
		} {
			for _, method := range []string{"GET", "POST"} {
				wantProblem(t, do(rt, method, target, nil), 404, CodeNotFound)
			}
		}
		if !withFallback {
			wantProblem(t, do(rt, "GET", "/", nil), 404, CodeNotFound)
		}
	}
}

func TestRouterMethodNotAllowedKeepsAllow(t *testing.T) {
	rt := testRouter()
	rt.SetFallback(text("web page"))
	w := do(rt, "PATCH", "/api/v1/things/42", nil)
	wantProblem(t, w, 405, CodeMethodNotAllowed)
	if got := w.Header().Get("Allow"); got != "DELETE, GET, HEAD" {
		t.Errorf("Allow = %q", got)
	}
}

func TestRouterRedirectsToCanonicalPath(t *testing.T) {
	rt := testRouter()
	rt.SetFallback(text("web page"))
	for target, want := range map[string]string{
		"/api/v1//things/42": "/api/v1/things/42",
		"/api/v1/x/../nope":  "/api/v1/nope",
		"/api/v1/tree":       "/api/v1/tree/",
	} {
		w := do(rt, "GET", target, nil)
		if w.Code != 307 || w.Header().Get("Location") != want {
			t.Errorf("%s = %d to %q, want 307 to %q", target, w.Code, w.Header().Get("Location"), want)
		}
	}
}

func TestRouterRejectsBadPatterns(t *testing.T) {
	for name, patterns := range map[string][]string{
		"no method": {"/api/v1/x"},
		"duplicate": {"GET /x", "GET /x"},
		"conflict":  {"GET /{a}/x", "GET /x/{b}"},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("registration did not panic")
				}
			}()
			rt := NewRouter()
			for _, p := range patterns {
				rt.Handle(p, text(""))
			}
		})
	}
}

func TestRequestIDIsServerGenerated(t *testing.T) {
	var seen string
	h, logs := stack(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = RequestID(r.Context()) }))
	r := httptest.NewRequest("GET", "/x?token=canary-query", nil)
	r.Header.Set("X-Request-ID", "forged")
	r.Header.Set("Authorization", "Bearer canary-header")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if seen == "" || seen == "forged" || w.Header().Get("X-Request-ID") != seen {
		t.Errorf("context id %q, header id %q", seen, w.Header().Get("X-Request-ID"))
	}
	var rec map[string]any
	if err := json.Unmarshal(logs.Bytes(), &rec); err != nil {
		t.Fatalf("log %q: %v", logs, err)
	}
	if rec["request_id"] != seen || rec["status"] != 200.0 || rec["path"] != "/x" || rec["method"] != "GET" {
		t.Errorf("log record = %v", rec)
	}
	if strings.Contains(logs.String(), "canary") {
		t.Errorf("log contains credentials: %s", logs)
	}
}

func TestAccessLogRecordsRouteStatusSizeAndDuration(t *testing.T) {
	var logs bytes.Buffer
	clk := clock.NewFake(time.Unix(0, 0))
	rt := NewRouter()
	rt.Handle("GET /things/{id}", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		clk.Advance(1500 * time.Microsecond)
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "short")
	}))
	h := Standard(rt, Options{Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Clock: clk, MaxBodyBytes: 1})
	// A real server: httptest.ResponseRecorder takes the informational 103 for the final status.
	srv := httptest.NewServer(h)
	res, err := http.Get(srv.URL + "/things/7")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	srv.Close() // Waits for the handler, and so for the log record.
	var rec map[string]any
	if err := json.Unmarshal(logs.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	if rec["route"] != "GET /things/{id}" || rec["status"] != 418.0 || rec["bytes"] != 5.0 || rec["duration_ms"] != 1.5 {
		t.Errorf("log record = %v", rec)
	}
}

func TestPanicBecomesOpaque500(t *testing.T) {
	h, logs := stack(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("internal-detail") }))
	w := do(h, "GET", "/", nil)
	p := wantProblem(t, w, 500, CodeInternal)
	if p.RequestID == "" || p.RequestID != w.Header().Get("X-Request-ID") {
		t.Errorf("requestId = %q", p.RequestID)
	}
	if strings.Contains(w.Body.String(), "internal-detail") {
		t.Errorf("response reveals the cause: %s", w.Body)
	}
	for _, want := range []string{"internal-detail", `"stack"`, p.RequestID, `"status":500`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %q: %s", want, logs)
		}
	}
}

func TestPanicAfterResponseStartedAbortsConnection(t *testing.T) {
	h, _ := stack(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "partial")
		_ = http.NewResponseController(w).Flush()
		panic("late")
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if body, err := io.ReadAll(res.Body); err == nil {
		t.Errorf("client read a complete response %q", body)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h, _ := stack(NewRouter()) // Error responses carry the headers as well.
	w := do(h, "GET", "/", nil)
	for name, want := range map[string]string{
		"Content-Security-Policy":   "default-src 'none'; frame-ancestors 'none'",
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "no-referrer",
		"Cache-Control":             "no-store",
		"Strict-Transport-Security": "",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	w = do(SecurityHeaders(true)(text("")), "GET", "/", nil)
	if w.Header().Get("Strict-Transport-Security") == "" {
		t.Error("HSTS header missing when enabled")
	}
}

func TestLimitBody(t *testing.T) {
	var readErr error
	called := false
	h, _ := stack(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		called = true
		_, readErr = io.ReadAll(r.Body)
	}))

	do(h, "POST", "/", strings.NewReader(strings.Repeat("a", 16)))
	if !called || readErr != nil {
		t.Errorf("body at the limit: called=%v err=%v", called, readErr)
	}

	called = false
	wantProblem(t, do(h, "POST", "/", strings.NewReader(strings.Repeat("a", 17))), 413, CodeBodyTooLarge)
	if called {
		t.Error("handler ran despite the declared length")
	}

	// io.MultiReader hides the length, as chunked encoding does.
	do(h, "POST", "/", io.MultiReader(strings.NewReader(strings.Repeat("a", 17))))
	var tooLarge *http.MaxBytesError
	if !errors.As(readErr, &tooLarge) {
		t.Errorf("undeclared oversized body: err = %v", readErr)
	}
}

func TestReadyz(t *testing.T) {
	ok := func(context.Context) error { return nil }
	fail := func(context.Context) error { return errors.New("internal-detail") }
	tests := []struct {
		name   string
		second func(context.Context) error
		status int
		body   string
	}{
		{"ready", ok, 200, `{"status":"ready","checks":{"a":"ok","b":"ok","c":"ok"}}`},
		{"not ready", fail, 503, `{"status":"not_ready","checks":{"a":"ok","b":"failed","c":"not_checked"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			h := Readyz(slog.New(slog.NewJSONHandler(&logs, nil)), time.Second,
				ReadinessCheck{"a", ok}, ReadinessCheck{"b", tt.second}, ReadinessCheck{"c", ok})
			w := do(h, "GET", "/readyz", nil)
			if w.Code != tt.status || strings.TrimSpace(w.Body.String()) != tt.body {
				t.Errorf("got %d %s", w.Code, w.Body)
			}
			if logged := strings.Contains(logs.String(), "internal-detail"); logged != (tt.status != 200) {
				t.Errorf("logs = %s", &logs)
			}
		})
	}
}

func TestReadyzTimesOut(t *testing.T) {
	h := Readyz(slog.New(slog.DiscardHandler), 10*time.Millisecond, ReadinessCheck{"slow", func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}})
	if w := do(h, "GET", "/readyz", nil); w.Code != 503 {
		t.Errorf("status = %d", w.Code)
	}
}

// The headers a handler prepared for its own response must not describe the error that replaces it.
func TestPanicDiscardsTheHeadersOfTheHandler(t *testing.T) {
	h, _ := stack(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for name, value := range map[string]string{
			"Content-Length": "5", "Content-Encoding": "gzip", "Content-Disposition": "attachment",
			"Cache-Control": "public, max-age=31536000, immutable", "ETag": `"x"`,
			"Last-Modified": "Mon, 01 Jan 2024 00:00:00 GMT", "Set-Cookie": "a=b",
		} {
			w.Header().Set(name, value)
		}
		panic("x")
	}))
	srv := httptest.NewServer(h) // A real server applies Content-Length.
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var p Problem
	if err := json.NewDecoder(res.Body).Decode(&p); err != nil || p.Code != CodeInternal || res.StatusCode != 500 {
		t.Errorf("status %d, problem %+v, err %v", res.StatusCode, p, err)
	}
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	for _, name := range []string{"Content-Encoding", "Content-Disposition", "ETag", "Last-Modified", "Set-Cookie"} {
		if got := res.Header.Get(name); got != "" {
			t.Errorf("%s = %q", name, got)
		}
	}
	if res.Header.Get("X-Request-ID") == "" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the standard headers are missing: %v", res.Header)
	}
}

func TestReadyzRunsOneSetOfChecksAtATime(t *testing.T) {
	const requests = 50
	var active, most, runs atomic.Int32
	h := Readyz(slog.New(slog.DiscardHandler), time.Minute, ReadinessCheck{"slow", func(context.Context) error {
		runs.Add(1)
		if n := active.Add(1); n > most.Load() {
			most.Store(n)
		}
		defer active.Add(-1)
		time.Sleep(50 * time.Millisecond)
		return nil
	}})
	var wg sync.WaitGroup
	for range requests {
		wg.Go(func() {
			if w := do(h, "GET", "/readyz", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"slow":"ok"`) {
				t.Errorf("got %d %s", w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	if most.Load() != 1 || runs.Load() >= requests {
		t.Errorf("%d sets of checks for %d requests, %d at once", runs.Load(), requests, most.Load())
	}
	// Nothing is remembered: a later request sees the state at that time.
	before := runs.Load()
	do(h, "GET", "/readyz", nil)
	if runs.Load() != before+1 {
		t.Error("a later request got an old result")
	}
}

// The client that triggered the checks may leave while others wait for the same result.
func TestReadyzResultDoesNotDependOnTheFirstClient(t *testing.T) {
	h := Readyz(slog.New(slog.DiscardHandler), time.Minute, ReadinessCheck{"a", func(ctx context.Context) error { return ctx.Err() }})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil).WithContext(ctx))
	if w.Code != 200 {
		t.Errorf("status = %d", w.Code)
	}
}
