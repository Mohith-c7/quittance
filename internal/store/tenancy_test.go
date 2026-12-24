package store_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

// globalTables have no organisation and no row-level security. A new table must be added here on purpose or
// be a tenant table.
var globalTables = []string{"organizations", "schema_migrations", "sessions", "users"}

// tenantTables says for each tenant table how to insert one valid row as the runtime role.
var tenantTables = map[string]func(ctx context.Context, tx store.Tx, org, user uuid.UUID) error{
	"memberships": func(ctx context.Context, tx store.Tx, org, user uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into memberships (org_id, user_id, role, created_at) values ($1, $2, 'admin', now())`, org, user)
		return err
	},
	"api_keys": func(ctx context.Context, tx store.Tx, org, user uuid.UUID) error {
		_, err := tx.Exec(ctx, `
			insert into api_keys (id, org_id, name, secret_hash, prefix, role, created_by, created_at)
			values ($1, $2, 'key', $3, 'qtn_12345678', 'admin', $4, now())`, uuid.NewV7(), org, randomHash(), user)
		return err
	},
	"audit_events": func(ctx context.Context, tx store.Tx, org, user uuid.UUID) error {
		_, err := tx.Exec(ctx, `
			insert into audit_events (id, org_id, occurred_at, action, actor_user_id, details)
			values ($1, $2, now(), 'test.event', $3, '{}')`, uuid.NewV7(), org, user)
		return err
	},
	"signing_keys": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, insertSigningKey, uuid.NewV7(), org, randomHash())
		return err
	},
	"ledger_entries": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		return insertEntry(ctx, tx, org, 1, evidence.Digest{}, time.Now(), []byte("envelope 1"))
	},
	// These two refer to the entry above.
	"ledger_checkpoints": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `
			insert into ledger_checkpoints (id, org_id, seq, issued_at, envelope) values ($1, $2, 1, now(), 'x')`, uuid.NewV7(), org)
		return err
	},
	"policies": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, insertPolicy, org, 2, 3, 90*24*60*60)
		return err
	},
}

const (
	insertSigningKey = `
		insert into signing_keys (id, org_id, public_key, fingerprint, encrypted_private_key, active_from_seq, created_at)
		values ($1, $2, $3, sha256($3), decode(repeat('00', 70), 'hex'), 1, now())`
	insertPolicy = `
		insert into policies (org_id, ledger_seq, quorum_m, quorum_n, closure_k, closure_min_interval_seconds,
			verification_window_seconds, recheck_interval_seconds, proof_validity_seconds, four_eyes,
			sla_critical_days, sla_high_days, sla_medium_days, sla_low_days,
			max_hostnames, max_open_cases, max_pending_runs, max_runs_per_hour, min_check_spacing_seconds, changed_at)
		values ($1, 1, $2, $3, 1, 0, 1, 1, $4, true, 0, 0, 0, 0, 1, 1, 1, 1, 1, now())`
)

// insertEntry adds a row that continues the chain. Its envelope need not be one: the database does not look inside.
func insertEntry(ctx context.Context, tx store.Tx, org uuid.UUID, seq uint64, prev evidence.Digest, at time.Time, envelope []byte) error {
	hash := evidence.EntryHash(evidence.ID(org), seq, prev, evidence.DigestOf(envelope))
	_, err := tx.Exec(ctx, `
		insert into ledger_entries (org_id, seq, kind, recorded_at, entry_hash, envelope) values ($1, $2, 'key-event', $3, $4, $5)`,
		org, seq, at, hash[:], envelope)
	return err
}

func randomHash() []byte {
	b := make([]byte, 32)
	rand.Read(b)
	return b
}

type tenant struct{ org, user uuid.UUID }

// seedTenants creates two organisations with one user each, and one row per tenant table for each.
func seedTenants(t *testing.T) (db *testutil.DB, a, b tenant) {
	t.Helper()
	db = testutil.NewDB(t)
	a, b = tenant{uuid.NewV7(), uuid.NewV7()}, tenant{uuid.NewV7(), uuid.NewV7()}
	for i, x := range []tenant{a, b} {
		if err := db.Store.TenantTx(testContext(t), x.org, func(ctx context.Context, tx store.Tx) error {
			if _, err := tx.Exec(ctx, `insert into organizations (id, slug, name, created_at) values ($1, $2, 'Org', now())`,
				x.org, fmt.Sprint("org-", i)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				insert into users (id, email, display_name, password_hash, created_at) values ($1, $2, 'User', '$argon2id$x', now())`,
				x.user, fmt.Sprintf("user%d@example.com", i)); err != nil {
				return err
			}
			// The entry comes first, because rows of other tables refer to it.
			const first = "ledger_entries"
			others := slices.DeleteFunc(slices.Collect(maps.Keys(tenantTables)), func(table string) bool { return table == first })
			for _, table := range append([]string{first}, others...) {
				if err := tenantTables[table](ctx, tx, x.org, x.user); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	return db, a, b
}

// orgsIn returns the organisations whose rows a query WITHOUT an organisation filter returns.
func orgsIn(table string, into *[]string) func(context.Context, store.Tx) error {
	return func(ctx context.Context, tx store.Tx) error {
		rows, err := tx.Query(ctx, `select coalesce(org_id::text, 'none') from `+table)
		if err != nil {
			return err
		}
		*into, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}
}

func TestEveryTableIsGlobalOrIsolated(t *testing.T) {
	db := testutil.NewDB(t)
	const policy = `(org_id = (NULLIF(current_setting('app.org_id'::text, true), ''::text))::uuid)`
	rows, err := db.Pool.Query(testContext(t), `
		select c.relname::text, c.relrowsecurity, c.relforcerowsecurity,
		       exists (select from pg_attribute where attrelid = c.oid and attname = 'org_id'),
		       coalesce(p.qual, ''), coalesce(p.with_check, ''), coalesce(p.cmd, ''), coalesce(p.roles::text, '')
		from pg_class c
		left join pg_policies p on p.schemaname = 'public' and p.tablename = c.relname and p.policyname = 'tenant_isolation'
		where c.relnamespace = 'public'::regnamespace and c.relkind in ('r', 'p')
		order by c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	type table struct {
		Name                       string
		Enabled, Forced, HasOrg    bool
		Using, Check, Command, Who string
	}
	tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[table])
	if err != nil {
		t.Fatal(err)
	}
	var tenants []string
	for _, x := range tables {
		if slices.Contains(globalTables, x.Name) {
			if x.HasOrg {
				t.Errorf("%s is listed as global but has org_id", x.Name)
			}
			continue
		}
		tenants = append(tenants, x.Name)
		if !x.HasOrg || !x.Enabled || !x.Forced || x.Using != policy || x.Check != policy || x.Command != "ALL" || x.Who != "{public}" {
			t.Errorf("tenant table %s: %+v", x.Name, x)
		}
		if tenantTables[x.Name] == nil {
			t.Errorf("the tenancy tests do not cover table %s", x.Name)
		}
	}
	if len(tenants) != len(tenantTables) {
		t.Errorf("tenant tables = %q, covered are %d", tenants, len(tenantTables))
	}

	// No other policy may let the runtime role read. A new one must be examined and added here.
	var others string
	if err := db.Pool.QueryRow(testContext(t), `
		select coalesce(string_agg(tablename || '.' || policyname || ' ' || cmd || ' ' ||
			case when 'public' = any(roles) then 'everyone' else 'owner' end, ', ' order by tablename, policyname), '')
		from pg_policies where policyname <> 'tenant_isolation'`).Scan(&others); err != nil {
		t.Fatal(err)
	}
	if want := "api_keys.definer_lookup SELECT owner, audit_events.without_organization INSERT everyone, memberships.definer_lookup SELECT owner"; others != want {
		t.Errorf("other policies = %s\nwant %s", others, want)
	}
}

// The three tests of ARCHITECTURE section 9 for every tenant table.

func TestTenantTablesReturnNoForeignRowsWithoutAFilter(t *testing.T) {
	db, a, b := seedTenants(t)
	for table, insert := range tenantTables {
		for _, x := range []tenant{a, b} {
			var got []string
			if err := db.Store.TenantTx(testContext(t), x.org, orgsIn(table, &got)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, []string{x.org.String()}) {
				t.Errorf("%s: %s sees rows of %q", table, x.org, got)
			}
		}
		// A row for another organisation cannot be written either.
		wantSQLState(t, db.Store.TenantTx(testContext(t), a.org, func(ctx context.Context, tx store.Tx) error {
			return insert(ctx, tx, b.org, a.user)
		}), "42501")
	}
}

func TestTenantTablesReturnNoRowsWithoutAnOrganization(t *testing.T) {
	db, a, _ := seedTenants(t)
	// Including an event that belongs to no organisation.
	if err := db.Store.SystemTx(testContext(t), func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `insert into audit_events (id, occurred_at, action, details) values ($1, now(), 'test.event', '{}')`, uuid.NewV7())
		return err
	}); err != nil {
		t.Fatalf("an event without an organisation: %v", err)
	}
	for table, insert := range tenantTables {
		var got []string
		if err := db.Store.SystemTx(testContext(t), orgsIn(table, &got)); err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Errorf("%s: a transaction without an organisation sees rows of %q", table, got)
		}
		wantSQLState(t, db.Store.SystemTx(testContext(t), func(ctx context.Context, tx store.Tx) error {
			return insert(ctx, tx, a.org, a.user)
		}), "42501")
	}
	// Such an event cannot be written from within an organisation, where nobody would ever see it.
	wantSQLState(t, db.Store.TenantTx(testContext(t), a.org, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `insert into audit_events (id, occurred_at, action, details) values ($1, now(), 'test.event', '{}')`, uuid.NewV7())
		return err
	}), "42501")
}

func TestTenantTablesHideRowsFromTheNextUserOfAConnection(t *testing.T) {
	db, a, b := seedTenants(t)
	st := openSingleConnection(t, db)
	for table := range tenantTables {
		for _, end := range []error{nil, errors.New("rolled back")} {
			var ofA, ofNone, ofB []string
			var pids [3]int
			with := func(i int, into *[]string, end error) func(context.Context, store.Tx) error {
				return func(ctx context.Context, tx store.Tx) error {
					if err := tx.QueryRow(ctx, `select pg_backend_pid()`).Scan(&pids[i]); err != nil {
						return err
					}
					return errors.Join(orgsIn(table, into)(ctx, tx), end)
				}
			}
			if err := st.TenantTx(testContext(t), a.org, with(0, &ofA, end)); !errors.Is(err, end) {
				t.Fatal(err)
			}
			if err := st.SystemTx(testContext(t), with(1, &ofNone, nil)); err != nil {
				t.Fatal(err)
			}
			if err := st.TenantTx(testContext(t), b.org, with(2, &ofB, nil)); err != nil {
				t.Fatal(err)
			}
			if pids[0] != pids[1] || pids[1] != pids[2] {
				t.Fatalf("connection was not reused: %v", pids)
			}
			if !slices.Equal(ofA, []string{a.org.String()}) || len(ofNone) != 0 || !slices.Equal(ofB, []string{b.org.String()}) {
				t.Errorf("%s: a sees %q, no organisation sees %q, b sees %q", table, ofA, ofNone, ofB)
			}
		}
	}
}

// The look-up functions cross organisations on purpose. They must answer only their one question, and must
// not leave the door open behind them.
func TestLookupFunctionsAreNarrow(t *testing.T) {
	db, a, b := seedTenants(t)
	ctx := testContext(t)
	if err := db.Store.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		var orgs []uuid.UUID
		rows, err := tx.Query(ctx, `select org_id from user_memberships($1)`, b.user)
		if err != nil {
			return err
		}
		if orgs, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
			return err
		}
		if !slices.Equal(orgs, []uuid.UUID{b.org}) {
			t.Errorf("memberships of b's user = %v", orgs)
		}
		var keys int
		if err := tx.QueryRow(ctx, `select count(*) from api_key_by_hash($1)`, randomHash()).Scan(&keys); err != nil {
			return err
		}
		if keys != 0 {
			t.Errorf("%d keys have a random hash", keys)
		}
		// The parameter that the functions use does nothing for the runtime role.
		for _, lookup := range []string{"user_memberships", "api_key_by_hash"} {
			if _, err := tx.Exec(ctx, `select set_config('app.definer_lookup', $1, true)`, lookup); err != nil {
				return err
			}
			for table := range tenantTables {
				var got []string
				if err := orgsIn(table, &got)(ctx, tx); err != nil {
					return err
				}
				if len(got) != 0 {
					t.Errorf("app.definer_lookup = %s shows %s of %q", lookup, table, got)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Disabled memberships and revoked keys are not found.
	hash := randomHash()
	if err := db.Store.TenantTx(ctx, a.org, func(ctx context.Context, tx store.Tx) error {
		var found [2]int
		if _, err := tx.Exec(ctx, `
			insert into api_keys (id, org_id, name, secret_hash, prefix, role, created_by, created_at)
			values ($1, $2, 'key', $3, 'qtn_12345678', 'admin', $4, now())`, uuid.NewV7(), a.org, hash, a.user); err != nil {
			return err
		}
		const count = `select (select count(*) from api_key_by_hash($1)), (select count(*) from user_memberships($2))`
		if err := tx.QueryRow(ctx, count, hash, a.user).Scan(&found[0], &found[1]); err != nil {
			return err
		}
		if found != [2]int{1, 1} {
			t.Errorf("keys, memberships = %v before", found)
		}
		if _, err := tx.Exec(ctx, `update api_keys set revoked_at = now() where org_id = $1`, a.org); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update memberships set disabled_at = now() where org_id = $1`, a.org); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, count, hash, a.user).Scan(&found[0], &found[1]); err != nil {
			return err
		}
		if found != [2]int{} {
			t.Errorf("keys, memberships = %v after revocation", found)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	var bad string
	if err := db.Pool.QueryRow(ctx, `
		select coalesce(string_agg(p.oid::regprocedure::text, ', '), '')
		from pg_proc p
		where p.pronamespace = 'public'::regnamespace
		  and (exists (select from aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) where grantee = 0)
		       or not coalesce('search_path=pg_catalog, pg_temp' = any(p.proconfig), false))`).Scan(&bad); err != nil {
		t.Fatal(err)
	}
	if bad != "" {
		t.Errorf("functions that everyone may execute or whose search_path is not pinned: %s", bad)
	}
}

func TestAuditEventsAreAppendOnly(t *testing.T) {
	db, a, _ := seedTenants(t)
	wantUnchangeable(t, db, a, "audit_events", []string{
		`update audit_events set action = 'test.changed'`,
		`update audit_events set org_id = null`,
		`delete from audit_events`,
		`truncate audit_events`,
	})
}

func TestLedgerTablesAreAppendOnly(t *testing.T) {
	db, a, b := seedTenants(t)
	wantUnchangeable(t, db, a, "ledger_entries", []string{
		`update ledger_entries set envelope = 'x'`,
		`update ledger_entries set recorded_at = recorded_at - interval '1 day'`,
		`update ledger_entries set org_id = '` + b.org.String() + `'`,
		`update ledger_entries set seq = seq + 1`,
		`delete from ledger_entries`,
		`truncate ledger_entries cascade`,
	})
	wantUnchangeable(t, db, a, "ledger_checkpoints", []string{
		`update ledger_checkpoints set envelope = 'x'`,
		`delete from ledger_checkpoints`,
		`truncate ledger_checkpoints`,
	})
	// A signing key can be retired, but not by an entry that does not exist, and otherwise not changed at all.
	wantUnchangeable(t, db, a, "signing_keys", []string{
		`update signing_keys set public_key = decode(repeat('00', 32), 'hex')`,
		`update signing_keys set active_from_seq = 2`,
		`delete from signing_keys`,
		`truncate signing_keys`,
	})
	for _, sql := range []string{
		`update signing_keys set encrypted_private_key = null`,
		`update signing_keys set encrypted_private_key = decode(repeat('01', 70), 'hex')`,
		`update signing_keys set encrypted_private_key = null, retired_at_seq = 2, retired_at = now()`,
	} {
		wantSQLState(t, execIn(t, db, a, sql), "55000")
	}
	const retire = `update signing_keys set encrypted_private_key = null, retired_at_seq = 1, retired_at = now()`
	if err := execIn(t, db, a, retire); err != nil {
		t.Errorf("retire by the last entry: %v", err)
	}
	for _, sql := range []string{retire, `update signing_keys set encrypted_private_key = decode(repeat('00', 70), 'hex'), retired_at_seq = null, retired_at = null`} {
		wantSQLState(t, execIn(t, db, a, sql), "55000") // It cannot come back.
	}
}

func execIn(t *testing.T, db *testutil.DB, x tenant, sql string, args ...any) error {
	t.Helper()
	return db.Store.TenantTx(testContext(t), x.org, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
}

// The database itself refuses whatever does not continue the chain, also from a server that has been taken over.
func TestLedgerEntriesContinueTheChain(t *testing.T) {
	db, a, _ := seedTenants(t)
	var head evidence.Digest
	var at time.Time
	if err := db.Store.TenantTx(testContext(t), a.org, func(ctx context.Context, tx store.Tx) error {
		var hash []byte
		err := tx.QueryRow(ctx, `select entry_hash, recorded_at from ledger_entries`).Scan(&hash, &at)
		copy(head[:], hash)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	envelope := []byte("envelope 2")
	for name, tt := range map[string]struct {
		seq      uint64
		prev     evidence.Digest
		at       time.Time
		envelope []byte
		code     string
	}{
		"gap":                     {3, head, at, envelope, "23514"},
		"fork":                    {1, evidence.Digest{}, at, envelope, "23514"},
		"zero":                    {0, evidence.Digest{}, at, envelope, "23514"},
		"wrong previous hash":     {2, evidence.Digest{1}, at, envelope, "23514"},
		"earlier than the head":   {2, head, at.Add(-time.Microsecond), envelope, "23514"},
		"empty envelope":          {2, head, at, []byte{}, "23514"},
		"envelope over the limit": {2, head, at, make([]byte, evidence.MaxEnvelopeBytes+1), "23514"},
		"largest envelope":        {2, head, at, make([]byte, evidence.MaxEnvelopeBytes), ""},
	} {
		undo := errors.New("undo")
		err := db.Store.TenantTx(testContext(t), a.org, func(ctx context.Context, tx store.Tx) error {
			if err := insertEntry(ctx, tx, a.org, tt.seq, tt.prev, tt.at, tt.envelope); err != nil {
				return err
			}
			return undo
		})
		if tt.code == "" {
			if !errors.Is(err, undo) {
				t.Errorf("%s: %v", name, err)
			}
		} else if err == nil || errors.Is(err, undo) {
			t.Errorf("%s was accepted", name)
		} else {
			wantSQLState(t, err, tt.code)
		}
	}
	// A hash that is not the one of the row.
	wantSQLState(t, execIn(t, db, a, `
		insert into ledger_entries (org_id, seq, kind, recorded_at, entry_hash, envelope) values ($1, 2, 'key-event', $2, $3, 'x')`,
		a.org, at, randomHash()), "23514")
}

func TestLedgerConstraints(t *testing.T) {
	db, a, _ := seedTenants(t)
	wantSQLState(t, execIn(t, db, a, insertSigningKey, uuid.NewV7(), a.org, randomHash()), "23505") // A second active key.
	for name, sql := range map[string]string{
		"private key in clear": `insert into signing_keys (id, org_id, public_key, fingerprint, encrypted_private_key, active_from_seq, created_at)
			values ($1, $2, $3, sha256($3), $3, 5, now())`,
		"fingerprint of another key": `insert into signing_keys (id, org_id, public_key, fingerprint, encrypted_private_key, active_from_seq, created_at)
			values ($1, $2, $3, $3, decode(repeat('00', 70), 'hex'), 5, now())`,
		"active key without a private part": `insert into signing_keys (id, org_id, public_key, fingerprint, active_from_seq, created_at)
			values ($1, $2, $3, sha256($3), 5, now())`,
	} {
		t.Run(name, func(t *testing.T) {
			wantSQLState(t, execIn(t, db, a, sql, uuid.NewV7(), a.org, randomHash()), "23514")
		})
	}
	wantSQLState(t, execIn(t, db, a, `
		insert into ledger_checkpoints (id, org_id, seq, issued_at, envelope) values ($1, $2, 2, now(), 'x')`, uuid.NewV7(), a.org), "23503")
	for _, set := range []string{
		"quorum_m = 0", "quorum_m = 4", "quorum_n = 4", "quorum_m = 1, quorum_n = 2", "closure_k = 0", "proof_validity_seconds = 7776001",
	} {
		wantSQLState(t, execIn(t, db, a, `update policies set `+set), "23514")
	}
	if err := execIn(t, db, a, `update policies set quorum_m = 1, quorum_n = 1`); err != nil {
		t.Errorf("quorum 1 of 1: %v", err)
	}
	wantSQLState(t, execIn(t, db, a, `update policies set ledger_seq = 2`), "23503") // No such policy-event.
}

// wantUnchangeable runs statements that change a table as the runtime role, which lacks the privilege, and as the
// roles that have it, which run into the triggers.
func wantUnchangeable(t *testing.T, db *testutil.DB, a tenant, table string, statements []string) {
	t.Helper()
	for _, sql := range append(slices.Clone(statements), `alter table `+table+` disable trigger all`, `drop trigger reject_truncate on `+table) {
		wantSQLState(t, db.Store.TenantTx(testContext(t), a.org, func(ctx context.Context, tx store.Tx) error {
			_, err := tx.Exec(ctx, sql)
			return err
		}), "42501")
	}
	// Those who have the privileges run into the triggers.
	for name, url := range map[string]string{"owner": db.OwnerURL, "superuser": db.AdminURL} {
		conn, err := pgx.Connect(testContext(t), url)
		if err != nil {
			t.Fatal("connect as " + name)
		}
		defer conn.Close(context.Background())
		for _, sql := range statements {
			err := pgx.BeginFunc(testContext(t), conn, func(tx pgx.Tx) error {
				if _, err := tx.Exec(testContext(t), `select set_config('app.org_id', $1, true)`, a.org.String()); err != nil {
					return err
				}
				_, err := tx.Exec(testContext(t), sql)
				return err
			})
			if wantSQLState(t, err, "55000"); err == nil {
				t.Errorf("%s: %s succeeded", name, sql)
			}
		}
	}
}

func TestRuntimeRoleHasOnlyTheNeededPrivileges(t *testing.T) {
	db, a, b := seedTenants(t)
	for _, sql := range []string{
		`update users set is_operator = true`,
		`update users set email = 'x@example.com'`,
		`update users set disabled_at = null`,
		`delete from users`,
		`update organizations set slug = 'x'`,
		`delete from organizations`,
		`update sessions set user_id = user_id`,
		`update sessions set expires_at = now()`,
		`update memberships set user_id = user_id`,
		`update memberships set org_id = '` + b.org.String() + `'`,
		`delete from memberships`,
		`update api_keys set role = 'admin'`,
		`update api_keys set secret_hash = secret_hash`,
		`delete from api_keys`,
		`update policies set org_id = '` + b.org.String() + `'`,
		`delete from policies`,
		`truncate policies`,
	} {
		err := db.Store.TenantTx(testContext(t), a.org, func(ctx context.Context, tx store.Tx) error {
			_, err := tx.Exec(ctx, sql)
			return err
		})
		if err == nil {
			t.Errorf("%s succeeded", sql)
		}
		wantSQLState(t, err, "42501")
	}
}

func TestIdentityConstraints(t *testing.T) {
	db, a, _ := seedTenants(t)
	now := time.Now()
	newUser := func(email, hash string) (string, []any) {
		return `insert into users (id, email, display_name, password_hash, created_at) values ($1, $2, 'X', $3, $4)`,
			[]any{uuid.NewV7(), email, hash, now}
	}
	for name, tt := range map[string]struct {
		code string
		stmt func() (string, []any)
	}{
		"address differs only in case": {"23505", func() (string, []any) { return newUser("USER0@Example.com", "$argon2id$x") }},
		"address without @":            {"23514", func() (string, []any) { return newUser("user", "$argon2id$x") }},
		"password in clear":            {"23514", func() (string, []any) { return newUser("x@example.com", "hunter2") }},
		"unknown role": {"23514", func() (string, []any) {
			return `update memberships set role = 'owner' where org_id = $1`, []any{a.org}
		}},
		"second membership": {"23505", func() (string, []any) {
			return `insert into memberships (org_id, user_id, role, created_at) values ($1, $2, 'viewer', $3)`, []any{a.org, a.user, now}
		}},
		"membership of nobody": {"23503", func() (string, []any) {
			return `insert into memberships (org_id, user_id, role, created_at) values ($1, $2, 'viewer', $3)`, []any{a.org, uuid.NewV7(), now}
		}},
		"slug in use": {"23505", func() (string, []any) {
			return `insert into organizations (id, slug, name, created_at) values ($1, 'org-0', 'X', $2)`, []any{uuid.NewV7(), now}
		}},
		"token instead of its hash": {"23514", func() (string, []any) {
			return `insert into sessions (id, token_hash, user_id, csrf_secret, created_at, last_seen_at, expires_at)
				values ($1, $2, $3, $4, $5, $5, $6)`, []any{uuid.NewV7(), []byte(strings.Repeat("x", 43)), a.user, randomHash(), now, now.Add(time.Hour)}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			sql, args := tt.stmt()
			wantSQLState(t, db.Store.TenantTx(testContext(t), a.org, func(ctx context.Context, tx store.Tx) error {
				_, err := tx.Exec(ctx, sql, args...)
				return err
			}), tt.code)
		})
	}
}
