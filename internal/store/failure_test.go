package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

// More goroutines than connections, so every connection keeps changing hands between organisations.
func TestConcurrentTenantsNeverSeeEachOther(t *testing.T) {
	db, a, b := twoTenants(t)
	separator := "?"
	if strings.Contains(db.RuntimeURL, "?") {
		separator = "&"
	}
	st, err := store.Open(testContext(t), db.RuntimeURL+separator+"pool_max_conns=3")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx, failure := testContext(t), errors.New("rolled back")

	worker := func(kind int) error {
		for i := range 40 {
			var got, want []string
			var err error
			switch kind {
			case 0:
				want, err = []string{"of a"}, st.TenantTx(ctx, a, notes(&got))
			case 1:
				want = []string{"of b"}
				err = st.TenantTx(ctx, b, func(ctx context.Context, tx store.Tx) error {
					return errors.Join(notes(&got)(ctx, tx), failure)
				})
				if errors.Is(err, failure) {
					err = nil
				}
			case 2:
				err = st.SystemTx(ctx, notes(&got))
			}
			if err != nil {
				return err
			}
			if !slices.Equal(got, want) {
				return fmt.Errorf("worker of kind %d, round %d sees %q, want %q", kind, i, got, want)
			}
		}
		return nil
	}
	var wg sync.WaitGroup
	errs := make([]error, 12)
	for i := range errs {
		wg.Go(func() { errs[i] = worker(i % 3) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Error(err)
	}
}

func TestCancelledTenantTxLeavesNothingBehind(t *testing.T) {
	db, a, _ := twoTenants(t)
	st := openSingleConnection(t, db)

	ctx, cancel := context.WithCancel(testContext(t))
	err := st.TenantTx(ctx, a, func(ctx context.Context, tx store.Tx) error {
		if err := insert("cancelled", a)(ctx, tx); err != nil {
			return err
		}
		time.AfterFunc(50*time.Millisecond, cancel)
		_, err := tx.Exec(ctx, `select pg_sleep(30)`)
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	// Cancelled before the commit, although fn itself succeeded.
	ctx, cancel = context.WithCancel(testContext(t))
	if err := st.TenantTx(ctx, a, func(ctx context.Context, tx store.Tx) error {
		defer cancel()
		return insert("cancelled late", a)(ctx, tx)
	}); err == nil {
		t.Error("a transaction whose context was cancelled before the commit reported success")
	}

	var none, ofA []string
	if err := st.SystemTx(testContext(t), notes(&none)); err != nil {
		t.Fatalf("the pool is unusable afterwards: %v", err)
	}
	if err := st.TenantTx(testContext(t), a, notes(&ofA)); err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 || !slices.Equal(ofA, []string{"of a"}) {
		t.Errorf("no organisation sees %q, a sees %q", none, ofA)
	}
}

func TestTenantDeleteAndMoveStayInsideTheOrganisation(t *testing.T) {
	db, a, b := twoTenants(t)
	// Handing an own row over to another organisation is a write to that organisation.
	wantSQLState(t, db.Store.TenantTx(testContext(t), a, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `update tenant_probe set org_id = $1`, b.String())
		return err
	}), "42501")
	if err := db.Store.TenantTx(testContext(t), a, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `delete from tenant_probe`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var ofB []string
	if err := db.Store.TenantTx(testContext(t), b, notes(&ofB)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ofB, []string{"of b"}) {
		t.Errorf("after a deleted everything it can see, b has %q", ofB)
	}
}

// If the context were not local to the transaction, the statement after the early commit would still see a.
func TestRawCommitEndsTheOrganisationContext(t *testing.T) {
	db, a, _ := twoTenants(t)
	st := openSingleConnection(t, db)
	var got []string
	_ = st.TenantTx(testContext(t), a, func(ctx context.Context, tx store.Tx) error {
		if _, err := tx.Exec(ctx, `commit`); err != nil {
			return err
		}
		return notes(&got)(ctx, tx)
	})
	if len(got) != 0 {
		t.Errorf("rows after the transaction ended: %q", got)
	}
}

func TestCheckRuntimeRoleFindsIndirectPrivileges(t *testing.T) {
	db := testutil.NewDB(t)
	app := userOf(t, db.RuntimeURL)
	middle := "middle_" + strings.ReplaceAll(uuid.NewV7().String(), "-", "")
	top := "top_" + strings.ReplaceAll(uuid.NewV7().String(), "-", "")
	db.ExecAdmin(t, "create role "+middle+"; create role "+top+"; grant "+top+" to "+middle+"; grant "+middle+" to "+app)
	t.Cleanup(func() { db.ExecAdmin(t, "drop role "+middle+"; drop role "+top) })

	for _, tt := range []struct{ name, set, undo, reason string }{
		{"superuser two levels up", "alter role " + top + " superuser", "alter role " + top + " nosuperuser", "superuser"},
		{"bypassrls two levels up", "alter role " + top + " bypassrls", "alter role " + top + " nobypassrls", "BYPASSRLS"},
		{"replication", "alter role " + app + " replication", "alter role " + app + " noreplication", "REPLICATION"},
		{"replication two levels up", "alter role " + top + " replication", "alter role " + top + " noreplication", "REPLICATION"},
		{"reads server files", "grant pg_read_server_files to " + app, "revoke pg_read_server_files from " + app, "server"},
		{"writes server files", "grant pg_write_server_files to " + app, "revoke pg_write_server_files from " + app, "server"},
		{"runs server programs two levels up", "grant pg_execute_server_program to " + top, "revoke pg_execute_server_program from " + top, "server"},
		{"group owns a table", "create table stray (); alter table stray owner to " + top, "drop table stray", "tables"},
		{"owns a partitioned table", "create table parted (i int) partition by list (i); alter table parted owner to " + app, "drop table parted", "tables"},
		{"owns the schema", "alter schema public owner to " + app, "alter schema public owner to pg_database_owner", "schema"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db.ExecAdmin(t, tt.set)
			defer db.ExecAdmin(t, tt.undo)
			err := db.Store.CheckRuntimeRole(testContext(t))
			var privileged *store.PrivilegedRoleError
			if !errors.As(err, &privileged) || !strings.Contains(err.Error(), tt.reason) {
				t.Errorf("err = %v, want a refusal that mentions %q", err, tt.reason)
			}
		})
	}
	if err := db.Store.CheckRuntimeRole(testContext(t)); err != nil {
		t.Errorf("harmless group membership is refused: %v", err)
	}
}

func TestCheckRuntimeRoleFindsDatabaseOwnership(t *testing.T) {
	db := testutil.NewDB(t)
	app := userOf(t, db.RuntimeURL)
	var name string
	if err := db.Pool.QueryRow(testContext(t), `select current_database()`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	db.ExecAdmin(t, "alter database "+pgx.Identifier{name}.Sanitize()+" owner to "+app)
	var privileged *store.PrivilegedRoleError
	if err := db.Store.CheckRuntimeRole(testContext(t)); !errors.As(err, &privileged) {
		t.Errorf("err = %v, want a refusal", err)
	}
}

// Without a verdict the caller must not start, so a failed inspection has to be an error.
func TestCheckRuntimeRoleFailsWhenItCannotLook(t *testing.T) {
	db := testutil.NewDB(t)
	ctx, cancel := context.WithCancel(testContext(t))
	cancel()
	err := db.Store.CheckRuntimeRole(ctx)
	var privileged *store.PrivilegedRoleError
	if err == nil || errors.As(err, &privileged) {
		t.Errorf("err = %v, want an error that is not a verdict", err)
	}
}

func TestMigrateWaitsForTheLockAndHonoursTheContext(t *testing.T) {
	db := testutil.NewEmptyDB(t)
	cfg, err := pgx.ParseConfig(db.OwnerURL)
	if err != nil {
		t.Fatal("invalid URL")
	}
	holder, err := pgx.ConnectConfig(testContext(t), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(context.Background())
	// The documented constant: "quittanc" in ASCII. Changing it would let an old and a new version migrate
	// at the same time.
	const lockKey int64 = 0x7175697474616e63
	if _, err := holder.Exec(testContext(t), `select pg_advisory_lock($1)`, lockKey); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(testContext(t), 300*time.Millisecond)
	defer cancel()
	if err := store.Migrate(ctx, db.OwnerURL, clock.Real{}, quiet); err == nil {
		t.Fatal("Migrate did not wait for the lock")
	}
	var created bool
	if err := holder.QueryRow(testContext(t), `select to_regclass('public.schema_migrations') is not null`).Scan(&created); err != nil {
		t.Fatal(err)
	}
	if created {
		t.Error("Migrate changed the database without the lock")
	}

	done := make(chan error, 1)
	go func() { done <- store.Migrate(testContext(t), db.OwnerURL, clock.Real{}, quiet) }()
	select {
	case err := <-done:
		t.Fatalf("Migrate returned while the lock was held: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if _, err := holder.Exec(testContext(t), `select pg_advisory_unlock($1)`, lockKey); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Errorf("after the lock was released: %v", err)
	}
}

func TestMigrateRefusesTheRuntimeRoleAndNewerDatabases(t *testing.T) {
	empty := testutil.NewEmptyDB(t)
	wantSQLState(t, store.Migrate(testContext(t), empty.RuntimeURL, clock.Real{}, quiet), "42501")

	db := testutil.NewDB(t)
	wantSQLState(t, store.Migrate(testContext(t), db.RuntimeURL, clock.Real{}, quiet), "42501")

	db.Exec(t, `insert into schema_migrations select max(version) + 1, 'future', 'x', now() from schema_migrations`)
	const want = "does not know"
	if err := store.Migrate(testContext(t), db.OwnerURL, clock.Real{}, quiet); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Migrate on a newer database: %v", err)
	}
	if err := db.Store.CheckMigrations(testContext(t)); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("CheckMigrations on a newer database: %v", err)
	}
}

// Concurrent runs of a set that fails must neither record the failed migration nor keep the lock.
func TestConcurrentFailingMigrationsReleaseTheLock(t *testing.T) {
	db := testutil.NewEmptyDB(t)
	fsys := fstest.MapFS{
		"migrations/0001_ok.sql":     {Data: []byte(`create table one ();`)},
		"migrations/0002_broken.sql": {Data: []byte(`create table two (); select 1/0;`)},
	}
	ctx := testContext(t)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { errs[i] = store.MigrateFS(ctx, db.OwnerURL, fsys, clock.Real{}, quiet) })
	}
	wg.Wait()
	for _, err := range errs {
		wantSQLState(t, err, "22012")
	}
	db.Exec(t, `do $$ begin
		assert (select array_agg(version) from schema_migrations) = array[1], 'recorded versions';
		assert to_regclass('public.two') is null, 'table of the failed migration';
	end $$`)
}

// A value that outlives its transaction, here through SQL that code must not send, may not decide what the
// next user of the connection sees.
func TestStaleSessionContextIsIgnored(t *testing.T) {
	db, a, b := twoTenants(t)
	st := openSingleConnection(t, db)
	ctx := testContext(t)
	if err := st.TenantTx(ctx, a, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `select set_config('app.org_id', $1, false)`, a.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var ofNone, ofB []string
	if err := st.SystemTx(ctx, notes(&ofNone)); err != nil {
		t.Fatal(err)
	}
	if err := st.TenantTx(ctx, b, notes(&ofB)); err != nil {
		t.Fatal(err)
	}
	if len(ofNone) != 0 || !slices.Equal(ofB, []string{"of b"}) {
		t.Errorf("no organisation sees %q, b sees %q", ofNone, ofB)
	}
}

func TestRowsDoNotRevealTheConnection(t *testing.T) {
	db := testutil.NewDB(t)
	if err := db.Store.SystemTx(testContext(t), func(ctx context.Context, tx store.Tx) error {
		rows, err := tx.Query(ctx, `select 1`)
		if err != nil {
			return err
		}
		defer rows.Close()
		if rows.Conn() != nil {
			t.Error("the rows give access to the connection, and so to commit")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTransportWarning(t *testing.T) {
	const unencrypted, unverified = "can be unencrypted", "is not verified"
	for url, want := range map[string]string{
		"postgres://app:s3cr3t@db.example/q":                                unencrypted, // The default is "prefer".
		"postgres://app:s3cr3t@db.example/q?sslmode=disable":                unencrypted,
		"postgres://app:s3cr3t@db.example/q?sslmode=allow":                  unencrypted,
		"postgres://app:s3cr3t@localhost,db.example/q?sslmode=disable":      unencrypted,
		"postgres://app:s3cr3t@localhost/q?host=db.example&sslmode=disable": unencrypted,
		"postgres://app:s3cr3t@db.example/q?sslmode=require":                unverified,
		"postgres://app:s3cr3t@db.example/q?sslmode=verify-ca":              "",
		"postgres://app:s3cr3t@db.example/q?sslmode=verify-full":            "",
		"postgres://app:s3cr3t@localhost/q?sslmode=disable":                 "",
		"postgres://app:s3cr3t@127.0.0.1/q":                                 "",
		"postgres://app:s3cr3t@[::1]/q?sslmode=disable":                     "",
		"postgres://app:s3cr3t@/q?host=/var/run/postgresql&sslmode=disable": "",
		"postgres://app:s3cr3t@db.example:bad/q":                            "",
	} {
		got := store.TransportWarning(url)
		if (got == "") != (want == "") || !strings.Contains(got, want) || strings.Contains(got, "s3cr3t") {
			t.Errorf("%s: warning = %q, want %q", url, got, want)
		}
	}
}
