// Package ledgertest puts a ledger that evidencetest has built in memory into the database, so that tests of the server
// have cases, runs and observations of every kind before anything can make them, and the server can go on with the ledger.
// Only test files may import it.
package ledgertest

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Store creates the organisation of the ledger with the ledger, its keys and its policy. The private part of the active
// key is encrypted with master.
func Store(t testing.TB, st *store.Store, master *secrets.MasterKey, slug string, l *evidencetest.Ledger) uuid.UUID {
	t.Helper()
	org := uuid.UUID(l.OrgID)
	type key struct {
		event       *evidence.KeyEvent
		from, until uint64
		retired     *time.Time
	}
	var keys []*key
	var lastPolicy *evidence.PolicyEvent
	var seqs []int64
	var kinds []string
	var times []time.Time
	var hashes, envelopes [][]byte
	var head evidence.Digest
	for i, env := range l.Entries {
		seq := uint64(i + 1)
		statement, err := env.Statement()
		if err != nil {
			t.Fatal(err)
		}
		p := statement.(evidence.LedgerPredicate)
		at := p.Header().RecordedAt.Time()
		kind := strings.Split(p.PredicateType(), "/")
		head = evidence.EntryHash(l.OrgID, seq, head, env.Digest())
		seqs, kinds, times = append(seqs, int64(seq)), append(kinds, kind[len(kind)-2]), append(times, at)
		hashes, envelopes = append(hashes, bytes.Clone(head[:])), append(envelopes, env.Bytes())
		switch e := p.(type) {
		case *evidence.PolicyEvent:
			lastPolicy = e
		case *evidence.KeyEvent:
			if e.Event == evidence.KeyGenesis {
				keys = append(keys, &key{event: e, from: 1})
			} else if e.Event == evidence.KeyLedgerKeyRotated {
				last := keys[len(keys)-1]
				last.until, last.retired = seq, &at
				keys = append(keys, &key{event: e, from: seq + 1})
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := st.TenantTx(ctx, org, func(ctx context.Context, tx store.Tx) error {
		if _, err := tx.Exec(ctx, `insert into organizations (id, slug, name, created_at) values ($1, $2, $2, now())`, org, slug); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			insert into ledger_entries (org_id, seq, kind, recorded_at, entry_hash, envelope)
			select $1, * from unnest($2::bigint[], $3::text[], $4::timestamptz[], $5::bytea[], $6::bytea[])`,
			org, seqs, kinds, times, hashes, envelopes); err != nil {
			return err
		}
		for _, k := range keys {
			id := uuid.NewV7()
			var private []byte
			var until *uint64
			if k.until != 0 {
				until = &k.until
			} else {
				var err error
				if private, err = master.Encrypt(l.Key.Seed(), secrets.Location{Table: "signing_keys", Column: "encrypted_private_key", OrgID: org, RowID: id}); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `
				insert into signing_keys (id, org_id, public_key, fingerprint, encrypted_private_key, active_from_seq, retired_at_seq, created_at, retired_at)
				values ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
				id, org, []byte(k.event.Key.Public()), k.event.Key.Fingerprint[:], private, k.from, until, k.event.RecordedAt.Time(), k.retired); err != nil {
				return err
			}
		}
		p, q := lastPolicy.Policy, policy.Default().Quotas
		_, err := tx.Exec(ctx, `
			insert into policies (org_id, ledger_seq, changed_at, quorum_m, quorum_n, closure_k, closure_min_interval_seconds,
				verification_window_seconds, recheck_interval_seconds, proof_validity_seconds, four_eyes,
				sla_critical_days, sla_high_days, sla_medium_days, sla_low_days,
				max_hostnames, max_open_cases, max_pending_runs, max_runs_per_hour, min_check_spacing_seconds)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)`,
			org, lastPolicy.Ledger.Seq, lastPolicy.RecordedAt.Time(), p.QuorumM, p.QuorumN, p.ClosureK, p.ClosureMinIntervalSeconds,
			p.VerificationWindowSeconds, p.RecheckIntervalSeconds, p.ProofValiditySeconds, p.FourEyes,
			p.SLADays.Critical, p.SLADays.High, p.SLADays.Medium, p.SLADays.Low,
			q.MaxHostnames, q.MaxOpenCases, q.MaxPendingRuns, q.MaxRunsPerHour, q.MinCheckSpacing)
		return err
	}); err != nil {
		t.Fatalf("store the ledger of %s: %v", slug, err)
	}
	return org
}

// Observations gives access to the observations of ledgers in memory, by organisation. It stands in for the store of
// internal/checks.
type Observations map[uuid.UUID]*evidencetest.Ledger

// Envelopes implements packs.Observations.
func (o Observations) Envelopes(_ context.Context, _ store.Tx, orgID uuid.UUID, digests []evidence.Digest) (map[evidence.Digest][]byte, error) {
	found := map[evidence.Digest][]byte{}
	if l := o[orgID]; l != nil {
		for _, d := range digests {
			if raw, ok := l.Observations[d]; ok {
				found[d] = raw
			}
		}
	}
	return found, nil
}
