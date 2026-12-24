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
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/tenancy"
	"github.com/Mohith-c7/quittance/web"
)

const (
	startupTimeout   = 15 * time.Second
	readinessTimeout = 3 * time.Second
	shutdownTimeout  = 20 * time.Second
)

func serverCommand(ctx context.Context, getenv config.Getenv, stdout io.Writer) error {
	cfg, err := config.LoadServer(getenv)
	if err != nil {
		return err
	}
	return runServer(ctx, cfg, newLogger(stdout, cfg.LogLevel), allowPrivilegedRole(getenv))
}

// runServer serves until ctx is cancelled and then lets requests in progress finish.
func runServer(ctx context.Context, cfg config.Server, logger *slog.Logger, allowPrivileged bool) error {
	warnAboutTransport(logger, cfg.Common, cfg.DatabaseURL)
	startCtx, cancel := context.WithTimeout(ctx, startupTimeout)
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
	// Outdated migrations do not prevent the start: /readyz reports them, and the server becomes ready
	// once they have been applied.
	if err := st.CheckMigrations(startCtx); err != nil {
		logger.Warn("not ready to serve", "error", err.Error())
	}

	webApp, err := httpx.WebApp(web.Assets())
	if err != nil {
		return fmt.Errorf("web application: %w", err)
	}
	setupToken, err := prepareSetup(startCtx, st, cfg.SetupToken.Reveal(), logger)
	if err != nil {
		return err
	}
	router := newRoutes(services{
		store: st, clock: clock.Real{}, logger: logger, cfg: cfg,
		hasher: auth.NewHasher(auth.ProductionHashParams), setupToken: setupToken,
		ready: []httpx.ReadinessCheck{
			{Name: "database", Check: st.Ping},
			{Name: "migrations", Check: st.CheckMigrations},
			{Name: "role", Check: checkRole},
		},
	}).Router()
	router.SetFallback(webApp)
	handler := newHandler(cfg, logger, clock.Real{}, router)
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	if host, _, err := net.SplitHostPort(cfg.ListenAddr); cfg.Environment == config.Development &&
		(err != nil || (host != "localhost" && !net.ParseIP(host).IsLoopback())) {
		logger.Warn("development mode is reachable from other machines; its session cookies are sent without encryption")
	}
	logger.Info("server started", "addr", ln.Addr().String(), "environment", string(cfg.Environment), "version", buildInfo().Version)
	return serve(ctx, ln, handler, logger)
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
		Store: s.store, Clock: s.clock, Logger: s.logger, Hasher: s.hasher, SetupToken: s.setupToken,
	}).Register(rt)
	rt.Handle("GET /api/v1/audit-events", auth.Require(auth.AuditRead), audit.ListHandler(s.store, s.logger, auth.OrgFrom))
	return rt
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
