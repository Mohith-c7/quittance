//go:build dev

package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil/devlab"
	"github.com/Mohith-c7/quittance/internal/testutil/localpg"
)

const (
	allowPrivilegedRoleVar = "QUITTANCE_DEV_ALLOW_PRIVILEGED_ROLE"
	devDirVar              = "QUITTANCE_DEV_DIR"
	labDomainVar           = "QUITTANCE_DEV_LAB_DOMAIN"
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

func isLoopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// runDev keeps the database and the master key in devDir and shares the programs in cacheDir with the tests. It
// ignores the variables for both: it always uses its own.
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
	around := realSurroundings
	if domain := getenv(labDomainVar); domain != "" {
		// Whoever may add findings to a lab can look for open ports on this machine and in its network.
		if host, _, _ := net.SplitHostPort(addr); !isLoopback(host) {
			return fmt.Errorf("%s: the lab listens only on this machine, so %s must have the host 127.0.0.1, ::1 or localhost, got %q", labDomainVar, config.ListenAddrVar, addr)
		}
		zoneFile := filepath.Join(devDir, "lab.zone")
		var lab *devlab.Lab
		if lab, err = devlab.Start(domain, zoneFile, logger); err != nil {
			return fmt.Errorf("%s: %w", labDomainVar, err)
		}
		defer func() { err = errors.Join(err, lab.Stop()) }()
		around.newGuard = func(config.Checks) (*netguard.Guard, error) { return lab.Guard() }
		outer := getenv
		getenv = func(name string) string {
			if name == config.DNSResolversVar {
				return lab.Addr().String()
			}
			return outer(name)
		}
		logger.Warn("the lab is on: the vantage point inside the server reaches this machine and private networks, and every observation is marked as relaxed",
			"domain", domain, "zone_file", zoneFile, "name_server", lab.Addr().String())
	}
	checks, err := config.LoadChecks(getenv)
	if err != nil {
		return err
	}

	dataDir := filepath.Join(devDir, "data")
	password, err := keptSecret(devDir, "superuser-password", rand.Text)
	if err != nil {
		return err
	}
	encodedKey, err := keptSecret(devDir, "master-key", newMasterKey)
	if err != nil {
		return err
	}
	masterKey, err := secrets.ParseMasterKey(encodedKey)
	if err != nil {
		return fmt.Errorf("read development master key: %w", err)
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
	return runServerWithin(ctx, startLimits{database: startupTimeout, ledgers: ledgerCheckTimeout}, config.Server{
		Common: common, ListenAddr: addr, DatabaseURL: config.Secret(appURL), MasterKey: masterKey, Access: access, Checks: checks,
	}, logger, false, around)
}

func newMasterKey() string {
	key := make([]byte, 32)
	rand.Read(key) // Never fails: it ends the program instead.
	return base64.StdEncoding.EncodeToString(key)
}

// keptSecret returns a secret that the development data needs again at the next start: the password the database
// was created with, or the master key. It is generated once and kept beside the data, inside a directory that Git
// ignores.
func keptSecret(dir, name string, generate func() string) (string, error) {
	path := filepath.Join(dir, name)
	b, err := os.ReadFile(path)
	if err == nil {
		return strings.TrimSpace(string(b)), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("read development secret: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create development directory: %w", err)
	}
	secret := generate()
	if err := os.WriteFile(path, []byte(secret+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("store development secret: %w", err)
	}
	return secret, nil
}
