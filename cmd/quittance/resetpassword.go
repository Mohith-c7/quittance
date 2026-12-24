package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/store"
)

// resetPasswordCommand is the way back in for someone who has lost their password. It is a command because the
// right to run programs on the host, with the server's configuration, is what authorises it: no one who is
// signed in may take over an account, which other organisations may share.
func resetPasswordCommand(ctx context.Context, email string, getenv config.Getenv, stdout, stderr io.Writer) error {
	cfg, err := config.LoadHost(getenv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	logger := newLogger(stderr, cfg.LogLevel) // Only the password belongs on the standard output.
	st, err := openForHost(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer st.Close()
	// Resetting a password starts no session, so it needs no timeouts.
	password, err := auth.New(auth.Options{
		Store: st, Clock: clock.Real{}, Logger: logger, Hasher: auth.NewHasher(auth.ProductionHashParams),
	}).ResetPassword(ctx, email)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Temporary password: %s\nIt is shown only now and must be replaced at the first sign-in. All sessions of the person have ended.\n", password)
	return nil
}

// openForHost opens the database for a command on the host, with the checks of the server.
func openForHost(ctx context.Context, cfg config.Host, logger *slog.Logger) (*store.Store, error) {
	warnAboutTransport(logger, cfg.Common, cfg.DatabaseURL)
	st, err := store.Open(ctx, cfg.DatabaseURL.Reveal())
	if err != nil {
		return nil, err
	}
	if err := errors.Join(st.CheckRuntimeRole(ctx), st.CheckMigrations(ctx)); err != nil {
		st.Close()
		return nil, err
	}
	return st, nil
}
