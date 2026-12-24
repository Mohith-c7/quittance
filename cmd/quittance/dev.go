//go:build dev

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil/localpg"
)

const (
	allowPrivilegedRoleVar = "QUITTANCE_DEV_ALLOW_PRIVILEGED_ROLE"
	devDirVar              = "QUITTANCE_DEV_DIR"
)

func allowPrivilegedRole(getenv config.Getenv) bool { return getenv(allowPrivilegedRoleVar) == "true" }

func devCommands() []command {
	return []command{{"dev", "start an embedded PostgreSQL, migrate it and run the server", devCommand}}
}

func devCommand(ctx context.Context, getenv config.Getenv, stdout io.Writer) error {
	cacheDir, err := localpg.Dir()
	if err != nil {
		return err
	}
	devDir := getenv(devDirVar)
	if devDir == "" {
		devDir = filepath.Join(cacheDir, "dev")
	}
	return runDev(ctx, getenv, stdout, cacheDir, devDir)
}

// runDev keeps the database in devDir and shares the programs in cacheDir with the tests. It ignores the
// database variables: it always uses its own database.
func runDev(ctx context.Context, getenv config.Getenv, stdout io.Writer, cacheDir, devDir string) (err error) {
	common, err := config.LoadCommon(getenv)
	if err != nil {
		return err
	}
	common.Environment = config.Development
	addr, err := config.LoadListenAddr(getenv)
	if err != nil {
		return err
	}
	access, err := config.LoadAccess(getenv)
	if err != nil {
		return err
	}
	logger := newLogger(stdout, common.LogLevel)

	dataDir := filepath.Join(devDir, "data")
	password, err := superuserPassword(devDir)
	if err != nil {
		return err
	}
	logger.Info("starting embedded PostgreSQL; this downloads it the first time, and waits if another `quittance dev` is using the data", "data_dir", dataDir)
	pg, err := localpg.Start(ctx, localpg.Options{Dir: cacheDir, DataDir: dataDir, Password: password})
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, pg.Stop())
		logger.Info("embedded PostgreSQL stopped")
	}()

	// The passwords of these two roles are new at every start, so they need not be stored.
	roles := localpg.Roles{
		Owner: "quittance_owner", OwnerPassword: rand.Text(),
		App: "quittance_app", AppPassword: rand.Text(),
	}
	const database = "quittance"
	setupCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := localpg.Prepare(setupCtx, pg.AdminURL(), roles, database); err != nil {
		return err
	}
	ownerURL, err := localpg.URL(pg.AdminURL(), roles.Owner, roles.OwnerPassword, database)
	if err != nil {
		return err
	}
	if err := store.Migrate(setupCtx, ownerURL, clock.Real{}, logger); err != nil {
		return err
	}
	appURL, err := localpg.URL(pg.AdminURL(), roles.App, roles.AppPassword, database)
	if err != nil {
		return err
	}
	return runServer(ctx, config.Server{Common: common, ListenAddr: addr, DatabaseURL: config.Secret(appURL), Access: access}, logger, false)
}

// superuserPassword returns the password the development database was created with. It is generated once
// and kept beside the data, inside a directory that Git ignores.
func superuserPassword(dir string) (string, error) {
	path := filepath.Join(dir, "superuser-password")
	b, err := os.ReadFile(path)
	if err == nil {
		return strings.TrimSpace(string(b)), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("read development database password: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create development directory: %w", err)
	}
	password := rand.Text()
	if err := os.WriteFile(path, []byte(password+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("store development database password: %w", err)
	}
	return password, nil
}
