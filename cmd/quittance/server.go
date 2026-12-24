package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/assets"
	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/cases"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/packs"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/scheduler"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/tenancy"
	"github.com/Mohith-c7/quittance/internal/vantage"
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
	return runServerWithin(ctx, startLimits{database: startupTimeout, ledgers: ledgerCheckTimeout}, cfg, logger, allowPrivileged, realSurroundings)
}

func runServerWithin(ctx context.Context, limits startLimits, cfg config.Server, logger *slog.Logger, allowPrivileged bool, around surroundings) error {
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

	ledgers := ledger.New(around.clock, cfg.MasterKey, logger)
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
	checking, err := newChecking(cfg.Checks, around)
	if err != nil {
		return err
	}
	work, err := newWork(st, around.clock, ledgers, cfg.MasterKey, logger)
	if err != nil {
		return err
	}
	router := newRoutes(services{
		store: st, clock: around.clock, logger: logger, cfg: cfg, work: work,
		hasher: auth.NewHasher(auth.ProductionHashParams), ledger: ledgers, setupToken: setupToken,
		observations: work.checks,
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
	handler := newHandler(cfg, logger, around.clock, prepared.guard(router))
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	if host, _, err := net.SplitHostPort(cfg.ListenAddr); cfg.Environment == config.Development &&
		(err != nil || (host != "localhost" && !net.ParseIP(host).IsLoopback())) {
		logger.Warn("development mode is reachable from other machines; its session cookies are sent without encryption")
	}
	logger.Info("server started", "addr", ln.Addr().String(), "environment", string(cfg.Environment), "version", buildInfo().Version)
	var background sync.WaitGroup
	background.Go(func() { work.scheduler.Run(serveCtx, around.round, prepared.ensure) })
	background.Go(func() { runBuiltInVantage(serveCtx, work, checking, prepared.ensure, logger) })
	err = serve(serveCtx, ln, handler, logger)
	stop()
	background.Wait() // Before the database is closed.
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
		BodyLimits:   map[string]int64{cases.UploadRoute: cases.MaxUploadBytes},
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

// work is what goes on without a request: domains, runs, cases and the scheduler that drives them.
type work struct {
	checks    *checks.Service
	vantages  *vantage.Service
	assets    *assets.Service
	cases     *cases.Service
	scheduler *scheduler.Scheduler
}

// newWork connects the packages that know of each other only through interfaces.
func newWork(st *store.Store, clk clock.Clock, ledgers *ledger.Ledger, master *secrets.MasterKey, logger *slog.Logger) (work, error) {
	registry, err := recipes.NewRegistry(recipes.All()...)
	if err != nil {
		return work{}, err
	}
	runs := checks.New(checks.Options{Store: st, Clock: clk, Ledger: ledgers, Recipes: registry, Logger: logger})
	domains := assets.New(assets.Options{Store: st, Clock: clk, Ledger: ledgers, Checks: runs, Logger: logger})
	runs.SetAuthority(domains)
	runs.Handle(evidence.PurposeOwnership, domains)
	mapper, err := cases.NewMapper(registry)
	if err != nil {
		return work{}, err
	}
	exposures := cases.New(cases.Options{Store: st, Clock: clk, Ledger: ledgers, Checks: runs, Assets: domains, Mapper: mapper, Logger: logger})
	domains.SetCases(exposures)
	for _, purpose := range []evidence.Purpose{evidence.PurposeReproduce, evidence.PurposeVerifyFix, evidence.PurposeRegression} {
		runs.Handle(purpose, exposures)
	}
	vantages := vantage.New(vantage.Options{Store: st, Clock: clk, Ledger: ledgers, Checks: runs, Master: master, Logger: logger})
	return work{checks: runs, vantages: vantages, assets: domains, cases: exposures, scheduler: scheduler.New(st, logger,
		// First, because a run can count only on the vantage points that are on the ledger.
		scheduler.Task{Name: "keys of vantage points", Do: vantages.Sync},
		scheduler.Task{Name: "runs", Do: runs.Sweep},
		scheduler.Task{Name: "ownership proofs", Do: domains.Sweep},
		// After them, because what a case needs depends on both.
		scheduler.Task{Name: "cases", Do: exposures.Sweep},
	)}, nil
}

// services is what the handlers need.
type services struct {
	store      *store.Store
	clock      clock.Clock
	logger     *slog.Logger
	cfg        config.Server
	hasher     *auth.Hasher
	ledger     *ledger.Ledger
	work       work
	setupToken string
	// observations are those that packs contain.
	observations packs.Observations
	ready        []httpx.ReadinessCheck
}

// newRoutes builds the complete route table of the API.
func newRoutes(s services) *auth.Routes {
	access := auth.New(auth.Options{
		Store: s.store, Clock: s.clock, Logger: s.logger, Hasher: s.hasher,
		IdleTimeout: s.cfg.SessionIdleTimeout, AbsoluteTimeout: s.cfg.SessionAbsoluteTimeout,
		InsecureCookies: s.cfg.Environment == config.Development,
		VantageOf: func(ctx context.Context, credential string) (uuid.UUID, bool, error) {
			id, err := s.work.checks.Authenticate(ctx, credential)
			if errors.Is(err, checks.ErrUnknownVantage) {
				return id, false, nil
			}
			return id, err == nil, err
		},
	})
	rt := access.NewRoutes()
	rt.Handle("GET /healthz", auth.Public(), httpx.Healthz())
	rt.Handle("GET /readyz", auth.Public(), httpx.Readyz(s.logger, readinessTimeout, s.ready...))
	rt.Handle("GET /api/v1/meta", auth.Public(), httpx.Meta(buildInfo()))
	access.Register(rt)
	tenancy.New(tenancy.Options{
		Store: s.store, Clock: s.clock, Logger: s.logger, Hasher: s.hasher, Ledger: s.ledger, SetupToken: s.setupToken,
		Installation: s.work.vantages.RecordAll,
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

	domains := assets.NewAPI(s.work.assets, ledgerCaller)
	rt.Handle("GET /api/v1/domains", auth.Require(auth.DomainRead), http.HandlerFunc(domains.ListDomains))
	rt.Handle("POST /api/v1/domains", auth.Require(auth.DomainManage), http.HandlerFunc(domains.AddDomain))
	rt.Handle("GET /api/v1/domains/{domainId}", auth.Require(auth.DomainRead), http.HandlerFunc(domains.GetDomain))
	rt.Handle("DELETE /api/v1/domains/{domainId}", auth.Require(auth.DomainRemove), http.HandlerFunc(domains.RemoveDomain))
	rt.Handle("POST /api/v1/domains/{domainId}/checks", auth.Require(auth.DomainManage), http.HandlerFunc(domains.CheckDomain))
	rt.Handle("GET /api/v1/domains/{domainId}/hostnames", auth.Require(auth.DomainRead), http.HandlerFunc(domains.ListHostnames))
	rt.Handle("POST /api/v1/domains/{domainId}/hostnames", auth.Require(auth.DomainManage), http.HandlerFunc(domains.AddHostname))
	rt.Handle("DELETE /api/v1/domains/{domainId}/hostnames/{hostnameId}", auth.Require(auth.DomainManage), http.HandlerFunc(domains.RemoveHostname))

	runs := checks.NewAPI(s.store, s.logger, auth.OrgFrom)
	rt.Handle("GET /api/v1/runs/{runId}", auth.Require(auth.RunRead), http.HandlerFunc(runs.GetRun))
	rt.Handle("GET /api/v1/observations/{observationId}/envelope", auth.Require(auth.RunRead), http.HandlerFunc(runs.DownloadObservation))

	exposures := s.work.cases
	if exposures == nil {
		exposures = cases.New(cases.Options{Clock: s.clock}) // Only the table is wanted, for the documents.
	}
	cases.NewAPI(exposures, caseCaller).Register(rt)

	vantage.NewAPI(s.work.vantages, s.clock).Register(rt)

	exports := packs.New(packs.Options{
		Store: s.store, Ledger: s.ledger, Clock: s.clock, Logger: s.logger, Observations: s.observations, Verify: verifyPack,
		Generator: "quittance " + buildInfo().Version, Caller: ledgerCaller,
	})
	rt.Handle("GET /api/v1/packs", auth.Require(auth.PackExport), http.HandlerFunc(exports.List))
	rt.Handle("POST /api/v1/packs", auth.Require(auth.PackExport), http.HandlerFunc(exports.Create))
	rt.Handle("GET /api/v1/packs/{packId}/download", auth.Require(auth.PackExport), http.HandlerFunc(exports.Download))
	return rt
}

func ledgerCaller(ctx context.Context) ledger.Caller {
	p := auth.PrincipalFrom(ctx)
	return ledger.Caller{OrgID: p.OrgID, UserID: p.UserID, Actor: p.Actor()}
}

// caseCaller adds what the caller may do, on which it depends whose move a case is.
func caseCaller(ctx context.Context) (ledger.Caller, cases.Caller) {
	p := auth.PrincipalFrom(ctx)
	return ledgerCaller(ctx), cases.Caller{
		Actor: p.Actor(), MayWork: p.Can(auth.CaseWork), MayProve: p.Can(auth.DomainManage), Operator: p.Can(auth.VantageManage),
	}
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
