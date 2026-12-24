// Package testutil contains the shared test harness. Only test files may import it.
package testutil

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil/localpg"
)

// AdminURLVar names a server to use instead of an embedded one: a postgres:// URL that connects as a
// superuser. The harness creates roles and databases with random names there and drops them again.
const AdminURLVar = "QUITTANCE_TEST_ADMIN_DATABASE_URL"

const operationTimeout = time.Minute

// DB is a database that belongs to one test.
type DB struct {
	// Store and Pool are connected as the runtime role, which row-level security applies to.
	Store *store.Store
	Pool  *pgxpool.Pool

	// URLs of this database for the runtime role, the owner of the schema, and the superuser.
	RuntimeURL, OwnerURL, AdminURL string
}

// Main runs the tests of a package that uses NewDB, and cleans up afterwards:
//
//	func TestMain(m *testing.M) { testutil.Main(m) }
//
// The server starts when a test first needs it.
func Main(m *testing.M) {
	shared.allowed = true
	code := m.Run()
	if err := shared.stop(); err != nil {
		fmt.Fprintln(os.Stderr, "testutil:", err)
		code = max(code, 1)
	}
	if code != 0 {
		shared.explain(os.Stderr)
	}
	os.Exit(code)
}

// NewDB returns a new, migrated database, which is dropped when the test ends.
func NewDB(t testing.TB) *DB {
	t.Helper()
	db := newDatabase(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()

	var err error
	if db.Store, err = store.Open(ctx, db.RuntimeURL); err != nil {
		t.Fatalf("open store as the runtime role: %v", err)
	}
	t.Cleanup(db.Store.Close)
	if db.Pool, err = pgxpool.New(ctx, db.RuntimeURL); err != nil {
		t.Fatalf("open pool as the runtime role: %v", err)
	}
	t.Cleanup(db.Pool.Close)
	return db
}

// NewEmptyDB returns a database in which the roles exist but no migration has run. Store and Pool are nil.
func NewEmptyDB(t testing.TB) *DB {
	t.Helper()
	return newDatabase(t, false)
}

// Exec runs SQL as the owner of the schema, for example to create a table that only a test needs.
func (db *DB) Exec(t testing.TB, sql string) {
	t.Helper()
	execAs(t, db.OwnerURL, sql)
}

// ExecAdmin runs SQL as the superuser.
func (db *DB) ExecAdmin(t testing.TB, sql string) {
	t.Helper()
	execAs(t, db.AdminURL, sql)
}

func execAs(t testing.TB, url, sql string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()
	if err := withConn(ctx, url, func(c *pgx.Conn) error {
		_, err := c.Exec(ctx, sql)
		return err
	}); err != nil {
		t.Fatalf("execute %q: %v", sql, err)
	}
}

func newDatabase(t testing.TB, migrated bool) *DB {
	t.Helper()
	if err := shared.start(); err != nil {
		t.Fatalf("test database server: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()

	name, template := "quittance_test_"+randomName(), ""
	if migrated {
		template = shared.template
	}
	if err := withConn(ctx, shared.adminURL, func(c *pgx.Conn) error {
		return localpg.CreateDatabase(ctx, c, name, shared.roles.Owner, template)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
		defer cancel()
		if err := withConn(ctx, shared.adminURL, func(c *pgx.Conn) error { return dropDatabase(ctx, c, name) }); err != nil {
			t.Error(err)
		}
	})

	db := &DB{}
	var err1, err2, err3 error
	db.RuntimeURL, err1 = localpg.URL(shared.adminURL, shared.roles.App, shared.roles.AppPassword, name)
	db.OwnerURL, err2 = localpg.URL(shared.adminURL, shared.roles.Owner, shared.roles.OwnerPassword, name)
	db.AdminURL, err3 = adminURLFor(name)
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	return db
}

// server is the one database server of a test binary.
type server struct {
	allowed bool
	once    sync.Once
	err     error

	embedded *localpg.Server // nil when an external server is used.
	log      bytes.Buffer    // Of the embedded server, once it has stopped.
	adminURL string
	roles    localpg.Roles
	template string
}

var shared server

func (s *server) start() error {
	if !s.allowed {
		return errors.New("the package needs `func TestMain(m *testing.M) { testutil.Main(m) }`")
	}
	s.once.Do(func() { s.err = s.setUp() })
	return s.err
}

func (s *server) setUp() error {
	ctx := context.Background()
	s.roles = localpg.Roles{
		Owner: "quittance_owner", OwnerPassword: rand.Text(),
		App: "quittance_app", AppPassword: rand.Text(),
	}
	if s.adminURL = os.Getenv(AdminURLVar); s.adminURL != "" {
		// The server may be shared, so existing roles must not be touched.
		suffix := "_test_" + randomName()
		s.roles.Owner += suffix
		s.roles.App += suffix
	} else {
		dir, err := localpg.Dir()
		if err != nil {
			return err
		}
		if s.embedded, err = localpg.Start(ctx, localpg.Options{
			Dir:      dir,
			Password: rand.Text(),
			Log:      &s.log,
			// The data is thrown away, so durability only costs time.
			Parameters: map[string]string{"fsync": "off", "synchronous_commit": "off", "full_page_writes": "off"},
		}); err != nil {
			return err
		}
		s.adminURL = s.embedded.AdminURL()
	}

	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	template := "quittance_template_" + randomName()
	if err := localpg.Prepare(ctx, s.adminURL, s.roles, template); err != nil {
		return err
	}
	s.template = template
	ownerURL, err := localpg.URL(s.adminURL, s.roles.Owner, s.roles.OwnerPassword, template)
	if err != nil {
		return err
	}
	return store.Migrate(ctx, ownerURL, clock.Real{}, slog.New(slog.DiscardHandler))
}

func (s *server) stop() error {
	if s.embedded != nil {
		return s.embedded.Stop()
	}
	if s.template == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()
	return withConn(ctx, s.adminURL, func(c *pgx.Conn) error {
		if err := dropDatabase(ctx, c, s.template); err != nil {
			return err
		}
		for _, role := range []string{s.roles.App, s.roles.Owner} {
			if _, err := c.Exec(ctx, "drop role "+pgx.Identifier{role}.Sanitize()); err != nil {
				return fmt.Errorf("drop role %s: %w", role, err)
			}
		}
		return nil
	})
}

// explain writes what the server said about itself, such as why one of its processes ended. Without it nobody could tell why
// a server went away in the middle of the tests. The errors of statements are left out: tests cause many on purpose.
func (s *server) explain(w io.Writer) {
	for line := range strings.Lines(s.log.String()) {
		if strings.Contains(line, " LOG: ") || strings.Contains(line, " WARNING: ") || strings.Contains(line, " FATAL: ") || strings.Contains(line, " PANIC: ") {
			fmt.Fprint(w, "PostgreSQL: ", line)
		}
	}
}

func adminURLFor(database string) (string, error) {
	cfg, err := pgx.ParseConfig(shared.adminURL)
	if err != nil {
		return "", fmt.Errorf("%s is not a valid database URL (value not shown)", AdminURLVar)
	}
	return localpg.URL(shared.adminURL, cfg.User, cfg.Password, database)
}

func dropDatabase(ctx context.Context, c *pgx.Conn, name string) error {
	if _, err := c.Exec(ctx, "drop database "+pgx.Identifier{name}.Sanitize()+" with (force)"); err != nil {
		return fmt.Errorf("drop database %s: %w", name, err)
	}
	return nil
}

func withConn(ctx context.Context, url string, fn func(*pgx.Conn) error) error {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return errors.New("the database URL is not valid (value not shown)")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	return errors.Join(fn(conn), conn.Close(ctx))
}

// MasterKey returns a master key for tests in the form of QUITTANCE_MASTER_KEY. Another fill gives another key.
func MasterKey(fill byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32))
}

func randomName() string { return strings.ToLower(rand.Text()[:12]) }

// QueryAdmin runs a query that returns one text value as the superuser, to whom row-level security does
// not apply. Tests use it to see what is really stored.
func (db *DB) QueryAdmin(t testing.TB, sql string, args ...any) (s string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()
	if err := withConn(ctx, db.AdminURL, func(c *pgx.Conn) error { return c.QueryRow(ctx, sql, args...).Scan(&s) }); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return s
}
