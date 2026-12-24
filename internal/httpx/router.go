package httpx

import (
	"net/http"
	"path"
	"slices"
	"strings"
)

// Router dispatches requests with net/http patterns and answers unmatched ones with problem documents.
//
// The web application's fallback is held here rather than registered as the pattern "/" because a "/"
// pattern matches every method: `POST /api/v1/meta` would then be served the web page instead of a 405.
type Router struct {
	mux      *http.ServeMux
	patterns []string
	fallback http.Handler
}

// NewRouter returns an empty router.
func NewRouter() *Router { return &Router{mux: http.NewServeMux()} }

// Handle registers a handler for a pattern of the form "METHOD /path". Like http.ServeMux it panics if
// the pattern is invalid or conflicts with another; a test builds the full route table so that this is
// found before release.
func (rt *Router) Handle(pattern string, h http.Handler) {
	if method, _, ok := strings.Cut(pattern, " "); !ok || method == "" {
		panic("httpx: pattern " + pattern + " must start with a method")
	}
	rt.mux.Handle(pattern, h)
	rt.patterns = append(rt.patterns, pattern)
}

// SetFallback sets the handler for paths that match no route and are not reserved.
func (rt *Router) SetFallback(h http.Handler) { rt.fallback = h }

// Patterns returns the registered patterns in registration order.
func (rt *Router) Patterns() []string { return slices.Clone(rt.patterns) }

func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h, pattern := rt.mux.Handler(r)
	if pattern != "" {
		rt.mux.ServeHTTP(w, r)
		return
	}
	// No route matched. Run the handler ServeMux chose against a probe to learn which case this is; it
	// is the only way to obtain the Allow header.
	probe := probeWriter{header: http.Header{}}
	h.ServeHTTP(&probe, r)
	switch {
	case probe.status == http.StatusMethodNotAllowed:
		w.Header().Set("Allow", probe.header.Get("Allow"))
		WriteProblem(w, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "The resource does not support this method.")
	case probe.status != http.StatusNotFound:
		rt.mux.ServeHTTP(w, r) // A redirect to the canonical form of the path.
	case rt.fallback != nil && !isReservedPath(r.URL.Path):
		rt.fallback.ServeHTTP(w, r)
	default:
		WriteProblem(w, r, http.StatusNotFound, CodeNotFound, "The resource does not exist.")
	}
}

// reservedPrefixes hold the paths that are for programs. All of /api/ is included so that a wrong version
// number is an error too, and the health endpoints so that a probe of "/readyz/" cannot take the web page
// for the answer that the server is ready.
var reservedPrefixes = []string{"/api/", "/vantage/v1/", "/healthz/", "/readyz/"}

// isReservedPath reports whether an unknown path must be a JSON 404 and never the web page.
func isReservedPath(p string) bool {
	p = path.Clean("/"+p) + "/"
	return slices.ContainsFunc(reservedPrefixes, func(prefix string) bool { return strings.HasPrefix(p, prefix) })
}

// probeWriter records the status and headers of a response and discards its body.
type probeWriter struct {
	header http.Header
	status int
}

func (p *probeWriter) Header() http.Header { return p.header }

func (p *probeWriter) WriteHeader(status int) {
	if p.status == 0 {
		p.status = status
	}
}

func (p *probeWriter) Write(b []byte) (int, error) {
	p.WriteHeader(http.StatusOK)
	return len(b), nil
}
