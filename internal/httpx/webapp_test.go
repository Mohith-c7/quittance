package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func builtWebApp(t *testing.T) http.Handler {
	t.Helper()
	app, err := WebApp(fstest.MapFS{
		".gitkeep":            {},
		"index.html":          {Data: []byte("<!doctype html>index")},
		"favicon.svg":         {Data: []byte("<svg/>")},
		"assets/app-Ab12.js":  {Data: []byte("script")},
		"assets/app-Cd34.css": {Data: []byte("style")},
	})
	if err != nil {
		t.Fatal(err)
	}
	rt := testRouter()
	rt.SetFallback(app)
	h, _ := stack(rt)
	return h
}

func TestWebAppServesFilesAndClientRoutes(t *testing.T) {
	const revalidate, forever = "no-cache", "public, max-age=31536000, immutable"
	h := builtWebApp(t)
	for _, tt := range []struct{ path, body, contentType, cacheControl string }{
		{"/", "<!doctype html>index", "text/html; charset=utf-8", revalidate},
		{"/index.html", "<!doctype html>index", "text/html; charset=utf-8", revalidate},
		{"/domains/example.com", "<!doctype html>index", "text/html; charset=utf-8", revalidate},
		{"/.gitkeep", "<!doctype html>index", "text/html; charset=utf-8", revalidate},
		{"/favicon.svg", "<svg/>", "image/svg+xml", revalidate},
		{"/assets/app-Ab12.js", "script", "text/javascript; charset=utf-8", forever},
		{"/assets/app-Cd34.css", "style", "text/css; charset=utf-8", forever},
	} {
		w := do(h, http.MethodGet, tt.path, nil)
		if w.Code != 200 || w.Body.String() != tt.body {
			t.Errorf("%s = %d %q", tt.path, w.Code, w.Body)
		}
		for name, want := range map[string]string{
			"Content-Type": tt.contentType, "Cache-Control": tt.cacheControl,
			"Content-Security-Policy": webContentSecurityPolicy, "X-Content-Type-Options": "nosniff",
		} {
			if got := w.Header().Values(name); len(got) != 1 || got[0] != want {
				t.Errorf("%s: %s = %q, want %q", tt.path, name, got, want)
			}
		}

		head := do(h, http.MethodHead, tt.path, nil)
		if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("ETag") != w.Header().Get("ETag") {
			t.Errorf("HEAD %s = %d, %d bytes, headers %v", tt.path, head.Code, head.Body.Len(), head.Header())
		}

		req := httptest.NewRequest(http.MethodGet, tt.path, nil)
		req.Header.Set("If-None-Match", w.Header().Get("ETag"))
		cached := httptest.NewRecorder()
		h.ServeHTTP(cached, req)
		if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
			t.Errorf("%s with its ETag = %d %q", tt.path, cached.Code, cached.Body)
		}
	}
}

func TestWebAppPolicyForbidsInlineAndForeignCode(t *testing.T) {
	if !strings.HasPrefix(webContentSecurityPolicy, "default-src 'none'; script-src 'self'; ") ||
		strings.Contains(webContentSecurityPolicy, "unsafe") || strings.Contains(webContentSecurityPolicy, "*") {
		t.Errorf("policy = %s", webContentSecurityPolicy)
	}
}

func TestWebAppRejectsOtherRequests(t *testing.T) {
	h := builtWebApp(t)
	wantProblem(t, do(h, http.MethodGet, "/assets/app-old.js", nil), http.StatusNotFound, CodeNotFound)
	wantProblem(t, do(h, http.MethodGet, "/api/v1/unknown", nil), http.StatusNotFound, CodeNotFound)
	for _, method := range []string{http.MethodPost, http.MethodDelete, http.MethodOptions} {
		w := do(h, method, "/", nil)
		wantProblem(t, w, http.StatusMethodNotAllowed, CodeMethodNotAllowed)
		if allow := w.Header().Get("Allow"); allow != "GET, HEAD" {
			t.Errorf("%s: Allow = %q", method, allow)
		}
	}
}

func TestWebAppThatWasNotBuilt(t *testing.T) {
	app, err := WebApp(fstest.MapFS{".gitkeep": {}})
	if err != nil {
		t.Fatal(err)
	}
	h, _ := stack(app)
	for _, path := range []string{"/", "/cases", "/assets/app.js"} {
		w := do(h, http.MethodGet, path, nil)
		wantProblem(t, w, http.StatusServiceUnavailable, CodeWebAppNotBuilt)
		if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control = %q", path, cc)
		}
	}
	wantProblem(t, do(h, http.MethodPost, "/", nil), http.StatusMethodNotAllowed, CodeMethodNotAllowed)
}

func TestWebAppRejectsUnusableBuilds(t *testing.T) {
	for name, files := range map[string]fstest.MapFS{
		"no index":     {"assets/app.js": {}},
		"unknown type": {"index.html": {}, "assets/app.wasm": {}},
	} {
		if _, err := WebApp(files); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
