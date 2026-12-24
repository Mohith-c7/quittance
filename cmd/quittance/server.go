package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/tenancy"
	"github.com/Mohith-c7/quittance/web"
)

const (
	startupTimeout = 15 * time.Second
	// The key of every organisation is checked, one after the other.
	ledgerCheckTimeout = 2 * time.Minute
	readinessTimeout   = 3 * time.Second
	shutdownTimeout    = 20 * time.Second
)

// startLimits bound the steps of the start. The time that one step takes is not taken from another.
type startLimits struct {
	// database is for connecting and examining the database, and again for finding out whether a setup is needed.
	database time.Duration
	ledgers  time.Duration
}

func serverCommand(ctx context.Context, getenv config.Getenv, stdout io.Writer) error {
	cfg, err := config.LoadServer(getenv)
	if err != nil {
		return err
	}
	return runServer(ctx, cfg, newLogger(stdout, cfg.LogLevel), allowPrivilegedRole(getenv))
}

// runServer serves until ctx is cancelled and then lets requests in progress finish.
func runServer(ctx context.Context, cfg config.Server, logger *slog.Logger, allowPrivileged bool) error {
	return runServerWithin(ctx, startLimits{database: startupTimeout, ledgers: ledgerCheckTimeout}, cfg, logger, allowPrivileged)
}

func runServerWithin(ctx context.Context, limits startLimits, cfg config.Server, logger *slog.Logger, allowPrivileged bool) error {
	warnAboutTransport(logger, cfg.Common, cfg.DatabaseURL)
	startCtx, cancel := context.WithTimeout(ctx, limits.database)
	defer cancel()
	st, err := store.Open(startCtx, cfg.DatabaseURL.Reveal())
	if err != nil {
		return err
	}
	defer st.Close()

	checkRole := st.CheckRuntimeRole
	if allowPrivileged {
		logger.Warn("the check of the database role is disabled; tenant isolation is not guaranteed")
		checkRole = func(context.Context) error { return nil }
	}
	if err := checkRole(startCtx); err != nil {
		return fmt.Errorf("refusing to start: %w", err)
	}

	ledgers := ledger.New(clock.Real{}, cfg.MasterKey, logger)
	serveCtx, stop := context.WithCancel(ctx)
	defer stop()
	prepared := &preparation{stop: stop, run: func() error {
		ctx, cancel := context.WithTimeout(serveCtx, limits.ledgers)
		defer cancel()
		if err := st.CheckMigrations(ctx); err != nil {
			return err
		}
		return tenancy.PrepareLedgers(ctx, st, ledgers, logger)
	}}
	// Outdated migrations do not prevent the start: /readyz reports them, and the server becomes ready
	// once they have been applied. The ledgers are then prepared before it does.
	if err := st.CheckMigrations(startCtx); err != nil {
		logger.Warn("not ready to serve", "error", err.Error())
	} else if err := prepared.ensure(ctx); err != nil {
		return fmt.Errorf("refusing to start: %w", err)
	}

	webApp, err := httpx.WebApp(web.Assets())
	if err != nil {
		return fmt.Errorf("web application: %w", err)
	}
	setupCtx, cancelSetup := context.WithTimeout(ctx, limits.database)
	defer cancelSetup()
	setupToken, err := prepareSetup(setupCtx, st, cfg.SetupToken.Reveal(), logger)
	if err != nil {
		return fmt.Errorf("find out whether the installation has been set up: %w", err)
	}
	router := newRoutes(services{
		store: st, clock: clock.Real{}, logger: logger, cfg: cfg,
		hasher: auth.NewHasher(auth.ProductionHashParams), ledger: ledgers, setupToken: setupToken,
		ready: []httpx.ReadinessCheck{
			{Name: "database", Check: st.Ping},
			{Name: "migrations", Check: func(ctx context.Context) error {
				if err := st.CheckMigrations(ctx); err != nil {
					return err
				}
				return prepared.ensure(ctx) // What the migrations leave to the server, which has the master key.
			}},
			{Name: "role", Check: checkRole},
		},
	}).Router()
	router.SetFallback(webApp)
	handler := newHandler(cfg, logger, clock.Real{}, prepared.guard(router))
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	if host, _, err := net.SplitHostPort(cfg.ListenAddr); cfg.Environment == config.Development &&
		(err != nil || (host != "localhost" && !net.ParseIP(host).IsLoopback())) {
		logger.Warn("development mode is reachable from other machines; its session cookies are sent without encryption")
	}
	logger.Info("server started", "addr", ln.Addr().String(), "environment", string(cfg.Environment), "version", buildInfo().Version)
	err = serve(serveCtx, ln, handler, logger)
	if fatal := prepared.fatalError(); fatal != nil {
		return errors.Join(fmt.Errorf("refusing to go on: %w", fatal), err)
	}
	return err
}

// warnAboutTransport only warns: a private network or a tunnel can be a reason to accept such a connection.
func warnAboutTransport(logger *slog.Logger, cfg config.Common, databaseURL config.Secret) {
	if cfg.Environment != config.Production {
		return
	}
	if warning := store.TransportWarning(databaseURL.Reveal()); warning != "" {
		logger.Warn(warning)
	}
}

func newHandler(cfg config.Server, logger *slog.Logger, clk clock.Clock, router http.Handler) http.Handler {
	return httpx.Standard(router, httpx.Options{
		Logger:       logger,
		Clock:        clk,
		MaxBodyBytes: httpx.DefaultMaxBodyBytes,
		HSTS:         cfg.Environment == config.Production,

		TrustedProxies: cfg.TrustedProxies,
	})
}

// prepareSetup returns the token that authorises the set-up of a new installation, or "" if it has been set
// up. A generated token is logged, since only someone who can read the log may set the installation up. It
// is not stored: after a restart without set-up there is another one.
func prepareSetup(ctx context.Context, st *store.Store, chosen string, logger *slog.Logger) (string, error) {
	needed, err := tenancy.SetupNeeded(ctx, st)
	if err != nil || !needed {
		return "", err
	}
	if chosen != "" {
		logger.Warn("this installation has not been set up; use the token from " + config.SetupTokenVar)
		return chosen, nil
	}
	token := auth.NewToken()
	logger.Warn("this installation has not been set up; use this one-time token", "setup_token", token)
	return token, nil
}

// services is what the handlers need.
type services struct {
	store      *store.Store
	clock      clock.Clock
	logger     *slog.Logger
	cfg        config.Server
	hasher     *auth.Hasher
	ledger     *ledger.Ledger
	setupToken string
	ready      []httpx.ReadinessCheck
}

// newRoutes builds the complete route table of the API.
func newRoutes(s services) *auth.Routes {
	access := auth.New(auth.Options{
		Store: s.store, Clock: s.clock, Logger: s.logger, Hasher: s.hasher,
		IdleTimeout: s.cfg.SessionIdleTimeout, AbsoluteTimeout: s.cfg.SessionAbsoluteTimeout,
		InsecureCookies: s.cfg.Environment == config.Development,
	})
	rt := access.NewRoutes()
	rt.Handle("GET /healthz", auth.Public(), httpx.Healthz())
	rt.Handle("GET /readyz", auth.Public(), httpx.Readyz(s.logger, readinessTimeout, s.ready...))
	rt.Handle("GET /api/v1/meta", auth.Public(), httpx.Meta(buildInfo()))
	access.Register(rt)
	tenancy.New(tenancy.Options{
		Store: s.store, Clock: s.clock, Logger: s.logger, Hasher: s.hasher, Ledger: s.ledger, SetupToken: s.setupToken,
	}).Register(rt)
	rt.Handle("GET /api/v1/audit-events", auth.Require(auth.AuditRead), audit.ListHandler(s.store, s.logger, auth.OrgFrom))

	entries := ledger.NewAPI(s.store, s.ledger, s.logger, ledgerCaller)
	rt.Handle("GET /api/v1/ledger/entries", auth.Require(auth.LedgerRead), http.HandlerFunc(entries.ListEntries))
	rt.Handle("GET /api/v1/ledger/entries/{seq}", auth.Require(auth.LedgerRead), http.HandlerFunc(entries.GetEntry))
	rt.Handle("GET /api/v1/ledger/keys", auth.Require(auth.LedgerRead), http.HandlerFunc(entries.ListKeys))
	rt.Handle("POST /api/v1/ledger/keys", auth.Require(auth.LedgerRotateKey), http.HandlerFunc(entries.RotateKey))
	rt.Handle("POST /api/v1/ledger/checkpoints", auth.Require(auth.LedgerIssueCheckpoint), http.HandlerFunc(entries.IssueCheckpoint))
	rt.Handle("GET /api/v1/ledger/checkpoints/{checkpointId}", auth.Require(auth.LedgerRead), http.HandlerFunc(entries.DownloadCheckpoint))

	policies := policy.NewAPI(s.store, s.ledger, s.logger, ledgerCaller)
	rt.Handle("GET /api/v1/policy", auth.Require(auth.PolicyRead), http.HandlerFunc(policies.Get))
	rt.Handle("PUT /api/v1/policy", auth.Require(auth.PolicyManage), http.HandlerFunc(policies.Put))
	return rt
}

func ledgerCaller(ctx context.Context) ledger.Caller {
	p := auth.PrincipalFrom(ctx)
	return ledger.Caller{OrgID: p.OrgID, UserID: p.UserID, Actor: p.Actor()}
}

func serve(ctx context.Context, ln net.Listener, handler http.Handler, logger *slog.Logger) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	select {
	case err := <-served:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		// Requests are still running after the grace period; cut them off.
		return errors.Join(fmt.Errorf("shut down: %w", err), srv.Close())
	}
	logger.Info("server stopped")
	return nil
}
