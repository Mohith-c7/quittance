package store_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"os"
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
var globalTables = []string{"organizations", "schema_migrations", "sessions", "users", "vantage_enrolment_tokens", "vantages"}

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
	"domains": func(ctx context.Context, tx store.Tx, org, user uuid.UUID) error {
		// Both organisations have the same domain.
		_, err := tx.Exec(ctx, `
			insert into domains (id, org_id, name, added_by_type, added_by_id, added_at) values ($1, $2, 'example.com', 'user', $3, now())`,
			rowOf(org, "domain"), org, user)
		return err
	},
	"packs": func(ctx context.Context, tx store.Tx, org, user uuid.UUID) error {
		_, err := tx.Exec(ctx, insertPack, uuid.NewV7(), org, user)
		return err
	},
	"ownership_proofs": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `
			insert into ownership_proofs (domain_id, org_id, challenge, state, consecutive_misses, issued_seq, answers_seq, next_check_at)
			values ($1, $2, $3, 'pending', 0, 1, 1, now())`,
			rowOf(org, "domain"), org, "quittance-challenge="+base64.RawURLEncoding.EncodeToString(randomHash()))
		return err
	},
	"hostnames": func(ctx context.Context, tx store.Tx, org, user uuid.UUID) error {
		_, err := tx.Exec(ctx, insertHostname, uuid.NewV7(), org, rowOf(org, "domain"), "www.example.com", user)
		return err
	},
	"runs": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, insertRun, rowOf(org, "run"), org, rowOf(org, "domain"))
		return err
	},
	"jobs": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, insertJob, rowOf(org, "job"), org, rowOf(org, "run"), rowOf(org, "vantage"))
		return err
	},
	"observations": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, insertObservation, rowOf(org, "job"), org, rowOf(org, "run"), rowOf(org, "vantage"), "envelope")
		return err
	},
	"cases": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, insertCase, rowOf(org, "case"), org, rowOf(org, "domain"), "fingerprint")
		return err
	},
	"findings": func(ctx context.Context, tx store.Tx, org, user uuid.UUID) error {
		_, err := tx.Exec(ctx, insertFinding, uuid.NewV7(), org, rowOf(org, "case"), user)
		return err
	},
	"case_entries": func(ctx context.Context, tx store.Tx, org, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into case_entries (org_id, seq, case_id, moved_to) values ($1, 1, $2, 'new')`, org, rowOf(org, "case"))
		return err
	},
}

// tenantOrder lists the tables to which rows of others refer, in the order in which they are filled. The rest comes after.
var tenantOrder = []string{"ledger_entries", "domains", "runs", "jobs", "cases"}

// rowOf is the id of the row of an organisation that others refer to.
func rowOf(org uuid.UUID, table string) uuid.UUID {
	hash := sha256.Sum256(append(org[:], table...))
	return uuid.UUID(hash[:16])
}

const (
	insertPack = `
		insert into packs (id, org_id, created_at, created_by_user_id, period_from, period_to, from_seq, to_seq, head_seq,
			observations, single_vantage_point, ledger_key, content, digest)
		values ($1, $2, now(), $3, now() - interval '1 day', now(), 1, 1, 1, 0, false, sha256('key'), 'x', sha256('x'))`
	insertSigningKey = `
		insert into signing_keys (id, org_id, public_key, fingerprint, encrypted_private_key, active_from_seq, created_at)
		values ($1, $2, $3, sha256($3), decode(repeat('00', 70), 'hex'), 1, now())`
	insertPolicy = `
		insert into policies (org_id, ledger_seq, quorum_m, quorum_n, closure_k, closure_min_interval_seconds,
			verification_window_seconds, recheck_interval_seconds, proof_validity_seconds, four_eyes,
			sla_critical_days, sla_high_days, sla_medium_days, sla_low_days,
			max_hostnames, max_open_cases, max_pending_runs, max_runs_per_hour, min_check_spacing_seconds, changed_at)
		values ($1, 1, $2, $3, 1, 0, 1, 1, $4, true, 0, 0, 0, 0, 1, 1, 1, 1, 1, now())`
	insertHostname = `
		insert into hostnames (id, org_id, domain_id, name, origin, added_by_type, added_by_id, added_at)
		values ($1, $2, $3, $4, 'manual', 'user', $5, now())`
	insertRun = `
		insert into runs (id, org_id, purpose, target, recipe, recipe_version, params, domain_id, answers_state, answers_seq, not_before,
			quorum_m, quorum_n, created_at, deadline)
		values ($1, $2, 'ownership', 'example.com', 'ownership.dns_txt', 1, '{}', $3, 'pending', 1, now(), 2, 3, now(), now() + interval '1 hour')`
	insertJob = `
		insert into jobs (id, org_id, run_id, vantage_id, state, available_at, attempts, leased_at, lease_expires_at)
		values ($1, $2, $3, $4, 'leased', now(), 1, now(), now() + interval '1 minute')`
	insertObservation = `
		insert into observations (job_id, org_id, run_id, vantage_id, envelope, envelope_digest, outcome, received_at)
		values ($1, $2, $3, $4, convert_to($5, 'UTF8'), sha256(convert_to($5, 'UTF8')), 'exposed', now())`
	insertCase = `
		insert into cases (id, org_id, fingerprint, hostname, domain_id, domain_name, title, title_key, severity, sources, findings,
			mapping_version, recipe, recipe_version, params, state, version, created_seq, created_at, entered_seq, entered_at, entered_event,
			undecided, reproductions, fix_attempts, watches, observed_reasons, single_vantage_point, relaxed_network, finding_seq, planned_seq)
		values ($1, $2, sha256(convert_to($4, 'UTF8')), 'www.example.com', $3, 'example.com', 'Claim', 'claim', 'high', '{manual}', 1,
			1, 'tcp.port_open', 1, '{}', 'new', 1, 1, now(), 1, now(), 'created', 0, 1, 0, 0, '{}', false, false, 1, 1)`
	insertFinding = `
		insert into findings (id, org_id, case_id, source, title, severity, matched, query_removed, parameters_removed, path_cut,
			repeated, number, received_at, received_by_type, received_by_id, entry_seq)
		values ($1, $2, $3, 'manual', 'Claim', 'high', false, false, false, false, false, 1, now(), 'user', $4, 1)`
	insertVantage = `
		insert into vantages (id, name, operator_class, public_key, credential_hash, enrolled_at) values ($1, $2, 'operator', $3, $4, now())`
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
			if _, err := tx.Exec(ctx, insertVantage, rowOf(x.org, "vantage"), fmt.Sprint("vp-", i), randomHash(), randomHash()); err != nil {
				return err
			}
			others := slices.DeleteFunc(slices.Collect(maps.Keys(tenantTables)), func(table string) bool { return slices.Contains(tenantOrder, table) })
			for _, table := range append(slices.Clone(tenantOrder), others...) {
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
	if want := "api_keys.definer_lookup SELECT owner, audit_events.without_organization INSERT everyone, jobs.definer_lookup SELECT owner, memberships.definer_lookup SELECT owner"; others != want {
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
		// The jobs of both are leased until later, and then each vantage point finds its own organisation only.
		for _, tt := range []struct {
			vantage uuid.UUID
			after   time.Duration
			want    []uuid.UUID
		}{{rowOf(a.org, "vantage"), 0, nil}, {rowOf(a.org, "vantage"), time.Hour, []uuid.UUID{a.org}}, {rowOf(b.org, "vantage"), time.Hour, []uuid.UUID{b.org}}, {uuid.NewV7(), time.Hour, nil}} {
			rows, err := tx.Query(ctx, `select org_id from organizations_with_jobs($1, now() + $2)`, tt.vantage, tt.after)
			if err != nil {
				return err
			}
			if orgs, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
				return err
			}
			if !slices.Equal(orgs, tt.want) {
				t.Errorf("organisations with jobs for %s after %s = %v, want %v", tt.vantage, tt.after, orgs, tt.want)
			}
		}
		// The parameter that the functions use does nothing for the runtime role.
		for _, lookup := range []string{"user_memberships", "api_key_by_hash", "organizations_with_jobs"} {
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

func TestObservationsAreAppendOnly(t *testing.T) {
	db, a, _ := seedTenants(t)
	wantUnchangeable(t, db, a, "observations", []string{
		`update observations set outcome = 'not_exposed'`,
		`update observations set envelope = 'x', envelope_digest = sha256('x')`,
		`delete from observations`,
		`truncate observations`,
	})
}

func TestARunIsConcludedOnce(t *testing.T) {
	db, a, _ := seedTenants(t)
	const conclude = `update runs set concluded_at = now(), eligible_vantages = 3, verdict = 'exposed', reason = 'quorum', netguard = 'enforced', applied = `
	for _, incomplete := range []string{
		`update runs set verdict = 'exposed'`,
		`update runs set concluded_at = now()`,
		conclude + `false, entry_seq = 1`, // A run without an effect has no entry.
	} {
		wantSQLState(t, execIn(t, db, a, incomplete), "23514")
	}
	if err := execIn(t, db, a, conclude+`true, entry_seq = 1`); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{conclude + `false, entry_seq = null`, `update runs set verdict = 'not_exposed'`} {
		wantSQLState(t, execIn(t, db, a, sql), "55000")
	}
	// It outlives its domain.
	if err := execIn(t, db, a, `delete from domains`); err != nil {
		t.Fatal(err)
	}
	if got := db.QueryAdmin(t, `
		select concat_ws(' ', (select count(*) from hostnames where org_id = $1), (select count(*) from ownership_proofs where org_id = $1),
			(select count(*) from runs where org_id = $1 and domain_id is null and verdict = 'exposed'), (select count(*) from domains))`, a.org); got != "0 0 1 1" {
		t.Errorf("host names, proofs, runs, domains = %s", got)
	}
}

func TestAssetsAndRunsConstraints(t *testing.T) {
	db, a, b := seedTenants(t)
	aDomain, aRun, aJob, aVantage := rowOf(a.org, "domain"), rowOf(a.org, "run"), rowOf(a.org, "job"), rowOf(a.org, "vantage")
	id := uuid.NewV7
	// Rows of the other organisation that no index has yet.
	bDomain, bRun, bJob := id(), id(), id()
	for _, x := range []struct {
		sql  string
		args []any
	}{
		{`insert into domains (id, org_id, name, added_by_type, added_by_id, added_at) values ($1, $2, 'example.org', 'user', $3, now())`, []any{bDomain, b.org, b.user}},
		{insertRun, []any{bRun, b.org, bDomain}},
		{`update runs set concluded_at = now(), eligible_vantages = 0, verdict = 'inconclusive', reason = 'split', netguard = 'enforced', applied = false where id = $1`, []any{bRun}},
		{insertJob, []any{bJob, b.org, bRun, aVantage}},
	} {
		if err := execIn(t, db, b, x.sql, x.args...); err != nil {
			t.Fatal(err)
		}
	}
	for name, tt := range map[string]struct {
		code, sql string
		args      []any
	}{
		"domain of another organisation":          {"23503", insertHostname, []any{id(), a.org, bDomain, "x.example.com", a.user}},
		"run for a foreign domain":                {"23503", insertRun, []any{id(), a.org, bDomain}},
		"job of a foreign run":                    {"23503", insertJob, []any{id(), a.org, rowOf(b.org, "run"), aVantage}},
		"observation of a foreign job":            {"23503", insertObservation, []any{bJob, a.org, aRun, aVantage, "x"}},
		"second host name":                        {"23505", insertHostname, []any{id(), a.org, aDomain, "www.example.com", a.user}},
		"host name in capitals":                   {"23514", insertHostname, []any{id(), a.org, aDomain, "WWW.example.com", a.user}},
		"second run of a domain":                  {"23505", insertRun, []any{id(), a.org, aDomain}},
		"second job of a vantage point":           {"23505", insertJob, []any{id(), a.org, aRun, aVantage}},
		"second observation of a job":             {"23505", insertObservation, []any{aJob, a.org, aRun, aVantage, "other"}},
		"second active vantage point with a name": {"23505", insertVantage, []any{id(), "vp-0", randomHash(), randomHash()}},
		"credential in clear":                     {"23514", insertVantage, []any{id(), "vp-9", randomHash(), []byte("credential")}},
		"verified without an end":                 {"23514", `update ownership_proofs set state = 'valid', verified_at = now(), decided_seq = 1`, nil},
		"proof for more than 90 days": {"23514", `
			update ownership_proofs set state = 'valid', verified_at = now(), decided_seq = 1, expires_at = now() + interval '2160 hours 1 second'`, nil},
		"unknown entry":                {"23503", `update ownership_proofs set answers_seq = 2`, nil},
		"queued job without its lease": {"23514", `update jobs set leased_at = null`, nil},
		"token for more than an hour": {"23514", `
			insert into vantage_enrolment_tokens (id, name, token_hash, created_by, created_at, expires_at)
			values ($1, 'vp-9', $2, $3, now(), now() + interval '61 minutes')`, []any{id(), randomHash(), a.user}},
	} {
		t.Run(name, func(t *testing.T) { wantSQLState(t, execIn(t, db, a, tt.sql, tt.args...), tt.code) })
	}
	if err := execIn(t, db, a, `
		update ownership_proofs set state = 'valid', verified_at = now(), decided_seq = 1, expires_at = now() + interval '2160 hours'`); err != nil {
		t.Errorf("a proof for 90 days: %v", err)
	}
	// A name is free again after the revocation.
	if err := execIn(t, db, a, `update vantages set revoked_at = now() where name = 'vp-0'`); err != nil {
		t.Fatal(err)
	}
	if err := execIn(t, db, a, insertVantage, id(), "vp-0", randomHash(), randomHash()); err != nil {
		t.Errorf("the name of a revoked vantage point: %v", err)
	}
}

// The database refuses cases that no decision can lead to, and rows that point to another organisation.
func TestCaseConstraints(t *testing.T) {
	db, a, b := seedTenants(t)
	id, aCase := uuid.NewV7, rowOf(a.org, "case")
	for name, tt := range map[string]struct {
		code, sql string
		args      []any
	}{
		"second case with a fingerprint": {"23505", insertCase, []any{id(), a.org, rowOf(a.org, "domain"), "fingerprint"}},
		"case under a foreign domain":    {"23503", insertCase, []any{id(), a.org, rowOf(b.org, "domain"), "other"}},
		"finding of a foreign case":      {"23503", strings.Replace(insertFinding, "$4, 1)", "$4, 2)", 1), []any{id(), a.org, rowOf(b.org, "case"), a.user}},
		"foreign run":                    {"23503", `update cases set running_run_id = $1`, []any{rowOf(b.org, "run")}},
		"entry that does not exist":      {"23503", `update cases set version = 2`, nil},
		"second finding for an entry":    {"23505", strings.Replace(insertFinding, "1, now()", "2, now()", 1), []any{id(), a.org, aCase, a.user}},
		"second finding with a number":   {"23505", strings.Replace(insertFinding, "false, 1, now()", "true, 1, now()", 1), []any{id(), a.org, aCase, a.user}},
		"observed after the year 9999": {"23514", strings.NewReplacer("repeated,", "observed_at, repeated,", "false, 1, now()", "'9999-12-31 23:59:59.9999999+00', true, 2, now()").Replace(insertFinding),
			[]any{id(), a.org, aCase, a.user}},
		"unverifiable with a recipe":         {"23514", `update cases set state = 'unverifiable'`, nil},
		"confirmed without its entry":        {"23514", `update cases set state = 'confirmed'`, nil},
		"verifying without a claim":          {"23514", `update cases set state = 'verifying', confirmed_seq = 1, confirmed_at = now()`, nil},
		"closed without a watch":             {"23514", `update cases set state = 'closed_verified', confirmed_seq = 1, confirmed_at = now()`, nil},
		"remediating by nobody":              {"23514", `update cases set state = 'remediating', confirmed_seq = 1, confirmed_at = now()`, nil},
		"due without a confirmation":         {"23514", `update cases set due_at = now()`, nil},
		"half a suspension":                  {"23514", `update cases set suspended_seq = 1`, nil},
		"half a removal":                     {"23514", `update cases set removed_seq = 1`, nil},
		"unknown state":                      {"23514", `update cases set state = 'fixed'`, nil},
		"finding of nuclei without its file": {"23514", strings.Replace(insertFinding, "'manual'", "'nuclei'", 1), []any{id(), a.org, aCase, a.user}},
	} {
		t.Run(name, func(t *testing.T) { wantSQLState(t, execIn(t, db, a, tt.sql, tt.args...), tt.code) })
	}
	// Findings that tell the ledger nothing new share an entry.
	if err := execIn(t, db, a, strings.Replace(insertFinding, "false, 1, now()", "true, 2, now()", 1), id(), a.org, aCase, a.user); err != nil {
		t.Errorf("a repeated finding: %v", err)
	}
	// A case outlives its domain.
	if err := execIn(t, db, a, `delete from domains`); err != nil {
		t.Fatal(err)
	}
	if got := db.QueryAdmin(t, `select concat_ws(' ', domain_id is null, domain_name) from cases where org_id = $1`, a.org); got != "t example.com" {
		t.Errorf("case = %s", got)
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
		`update domains set name = 'example.org'`,
		`update ownership_proofs set challenge = challenge`,
		`update ownership_proofs set issued_seq = 1`,
		`delete from ownership_proofs`,
		`update hostnames set domain_id = domain_id`,
		`update runs set params = '{}'`,
		`update runs set domain_id = null`,
		`update runs set quorum_m = 1`,
		`delete from runs`,
		`update jobs set vantage_id = vantage_id`,
		`delete from jobs`,
		`update cases set fingerprint = fingerprint`,
		`update cases set hostname = 'x.example.com'`,
		`update cases set params = '{}'`,
		`update cases set created_seq = 1`,
		`update cases set title = 'x'`,
		`delete from cases`,
		`update findings set severity = 'low'`,
		`delete from findings`,
		`update case_entries set moved_to = null`,
		`delete from case_entries`,
		`update vantages set public_key = public_key`,
		`update vantages set credential_hash = credential_hash`,
		`update vantages set operator_class = 'operator'`,
		`update vantages set name = name`,
		`delete from vantages`,
		`update vantage_enrolment_tokens set expires_at = now()`,
		`update vantage_enrolment_tokens set token_hash = token_hash`,
		`delete from vantage_enrolment_tokens`,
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

func TestPacksAreAppendOnly(t *testing.T) {
	db, a, b := seedTenants(t)
	wantUnchangeable(t, db, a, "packs", []string{
		`update packs set content = 'y', digest = sha256('y')`,
		`update packs set created_at = created_at - interval '1 day'`,
		`update packs set org_id = '` + b.org.String() + `'`,
		`delete from packs`,
		`truncate packs`,
	})
}

func TestAnOperatorCanRemoveOldPacks(t *testing.T) {
	db, a, b := seedTenants(t)
	runbook, err := os.ReadFile("../../docs/operations/runbook.md")
	if err != nil {
		t.Fatal(err)
	}
	_, statements, found := strings.Cut(string(runbook), "```sql\nbegin;\nalter table packs disable trigger")
	statements, _, closed := strings.Cut(statements, "```")
	if !found || !closed {
		t.Fatal("the runbook does not say how to remove packs")
	}
	slug := db.QueryAdmin(t, `select slug from organizations where id = '`+a.org.String()+`'`)
	statements = "begin;\nalter table packs disable trigger" + strings.Replace(statements, "'example'", "'"+slug+"'", 1)
	old := strings.Replace(insertPack, "$2, now()", "$2, now() - interval '2 years'", 1)
	for _, x := range []tenant{a, b} {
		if err := execIn(t, db, x, old, uuid.NewV7(), x.org, x.user); err != nil {
			t.Fatal(err)
		}
	}
	count := func(x tenant) string {
		return db.QueryAdmin(t, `select count(*) || ' ' || count(*) filter (where created_at < now() - interval '1 year') from packs where org_id = '`+x.org.String()+`'`)
	}
	if got := count(a) + ", " + count(b); got != "2 1, 2 1" {
		t.Fatalf("packs and old packs: %s", got)
	}
	db.ExecAdmin(t, statements)
	if got := count(a) + ", " + count(b); got != "1 0, 2 1" {
		t.Errorf("packs and old packs: %s, want only the old one of the first organisation removed", got)
	}
	wantUnchangeable(t, db, a, "packs", []string{`delete from packs`})
}

func TestPackConstraints(t *testing.T) {
	db, a, _ := seedTenants(t)
	const values = `values ($1, $2, now(), $3, now() - interval '1 day', now(), 1, 1, 1, 0, false, sha256('key'), 'x', sha256('x'))`
	for name, tt := range map[string]struct{ old, new, code string }{
		"digest of something else": {`sha256('x')`, `sha256('y')`, "23514"},
		"empty file":               {`'x', sha256('x')`, `'', sha256('')`, "23514"},
		"file over the limit": {`'x', sha256('x')`,
			`convert_to(repeat('x', 67108865), 'UTF8'), sha256(convert_to(repeat('x', 67108865), 'UTF8'))`, "23514"},
		"largest file": {`'x', sha256('x')`,
			`convert_to(repeat('x', 67108864), 'UTF8'), sha256(convert_to(repeat('x', 67108864), 'UTF8'))`, ""},
		"period that ends before it starts": {`now() - interval '1 day', now()`, `now(), now() - interval '1 day'`, "23514"},
		"range that starts at 0":            {`1, 1, 1, 0`, `0, 1, 1, 0`, "23514"},
		"range beyond the head":             {`1, 1, 1, 0`, `1, 2, 1, 0`, "23514"},
		"head that does not exist":          {`1, 1, 1, 0`, `1, 1, 2, 0`, "23503"},
		"key fingerprint too short":         {`sha256('key')`, `'key'`, "23514"},
		"nobody made it":                    {`$3`, `nullif($3::uuid, $3::uuid)`, "23514"},
	} {
		sql := strings.Replace(insertPack, values, strings.Replace(values, tt.old, tt.new, 1), 1)
		err := execIn(t, db, a, sql, uuid.NewV7(), a.org, a.user)
		if tt.code == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
		wantSQLState(t, err, tt.code)
	}
}
