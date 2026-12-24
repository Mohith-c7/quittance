package httpx

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"runtime/debug"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/clock"
)

// DefaultMaxBodyBytes is the request body limit for ordinary JSON endpoints.
const DefaultMaxBodyBytes = 1 << 20

const requestIDHeader = "X-Request-ID"

// Middleware wraps a handler with additional behaviour.
type Middleware func(http.Handler) http.Handler

// Chain applies middleware to h; the first one listed sees the request first.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// Options configures the standard middleware stack.
type Options struct {
	Logger       *slog.Logger
	Clock        clock.Clock
	MaxBodyBytes int64
	// BodyLimits has the routes with another limit, by method and path, as in "POST /api/v1/x".
	BodyLimits map[string]int64
	// HSTS tells browsers to use HTTPS only. Enable it wherever users reach the server through TLS.
	HSTS bool
	// TrustedProxies are the peers whose X-Forwarded-For header is believed.
	TrustedProxies []netip.Prefix
}

// Standard wraps h with the middleware every request goes through. Logging is outside recovery so that
// a panicking request is logged with the status the client received.
func Standard(h http.Handler, o Options) http.Handler {
	return Chain(h,
		WithRequestID(),
		WithClientIP(o.TrustedProxies),
		AccessLog(o.Logger, o.Clock),
		Recover(o.Logger),
		SecurityHeaders(o.HSTS),
		limitBody(func(r *http.Request) int64 {
			if limit, ok := o.BodyLimits[r.Method+" "+r.URL.Path]; ok {
				return limit
			}
			return o.MaxBodyBytes
		}),
	)
}

type requestIDKey struct{}

// RequestID returns the id of the request the context belongs to, or "" outside a request.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// WithRequestID gives every request a new id and returns it in X-Request-ID. An id sent by the client is
// ignored: it could be used to forge or confuse log entries.
func WithRequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := uuid.NewV7().String()
			w.Header().Set(requestIDHeader, id)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
		})
	}
}

// AccessLog writes one record per request. The query string, headers and body are never logged because
// they can carry credentials or personal data.
func AccessLog(logger *slog.Logger, clk clock.Clock) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := clk.Now()
			rec := &responseRecorder{ResponseWriter: w}
			defer func() {
				status := rec.status
				if status == 0 {
					status = http.StatusOK // What net/http sends when a handler writes nothing.
				}
				logger.LogAttrs(r.Context(), slog.LevelInfo, "http request",
					slog.String("request_id", RequestID(r.Context())),
					slog.String("method", r.Method),
					slog.String("path", r.URL.Path),
					slog.String("route", r.Pattern),
					slog.Int("status", status),
					slog.Int64("bytes", rec.bytes),
					slog.Float64("duration_ms", float64(clk.Now().Sub(start).Microseconds())/1000),
					slog.String("remote_addr", r.RemoteAddr),
					slog.String("client_ip", ClientIP(r.Context()).String()),
				)
			}()
			next.ServeHTTP(rec, r)
		})
	}
}

// Recover turns a panic into a 500 problem document that says nothing about the cause, which is logged.
// If the response has already started it aborts the connection, so that the client cannot mistake a
// truncated body for a complete one.
func Recover(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := &responseRecorder{ResponseWriter: w}
			defer func() {
				cause := recover()
				if cause == nil {
					return
				}
				if cause == http.ErrAbortHandler {
					panic(cause)
				}
				logger.LogAttrs(r.Context(), slog.LevelError, "panic in http handler",
					slog.String("request_id", RequestID(r.Context())),
					slog.String("panic", fmt.Sprint(cause)),
					slog.String("stack", string(debug.Stack())),
				)
				if rec.status != 0 {
					panic(http.ErrAbortHandler)
				}
				// These describe the response the handler was preparing: its length would cut the problem
				// document short, and its validators and lifetime would let caches keep the error.
				h := w.Header()
				for _, name := range []string{
					"Content-Length", "Content-Encoding", "Content-Range", "Content-Disposition",
					"ETag", "Last-Modified", "Expires", "Set-Cookie", "Location",
				} {
					h.Del(name)
				}
				h.Set("Cache-Control", "no-store")
				WriteProblem(w, r, http.StatusInternalServerError, CodeInternal, "An unexpected error occurred. Quote the request id when reporting it.")
			}()
			next.ServeHTTP(rec, r)
		})
	}
}

// SecurityHeaders sets the headers suited to API responses. A handler that serves HTML replaces the
// Content-Security-Policy and Cache-Control values with its own.
func SecurityHeaders(hsts bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
			h.Set("Cross-Origin-Resource-Policy", "same-origin")
			h.Set("Cache-Control", "no-store")
			if hsts {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// LimitBody rejects a request whose declared length exceeds limit, and makes reading beyond limit fail
// with *http.MaxBytesError when the length was not declared.
func LimitBody(limit int64) Middleware {
	return limitBody(func(*http.Request) int64 { return limit })
}

func limitBody(limitOf func(*http.Request) int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit := limitOf(r)
			if r.ContentLength > limit {
				w.Header().Set("Connection", "close")
				WriteProblem(w, r, http.StatusRequestEntityTooLarge, CodeBodyTooLarge,
					fmt.Sprintf("The request body must not exceed %d bytes.", limit))
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	}
}

// responseRecorder remembers the final status and the number of body bytes written.
type responseRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (r *responseRecorder) WriteHeader(status int) {
	// 1xx responses other than 101 precede the real one.
	if r.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach the connection's own writer.
func (r *responseRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
