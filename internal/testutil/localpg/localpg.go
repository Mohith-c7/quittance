// Package localpg runs a private PostgreSQL 16 server without Docker or an installation, and creates the
// two database roles. It exists for the test harness and for `quittance dev`; a test ensures that nothing
// else imports it, so that the production binary does not contain it.
package localpg

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres/v2"
)

// CacheDirVar names the directory for downloaded PostgreSQL binaries, temporary servers and the data of
// `quittance dev`.
const CacheDirVar = "QUITTANCE_PG_CACHE_DIR"

// The first start downloads PostgreSQL.
const startTimeout = 5 * time.Minute

const (
	embeddedModule  = "github.com/fergusstrange/embedded-postgres/v2"
	supervisorBuild = 3 * time.Minute
)

// Options configures a server.
type Options struct {
	// Dir is the parent of everything the server writes.
	Dir string
	// DataDir keeps the database between runs. If empty, the data is deleted when the server stops.
	DataDir string
	// Password belongs to the superuser "postgres". For an existing DataDir it must be the one it was
	// created with.
	Password string
	// Parameters are PostgreSQL settings.
	Parameters map[string]string
	// Log gets the end of the log of the server, without its password, when the server has stopped. Nil discards it.
	Log io.Writer
}

// Server is a running PostgreSQL server that listens on a random port of 127.0.0.1.
type Server struct {
	pg *embeddedpostgres.EmbeddedPostgres
	// release ends the context that the library ties the life of the server to.
	release context.CancelFunc
}

// Start starts a server. It also stops if the calling process dies. Cancelling ctx interrupts the start,
// but has no effect on a server that Start has returned.
func Start(ctx context.Context, o Options) (*Server, error) {
	supervisor, err := buildSupervisor(ctx, o.Dir)
	if err != nil {
		return nil, fmt.Errorf("start embedded PostgreSQL: %w", err)
	}
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16).
		Port(0).
		Password(o.Password).
		Supervisor(supervisor).
		Storage(embeddedpostgres.Storage{
			CacheDir: o.Dir,
			WorkDir:  filepath.Join(o.Dir, "work"),
			DataDir:  o.DataDir,
		}).
		StartParameters(o.Parameters).
		StartTimeout(startTimeout).
		Logger(cmp.Or[io.Writer](o.Log, io.Discard)))
	// The context given to the library limits the life of the server, not only its start. The caller
	// stops the server itself, after everything that uses it, so ctx is followed only during the start.
	life, release := context.WithCancel(context.WithoutCancel(ctx))
	stopFollowing := context.AfterFunc(ctx, release)
	err = pg.StartContext(life)
	if interrupted := !stopFollowing(); interrupted {
		// The start may have succeeded just before; Close does nothing if it did not.
		return nil, fmt.Errorf("start embedded PostgreSQL: %w", errors.Join(ctx.Err(), err, pg.Close()))
	}
	if err != nil {
		release()
		return nil, fmt.Errorf("start embedded PostgreSQL: %w", err)
	}
	return &Server{pg: pg, release: release}, nil
}

// buildSupervisor returns the program with which the library starts and stops PostgreSQL. The library
// would download it and check it only against a file from the same place; built from the module source, it
// is covered by go.sum like all other code. It is built once per module version.
func buildSupervisor(ctx context.Context, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, supervisorBuild)
	defer cancel()
	root, err := moduleRoot()
	if err != nil {
		return "", fmt.Errorf("build the PostgreSQL supervisor: %w", err)
	}
	version, err := goCommand(ctx, root, "list", "-m", "-f", "{{.Version}}", embeddedModule)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("supervisor-%s-%s-%s", version, runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create cache directory: %w", err)
	}
	// Several processes may get here at once, so each builds its own file and moves it into place.
	temp, err := os.MkdirTemp(dir, "supervisor-build-")
	if err != nil {
		return "", fmt.Errorf("create build directory: %w", err)
	}
	defer os.RemoveAll(temp)
	built := filepath.Join(temp, name)
	if _, err := goCommand(ctx, root, "build", "-trimpath", "-o", built, embeddedModule+"/cmd/embedded-postgres"); err != nil {
		return "", err
	}
	if err := os.Rename(built, path); err != nil {
		// Windows does not replace a program that another process has just put there and started.
		if _, statErr := os.Stat(path); statErr != nil {
			return "", fmt.Errorf("store the PostgreSQL supervisor: %w", err)
		}
	}
	return path, nil
}

func goCommand(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	cmd.WaitDelay = 5 * time.Second // Compilers started by the go command can outlive it.
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %w\n%s", args[0], errors.Join(ctx.Err(), err), stderr.String())
	}
	return strings.TrimSpace(string(out)), nil
}

// AdminURL connects to the "postgres" database as the superuser.
func (s *Server) AdminURL() string { return s.pg.ConnectionURL() }

// Stop shuts the server down and removes its temporary files.
func (s *Server) Stop() error {
	defer s.release()
	if err := s.pg.Close(); err != nil {
		return fmt.Errorf("stop embedded PostgreSQL: %w", err)
	}
	return nil
}

// Dir returns the directory named by QUITTANCE_PG_CACHE_DIR or, if that is unset, .cache/embedded-postgres
// in the repository that contains the working directory.
func Dir() (string, error) {
	if dir := os.Getenv(CacheDirVar); dir != "" {
		return filepath.Abs(dir)
	}
	root, err := moduleRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, ".cache", "embedded-postgres"), nil
}

// moduleRoot returns the repository that contains the working directory.
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("find working directory: %w", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("run inside the repository")
		}
		dir = parent
	}
}
