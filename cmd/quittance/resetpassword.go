package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/store"
)

// resetPasswordCommand is the way back in for someone who has lost their password. It is a command because the
// right to run programs on the host, with the server's configuration, is what authorises it: no one who is
// signed in may take over an account, which other organisations may share.
func resetPasswordCommand(ctx context.Context, email string, getenv config.Getenv, stdout, stderr io.Writer) error {
	cfg, err := config.LoadServer(getenv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	logger := newLogger(stderr, cfg.LogLevel) // Only the password belongs on the standard output.
	warnAboutTransport(logger, cfg.Common, cfg.DatabaseURL)
	st, err := store.Open(ctx, cfg.DatabaseURL.Reveal())
	if err != nil {
		return err
	}
	defer st.Close()
	if err := errors.Join(st.CheckRuntimeRole(ctx), st.CheckMigrations(ctx)); err != nil {
		return err
	}
	password, err := auth.New(auth.Options{
		Store: st, Clock: clock.Real{}, Logger: logger, Hasher: auth.NewHasher(auth.ProductionHashParams),
		IdleTimeout: cfg.SessionIdleTimeout, AbsoluteTimeout: cfg.SessionAbsoluteTimeout,
	}).ResetPassword(ctx, email)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Temporary password: %s\nIt is shown only now and must be replaced at the first sign-in. All sessions of the person have ended.\n", password)
	return nil
}
