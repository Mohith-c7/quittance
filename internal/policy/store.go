package policy

import (
	"context"
	"fmt"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Create puts the default policy in force for a new organisation, right after the genesis entry of its ledger.
func Create(ctx context.Context, tx store.Tx, w *ledger.Writer, orgID uuid.UUID, actor evidence.Actor) error {
	s := Default()
	e, err := w.Append(ctx, actor, event(s))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into public.policies (org_id, ledger_seq, changed_at, quorum_m, quorum_n, closure_k, closure_min_interval_seconds,
			verification_window_seconds, recheck_interval_seconds, proof_validity_seconds, four_eyes,
			sla_critical_days, sla_high_days, sla_medium_days, sla_low_days,
			max_hostnames, max_open_cases, max_pending_runs, max_runs_per_hour, min_check_spacing_seconds)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)`,
		arguments(orgID, e, s)...); err != nil {
		return fmt.Errorf("create policy: %w", err)
	}
	return nil
}

// arguments are the values of a row, in the order of both statements that write one.
func arguments(orgID uuid.UUID, e ledger.Entry, s Settings) []any {
	p, q := s.Policy, s.Quotas
	return []any{
		orgID, e.Seq, e.RecordedAt, p.QuorumM, p.QuorumN, p.ClosureK, p.ClosureMinIntervalSeconds,
		p.VerificationWindowSeconds, p.RecheckIntervalSeconds, p.ProofValiditySeconds, p.FourEyes,
		p.SLADays.Critical, p.SLADays.High, p.SLADays.Medium, p.SLADays.Low,
		q.MaxHostnames, q.MaxOpenCases, q.MaxPendingRuns, q.MaxRunsPerHour, q.MinCheckSpacing,
	}
}

// Get returns the policy in force.
func Get(ctx context.Context, tx store.Tx, orgID uuid.UUID) (Current, error) {
	var c Current
	p, q := &c.Policy, &c.Quotas
	if err := tx.QueryRow(ctx, `
		select ledger_seq, changed_at, quorum_m, quorum_n, closure_k, closure_min_interval_seconds,
			verification_window_seconds, recheck_interval_seconds, proof_validity_seconds, four_eyes,
			sla_critical_days, sla_high_days, sla_medium_days, sla_low_days,
			max_hostnames, max_open_cases, max_pending_runs, max_runs_per_hour, min_check_spacing_seconds
		from public.policies where org_id = $1`, orgID).Scan(
		&c.Version, &c.ChangedAt, &p.QuorumM, &p.QuorumN, &p.ClosureK, &p.ClosureMinIntervalSeconds,
		&p.VerificationWindowSeconds, &p.RecheckIntervalSeconds, &p.ProofValiditySeconds, &p.FourEyes,
		&p.SLADays.Critical, &p.SLADays.High, &p.SLADays.Medium, &p.SLADays.Low,
		&q.MaxHostnames, &q.MaxOpenCases, &q.MaxPendingRuns, &q.MaxRunsPerHour, &q.MinCheckSpacing); err != nil {
		return Current{}, fmt.Errorf("read policy: %w", err)
	}
	c.ChangedAt = c.ChangedAt.UTC()
	return c, nil
}

// Change puts new settings in force and returns them with what is different. version is the one that the caller has
// seen; if it is no longer in force, Change fails with ErrVersion. Settings that change nothing give no entry and no
// new version. w must come from tx.
func Change(ctx context.Context, tx store.Tx, w *ledger.Writer, orgID uuid.UUID, actor evidence.Actor, version uint64, s Settings) (Current, map[string]string, error) {
	if len(s.Validate()) > 0 {
		return Current{}, nil, ErrInvalid
	}
	before, err := Get(ctx, tx, orgID)
	if err != nil {
		return Current{}, nil, err
	}
	if before.Version != version {
		return Current{}, nil, ErrVersion
	}
	changes := before.changes(s)
	if len(changes) == 0 {
		return before, nil, nil
	}
	e, err := w.Append(ctx, actor, event(s))
	if err != nil {
		return Current{}, nil, err
	}
	if _, err := tx.Exec(ctx, `
		update public.policies set ledger_seq = $2, changed_at = $3, quorum_m = $4, quorum_n = $5, closure_k = $6,
			closure_min_interval_seconds = $7, verification_window_seconds = $8, recheck_interval_seconds = $9,
			proof_validity_seconds = $10, four_eyes = $11,
			sla_critical_days = $12, sla_high_days = $13, sla_medium_days = $14, sla_low_days = $15,
			max_hostnames = $16, max_open_cases = $17, max_pending_runs = $18, max_runs_per_hour = $19, min_check_spacing_seconds = $20
		where org_id = $1`, arguments(orgID, e, s)...); err != nil {
		return Current{}, nil, fmt.Errorf("change policy: %w", err)
	}
	return Current{Settings: s, Version: e.Seq, ChangedAt: e.RecordedAt}, changes, nil
}
