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

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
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
	router := newRouter(logger, []httpx.ReadinessCheck{
		{Name: "database", Check: st.Ping},
		{Name: "migrations", Check: st.CheckMigrations},
		{Name: "role", Check: checkRole},
	})
	router.SetFallback(webApp)
	handler := newHandler(cfg, logger, clock.Real{}, router)
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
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
	})
}

// newRouter builds the complete route table of the API.
func newRouter(logger *slog.Logger, ready []httpx.ReadinessCheck) *httpx.Router {
	rt := httpx.NewRouter()
	rt.Handle("GET /healthz", httpx.Healthz())
	rt.Handle("GET /readyz", httpx.Readyz(logger, readinessTimeout, ready...))
	rt.Handle("GET /api/v1/meta", httpx.Meta(buildInfo()))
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
