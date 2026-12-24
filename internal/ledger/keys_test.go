package ledger

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Whoever can change the table of keys cannot make the server vouch for a key that the signed entries do not introduce.
func TestKeysMustFollowFromTheLedger(t *testing.T) {
	e := newEnv(t)
	org, other := e.newOrg(), e.newOrg()
	e.rotate(org)
	e.rotate(org)
	reads := map[string]func(context.Context, store.Tx) error{
		"ReadKeys": func(ctx context.Context, tx store.Tx) error { _, err := ReadKeys(ctx, tx, org); return err },
		"ListKeys": func(ctx context.Context, tx store.Tx) error {
			_, err := ListKeys(ctx, tx, org, httpx.SeqPage{Limit: 1, Before: 4}) // A page without the changed key.
			return err
		},
		"KeyFor":   func(ctx context.Context, tx store.Tx) error { _, err := KeyFor(ctx, tx, org, 1); return err },
		"CheckKey": func(ctx context.Context, tx store.Tx) error { _, err := e.CheckKey(ctx, tx, org); return err },
	}
	// The keys of org sign the entries 1 to 3, 4 and from 5 on.
	mine := ` where org_id = '` + org.String() + `'`
	for name, sql := range map[string]string{
		"another public key": `update signing_keys set public_key = sha256('x'), fingerprint = sha256(sha256('x'))` + mine + ` and active_from_seq = 5`,
		"active key removed": `delete from signing_keys` + mine + ` and active_from_seq = 5`,
		"old key removed":    `delete from signing_keys` + mine + ` and active_from_seq = 1`,
		"key from elsewhere": `update signing_keys set org_id = '` + org.String() + `', active_from_seq = 9, encrypted_private_key = null, retired_at_seq = 9, retired_at = now() where org_id = '` + other.String() + `'`,
		"another range":      `update signing_keys set retired_at_seq = 2` + mine + ` and active_from_seq = 1`,
		"another time":       `update signing_keys set retired_at = retired_at + interval '1 hour'` + mine + ` and active_from_seq = 1`,
		"another creation":   `update signing_keys set created_at = created_at - interval '1 hour'` + mine + ` and active_from_seq = 5`,
		"retired at the end": `update signing_keys set encrypted_private_key = null, retired_at_seq = 9, retired_at = now()` + mine + ` and active_from_seq = 5`,
		"no genesis entry":   `delete from ledger_entries` + mine + ` and seq = 1`,
		"no rotation":        `delete from ledger_entries` + mine + ` and seq = 4`,
		"no entries":         `delete from ledger_entries` + mine,
	} {
		e.db.ExecAdmin(t, `
			create table kept_keys as table signing_keys; create table kept_entries as table ledger_entries;
			alter table signing_keys disable trigger all; alter table ledger_entries disable trigger all; `+sql)
		for what, read := range reads {
			e.read(org, func(ctx context.Context, tx store.Tx) error {
				if err := read(ctx, tx); !errors.Is(err, ErrDamaged) {
					t.Errorf("%s: %s gives %v, want %v", name, what, err, ErrDamaged)
				}
				return nil
			})
		}
		e.db.ExecAdmin(t, `
			delete from signing_keys; insert into signing_keys table kept_keys;
			delete from ledger_entries; insert into ledger_entries table kept_entries;
			alter table signing_keys enable trigger all; alter table ledger_entries enable trigger all;
			drop table kept_keys, kept_entries`)
	}
	e.verify(org)
	e.verify(other)
}

// A rotation needs the signatures of both keys. The runtime role can write everything but those.
func TestRotationWithoutBothSignaturesIsRefused(t *testing.T) {
	for _, missing := range []string{"outgoing", "incoming"} {
		e := newEnv(t)
		org := e.newOrg()
		incoming, err := newSigner()
		e.must(err)
		e.must(e.write(org, func(ctx context.Context, tx store.Tx, w *Writer) error {
			outgoing, err := w.activeKey(ctx)
			if err != nil {
				return err
			}
			by := map[string]*signer{"outgoing": incoming, "incoming": outgoing}[missing]
			entry, err := w.append(ctx, evidence.SystemActor(), keyEvent(evidence.KeyLedgerKeyRotated, incoming), by.private)
			if err != nil {
				return err
			}
			if err := retireKey(ctx, tx, org, outgoing.id, entry.Seq, entry.RecordedAt); err != nil {
				return err
			}
			return w.storeKey(ctx, incoming, entry.Seq+1, entry.RecordedAt)
		}))
		e.read(org, func(ctx context.Context, tx store.Tx) error {
			if keys, err := ReadKeys(ctx, tx, org); !errors.Is(err, ErrDamaged) || len(keys) != 0 {
				t.Errorf("not signed by the %s key: %d keys, %v", missing, len(keys), err)
			}
			return nil
		})
	}
}

// Readers do not take the lock. A rotation that is committed while they read must not look like damage.
func TestReadingKeysWhileTheyRotate(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	done := make(chan struct{})
	failed := make(chan error, 1)
	go func() {
		defer close(failed)
		for {
			select {
			case <-done:
				return
			default:
			}
			if err := e.db.Store.TenantTx(context.Background(), org, func(ctx context.Context, tx store.Tx) error {
				_, err := e.CheckKey(ctx, tx, org)
				return err
			}); err != nil {
				failed <- err
				return
			}
		}
	}()
	for range 40 {
		e.rotate(org)
	}
	close(done)
	if err := <-failed; err != nil {
		t.Error(err)
	}
}

// A checkpoint that nobody signed is neither given out again nor downloaded, and a good one from the same minute is still
// found behind it.
func TestForgedCheckpointsAreSkipped(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	issue := func() (c Checkpoint, issued bool) {
		e.must(e.write(org, func(ctx context.Context, _ store.Tx, w *Writer) (err error) {
			c, issued, err = w.Checkpoint(ctx)
			return err
		}))
		return c, issued
	}
	good, _ := issue()
	stranger, err := newSigner()
	e.must(err)
	at := start.Add(10 * time.Second)
	forged, err := evidence.Sign(&evidence.Checkpoint{HeadHash: good.HeadHash, OrgID: evidence.ID(org), Seq: 2, IssuedAt: evidence.At(at)}, stranger.private)
	e.must(err)
	id := uuid.NewV7()
	e.must(e.db.Store.TenantTx(testContext(t), org, func(ctx context.Context, tx store.Tx) error {
		return insertCheckpoint(ctx, tx, org, Checkpoint{ID: id, Seq: 2, IssuedAt: at, Envelope: forged})
	}))
	e.clk.Advance(20 * time.Second)
	if c, issued := issue(); issued || c.ID != good.ID {
		t.Errorf("got checkpoint %s, issued %v, want %s again", c.ID, issued, good.ID)
	}
	if !strings.Contains(e.logs.String(), "a stored checkpoint is not valid") {
		t.Errorf("nothing about it in the log: %s", e.logs)
	}
	e.read(org, func(ctx context.Context, tx store.Tx) error {
		if _, err := ReadCheckpoint(ctx, tx, org, id); err == nil || !strings.Contains(err.Error(), "is not signed by the ledger key") {
			t.Errorf("download: %v", err)
		}
		return nil
	})
	// A checkpoint by a key that has been retired since stays good.
	e.rotate(org)
	e.read(org, func(ctx context.Context, tx store.Tx) error {
		_, err := ReadCheckpoint(ctx, tx, org, good.ID)
		return err
	})
}
