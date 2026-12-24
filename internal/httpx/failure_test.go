package httpx

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func TestRequestIDsAreUniqueUnderConcurrency(t *testing.T) {
	h := WithRequestID()(text(""))
	var ids sync.Map
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 500 {
				id := do(h, "GET", "/", nil).Header().Get("X-Request-ID")
				if _, dup := ids.LoadOrStore(id, true); dup || id == "" {
					t.Errorf("request id %q is empty or repeated", id)
				}
			}
		})
	}
	wg.Wait()
}

// A path chosen by an attacker must not be able to add a line to the log.
func TestAccessLogCannotBeForgedThroughThePath(t *testing.T) {
	h, logs := stack(NewRouter())
	do(h, "GET", "/x%0A%7B%22msg%22%3A%22forged%22%7D%0D%1B%5B31m", nil)
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 1 || !json.Valid([]byte(lines[0])) || strings.Contains(logs.String(), "\x1b") {
		t.Errorf("log = %q", logs)
	}
}

func TestAbortHandlerPanicIsPassedOn(t *testing.T) {
	h, logs := stack(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer func() {
		if cause := recover(); cause != http.ErrAbortHandler {
			t.Errorf("recovered %v", cause)
		}
		if strings.Contains(logs.String(), "panic in http handler") {
			t.Errorf("a deliberate abort is logged as an error: %s", logs)
		}
	}()
	do(h, "GET", "/", nil)
}

func TestUnencodableResponseBecomes500(t *testing.T) {
	h, _ := stack(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]any{"canary-key": func() {}})
	}))
	w := do(h, "GET", "/", nil)
	wantProblem(t, w, http.StatusInternalServerError, CodeInternal)
	if strings.Contains(w.Body.String(), "func") {
		t.Errorf("response reveals the cause: %s", w.Body)
	}
}

// With HTTP/1.1 keep-alive, an oversized body that nobody read must not be taken for the next request.
func TestOversizedBodyIsNotParsedAsAnotherRequest(t *testing.T) {
	var logs strings.Builder
	var mu sync.Mutex
	paths := []string{}
	h := Standard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		paths = append(paths, r.URL.Path)
	}), Options{Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Clock: realClock{}, MaxBodyBytes: 16})
	srv := httptest.NewServer(h)
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	smuggled := "GET /smuggled HTTP/1.1\r\nHost: x\r\n\r\n"
	if _, err := io.WriteString(conn, "POST /first HTTP/1.1\r\nHost: x\r\nContent-Length: 999999\r\n\r\n"+smuggled); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusRequestEntityTooLarge || !res.Close {
		t.Errorf("status = %d, connection closes = %v", res.StatusCode, res.Close)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 0 {
		t.Errorf("handler ran for %q", paths)
	}
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func TestHEADFollowsGET(t *testing.T) {
	h, _ := stack(testRouter())
	srv := httptest.NewServer(h)
	defer srv.Close()
	// "import" also matches GET /api/v1/things/{id}.
	for path, status := range map[string]int{"/api/v1/nope": 404, "/api/v1/things/7": 200, "/api/v1/things/import": 200} {
		res, err := http.Head(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != status {
			t.Errorf("HEAD %s = %d, want %d", path, res.StatusCode, status)
		}
	}
}

// ServeMux compares the decoded, cleaned path, so an encoded or dotted API path must not reach the web page.
func TestDisguisedAPIPathsNeverGetTheWebPage(t *testing.T) {
	h := builtWebApp(t)
	for _, target := range []string{
		"/api", "/api/", "/api%2Fv1%2Fnope", "/%61pi/v1/nope", "/vantage/v1", "/vantage%2Fv1%2Fx", "/x%2F..%2Fapi/v1/nope",
	} {
		wantProblem(t, do(h, "GET", target, nil), http.StatusNotFound, CodeNotFound)
	}
}

func TestRedirectsStayOnThisHost(t *testing.T) {
	h := builtWebApp(t)
	for _, target := range []string{"//evil.example/x", "//evil.example/%2e%2e", "/.//evil.example", "/x/..//evil.example"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.Path, r.RequestURI = target, target
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if loc := w.Header().Get("Location"); strings.HasPrefix(loc, "//") || strings.Contains(loc, "://") {
			t.Errorf("%s redirects to %q", target, loc)
		}
	}
}

func TestWebAppCannotBeLeftThroughThePath(t *testing.T) {
	h := builtWebApp(t)
	for _, target := range []string{"/assets/%2e%2e/%2e%2e/go.mod", "/assets/", "/assets/.gitkeep", "/assets/app-Ab12.js/", "/assets/APP-AB12.JS"} {
		wantProblem(t, do(h, "GET", target, nil), http.StatusNotFound, CodeNotFound)
	}
}

func TestWebAppRangeRequests(t *testing.T) {
	h := builtWebApp(t)
	for value, want := range map[string]struct {
		status int
		body   string
	}{
		"bytes=0-2":     {http.StatusPartialContent, "scr"},
		"bytes=-3":      {http.StatusPartialContent, "ipt"},
		"bytes=100-200": {http.StatusRequestedRangeNotSatisfiable, ""},
	} {
		r := httptest.NewRequest("GET", "/assets/app-Ab12.js", nil)
		r.Header.Set("Range", value)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want.status || (want.body != "" && w.Body.String() != want.body) {
			t.Errorf("%s = %d %q", value, w.Code, w.Body)
		}
	}
}

func TestWebAppETagFollowsTheContent(t *testing.T) {
	tag := func(content string) string {
		app, err := WebApp(fstest.MapFS{"index.html": {Data: []byte(content)}})
		if err != nil {
			t.Fatal(err)
		}
		return do(app, "GET", "/", nil).Header().Get("ETag")
	}
	if a, b := tag("one"), tag("two"); a == b || a != tag("one") {
		t.Errorf("ETags %s and %s", a, b)
	}
}
