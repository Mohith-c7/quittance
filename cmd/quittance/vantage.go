package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/scheduler"
	"github.com/Mohith-c7/quittance/internal/vantage"
)

// guardMaker makes the guard through which the recipes reach the network.
type guardMaker func(config.Checks) (*netguard.Guard, error)

// strictGuard is the only one outside tests, whatever the environment: no vantage point reaches an address that is not public.
func strictGuard(cfg config.Checks) (*netguard.Guard, error) {
	resolver, err := netguard.NewResolver(cfg.DNSResolvers)
	if err != nil {
		return nil, err
	}
	return netguard.New(netguard.Strict(), resolver)
}

// surroundings are what tests replace to lead a vantage point to fake targets, to let months pass, and to wait less.
// `quittance dev`, which no production binary has, replaces the guard. No configuration of a production binary leads here.
type surroundings struct {
	newGuard guardMaker
	clock    clock.Clock
	poll     time.Duration // 0 for the interval of internal/vantage.
	round    time.Duration // Between two rounds of the scheduler.
}

var realSurroundings = surroundings{newGuard: strictGuard, clock: clock.Real{}, round: scheduler.Interval}

// checking is what a vantage point needs to run recipes.
type checking struct {
	guard   *netguard.Guard
	clock   clock.Clock
	env     *recipes.Env
	recipes *recipes.Registry
	poll    time.Duration
}

func newChecking(cfg config.Checks, around surroundings) (c checking, err error) {
	c.poll, c.clock = around.poll, around.clock
	if c.guard, err = around.newGuard(cfg); err != nil {
		return c, err
	}
	if c.env, err = recipes.NewEnv(recipes.EnvConfig{
		Guard: c.guard, ControlEndpoint: cfg.VantageControlAddr, Version: buildInfo().Version, Clock: c.clock,
	}); err != nil {
		return c, err
	}
	c.recipes, err = recipes.NewRegistry(recipes.All()...)
	return c, err
}

func (c checking) agent(source vantage.Source, logger *slog.Logger) *vantage.Agent {
	return &vantage.Agent{
		Source: source, Recipes: c.recipes, Env: c.env, Families: c.guard.RoutedFamilies,
		Version: buildInfo().Version, Now: c.clock.Now, Logger: logger, Poll: c.poll,
	}
}

func vantageCommand(ctx context.Context, getenv config.Getenv, stdout io.Writer) error {
	cfg, err := config.LoadVantage(getenv)
	if err != nil {
		return err
	}
	return runVantage(ctx, cfg, newLogger(stdout, cfg.LogLevel), realSurroundings)
}

// runVantage enrols if that has not been done, and works until ctx is cancelled.
func runVantage(ctx context.Context, cfg config.Vantage, logger *slog.Logger, around surroundings) error {
	checking, err := newChecking(cfg.Checks, around)
	if err != nil {
		return err
	}
	identity, enrolled, err := vantage.LoadIdentity(cfg.StateFile)
	if err != nil {
		return err
	}
	if !enrolled {
		identity, err = vantage.Enrol(ctx, cfg.ServerURL, cfg.EnrolmentToken.Reveal(), cfg.StateFile, logger)
		switch {
		case errors.Is(err, vantage.ErrNotEnrolled):
			return fmt.Errorf("%w: ask an operator for one and set %s", err, config.VantageEnrolmentTokenVar)
		case ctx.Err() != nil:
			return nil // Stopped before the server could be reached.
		case err != nil:
			return err
		}
		logger.Info("enrolled; the enrolment token is of no use any more", "vantage_id", identity.ID.String(), "name", identity.Name)
	}
	server, err := vantage.NewRemote(cfg.ServerURL, identity.Credential)
	if err != nil {
		return err
	}
	agent := checking.agent(server, logger)
	agent.ID, agent.Key = identity.ID, identity.Key
	logger.Info("vantage point started", "vantage_id", identity.ID.String(), "name", identity.Name, "version", buildInfo().Version)
	if err := agent.Run(ctx); errors.Is(err, checks.ErrUnknownVantage) {
		return fmt.Errorf("the server does not accept vantage point %q any more: it has been revoked, or the server has another database. "+
			"To enrol again, delete the state file and set %s to a new token", identity.Name, config.VantageEnrolmentTokenVar)
	} else if err != nil {
		return err
	}
	logger.Info("vantage point stopped")
	return nil
}

// builtInPause is the time between two attempts to open the vantage point inside the server.
const builtInPause = 5 * time.Second

// runBuiltInVantage runs the vantage point inside the server until ctx is cancelled. It begins when ready returns nil, which is
// when the database has been migrated and the master key is known to be the right one.
func runBuiltInVantage(ctx context.Context, w work, c checking, ready func(context.Context) error, logger *slog.Logger) {
	logger = logger.With("vantage", "built_in")
	for ctx.Err() == nil {
		if ready(ctx) == nil { // Whoever makes the server ready logs why it is not.
			id, key, err := w.vantages.OpenBuiltIn(ctx)
			if err == nil {
				agent := c.agent(vantage.BuiltIn(w.checks, id), logger)
				agent.ID, agent.Key = id, key
				err = agent.Run(ctx) // It ends only if the vantage point has been replaced.
			}
			if err != nil && ctx.Err() == nil {
				logger.ErrorContext(ctx, "the vantage point inside the server does not work; trying again", "error", err.Error())
			}
		}
		timer := time.NewTimer(builtInPause)
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
}
