package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

const (
	readyBody    = `{"status":"ready","checks":{"database":"ok","migrations":"ok","role":"ok"}}`
	outdatedBody = `{"status":"not_ready","checks":{"database":"ok","migrations":"failed","role":"not_checked"}}`
)

// notOfVantages selects the entries of ledgers without a rotation that are not about the vantage point inside the server,
// which a server records when it gets to it.
const notOfVantages = `(kind <> 'key-event' or seq = 1)`

// An older organisation has no ledger and a newer one has. A start with the wrong master key must not start the missing
// ledger under it: nothing could remove that, and neither key would then open both.
func TestWrongMasterKeyWritesNothing(t *testing.T) {
	a, operator := newOrgApp(t)
	operator.addOrganization("second")
	a.db.ExecAdmin(t, `
		update organizations set created_at = '2020-01-01' where slug = 'first';
		alter table ledger_entries disable trigger all; alter table signing_keys disable trigger all;
		delete from policies where org_id = (select id from organizations where slug = 'first');
		delete from ledger_entries where org_id = (select id from organizations where slug = 'first');
		delete from signing_keys where org_id = (select id from organizations where slug = 'first');
		alter table ledger_entries enable trigger all; alter table signing_keys enable trigger all`)
	state := func() string {
		return a.db.QueryAdmin(t, `
			select concat_ws(' ', (select count(*) from ledger_entries where `+notOfVantages+`), (select count(*) from signing_keys), (select count(*) from policies))`)
	}
	env := map[string]string{config.DatabaseURLVar: a.db.RuntimeURL, config.MasterKeyVar: testutil.MasterKey('w'), config.ListenAddrVar: "127.0.0.1:0"}
	code, _, stderr := runWith(t, env, "server")
	if code != exitFailure || !strings.Contains(stderr, `refusing to start: ledger of organisation "second": this is not the master key`) {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
	if got := state(); got != "2 1 1" {
		t.Errorf("entries, keys, policies after a start with the wrong key = %s, want 2 1 1", got)
	}
	s := startServer(t, a.db.RuntimeURL)
	wantReadiness(t, s, 200, readyBody)
	if got := state(); got != "4 2 2" {
		t.Errorf("entries, keys, policies after a start with the right key = %s, want 4 2 2", got)
	}
}

// The API waits for the ledgers even if nobody asks for /readyz after the migration.
func TestRequestAfterALateMigrationFindsALedger(t *testing.T) {
	a, _ := newOrgApp(t)
	a.db.ExecAdmin(t, `
		drop function organizations_with_jobs(uuid, timestamptz);
		drop table case_entries, findings, cases, observations, jobs, runs, hostnames, ownership_proofs, domains, vantage_enrolment_tokens, vantages;
		drop table packs, policies, ledger_checkpoints, signing_keys, ledger_entries;
		drop function check_run_change(), check_ledger_entry(), check_signing_key_change();
		delete from schema_migrations where version >= 4`)
	s := startServer(t, a.db.RuntimeURL)
	if status, body := get(t, s.url+"/api/v1/policy"); status != http.StatusServiceUnavailable || !strings.Contains(body, `"code":"not_ready"`) {
		t.Errorf("before the migration = %d %s", status, body)
	}
	if status, body := get(t, s.url+"/api/v1/meta"); status != 200 {
		t.Errorf("version before the migration = %d %s", status, body)
	}
	if err := store.Migrate(context.Background(), a.db.OwnerURL, clock.Real{}, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if status, body := get(t, s.url+"/api/v1/policy"); status != http.StatusUnauthorized {
		t.Errorf("after the migration = %d %s", status, body)
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from ledger_entries where `+notOfVantages); got != "2" {
		t.Errorf("%s entries, want 2", got)
	}
	wantReadiness(t, s, 200, readyBody)
	if err := s.stop(); err != nil {
		t.Error(err)
	}
}

// The check of the master key is put off with the migrations, not left out.
func TestWrongMasterKeyIsFoundAfterALateMigration(t *testing.T) {
	a, _ := newOrgApp(t)
	a.db.Exec(t, `create table keep as table schema_migrations; delete from schema_migrations where version >= 5`)
	s := startServerWith(t, map[string]string{config.DatabaseURLVar: a.db.RuntimeURL, config.MasterKeyVar: testutil.MasterKey('w')})
	wantReadiness(t, s, 503, outdatedBody)
	a.db.Exec(t, `truncate schema_migrations; insert into schema_migrations table keep; drop table keep`)
	wantReadiness(t, s, 503, outdatedBody)
	if err := s.stop(); !errors.Is(err, secrets.ErrWrongKey) || !strings.Contains(err.Error(), `ledger of organisation "first": this is not the master key`) {
		t.Errorf("err = %v", err)
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from signing_keys`); got != "1" {
		t.Errorf("%s keys", got)
	}
}

// The ledgers have their own limit. What they take is not missing for the steps that follow.
func TestLedgerCheckMayOutlastTheOtherSteps(t *testing.T) {
	a, admin := newOrgApp(t)
	org, l := admin.orgID(), a.ledgerOf('m')
	a.db.ExecAdmin(t, `
		alter table ledger_entries disable trigger all; alter table signing_keys disable trigger all;
		delete from policies; delete from ledger_entries; delete from signing_keys;
		alter table ledger_entries enable trigger all; alter table signing_keys enable trigger all`)
	limits := startLimits{database: 4 * time.Second, ledgers: time.Minute}
	// While somebody else holds the lock of the ledger, the server cannot start the missing one.
	locked, released := make(chan struct{}), make(chan error, 1)
	go func() {
		released <- a.db.Store.TenantTx(context.Background(), org, func(ctx context.Context, tx store.Tx) error {
			defer close(locked)
			if _, err := l.Lock(ctx, tx, org); err != nil {
				return err
			}
			locked <- struct{}{}
			time.Sleep(limits.database + time.Second)
			return nil
		})
	}()
	<-locked
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	s := startCommand(t, 30*time.Second, func(ctx context.Context, stdout io.Writer) error {
		cfg := config.Server{ListenAddr: "127.0.0.1:0", DatabaseURL: config.Secret(a.db.RuntimeURL), MasterKey: master, Checks: noResolver}
		return runServerWithin(ctx, limits, cfg, newLogger(stdout, slog.LevelInfo), false, realSurroundings)
	})
	if took := time.Since(began); took < limits.database {
		t.Errorf("the server started after %s, so the test did not hold it up", took)
	}
	if err := <-released; err != nil {
		t.Fatal(err)
	}
	wantReadiness(t, s, 200, readyBody)
}

// The request that starts the preparation may give up before it is done. The preparation goes on and runs only once.
func TestPreparationOutlivesTheRequest(t *testing.T) {
	release, runs := make(chan struct{}), 0
	p := &preparation{stop: func() { t.Error("stopped") }, run: func() error { runs++; <-release; return nil }}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 3 {
		if err := p.ensure(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	}
	close(release)
	for range 2 {
		if err := p.ensure(context.Background()); err != nil {
			t.Error(err)
		}
	}
	if runs != 1 {
		t.Errorf("%d runs", runs)
	}
	// A failure that can pass is tried again and does not end the server.
	fail := errors.New("connection lost")
	p = &preparation{stop: func() { t.Error("stopped") }, run: func() error { return fail }}
	if err := p.ensure(context.Background()); !errors.Is(err, fail) || p.fatalError() != nil {
		t.Errorf("err = %v, fatal = %v", err, p.fatalError())
	}
	fail = nil
	if err := p.ensure(context.Background()); err != nil {
		t.Error(err)
	}
}
