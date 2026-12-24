package ledger

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

func TestMain(m *testing.M) { testutil.Main(m) }

var start = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

type env struct {
	*Ledger
	t    *testing.T
	db   *testutil.DB
	clk  *clock.Fake
	logs *bytes.Buffer
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, db: testutil.NewDB(t), clk: clock.NewFake(start), logs: &bytes.Buffer{}}
	e.Ledger = New(e.clk, masterKey(t, 'm'), slog.New(slog.NewTextHandler(e.logs, nil)))
	return e
}

func masterKey(t *testing.T, fill byte) *secrets.MasterKey {
	t.Helper()
	k, err := secrets.ParseMasterKey(testutil.MasterKey(fill))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// write runs fn as a transaction that holds the lock.
func (e *env) write(org uuid.UUID, fn func(context.Context, store.Tx, *Writer) error) error {
	return e.db.Store.TenantTx(testContext(e.t), org, func(ctx context.Context, tx store.Tx) error {
		w, err := e.Lock(ctx, tx, org)
		if err != nil {
			return err
		}
		return fn(ctx, tx, w)
	})
}

func (e *env) read(org uuid.UUID, fn func(context.Context, store.Tx) error) {
	e.t.Helper()
	if err := e.db.Store.TenantTx(testContext(e.t), org, fn); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

// emptyOrg creates an organisation without a ledger, newOrg one with a genesis entry and a policy.
func (e *env) emptyOrg() uuid.UUID {
	e.t.Helper()
	org := uuid.NewV7()
	e.must(e.db.Store.TenantTx(testContext(e.t), org, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `insert into organizations (id, slug, name, created_at) values ($1, $2, 'Org', now())`, org, "o"+org.String()[24:])
		return err
	}))
	return org
}

func (e *env) newOrg() uuid.UUID {
	e.t.Helper()
	org := e.emptyOrg()
	e.must(e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
		if _, err := w.Genesis(ctx, evidence.SystemActor()); err != nil {
			return err
		}
		_, err := w.Append(ctx, evidence.SystemActor(), policyOf(3))
		return err
	}))
	return org
}

func policyOf(k int) Build {
	return func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
		return &evidence.PolicyEvent{EntryHeader: h, Event: evidence.PolicySet, Policy: evidence.Policy{
			QuorumM: 2, QuorumN: 3, ClosureK: k, VerificationWindowSeconds: 1, RecheckIntervalSeconds: 1, ProofValiditySeconds: 1,
		}}, nil
	}
}

func (e *env) append(org uuid.UUID, build Build) (entry Entry, err error) {
	err = e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
		entry, err = w.Append(ctx, evidence.SystemActor(), build)
		return err
	})
	return entry, err
}

func (e *env) keys(org uuid.UUID) (keys []Key) {
	e.t.Helper()
	e.read(org, func(ctx context.Context, tx store.Tx) (err error) {
		keys, err = ListKeys(ctx, tx, org, httpx.SeqPage{Limit: 1000})
		return err
	})
	return keys
}

func (e *env) rotate(org uuid.UUID) {
	e.t.Helper()
	current := e.keys(org)[0].Fingerprint()
	e.must(e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
		_, err := w.Rotate(ctx, evidence.SystemActor(), current)
		return err
	}))
}

// verify builds a pack of the whole ledger from the database and checks it with the offline verifier, trusting the
// first key. It returns the entries.
func (e *env) verify(org uuid.UUID) []Entry {
	e.t.Helper()
	var entries []Entry
	var checkpoint Checkpoint
	e.must(e.write(org, func(ctx context.Context, tx store.Tx, w *Writer) error {
		var err error
		if checkpoint, _, err = w.Checkpoint(ctx); err != nil {
			return err
		}
		return ReadRange(ctx, tx, org, 1, w.Head().Seq, func(entry Entry) error {
			entries = append(entries, entry)
			return nil
		})
	}))
	src := evidence.PackSource{OrgID: evidence.ID(org), FromSeq: 1, ToSeq: uint64(len(entries)), Checkpoint: checkpoint.Envelope}
	for _, entry := range entries {
		src.Ledger = append(src.Ledger, entry.Envelope)
	}
	pack, err := evidence.BuildPack(src)
	e.must(err)
	encoded, err := pack.Marshal()
	e.must(err)
	keys := e.keys(org)
	trusted := keys[len(keys)-1].Fingerprint()
	result, err := verifier.Verify(encoded, verifier.Options{TrustedKey: &trusted})
	if err != nil {
		e.t.Fatalf("the ledger from the database does not verify: %v", err)
	}
	if result.Status != verifier.Verified || result.HeadSeq != uint64(len(entries)) || len(result.Lineage) != len(keys) {
		e.t.Fatalf("result = %+v", result)
	}
	return entries
}

func TestConcurrentWritersKeepOneChainPerOrganisation(t *testing.T) {
	const orgs, writers, rounds = 3, 8, 6
	e := newEnv(t)
	errUndo := errors.New("undo")
	var ids []uuid.UUID
	for range orgs {
		ids = append(ids, e.newOrg())
	}
	var wg sync.WaitGroup
	for _, org := range ids {
		for i := range writers {
			wg.Go(func() {
				for round := range rounds {
					undo := (i+round)%4 == 0
					err := e.write(org, func(ctx context.Context, tx store.Tx, w *Writer) error {
						// Something that must exist exactly when the entry does.
						if _, err := tx.Exec(ctx, `
							insert into audit_events (id, org_id, occurred_at, action, details) values ($1, $2, now(), 'test.event', '{}')`,
							uuid.NewV7(), org); err != nil {
							return err
						}
						if i == 1 {
							key, err := w.activeKey(ctx)
							if err != nil {
								return err
							}
							if _, err := w.Rotate(ctx, evidence.SystemActor(), evidence.Fingerprint(key.public())); err != nil {
								return err
							}
						} else if _, err := w.Append(ctx, evidence.SystemActor(), policyOf(round+1)); err != nil {
							return err
						}
						if undo {
							return errUndo
						}
						return nil
					})
					if undo != errors.Is(err, errUndo) || (!undo && err != nil) {
						t.Errorf("writer %d, round %d: %v", i, round, err)
					}
				}
			})
		}
	}
	wg.Wait()
	written := 0
	for i := range writers {
		for round := range rounds {
			if (i+round)%4 != 0 {
				written++
			}
		}
	}
	for _, org := range ids {
		if got := len(e.verify(org)); got != 2+written { // verify also requires that no number is missing.
			t.Errorf("%s has %d entries, want %d", org, got, 2+written)
		}
		if got := e.db.QueryAdmin(t, `select count(*)::text from audit_events where org_id = $1`, org); got != fmt.Sprint(written) {
			t.Errorf("%s changes for %d entries", got, written)
		}
		if got := e.db.QueryAdmin(t, `
			select count(*) || ' ' || count(encrypted_private_key) from signing_keys where org_id = $1`, org); !strings.HasSuffix(got, " 1") {
			t.Errorf("keys, private keys = %s, want one private key", got)
		}
	}
}

func TestFailedTransactionLeavesNothing(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	stop := errors.New("illegal transition")
	_, err := e.append(org, func(context.Context, evidence.EntryHeader) (evidence.LedgerPredicate, error) { return nil, stop })
	if !errors.Is(err, stop) {
		t.Errorf("err = %v", err)
	}
	// Content that the verifier would not accept is not signed.
	if _, err := e.append(org, policyOf(0)); err == nil {
		t.Error("an invalid policy was recorded")
	}
	// Cancelled in the middle of the transaction.
	ctx, cancel := context.WithCancel(testContext(t))
	err = e.db.Store.TenantTx(ctx, org, func(ctx context.Context, tx store.Tx) error {
		w, err := e.Lock(ctx, tx, org)
		if err != nil {
			return err
		}
		if _, err := w.Append(ctx, evidence.SystemActor(), policyOf(1)); err != nil {
			return err
		}
		cancel()
		_, err = w.Append(ctx, evidence.SystemActor(), policyOf(2))
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context canceled", err)
	}
	// Cancelled while it waits for the lock.
	e.must(e.write(org, func(context.Context, store.Tx, *Writer) error {
		waiting, cancel := context.WithTimeout(testContext(t), 200*time.Millisecond)
		defer cancel()
		err := e.db.Store.TenantTx(waiting, org, func(ctx context.Context, tx store.Tx) error {
			_, err := e.Lock(ctx, tx, org)
			return err
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want deadline exceeded", err)
		}
		return nil
	}))
	if entry, err := e.append(org, policyOf(1)); err != nil || entry.Seq != 3 {
		t.Errorf("next entry = %d, %v, want 3", entry.Seq, err)
	}
	e.verify(org)
}

func TestLockOrder(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	try := func(sql string) error {
		return e.db.Store.TenantTx(testContext(t), org, func(ctx context.Context, tx store.Tx) error {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
			_, err := e.Lock(ctx, tx, org)
			return err
		})
	}
	for _, sql := range []string{
		`select from policies for update`, // Nothing to lock yet, so it does no harm.
		`select count(*) from signing_keys`,
		`select pg_advisory_xact_lock(1)`,
	} {
		if err := try(sql); err != nil {
			t.Errorf("after %s: %v", sql, err)
		}
	}
	for _, sql := range []string{
		`insert into audit_events (id, org_id, occurred_at, action, details) values (gen_random_uuid(), '` + org.String() + `', now(), 'test.event', '{}')`,
		`select from signing_keys for update`,
		`select from signing_keys for key share`,
	} {
		if err := try(sql); !errors.Is(err, ErrLockOrder) {
			t.Errorf("after %s: err = %v, want %v", sql, err, ErrLockOrder)
		}
	}
}

// Writers that lock the same rows in opposite orders would end in a deadlock without the lock of the ledger. This
// shows that the rule is enough, whatever later packages do with their rows.
func TestWritersDoNotDeadlock(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	e.db.Exec(t, `
		create table items (id int primary key, n int not null);
		insert into items values (1, 0), (2, 0);
		grant select, update on items to quittance_runtime`)
	touch := func(ctx context.Context, tx store.Tx, id int) error {
		_, err := tx.Exec(ctx, `update items set n = n + 1 where id = $1`, id)
		return err
	}
	const writers, rounds = 8, 10
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			first, second := 1+i%2, 2-i%2
			for range rounds {
				if err := e.write(org, func(ctx context.Context, tx store.Tx, w *Writer) error {
					if err := touch(ctx, tx, first); err != nil {
						return err
					}
					if _, err := w.Append(ctx, evidence.SystemActor(), policyOf(1)); err != nil {
						return err
					}
					if err := touch(ctx, tx, second); err != nil {
						return err
					}
					_, err := w.Append(ctx, evidence.SystemActor(), policyOf(2))
					return err
				}); err != nil {
					t.Errorf("writer %d: %v", i, err)
				}
			}
		})
	}
	wg.Wait()
	if got := e.db.QueryAdmin(t, `select string_agg(n::text, ' ') from items`); got != "80 80" {
		t.Errorf("items = %s", got)
	}
	if got := len(e.verify(org)); got != 2+2*writers*rounds {
		t.Errorf("%d entries", got)
	}
}

func TestRecordedTimeNeverDecreases(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	last := start
	for _, at := range []time.Time{
		start.Add(time.Hour + 1500*time.Nanosecond), start.Add(-48 * time.Hour), start.Add(time.Hour), start.Add(2 * time.Hour),
	} {
		e.clk.Set(at)
		entry, err := e.append(org, policyOf(1))
		e.must(err)
		want := at.Truncate(time.Microsecond)
		if want.Before(last) {
			want = last
		}
		if signed := entry.Predicate.Header().RecordedAt.Time(); !entry.RecordedAt.Equal(want) || !signed.Equal(want) {
			t.Errorf("clock %s: recorded at %s, signed %s, want %s", at, entry.RecordedAt, signed, want)
		}
		last = entry.RecordedAt
	}
	if n := strings.Count(e.logs.String(), "the clock of this machine is behind"); n != 1 {
		t.Errorf("%d warnings about the clock, want 1:\n%s", n, e.logs)
	}
	// A checkpoint is not older than the entry that it is about.
	e.clk.Set(start)
	e.must(e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
		c, _, err := w.Checkpoint(ctx)
		if err == nil && !c.IssuedAt.Equal(last) {
			t.Errorf("checkpoint issued at %s, want %s", c.IssuedAt, last)
		}
		return err
	}))
	e.verify(org)
}

func TestRotationErasesTheOutgoingKey(t *testing.T) {
	e := newEnv(t)
	org, other := e.newOrg(), e.newOrg()
	first := e.keys(org)[0]
	e.rotate(org)
	keys := e.keys(org)
	if len(keys) != 2 || keys[0].ActiveFromSeq != 4 || keys[0].RetiredAtSeq != 0 || keys[0].RetiredAt != nil {
		t.Fatalf("keys = %+v", keys)
	}
	if old := keys[1]; !old.Public.Equal(first.Public) || old.ActiveFromSeq != 1 || old.RetiredAtSeq != 3 || old.RetiredAt == nil {
		t.Errorf("outgoing key = %+v", old)
	}
	if got := e.db.QueryAdmin(t, `
		select string_agg((encrypted_private_key is null)::text, ' ' order by active_from_seq) from signing_keys where org_id = $1`, org); got != "true false" {
		t.Errorf("private keys erased = %s", got)
	}
	// Directly after the rotation the checkpoint has to be by the incoming key; verify checks that.
	if got := len(e.verify(org)); got != 3 {
		t.Errorf("%d entries", got)
	}
	_, err := e.append(org, policyOf(2))
	e.must(err)
	e.rotate(org)
	e.verify(org)

	// A second rotation of the same key, such as a repeated request, does nothing.
	err = e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
		_, err := w.Rotate(ctx, evidence.SystemActor(), first.Fingerprint())
		return err
	})
	if !errors.Is(err, ErrKeyChanged) || len(e.keys(org)) != 3 {
		t.Errorf("err = %v, %d keys", err, len(e.keys(org)))
	}
	if len(e.keys(other)) != 1 {
		t.Error("another organisation has got a key")
	}
	e.verify(other)
}

func TestRotationThatFailsInTheMiddle(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	before := e.db.QueryAdmin(t, `select string_agg(signing_keys::text, ',') from signing_keys`)
	e.db.Exec(t, `
		create function fail() returns trigger language plpgsql as $$ begin raise exception 'injected failure'; end $$;
		grant execute on function fail() to quittance_runtime`)
	for _, at := range []string{
		"before insert on ledger_entries", // Nothing has been stored.
		"after update on signing_keys",    // The outgoing key is erased, and there is no other yet.
		"after insert on signing_keys",    // Everything is there but not committed.
	} {
		table := at[strings.LastIndex(at, " ")+1:]
		e.db.Exec(t, `create trigger fail `+at+` for each row execute function fail()`)
		err := e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
			key, err := w.activeKey(ctx)
			if err != nil {
				return err
			}
			_, err = w.Rotate(ctx, evidence.SystemActor(), evidence.Fingerprint(key.public()))
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "injected failure") {
			t.Errorf("%s: err = %v", at, err)
		}
		e.db.Exec(t, `drop trigger fail on `+table)
		if after := e.db.QueryAdmin(t, `select string_agg(signing_keys::text, ',') from signing_keys`); after != before {
			t.Errorf("%s: the keys changed from\n%s to\n%s", at, before, after)
		}
	}
	if entry, err := e.append(org, policyOf(1)); err != nil || entry.Seq != 3 {
		t.Errorf("entry %d, %v: the old key should still sign", entry.Seq, err)
	}
	e.rotate(org)
	e.verify(org)
}

func TestKeysThatCannotBeUsed(t *testing.T) {
	e := newEnv(t)
	org, other := e.newOrg(), e.newOrg()
	check := func(l *Ledger) error {
		return e.db.Store.TenantTx(testContext(t), org, func(ctx context.Context, tx store.Tx) error {
			if exists, err := l.CheckKey(ctx, tx, org); err != nil || !exists {
				return errors.Join(err, fmt.Errorf("exists = %v", exists))
			}
			return nil
		})
	}
	if err := check(e.Ledger); err != nil {
		t.Error(err)
	}
	wrong := New(e.clk, masterKey(t, 'w'), slog.New(slog.DiscardHandler))
	if err := check(wrong); !errors.Is(err, secrets.ErrWrongKey) {
		t.Errorf("err = %v, want %v", err, secrets.ErrWrongKey)
	}
	if err := appendWith(e, wrong, org); !errors.Is(err, secrets.ErrWrongKey) {
		t.Errorf("append with the wrong master key: %v", err)
	}

	// Somebody who can write to the database, but does not have the master key, exchanges the keys.
	e.db.ExecAdmin(t, `
		alter table signing_keys disable trigger only_retire;
		update signing_keys a set encrypted_private_key = b.encrypted_private_key from signing_keys b
		where a.org_id = '`+org.String()+`' and b.org_id = '`+other.String()+`'`)
	if err := check(e.Ledger); !errors.Is(err, secrets.ErrDecrypt) {
		t.Errorf("ciphertext of another organisation: %v", err)
	}
	if _, err := e.append(org, policyOf(1)); !errors.Is(err, secrets.ErrDecrypt) {
		t.Errorf("append with it: %v", err)
	}

	empty := e.emptyOrg()
	e.read(empty, func(ctx context.Context, tx store.Tx) error {
		if exists, err := e.CheckKey(ctx, tx, empty); err != nil || exists {
			t.Errorf("an organisation without a ledger: %v, %v", exists, err)
		}
		return nil
	})
	if _, err := e.append(empty, policyOf(1)); !errors.Is(err, ErrNoLedger) {
		t.Errorf("append without a genesis entry: %v", err)
	}
}

// appendWith appends with another ledger service to the database of e.
func appendWith(e *env, l *Ledger, org uuid.UUID) error {
	return e.db.Store.TenantTx(testContext(e.t), org, func(ctx context.Context, tx store.Tx) error {
		w, err := l.Lock(ctx, tx, org)
		if err != nil {
			return err
		}
		_, err = w.Append(ctx, evidence.SystemActor(), policyOf(1))
		return err
	})
}

func TestAppendDecidesPositionAndKeys(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	entry, err := e.append(org, func(ctx context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
		h.Ledger.Seq, h.Actor.ID, h.RecordedAt = 77, "somebody else", evidence.At(start.Add(-time.Hour))
		return policyOf(1)(ctx, h)
	})
	e.must(err)
	if h := entry.Predicate.Header(); h.Ledger.Seq != 3 || h.Actor.ID != "system" || !h.RecordedAt.Time().Equal(start) {
		t.Errorf("header = %+v", h)
	}
	for _, event := range []evidence.KeyEventType{evidence.KeyGenesis, evidence.KeyLedgerKeyRotated} {
		key, err := newSigner()
		e.must(err)
		if _, err := e.append(org, keyEvent(event, key)); err == nil {
			t.Errorf("%s was appended like any other entry", event)
		}
	}
	if err := e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
		_, err := w.Genesis(ctx, evidence.SystemActor())
		return err
	}); err == nil {
		t.Error("a ledger started twice")
	}
	e.verify(org)
}

func TestEntriesOfEveryKind(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	vantage, err := newSigner()
	e.must(err)
	vantageID, caseID := evidence.ID(uuid.NewV7()), evidence.ID(uuid.NewV7())
	const host = "db.example.com"
	digest := evidence.DigestOf([]byte("x"))
	enrolment := evidence.VantageKey(vantage.public(), vantageID, evidence.BuiltIn)
	for _, tt := range []struct {
		kind    Kind
		event   string
		summary string
		build   func(h evidence.EntryHeader) evidence.LedgerPredicate
	}{
		{KindKeyEvent, "vantage_enrolled", "enrolled with key ed25519:", func(h evidence.EntryHeader) evidence.LedgerPredicate {
			return &evidence.KeyEvent{EntryHeader: h, Event: evidence.KeyVantageEnrolled, Key: enrolment}
		}},
		{KindOwnershipProof, "issued", "Ownership proof of example.com: issued", func(h evidence.EntryHeader) evidence.LedgerPredicate {
			return &evidence.OwnershipProof{EntryHeader: h, Event: evidence.OwnershipIssued, Domain: "example.com", Method: "dns_txt", ChallengeDigest: digest}
		}},
		{KindCaseEvent, "created", host + ": created; now new", func(h evidence.EntryHeader) evidence.LedgerPredicate {
			return &evidence.CaseEvent{EntryHeader: h, Hostname: host, CaseID: caseID, Fingerprint: digest, Event: evidence.CaseCreated,
				To: evidence.StateNew, Source: "manual", Severity: evidence.SeverityHigh,
				Recipe: &evidence.Recipe{ID: "tcp.port_open", Version: 1}, Params: []byte(`{"port":5432}`)}
		}},
		{KindActionEvent, "proposed", "on " + host + ": proposed", func(h evidence.EntryHeader) evidence.LedgerPredicate {
			return &evidence.ActionEvent{EntryHeader: h, Hostname: host, ActionID: vantageID, CaseID: caseID, Event: evidence.ActionProposed,
				IntentDigest: digest, Connector: evidence.Connector{ID: caseID, Type: "webhook", ConfigVersion: 1}}
		}},
		{KindKeyEvent, "vantage_revoked", "revoked", func(h evidence.EntryHeader) evidence.LedgerPredicate {
			return &evidence.KeyEvent{EntryHeader: h, Event: evidence.KeyVantageRevoked, Key: enrolment}
		}},
	} {
		entry, err := e.append(org, func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
			return tt.build(h), nil
		})
		e.must(err)
		event, summary := Describe(entry.Predicate)
		if entry.Kind != tt.kind || event != tt.event || !strings.Contains(summary, tt.summary) {
			t.Errorf("%s %s: %q", entry.Kind, event, summary)
		}
	}
	entries := e.verify(org)
	counts := map[Kind]int{KindKeyEvent: 3, KindPolicyEvent: 1, KindOwnershipProof: 1, KindCaseEvent: 1, KindActionEvent: 1}
	for _, kind := range kinds {
		e.read(org, func(ctx context.Context, tx store.Tx) error {
			list, err := List(ctx, tx, org, Filter{Kind: kind}, httpx.SeqPage{Limit: 10})
			if len(list) != counts[kind] {
				t.Errorf("%s: %d entries, want %d", kind, len(list), counts[kind])
			}
			return err
		})
	}
	if len(entries) != 7 {
		t.Errorf("%d entries", len(entries))
	}
}

// The bytes around the payload are not ours to tidy up: another form has another digest, which breaks the chain.
func TestEnvelopeBytesSurviveTheRoundTrip(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	var odd []byte
	e.must(e.write(org, func(ctx context.Context, tx store.Tx, w *Writer) error {
		key, err := w.activeKey(ctx)
		if err != nil {
			return err
		}
		h := evidence.EntryHeader{
			Ledger:     evidence.Position{OrgID: evidence.ID(org), Seq: 3, PrevEntryHash: w.head.Hash},
			RecordedAt: evidence.At(start), Actor: evidence.SystemActor(),
		}
		p, err := policyOf(1)(ctx, h)
		if err != nil {
			return err
		}
		env, err := evidence.Sign(p, key.private)
		if err != nil {
			return err
		}
		var wire struct{ Signatures []struct{ Sig string } }
		if err := json.Unmarshal(env.Bytes(), &wire); err != nil {
			return err
		}
		sig, err := base64.StdEncoding.DecodeString(wire.Signatures[0].Sig)
		if err != nil {
			return err
		}
		// Another order, white space, URL-safe base64 without padding, no keyid, and a member nobody knows.
		odd = fmt.Appendf(nil, " {\r\n\t\"signatures\" : [ {\"sig\":%q} ],\n\"x\":\"\\u00e9 é\",\"payload\":%q,   \"payloadType\":\"application/vnd.in-toto+json\"}\n\n",
			base64.RawURLEncoding.EncodeToString(sig), base64.RawURLEncoding.EncodeToString(env.Payload()))
		parsed, err := evidence.ParseEnvelope(odd)
		if err != nil {
			return err
		}
		return insertEntries(ctx, tx, org, []Entry{{
			Seq: 3, Kind: KindPolicyEvent, RecordedAt: start, Envelope: parsed,
			Hash: evidence.EntryHash(evidence.ID(org), 3, w.head.Hash, parsed.Digest()),
		}})
	}))
	e.read(org, func(ctx context.Context, tx store.Tx) error {
		entry, err := ReadEntry(ctx, tx, org, 3)
		if err == nil && !bytes.Equal(entry.Envelope.Bytes(), odd) {
			t.Errorf("read back\n%q\nwant\n%q", entry.Envelope.Bytes(), odd)
		}
		return err
	})
	_, err := e.append(org, policyOf(2)) // Continues from it.
	e.must(err)
	if entries := e.verify(org); !bytes.Equal(entries[2].Envelope.Bytes(), odd) {
		t.Error("the pack has other bytes")
	}
}

// Whoever controls the database can change a row, but the server does not pass the result on as evidence.
func TestChangedRowsAreNotPassedOn(t *testing.T) {
	e := newEnv(t)
	org, other := e.newOrg(), e.newOrg()
	for name, set := range map[string]string{
		"time":          `recorded_at = recorded_at + interval '1 hour'`,
		"kind":          `kind = 'case-event'`,
		"hash":          `entry_hash = sha256('x')`,
		"envelope":      `envelope = envelope || ' '::bytea`,
		"other entry":   `envelope = (select envelope from ledger_entries o where o.org_id = '` + other.String() + `' and o.seq = 2)`,
		"not evidence":  `envelope = '{}'`,
		"another place": `envelope = (select envelope from ledger_entries o where o.org_id = '` + org.String() + `' and o.seq = 1)`,
	} {
		e.db.ExecAdmin(t, `
			create table kept as select * from ledger_entries where org_id = '`+org.String()+`' and seq = 2;
			alter table ledger_entries disable trigger all;
			update ledger_entries set `+set+` where org_id = '`+org.String()+`' and seq = 2`)
		e.read(org, func(ctx context.Context, tx store.Tx) error {
			if _, err := ReadEntry(ctx, tx, org, 2); err == nil || errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("changed %s: err = %v", name, err)
			}
			if _, err := List(ctx, tx, org, Filter{}, httpx.SeqPage{Limit: 5}); err == nil {
				t.Errorf("changed %s: the list shows it", name)
			}
			return nil
		})
		e.db.ExecAdmin(t, `
			update ledger_entries l set recorded_at = k.recorded_at, kind = k.kind, entry_hash = k.entry_hash, envelope = k.envelope
			from kept k where l.org_id = k.org_id and l.seq = k.seq;
			alter table ledger_entries enable trigger all;
			drop table kept`)
	}
	e.verify(org)
}

// Only what the signed entries say decides which keys count, and only up to now.
func TestReadVantageKeys(t *testing.T) {
	e := newEnv(t)
	org, other := e.newOrg(), e.newOrg()
	a, b := evidence.ID(uuid.NewV7()), evidence.ID(uuid.NewV7())
	key := func(fill byte, id evidence.ID) evidence.Key {
		return evidence.VantageKey(bytes.Repeat([]byte{fill}, 32), id, evidence.Operator)
	}
	event := func(kind evidence.KeyEventType, k evidence.Key) {
		t.Helper()
		_, err := e.append(org, func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
			return &evidence.KeyEvent{EntryHeader: h, Event: kind, Key: k}, nil
		})
		e.must(err)
	}
	want := func(org uuid.UUID, want ...evidence.Key) {
		t.Helper()
		e.read(org, func(ctx context.Context, tx store.Tx) error {
			keys, err := ReadVantageKeys(ctx, tx, org)
			if err != nil {
				return err
			}
			if len(keys) != len(want) {
				t.Errorf("%d keys, want %d", len(keys), len(want))
			}
			for _, k := range want {
				if got := keys[k.VantageID]; got.Fingerprint != k.Fingerprint {
					t.Errorf("key of %s = %s", k.VantageID, got.Fingerprint)
				}
			}
			return nil
		})
	}
	want(org)
	event(evidence.KeyVantageEnrolled, key(1, a))
	event(evidence.KeyVantageEnrolled, key(2, b))
	e.rotate(org)
	want(org, key(1, a), key(2, b))
	event(evidence.KeyVantageRevoked, key(1, a))
	want(org, key(2, b))
	event(evidence.KeyVantageEnrolled, key(3, a))
	want(org, key(3, a), key(2, b))
	want(other)
	e.verify(org)
}

// The verifier rejects a ledger that breaks these rules, and an entry cannot be taken back. So none of them may be written,
// whoever asks for it.
func TestRulesForKeysOfVantagePoints(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	a, b := evidence.ID(uuid.NewV7()), evidence.ID(uuid.NewV7())
	key := func(fill byte, id evidence.ID) evidence.Key {
		return evidence.VantageKey(bytes.Repeat([]byte{fill}, 32), id, evidence.Operator)
	}
	ledgerKey := evidence.VantageKey(e.keys(org)[0].Public, b, evidence.Operator)
	const enrol, revoke = evidence.KeyVantageEnrolled, evidence.KeyVantageRevoked
	for _, step := range []struct {
		name  string
		event evidence.KeyEventType
		key   evidence.Key
		ok    bool
	}{
		{"revoke a key that nobody has", revoke, key(1, a), false},
		{"enrol", enrol, key(1, a), true},
		{"enrol again", enrol, key(1, a), false},
		{"second key beside the first", enrol, key(2, a), false},
		{"key of another vantage point", enrol, key(1, b), false},
		{"key of the ledger", enrol, ledgerKey, false},
		{"revoke for another vantage point", revoke, key(1, b), false},
		{"revoke another key", revoke, key(2, a), false},
		{"revoke", revoke, key(1, a), true},
		{"revoke again", revoke, key(1, a), false},
		{"enrol a revoked key again", enrol, key(1, a), false},
		{"enrol the revoked key of another", enrol, key(1, b), false},
		{"replace the key", enrol, key(2, a), true},
	} {
		_, err := e.append(org, func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
			return &evidence.KeyEvent{EntryHeader: h, Event: step.event, Key: step.key}, nil
		})
		if step.ok && err != nil || !step.ok && !errors.Is(err, ErrVantageKey) {
			t.Errorf("%s: err = %v, want success = %v", step.name, err, step.ok)
		}
	}
	e.verify(org)

	// Two servers that enrol the same key at the same time: the second one waits for the lock and then sees the first.
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := e.append(org, func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
				return &evidence.KeyEvent{EntryHeader: h, Event: enrol, Key: key(3, b)}, nil
			})
			errs <- err
		}()
	}
	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrVantageKey) {
		t.Errorf("errors = %v, %v", first, second)
	}
	e.verify(org)
}

func TestReadRange(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	for range 3 {
		_, err := e.append(org, policyOf(1))
		e.must(err)
	}
	seqs := func(from, to uint64) (got []uint64, err error) {
		err = e.db.Store.TenantTx(testContext(t), org, func(ctx context.Context, tx store.Tx) error {
			return ReadRange(ctx, tx, org, from, to, func(entry Entry) error {
				got = append(got, entry.Seq)
				return nil
			})
		})
		return got, err
	}
	if got, err := seqs(2, 4); err != nil || fmt.Sprint(got) != "[2 3 4]" {
		t.Errorf("2 to 4 = %v, %v", got, err)
	}
	for _, r := range [][2]uint64{{0, 2}, {3, 2}, {1, 1 << 63}} {
		if _, err := seqs(r[0], r[1]); err == nil || !strings.Contains(err.Error(), "not valid") {
			t.Errorf("%v: err = %v", r, err)
		}
	}
	if _, err := seqs(4, 6); err == nil || !strings.Contains(err.Error(), "ledger entry 6 is missing") {
		t.Errorf("err = %v", err)
	}
	e.db.ExecAdmin(t, `alter table ledger_entries disable trigger all; delete from ledger_entries where seq = 3`)
	if _, err := seqs(1, 5); err == nil || !strings.Contains(err.Error(), "ledger entry 3 is missing") {
		t.Errorf("err = %v", err)
	}
}

func TestReadEntries(t *testing.T) {
	e := newEnv(t)
	org, other := e.newOrg(), e.newOrg()
	for range 3 {
		_, err := e.append(org, policyOf(1))
		e.must(err)
	}
	read := func(org uuid.UUID, seqs ...uint64) (got []uint64, err error) {
		err = e.db.Store.TenantTx(testContext(t), org, func(ctx context.Context, tx store.Tx) error {
			return ReadEntries(ctx, tx, org, seqs, func(entry Entry) error {
				got = append(got, entry.Seq)
				return nil
			})
		})
		return got, err
	}
	for want, seqs := range map[string][]uint64{"[]": nil, "[2 4 5]": {5, 2, 4}, "[1]": {1}} {
		if got, err := read(org, seqs...); err != nil || fmt.Sprint(got) != want {
			t.Errorf("%v = %v, %v", seqs, got, err)
		}
	}
	if _, err := read(org, 2, 6); err == nil || !strings.Contains(err.Error(), "1 of 2 entries") {
		t.Errorf("an entry that does not exist: %v", err)
	}
	if _, err := read(other, 3); err == nil {
		t.Error("an entry of another organisation was read")
	}
	stop := errors.New("stop")
	e.read(org, func(ctx context.Context, tx store.Tx) error {
		n := 0
		if err := ReadEntries(ctx, tx, org, []uint64{1, 2, 3}, func(Entry) error { n++; return stop }); !errors.Is(err, stop) || n != 1 {
			t.Errorf("%d calls, %v", n, err)
		}
		return nil
	})
}

func TestReadPeriod(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg() // Entries 1 and 2 at the start.
	for _, wait := range []time.Duration{time.Hour, 0, 0, time.Hour} {
		e.clk.Advance(wait)
		_, err := e.append(org, policyOf(1))
		e.must(err)
	}
	empty := e.emptyOrg()
	at := func(hours float64) time.Time { return start.Add(time.Duration(hours * float64(time.Hour))) }
	for _, tt := range []struct {
		org         uuid.UUID
		from, to    float64
		first, last uint64
	}{
		{org, -1, 9, 1, 6}, {org, 0, 1, 1, 2}, {org, 1, 2, 3, 5}, {org, 2, 3, 6, 6}, {org, 0.5, 1.5, 3, 5}, {org, 0, 1.5, 1, 5},
		{org, -2, -1, 0, 0}, {org, -1, 0, 0, 0}, {org, 0.5, 1, 0, 0}, {org, 1.2, 1.3, 0, 0}, {org, 2.5, 9, 0, 0}, {empty, -1, 9, 0, 0},
	} {
		e.read(tt.org, func(ctx context.Context, tx store.Tx) error {
			first, last, err := ReadPeriod(ctx, tx, tt.org, at(tt.from), at(tt.to))
			if err != nil || first != tt.first || last != tt.last {
				t.Errorf("hours %v to %v: entries %d to %d, %v, want %d to %d", tt.from, tt.to, first, last, err, tt.first, tt.last)
			}
			return err
		})
	}
}

func TestCheckpointIsGivenOutAgainForAMinute(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	issue := func() (c Checkpoint, issued bool) {
		e.must(e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) (err error) {
			c, issued, err = w.Checkpoint(ctx)
			return err
		}))
		return c, issued
	}
	first, issued := issue()
	if !issued || first.Seq != 2 {
		t.Fatalf("first = %+v, %v", first, issued)
	}
	e.clk.Advance(59 * time.Second)
	if again, issued := issue(); issued || again.ID != first.ID || !bytes.Equal(again.Envelope.Bytes(), first.Envelope.Bytes()) || again.HeadHash != first.HeadHash {
		t.Errorf("again = %+v, %v", again, issued)
	}
	e.clk.Advance(time.Second)
	if later, issued := issue(); !issued || later.ID == first.ID {
		t.Errorf("after a minute: %+v, %v", later, issued)
	}
	_, err := e.append(org, policyOf(1))
	e.must(err)
	if next, issued := issue(); !issued || next.Seq != 3 {
		t.Errorf("after an entry: %+v, %v", next, issued)
	}
	e.rotate(org) // The checkpoint of a retired key is never given out for the new head.
	if next, issued := issue(); !issued || next.Seq != 4 || !next.Envelope.SignedBy(e.keys(org)[0].Public) {
		t.Errorf("after a rotation: %+v, %v", next, issued)
	}
	e.read(org, func(ctx context.Context, tx store.Tx) error {
		if _, err := ReadCheckpoint(ctx, tx, org, uuid.NewV7()); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("unknown checkpoint: %v", err)
		}
		return nil
	})
}

// A server that was taken over can write to the ledger only what continues it. It cannot sign, so the verifier would
// reject what it adds.
func TestTamperingWithTheRuntimeRole(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	for _, sql := range []string{
		`update ledger_entries set envelope = 'x'`, `delete from ledger_entries`, `truncate ledger_entries`,
		`delete from signing_keys`, `delete from ledger_checkpoints`, `update signing_keys set public_key = public_key`,
		`alter table ledger_entries disable trigger check_chain`,
	} {
		err := e.write(org, func(ctx context.Context, tx store.Tx, _ *Writer) error {
			_, err := tx.Exec(ctx, sql)
			return err
		})
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "42501" {
			t.Errorf("%s: err = %v, want insufficient privilege", sql, err)
		}
	}
	e.verify(org)
}

// Thousands of entries at once make the same chain as one after the other, and all of a held transaction has one time.
func TestEntriesTogether(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	const n = 2*entriesPerStatement + 7
	before := len(e.verify(org))
	e.must(e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
		held := w.Hold()
		if err := w.Together(ctx, func() error {
			for i := range n {
				e.clk.Advance(time.Second)
				if entry, err := w.Append(ctx, evidence.SystemActor(), policyOf(1+i%2)); err != nil || !entry.RecordedAt.Equal(held) {
					return fmt.Errorf("entry %d at %s, held at %s: %w", entry.Seq, entry.RecordedAt, held, err)
				}
			}
			return nil
		}); err != nil {
			return err
		}
		_, err := w.Append(ctx, evidence.SystemActor(), policyOf(2))
		return err
	}))
	if got := len(e.verify(org)); got != before+n+1 {
		t.Errorf("%d entries, want %d", got, before+n+1)
	}
}
