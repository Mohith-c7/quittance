package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Added by the independent QA review of phase 2, part B.

// The connection of a writer is cut, as when the server is killed or the network fails, after it has done all of a
// rotation but before the commit. The next writer must get the lock at once and continue with the old key.
func TestQAConnectionLostBeforeTheCommitOfARotation(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	first := e.keys(org)[0].Fingerprint()
	err := e.write(org, func(ctx context.Context, tx store.Tx, w *Writer) error {
		if _, err := w.Rotate(ctx, evidence.SystemActor(), first); err != nil {
			return err
		}
		if _, err := w.Append(ctx, evidence.SystemActor(), policyOf(1)); err != nil {
			return err
		}
		var pid int
		if err := tx.QueryRow(ctx, `select pg_backend_pid()`).Scan(&pid); err != nil {
			return err
		}
		e.db.ExecAdmin(t, fmt.Sprintf(`select pg_terminate_backend(%d, 10000)`, pid))
		return nil // The writer believes that everything went well.
	})
	if err == nil {
		t.Fatal("the lost commit was reported as a success")
	}
	if keys := e.keys(org); len(keys) != 1 || keys[0].Fingerprint() != first || keys[0].RetiredAtSeq != 0 {
		t.Errorf("keys = %+v", keys)
	}
	entry, err := e.append(org, policyOf(2))
	if err != nil || entry.Seq != 3 {
		t.Errorf("next entry = %d, %v, want 3", entry.Seq, err)
	}
	e.rotate(org)
	e.verify(org)
}

// The context ends between the last statement and the commit.
func TestQACancelledBeforeTheCommit(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	ctx, cancel := context.WithCancel(testContext(t))
	err := e.db.Store.TenantTx(ctx, org, func(ctx context.Context, tx store.Tx) error {
		w, err := e.Lock(ctx, tx, org)
		if err != nil {
			return err
		}
		if _, err := w.Append(ctx, evidence.SystemActor(), policyOf(1)); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if err == nil {
		t.Error("a transaction whose context had ended was reported as committed")
	}
	if got := len(e.verify(org)); got != 2 {
		t.Errorf("%d entries, want 2", got)
	}
}

// Several entries and rotations in one transaction, also a key that signs nothing but its own replacement.
func TestQASeveralRotationsInOneTransaction(t *testing.T) {
	e := newEnv(t)
	org := e.emptyOrg()
	e.must(e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
		if _, err := w.Genesis(ctx, evidence.SystemActor()); err != nil {
			return err
		}
		for range 3 {
			key, err := w.activeKey(ctx)
			if err != nil {
				return err
			}
			if _, err := w.Rotate(ctx, evidence.SystemActor(), evidence.Fingerprint(key.public())); err != nil {
				return err
			}
		}
		_, err := w.Append(ctx, evidence.SystemActor(), policyOf(1))
		return err
	}))
	if got := len(e.verify(org)); got != 5 {
		t.Errorf("%d entries", got)
	}
	if got := e.db.QueryAdmin(t, `
		select string_agg(active_from_seq || '-' || coalesce(retired_at_seq::text, '') || ':' || (encrypted_private_key is not null), ' ' order by active_from_seq)
		from signing_keys`); got != "1-2:false 3-3:false 4-4:false 5-:true" {
		t.Errorf("keys = %s", got)
	}
}

// Two organisations whose ids end alike share a lock. They must wait for each other and nothing else.
func TestQAOrganisationsThatShareALock(t *testing.T) {
	e := newEnv(t)
	var orgs []uuid.UUID
	for i := range 2 {
		id := uuid.NewV7()
		copy(id[12:], []byte{1, 2, 3, 4})
		e.must(e.db.Store.TenantTx(testContext(t), id, func(ctx context.Context, tx store.Tx) error {
			_, err := tx.Exec(ctx, `insert into organizations (id, slug, name, created_at) values ($1, $2, 'Org', now())`, id, fmt.Sprint("same-lock-", i))
			return err
		}))
		orgs = append(orgs, id)
	}
	if lockKey(orgs[0]) != lockKey(orgs[1]) {
		t.Fatal("the test organisations have different locks")
	}
	var wg sync.WaitGroup
	for _, org := range orgs {
		wg.Go(func() {
			if err := e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
				_, err := w.Genesis(ctx, evidence.SystemActor())
				return err
			}); err != nil {
				t.Error(err)
				return
			}
			var inner sync.WaitGroup
			for range 4 {
				inner.Go(func() {
					for k := range 5 {
						if _, err := e.append(org, policyOf(k+1)); err != nil {
							t.Error(err)
						}
					}
				})
			}
			inner.Wait()
		})
	}
	wg.Wait()
	for _, org := range orgs {
		if got := len(e.verify(org)); got != 21 {
			t.Errorf("%s has %d entries, want 21", org, got)
		}
	}
}

// An operator may have set a stricter default isolation level for the database. The lock is then taken with a snapshot
// from before it, so a writer that had to wait sees an old head. Whatever it does, it must not damage the chain.
func TestQAStricterDefaultIsolationKeepsTheChain(t *testing.T) {
	for _, level := range []string{"repeatable read", "serializable"} {
		t.Run(level, func(t *testing.T) {
			e := newEnv(t)
			org := e.newOrg()
			e.db.ExecAdmin(t, `do $$ begin execute format('alter database %I set default_transaction_isolation = %L', current_database(), '`+level+`'); end $$`)
			st, err := store.Open(testContext(t), e.db.RuntimeURL)
			e.must(err)
			defer st.Close()
			var failed atomic.Int64
			var sample atomic.Value
			var wg sync.WaitGroup
			const writers, rounds = 6, 5
			for range writers {
				wg.Go(func() {
					for range rounds {
						if err := st.TenantTx(testContext(t), org, func(ctx context.Context, tx store.Tx) error {
							w, err := e.Lock(ctx, tx, org)
							if err != nil {
								return err
							}
							_, err = w.Append(ctx, evidence.SystemActor(), policyOf(1))
							return err
						}); err != nil {
							failed.Add(1)
							sample.Store(err.Error())
						}
					}
				})
			}
			wg.Wait()
			if got, want := len(e.verify(org)), 2+writers*rounds-int(failed.Load()); got != want {
				t.Errorf("%d entries, want %d", got, want)
			}
			t.Logf("%d of %d writers failed, for example: %v", failed.Load(), writers*rounds, sample.Load())
		})
	}
}

// interposed runs a function once, right before the nth query for one row.
type interposed struct {
	store.Tx
	n  int
	fn func()
}

func (i *interposed) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if i.n--; i.n == 0 {
		i.fn()
	}
	return i.Tx.QueryRow(ctx, sql, args...)
}

// Two servers start after an upgrade and find the same organisation without a ledger. The one that comes second must not
// take the half that it saw for damage: that message tells the operator to restore a backup.
func TestQACheckKeyWhileAnotherServerStartsTheLedger(t *testing.T) {
	e := newEnv(t)
	org := e.emptyOrg()
	e.read(org, func(ctx context.Context, tx store.Tx) error {
		between := &interposed{Tx: tx, n: 2, fn: func() {
			e.must(e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) error {
				_, err := w.Genesis(ctx, evidence.SystemActor())
				return err
			}))
		}}
		if _, err := e.CheckKey(ctx, between, org); err != nil {
			t.Errorf("a ledger that is being started by another server is reported as damaged: %v", err)
		}
		return nil
	})
}

// Whoever can write as the runtime role, but has no key, adds a checkpoint that nobody signed. The server must not hand it
// out as its own: the member who keeps it believes to be protected against a rewritten ledger.
func TestQAUnsignedCheckpointIsNotHandedOut(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	stranger, err := newSigner()
	e.must(err)
	forged, err := evidence.Sign(&evidence.Checkpoint{
		HeadHash: evidence.DigestOf([]byte("another history")), OrgID: evidence.ID(org), Seq: 2, IssuedAt: evidence.At(start),
	}, stranger.private)
	e.must(err)
	id := uuid.NewV7()
	e.must(e.db.Store.TenantTx(testContext(t), org, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `insert into ledger_checkpoints (id, org_id, seq, issued_at, envelope) values ($1, $2, 2, $3, $4)`,
			id, org, start, forged.Bytes())
		return err
	}))
	var got Checkpoint
	err = e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) (err error) {
		got, _, err = w.Checkpoint(ctx)
		return err
	})
	if err != nil {
		return // A refusal is an answer too.
	}
	head := e.verifyHead(org)
	if !got.Envelope.SignedBy(e.keys(org)[0].Public) || got.HeadHash != head {
		t.Errorf("the server hands out checkpoint %s of entry %d with head hash %s; the head is %s, signed by the ledger key: %v",
			got.ID, got.Seq, got.HeadHash, head, got.Envelope.SignedBy(e.keys(org)[0].Public))
	}
}

func (e *env) verifyHead(org uuid.UUID) (hash evidence.Digest) {
	e.t.Helper()
	e.read(org, func(ctx context.Context, tx store.Tx) error {
		h, err := ReadHead(ctx, tx, org)
		hash = h.Hash
		return err
	})
	return hash
}

// As TestChangedRowsAreNotPassedOn, for checkpoints.
func TestQAChangedCheckpointRowsAreNotPassedOn(t *testing.T) {
	e := newEnv(t)
	org, other := e.newOrg(), e.newOrg()
	ids := map[uuid.UUID]uuid.UUID{}
	for _, o := range []uuid.UUID{org, other} {
		e.must(e.write(o, func(ctx context.Context, _ store.Tx, w *Writer) error {
			c, _, err := w.Checkpoint(ctx)
			ids[o] = c.ID
			return err
		}))
	}
	for name, set := range map[string]string{
		"organisation": `envelope = (select envelope from kept where org_id = '` + other.String() + `')`,
		"time":         `issued_at = issued_at + interval '1 hour'`,
		"not evidence": `envelope = '{}'`,
	} {
		e.db.ExecAdmin(t, `
			create table kept as select * from ledger_checkpoints;
			alter table ledger_checkpoints disable trigger all;
			update ledger_checkpoints set `+set+` where org_id = '`+org.String()+`'`)
		e.read(org, func(ctx context.Context, tx store.Tx) error {
			if c, err := ReadCheckpoint(ctx, tx, org, ids[org]); err == nil {
				t.Errorf("changed %s: the server passes on a checkpoint of entry %d, issued %s", name, c.Seq, c.IssuedAt)
			}
			return nil
		})
		e.db.ExecAdmin(t, `
			update ledger_checkpoints c set issued_at = k.issued_at, envelope = k.envelope from kept k where k.id = c.id;
			alter table ledger_checkpoints enable trigger all;
			drop table kept`)
	}
}

// An entry that is too large is refused before anything is signed or stored, and the ledger goes on.
func TestQAEntryAboveTheSizeLimit(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	caseID := evidence.ID(uuid.NewV7())
	build := func(size int) Build {
		return func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
			return &evidence.CaseEvent{
				EntryHeader: h, Hostname: "db.example.com", CaseID: caseID, Fingerprint: evidence.DigestOf([]byte("x")),
				Event: evidence.CaseCreated, To: evidence.StateNew, Source: "manual", Severity: evidence.SeverityHigh,
				Recipe: &evidence.Recipe{ID: "http.path_exposed", Version: 1}, Params: fmt.Appendf(nil, `{"path":%q}`, strings.Repeat("a", size)),
			}, nil
		}
	}
	if _, err := e.append(org, build(evidence.MaxEnvelopeBytes)); err == nil {
		t.Error("an entry above the limit was recorded")
	}
	entry, err := e.append(org, build(700_000)) // About 930 KB in base64.
	e.must(err)
	if entry.Seq != 3 || entry.Envelope == nil || len(entry.Envelope.Bytes()) > evidence.MaxEnvelopeBytes {
		t.Errorf("entry %d with %d bytes", entry.Seq, len(entry.Envelope.Bytes()))
	}
	e.verify(org)
}

// Writers of one organisation wait for as long as their context allows and leave the pool usable afterwards.
func TestQAManyWaitersGiveUpWithoutHarm(t *testing.T) {
	e := newEnv(t)
	org, other := e.newOrg(), e.newOrg()
	e.must(e.write(org, func(context.Context, store.Tx, *Writer) error {
		var wg sync.WaitGroup
		for range 20 { // More than the pool has connections.
			wg.Go(func() {
				ctx, cancel := context.WithTimeout(testContext(t), 500*time.Millisecond)
				defer cancel()
				if err := e.db.Store.TenantTx(ctx, org, func(ctx context.Context, tx store.Tx) error {
					_, err := e.Lock(ctx, tx, org)
					return err
				}); !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("err = %v", err)
				}
			})
		}
		wg.Wait()
		return nil
	}))
	for _, o := range []uuid.UUID{org, other} {
		if entry, err := e.append(o, policyOf(1)); err != nil || entry.Seq != 3 {
			t.Errorf("afterwards: entry %d, %v", entry.Seq, err)
		}
	}
	e.verify(org)
}
