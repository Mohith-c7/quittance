package store_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

var quiet = slog.New(slog.DiscardHandler)

// probeTable is a tenant table exactly as ARCHITECTURE section 4 requires them.
const probeTable = `
	create table tenant_probe (org_id uuid not null, note text not null);
	alter table tenant_probe enable row level security;
	alter table tenant_probe force row level security;
	create policy tenant_isolation on tenant_probe
		using (org_id = nullif(current_setting('app.org_id', true), '')::uuid)
		with check (org_id = nullif(current_setting('app.org_id', true), '')::uuid);
	grant select, insert, update, delete on tenant_probe to quittance_runtime;`

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func insert(note string, org uuid.UUID) func(context.Context, store.Tx) error {
	return func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `insert into tenant_probe (org_id, note) values ($1, $2)`, org.String(), note)
		return err
	}
}

// notes reads the probe table WITHOUT an organisation filter.
func notes(into *[]string) func(context.Context, store.Tx) error {
	return func(ctx context.Context, tx store.Tx) error {
		rows, err := tx.Query(ctx, `select note from tenant_probe order by note`)
		if err != nil {
			return err
		}
		*into, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}
}

// twoTenants returns a database in which organisations a and b own one row each.
func twoTenants(t *testing.T) (db *testutil.DB, a, b uuid.UUID) {
	t.Helper()
	db, a, b = testutil.NewDB(t), uuid.NewV7(), uuid.NewV7()
	db.Exec(t, probeTable)
	for org, note := range map[uuid.UUID]string{a: "of a", b: "of b"} {
		if err := db.Store.TenantTx(testContext(t), org, insert(note, org)); err != nil {
			t.Fatal(err)
		}
	}
	return db, a, b
}

func TestHarnessConnectsAsTheRuntimeRole(t *testing.T) {
	db := testutil.NewDB(t)
	var user string
	var super, bypass, inGroup bool
	if err := db.Pool.QueryRow(testContext(t), `
		select rolname, rolsuper, rolbypassrls, pg_has_role(oid, 'quittance_runtime', 'USAGE')
		from pg_roles where rolname = current_user`).Scan(&user, &super, &bypass, &inGroup); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(user, "quittance_app") || super || bypass || !inGroup {
		t.Errorf("user=%s super=%v bypassrls=%v in group=%v", user, super, bypass, inGroup)
	}
}

func TestTenantTxSetsContextForTheTransactionOnly(t *testing.T) {
	db := testutil.NewDB(t)
	ctx, org := testContext(t), uuid.NewV7()
	// A single connection guarantees that both transactions use the same session.
	st := openSingleConnection(t, db)

	read := func(setting *string, pid *int) func(context.Context, store.Tx) error {
		return func(ctx context.Context, tx store.Tx) error {
			return tx.QueryRow(ctx, `select coalesce(current_setting('app.org_id', true), ''), pg_backend_pid()`).Scan(setting, pid)
		}
	}
	var inside, after string
	var pid1, pid2 int
	if err := st.TenantTx(ctx, org, read(&inside, &pid1)); err != nil {
		t.Fatal(err)
	}
	if err := st.SystemTx(ctx, read(&after, &pid2)); err != nil {
		t.Fatal(err)
	}
	if inside != org.String() {
		t.Errorf("inside TenantTx app.org_id = %q, want %s", inside, org)
	}
	if after != "" {
		t.Errorf("after TenantTx app.org_id = %q, want none", after)
	}
	if pid1 != pid2 {
		t.Errorf("transactions used different sessions (%d, %d); the test proves nothing", pid1, pid2)
	}
}

func TestRowLevelSecurityFiltersWithoutAnOrgFilter(t *testing.T) {
	db, a, b := twoTenants(t)
	for org, want := range map[uuid.UUID]string{a: "of a", b: "of b"} {
		var got []string
		if err := db.Store.TenantTx(testContext(t), org, notes(&got)); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []string{want}) {
			t.Errorf("rows = %q, want only %q", got, want)
		}
	}

	// The policy also covers writes: a can neither change nor create rows of b.
	if err := db.Store.TenantTx(testContext(t), a, func(ctx context.Context, tx store.Tx) error {
		tag, err := tx.Exec(ctx, `update tenant_probe set note = 'changed' where org_id = $1`, b.String())
		if err == nil && tag.RowsAffected() != 0 {
			t.Errorf("updated %d foreign rows", tag.RowsAffected())
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wantSQLState(t, db.Store.TenantTx(testContext(t), a, insert("smuggled", b)), "42501")
}

func TestNoOrganisationMeansNoRows(t *testing.T) {
	db, a, _ := twoTenants(t)
	var got []string
	if err := db.Store.SystemTx(testContext(t), notes(&got)); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("a transaction without an organisation sees %q", got)
	}
	wantSQLState(t, db.Store.SystemTx(testContext(t), insert("orphan", a)), "42501")
}

func TestReusedConnectionSeesNothingOfThePreviousOrganisation(t *testing.T) {
	db, a, b := twoTenants(t)
	st := openSingleConnection(t, db)
	ctx := testContext(t)
	failure := errors.New("rolled back")

	pid := func(into *int, then func(context.Context, store.Tx) error) func(context.Context, store.Tx) error {
		return func(ctx context.Context, tx store.Tx) error {
			if err := tx.QueryRow(ctx, `select pg_backend_pid()`).Scan(into); err != nil {
				return err
			}
			return then(ctx, tx)
		}
	}
	// The previous transaction may have ended either way.
	for _, end := range []error{nil, failure} {
		var pids [3]int
		var ofA, ofB, ofNone []string
		if err := st.TenantTx(ctx, a, pid(&pids[0], func(ctx context.Context, tx store.Tx) error {
			return errors.Join(notes(&ofA)(ctx, tx), end)
		})); !errors.Is(err, end) {
			t.Fatal(err)
		}
		if err := st.SystemTx(ctx, pid(&pids[1], notes(&ofNone))); err != nil {
			t.Fatal(err)
		}
		if err := st.TenantTx(ctx, b, pid(&pids[2], notes(&ofB))); err != nil {
			t.Fatal(err)
		}
		if pids[0] != pids[1] || pids[1] != pids[2] {
			t.Fatalf("connection was not reused: %v", pids)
		}
		if !slices.Equal(ofA, []string{"of a"}) || len(ofNone) != 0 || !slices.Equal(ofB, []string{"of b"}) {
			t.Errorf("a sees %q, no organisation sees %q, b sees %q", ofA, ofNone, ofB)
		}
	}
}

func TestTxCommitsOnlyOnSuccess(t *testing.T) {
	db, a, _ := twoTenants(t)
	ctx, failure := testContext(t), errors.New("failure")

	err := db.Store.TenantTx(ctx, a, func(ctx context.Context, tx store.Tx) error {
		return errors.Join(insert("from error", a)(ctx, tx), failure)
	})
	if !errors.Is(err, failure) {
		t.Errorf("err = %v, want the error of fn", err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic was swallowed")
			}
		}()
		_ = db.Store.TenantTx(ctx, a, func(ctx context.Context, tx store.Tx) error {
			_ = insert("from panic", a)(ctx, tx)
			panic("x")
		})
	}()
	// A statement error that fn ignores still aborts the transaction, and must not look like success.
	if err := db.Store.TenantTx(ctx, a, func(ctx context.Context, tx store.Tx) error {
		_, _ = tx.Exec(ctx, `select 1/0`)
		return nil
	}); err == nil {
		t.Error("commit of an aborted transaction reported success")
	}

	var got []string
	if err := db.Store.TenantTx(ctx, a, notes(&got)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"of a"}) {
		t.Errorf("rows = %q", got)
	}
}

func TestTenantTxRejectsNilOrganisation(t *testing.T) {
	db := testutil.NewDB(t)
	err := db.Store.TenantTx(testContext(t), uuid.Nil(), func(context.Context, store.Tx) error {
		t.Error("fn ran")
		return nil
	})
	if err == nil {
		t.Error("no error")
	}
}

func TestCheckRuntimeRole(t *testing.T) {
	db := testutil.NewDB(t)
	appRole, ownerRole := userOf(t, db.RuntimeURL), userOf(t, db.OwnerURL)

	check := func(t *testing.T, url string) error {
		t.Helper()
		st, err := store.Open(testContext(t), url)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		return st.CheckRuntimeRole(testContext(t))
	}
	wantReason := func(t *testing.T, err error, reason string) {
		t.Helper()
		var privileged *store.PrivilegedRoleError
		if !errors.As(err, &privileged) || !strings.Contains(err.Error(), reason) {
			t.Errorf("err = %v, want a PrivilegedRoleError mentioning %q", err, reason)
		}
	}

	t.Run("runtime role is accepted", func(t *testing.T) {
		if err := check(t, db.RuntimeURL); err != nil {
			t.Error(err)
		}
	})
	t.Run("superuser", func(t *testing.T) { wantReason(t, check(t, db.AdminURL), "superuser") })
	t.Run("superuser disguised by set role", func(t *testing.T) {
		separator := "?"
		if strings.Contains(db.AdminURL, "?") {
			separator = "&"
		}
		wantReason(t, check(t, db.AdminURL+separator+"role="+appRole), "superuser")
	})
	t.Run("owner", func(t *testing.T) { wantReason(t, check(t, db.OwnerURL), "owns") })

	// Role changes are visible to the whole server, so each is undone at once.
	t.Run("bypassrls", func(t *testing.T) {
		db.ExecAdmin(t, "alter role "+appRole+" bypassrls")
		defer db.ExecAdmin(t, "alter role "+appRole+" nobypassrls")
		wantReason(t, check(t, db.RuntimeURL), "BYPASSRLS")
	})
	t.Run("member of the owner role", func(t *testing.T) {
		db.ExecAdmin(t, "grant "+ownerRole+" to "+appRole+" with inherit false")
		defer db.ExecAdmin(t, "revoke "+ownerRole+" from "+appRole)
		wantReason(t, check(t, db.RuntimeURL), "tables")
	})
	t.Run("owns a table", func(t *testing.T) {
		db.ExecAdmin(t, "create table stray (); alter table stray owner to "+appRole)
		defer db.ExecAdmin(t, "drop table stray")
		wantReason(t, check(t, db.RuntimeURL), "tables")
	})
}

func TestRuntimeRoleCannotChangeTheSchema(t *testing.T) {
	db := testutil.NewDB(t)
	for _, sql := range []string{
		`create table public.x ()`,
		`create temporary table x ()`,
		`drop table public.schema_migrations`,
		`delete from public.schema_migrations`,
		`insert into public.schema_migrations values (99, 'x', 'x', now())`,
	} {
		_, err := db.Pool.Exec(testContext(t), sql)
		wantSQLState(t, err, "42501")
	}
}

func TestMigrateAndCheckMigrations(t *testing.T) {
	db := testutil.NewEmptyDB(t)
	ctx := testContext(t)
	st, err := store.Open(ctx, db.RuntimeURL)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.CheckMigrations(ctx); err == nil {
		t.Error("an empty database counts as current")
	}

	// Several instances may start at once; the lock makes that safe.
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { errs[i] = store.Migrate(ctx, db.OwnerURL, clock.NewFake(at), quiet) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if err := st.CheckMigrations(ctx); err != nil {
		t.Errorf("after Migrate: %v", err)
	}
	var appliedAt time.Time
	if err := st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		return tx.QueryRow(ctx, `select applied_at from schema_migrations where version = 1`).Scan(&appliedAt)
	}); err != nil {
		t.Fatal(err)
	}
	if !appliedAt.Equal(at) {
		t.Errorf("applied_at = %v, want the time of the injected clock", appliedAt)
	}

	db.Exec(t, `update schema_migrations set checksum = 'edited' where version = 1`)
	if err := st.CheckMigrations(ctx); err == nil || !strings.Contains(err.Error(), "changed after it was applied") {
		t.Errorf("CheckMigrations with a wrong checksum: %v", err)
	}
	if err := store.Migrate(ctx, db.OwnerURL, clock.Real{}, quiet); err == nil || !strings.Contains(err.Error(), "changed after it was applied") {
		t.Errorf("Migrate with a wrong checksum: %v", err)
	}
}

func TestFailedMigrationLeavesTheLastCompleteVersion(t *testing.T) {
	db := testutil.NewEmptyDB(t)
	ctx := testContext(t)
	fsys := fstest.MapFS{
		"migrations/0001_ok.sql":     {Data: []byte(`create table one (); create table two ();`)},
		"migrations/0002_broken.sql": {Data: []byte(`create table three (); select 1/0;`)},
	}
	err := store.MigrateFS(ctx, db.OwnerURL, fsys, clock.Real{}, quiet)
	if err == nil || !strings.Contains(err.Error(), "0002_broken") {
		t.Fatalf("err = %v", err)
	}
	// Nothing of the failed migration remains, so the corrected file applies cleanly.
	fsys["migrations/0002_broken.sql"] = &fstest.MapFile{Data: []byte(`create table three ();`)}
	if err := store.MigrateFS(ctx, db.OwnerURL, fsys, clock.Real{}, quiet); err != nil {
		t.Errorf("retry after correcting the migration: %v", err)
	}
	fsys["migrations/0001_ok.sql"] = &fstest.MapFile{Data: []byte(`create table one ();`)}
	if err := store.MigrateFS(ctx, db.OwnerURL, fsys, clock.Real{}, quiet); err == nil || !strings.Contains(err.Error(), "changed after it was applied") {
		t.Errorf("edited migration: err = %v", err)
	}
}

func TestErrorsDoNotRevealTheDatabaseURL(t *testing.T) {
	ctx := testContext(t)
	for _, url := range []string{
		"postgres://app:s3cr3t-pw@127.0.0.1:1/quittance", // Refused.
		"postgres://app:s3cr3t-pw@127.0.0.1:bad/quittance",
	} {
		_, openErr := store.Open(ctx, url)
		migrateErr := store.Migrate(ctx, url, clock.Real{}, quiet)
		for _, err := range []error{openErr, migrateErr} {
			if err == nil {
				t.Fatal("no error")
			}
			if strings.Contains(err.Error(), "s3cr3t") || strings.Contains(err.Error(), "postgres://") {
				t.Errorf("error reveals the URL: %v", err)
			}
		}
	}
}

func openSingleConnection(t *testing.T, db *testutil.DB) *store.Store {
	t.Helper()
	separator := "?"
	if strings.Contains(db.RuntimeURL, "?") {
		separator = "&"
	}
	st, err := store.Open(testContext(t), db.RuntimeURL+separator+"pool_max_conns=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

func userOf(t *testing.T, url string) string {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid URL")
	}
	return cfg.ConnConfig.User
}

func wantSQLState(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Errorf("err = %v, want SQLSTATE %s", err, code)
	}
}

// The lock of the ledger needs READ COMMITTED: what is read after waiting for it must be what the previous holder
// committed. An operator may have set another default.
func TestIsolationLevelDoesNotDependOnTheDefault(t *testing.T) {
	db := testutil.NewDB(t)
	db.ExecAdmin(t, `do $$ begin execute format('alter database %I set default_transaction_isolation = serializable', current_database()); end $$`)
	st, err := store.Open(testContext(t), db.RuntimeURL)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	check := func(ctx context.Context, tx store.Tx) error {
		var standard, level string
		if err := tx.QueryRow(ctx, `select current_setting('default_transaction_isolation'), current_setting('transaction_isolation')`).Scan(&standard, &level); err != nil {
			return err
		}
		if standard != "serializable" || level != "read committed" {
			t.Errorf("default %q, transaction %q", standard, level)
		}
		return nil
	}
	if err := errors.Join(st.SystemTx(testContext(t), check), st.TenantTx(testContext(t), uuid.NewV7(), check)); err != nil {
		t.Error(err)
	}
}

// The size of the pool does not depend on the number of processors, and the URL can set it.
func TestPoolSize(t *testing.T) {
	db := testutil.NewDB(t)
	if got := store.MaxConns(db.Store); got != 20 {
		t.Errorf("%d connections by default", got)
	}
	if got := store.MaxConns(openSingleConnection(t, db)); got != 1 {
		t.Errorf("%d connections, but the URL says 1", got)
	}
}
