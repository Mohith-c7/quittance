// Command quittance is the single binary of the product. This package only wires the subcommands.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

const (
	exitFailure = 1
	exitUsage   = 2
)

type command struct {
	name    string
	summary string
	run     func(ctx context.Context, getenv config.Getenv, stdout io.Writer) error
}

func commands() []command {
	return append([]command{
		{"server", "run the HTTP server", serverCommand},
		{"vantage", "run a vantage point that takes its work from a server elsewhere", vantageCommand},
		{"migrate", "bring the database schema up to date", migrateCommand},
		{"version", "print version and build information", versionCommand},
	}, devCommands()...)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, getenv config.Getenv, stdout, stderr io.Writer) int {
	// verify is the only subcommand with arguments and exit codes of its own, and it needs no configuration.
	if len(args) > 0 && args[0] == "verify" {
		return verifier.Command(args[1:], stdout, stderr)
	}
	if len(args) == 2 && args[0] == "reset-password" {
		if err := resetPasswordCommand(ctx, args[1], getenv, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "quittance reset-password: %v\n", err)
			return exitFailure
		}
		return 0
	}
	if len(args) == 2 && args[0] == "key" {
		if err := keyCommand(ctx, args[1], getenv, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "quittance key: %v\n", err)
			return exitFailure
		}
		return 0
	}
	if len(args) == 1 {
		switch args[0] {
		case "help", "-h", "--help":
			usage(stdout)
			return 0
		}
		for _, c := range commands() {
			if c.name != args[0] {
				continue
			}
			if err := c.run(ctx, getenv, stdout); err != nil {
				fmt.Fprintf(stderr, "quittance %s: %v\n", c.name, err)
				return exitFailure
			}
			return 0
		}
	}
	usage(stderr)
	return exitUsage
}

func usage(w io.Writer) {
	fmt.Fprint(w, "Usage: quittance <command>\n\nCommands:\n")
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-22s %s\n", c.name, c.summary)
	}
	fmt.Fprintf(w, "  %-22s %s\n", "key <organisation>", "print the fingerprints of the ledger keys of an organisation, given its slug")
	fmt.Fprintf(w, "  %-22s %s\n", "reset-password <email>", "give a person a new temporary password")
	fmt.Fprintf(w, "  %-22s %s\n", "verify <pack>", "check an evidence pack offline; see quittance verify --help")
	fmt.Fprint(w, "\nConfiguration is read from environment variables; see .env.example.\n")
}

func newLogger(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level}))
}

func migrateCommand(ctx context.Context, getenv config.Getenv, stdout io.Writer) error {
	cfg, err := config.LoadMigrate(getenv)
	if err != nil {
		return err
	}
	logger := newLogger(stdout, cfg.LogLevel)
	warnAboutTransport(logger, cfg.Common, cfg.DatabaseURL)
	return store.Migrate(ctx, cfg.DatabaseURL.Reveal(), clock.Real{}, logger)
}

func versionCommand(_ context.Context, _ config.Getenv, stdout io.Writer) error {
	info := buildInfo()
	fmt.Fprintf(stdout, "quittance %s\ngo: %s\n", info.Version, info.GoVersion)
	if info.Commit != "" {
		fmt.Fprintf(stdout, "commit: %s\ncommit time: %s\n", info.Commit, info.CommitTime)
	}
	if info.Modified != nil {
		fmt.Fprintf(stdout, "modified: %t\n", *info.Modified)
	}
	return nil
}
