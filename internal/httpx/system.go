package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// BuildInfo identifies the running binary. Members that the build did not record are omitted.
type BuildInfo struct {
	Version    string `json:"version"`
	GoVersion  string `json:"goVersion"`
	Commit     string `json:"commit,omitempty"`
	CommitTime string `json:"commitTime,omitempty"`
	// Modified is true when the binary was built from a tree with uncommitted changes.
	Modified *bool `json:"modified,omitempty"`
}

// Meta serves the build information.
func Meta(info BuildInfo) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, info)
	})
}

// Healthz reports that the process is alive. It deliberately checks nothing else: a database outage must
// not make an orchestrator restart the server.
func Healthz() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, struct {
			Status string `json:"status"`
		}{"ok"})
	})
}

// ReadinessCheck is one condition for serving traffic.
type ReadinessCheck struct {
	Name  string
	Check func(context.Context) error
}

type readiness struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

// Readyz runs the checks in order and stops at the first failure, since later ones depend on earlier
// ones. The response names the failed check; the reason is only logged.
//
// Anyone may call this endpoint, so requests that arrive while the checks run share their result: a flood
// of them occupies one database connection and cannot starve other requests, or the genuine probe.
func Readyz(logger *slog.Logger, timeout time.Duration, checks ...ReadinessCheck) http.Handler {
	type outcome struct {
		status int
		result readiness
	}
	evaluate := func(ctx context.Context) outcome {
		// The result is for other requests too, so it must not depend on whether this client stays.
		checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()

		result := readiness{Status: "ready", Checks: make(map[string]string, len(checks))}
		status := http.StatusOK
		for _, c := range checks {
			if status != http.StatusOK {
				result.Checks[c.Name] = "not_checked"
				continue
			}
			if err := c.Check(checkCtx); err != nil {
				logger.LogAttrs(ctx, slog.LevelError, "readiness check failed",
					slog.String("request_id", RequestID(ctx)),
					slog.String("check", c.Name),
					slog.String("error", err.Error()),
				)
				result.Status, result.Checks[c.Name] = "not_ready", "failed"
				status = http.StatusServiceUnavailable
				continue
			}
			result.Checks[c.Name] = "ok"
		}
		return outcome{status, result}
	}

	var mu sync.Mutex
	var running func() outcome // nil while no checks run.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if running == nil {
			running = sync.OnceValue(func() outcome {
				defer func() {
					mu.Lock()
					defer mu.Unlock()
					running = nil
				}()
				return evaluate(r.Context())
			})
		}
		wait := running
		mu.Unlock()
		o := wait()
		WriteJSON(w, o.status, o.result)
	})
}
