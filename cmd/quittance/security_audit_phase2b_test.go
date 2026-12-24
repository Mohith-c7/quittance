package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// Added by the security audit of phase 2, part B. Each test fails while the finding it describes exists.

// The two variables for the master key have nearly the same name. Whoever puts the key itself into the one for the file
// must not find it in the log: this version cannot replace a master key.
func TestAuditMasterKeyInTheFileVariableIsNotPrinted(t *testing.T) {
	key := testutil.MasterKey('m')
	code, stdout, stderr := runWith(t, map[string]string{
		config.DatabaseURLVar: "postgres://quittance_app@localhost:1/quittance", config.MasterKeyFileVar: key,
	}, "server")
	if code != exitFailure {
		t.Fatalf("code %d", code)
	}
	if strings.Contains(stdout+stderr, key) {
		t.Errorf("the output contains the master key: %s", stderr)
	}
}

// Whoever can write as the runtime role, but does not have the master key, puts a key of their own in the place of the
// ledger key. The commands and answers from which people take the fingerprint they trust must not vouch for it.
func TestAuditForeignLedgerKeyIsNotShownAsCurrent(t *testing.T) {
	a, admin := newOrgApp(t)
	org := uuid.MustParse(admin.do("GET", "/api/v1/session", nil).want(200, "").str("activeOrganization.id"))
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	foreign := evidence.FormatFingerprint(evidence.Fingerprint(public))
	at := a.clk.Now()
	event := func(seq uint64, prev evidence.Digest, kind evidence.KeyEventType) *evidence.Envelope {
		env, err := evidence.Sign(&evidence.KeyEvent{
			EntryHeader: evidence.EntryHeader{
				Ledger:     evidence.Position{OrgID: evidence.ID(org), Seq: seq, PrevEntryHash: prev},
				RecordedAt: evidence.At(at), Actor: evidence.SystemActor(),
			},
			Event: kind, Key: evidence.LedgerKey(public),
		}, private) // Never by the real ledger key.
		if err != nil {
			t.Fatal(err)
		}
		return env
	}
	if err := a.db.Store.TenantTx(context.Background(), org, func(ctx context.Context, tx store.Tx) error {
		head, err := ledger.ReadHead(ctx, tx, org)
		if err != nil {
			return err
		}
		seq := head.Seq + 1
		env := event(seq, head.Hash, evidence.KeyLedgerKeyRotated)
		hash := evidence.EntryHash(evidence.ID(org), seq, head.Hash, env.Digest())
		if _, err := tx.Exec(ctx, `insert into public.ledger_entries (org_id, seq, kind, recorded_at, entry_hash, envelope)
			values ($1, $2, 'key-event', $3, $4, $5)`, org, seq, at, hash[:], env.Bytes()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update public.signing_keys set encrypted_private_key = null, retired_at_seq = $2, retired_at = $3
			where org_id = $1 and retired_at_seq is null`, org, seq, at); err != nil {
			return err
		}
		fingerprint := evidence.Fingerprint(public)
		_, err = tx.Exec(ctx, `insert into public.signing_keys (id, org_id, public_key, fingerprint, encrypted_private_key, active_from_seq, created_at)
			values ($1, $2, $3, $4, $5, $6, $7)`, uuid.NewV7(), org, []byte(public), fingerprint[:], make([]byte, 70), seq+1, at)
		return err
	}); err != nil {
		t.Logf("the database refused the foreign key: %v", err)
		return
	}

	code, stdout, stderr := runWith(t, map[string]string{config.DatabaseURLVar: a.db.RuntimeURL}, "key", "first")
	if code == 0 && strings.Contains(stdout, foreign) {
		t.Errorf("quittance key vouches for a key that the ledger key never signed (stderr %q):\n%s", stderr, stdout)
	}
	if keys := admin.do("GET", "/api/v1/ledger/keys", nil); keys.status == 200 && keys.items()[0]["fingerprint"] == foreign {
		t.Errorf("the API shows it as the current key: %s", keys.raw)
	}

	// What it is good for: another history of the organisation, which verifies with the fingerprint just printed.
	genesis := event(1, evidence.Digest{}, evidence.KeyGenesis)
	checkpoint, err := evidence.Sign(&evidence.Checkpoint{
		HeadHash: evidence.EntryHash(evidence.ID(org), 1, evidence.Digest{}, genesis.Digest()), OrgID: evidence.ID(org), Seq: 1, IssuedAt: evidence.At(at),
	}, private)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := evidence.BuildPack(evidence.PackSource{OrgID: evidence.ID(org), FromSeq: 1, ToSeq: 1, Ledger: []*evidence.Envelope{genesis}, Checkpoint: checkpoint})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := pack.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	trusted := evidence.Fingerprint(public)
	result, err := verifier.Verify(encoded, verifier.Options{TrustedKey: &trusted})
	t.Logf("forged pack with the printed fingerprint: status %v, err %v", result.Status, err)
}

// The server starts with an old schema and says that it becomes ready once the migrations have been applied. The check of
// the master key and the ledgers of older organisations must not be lost on that way.
func TestAuditServerStartedBeforeTheLedgerMigrationBecomesUsable(t *testing.T) {
	a, _ := newOrgApp(t)
	// The database as the version before left it.
	a.db.ExecAdmin(t, `
		drop function organizations_with_jobs(uuid, timestamptz);
		drop table case_entries, findings, cases, observations, jobs, runs, hostnames, ownership_proofs, domains, vantage_enrolment_tokens, vantages;
		drop table packs, policies, ledger_checkpoints, signing_keys, ledger_entries;
		drop function check_run_change(), check_ledger_entry(), check_signing_key_change();
		delete from schema_migrations where version >= 4`)
	s := startServer(t, a.db.RuntimeURL)
	if code, body := get(t, s.url+"/readyz"); code != http.StatusServiceUnavailable {
		t.Fatalf("readyz before the migration = %d %s", code, body)
	}
	if err := store.Migrate(context.Background(), a.db.OwnerURL, clock.Real{}, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	if code, body := get(t, s.url+"/readyz"); code != http.StatusOK {
		t.Logf("readyz after the migration = %d %s", code, body)
		return // Not claiming to be ready is an answer too.
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from ledger_entries`); got == "0" {
		admin := a.signIn(adminEmail, adminPassword)
		t.Errorf("the server is ready, but the organisation has no ledger: GET policy = %d, POST checkpoint = %d",
			admin.do("GET", "/api/v1/policy", nil).status, admin.do("POST", "/api/v1/ledger/checkpoints", nil).status)
	}
}
