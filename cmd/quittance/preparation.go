package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/secrets"
)

// preparation checks the master key and starts missing ledgers once, before anything relies on them. That is normally
// at the start. If the migrations are applied later, it is when the server is first asked whether it is ready, or for
// anything else.
type preparation struct {
	run func() error
	// stop ends the server. It is called if run finds that the server must not go on.
	stop func()

	mu      sync.Mutex
	done    bool
	current *attempt // nil while run is not running.
	fatal   error
}

type attempt struct {
	finished chan struct{}
	err      error // Set before finished is closed.
}

// ensure returns nil once run has succeeded. Until then it starts run, unless it is running already, and waits for it for
// as long as ctx allows. run goes on after that, because it can take longer than a request may.
func (p *preparation) ensure(ctx context.Context) error {
	p.mu.Lock()
	if p.done {
		p.mu.Unlock()
		return nil
	}
	a := p.current
	if a == nil {
		a = &attempt{finished: make(chan struct{})}
		p.current = a
		go p.try(a)
	}
	p.mu.Unlock()
	select {
	case <-a.finished:
		return a.err
	case <-ctx.Done():
		return fmt.Errorf("the ledgers are still being prepared: %w", ctx.Err())
	}
}

func (p *preparation) try(a *attempt) {
	a.err = p.run()
	p.mu.Lock()
	p.done, p.current = a.err == nil, nil
	// Any other failure, such as a lost connection, can be gone at the next attempt.
	hopeless := errors.Is(a.err, secrets.ErrWrongKey) || errors.Is(a.err, secrets.ErrDecrypt) || errors.Is(a.err, ledger.ErrDamaged)
	if hopeless && p.fatal == nil {
		p.fatal = a.err
	}
	p.mu.Unlock()
	close(a.finished)
	if hopeless {
		p.stop()
	}
}

// fatalError returns why the server has been stopped, or nil if it has not.
func (p *preparation) fatalError() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fatal
}

const codeNotReady = "not_ready"

// guard keeps requests from both APIs until the preparation has succeeded. With a wrong master key a new organisation would
// otherwise get a ledger that the right key does not open.
func (p *preparation) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The version is public and does not depend on the database.
		if (strings.HasPrefix(r.URL.Path, "/api/v1/") && r.URL.Path != "/api/v1/meta") || strings.HasPrefix(r.URL.Path, "/vantage/v1/") {
			if p.ensure(r.Context()) != nil { // The readiness check logs the reason.
				httpx.WriteProblem(w, r, http.StatusServiceUnavailable, codeNotReady, "The server is not ready yet. The readiness check and its log say why.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
