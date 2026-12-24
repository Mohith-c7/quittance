package checks

import (
	"context"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/store"
)

// This file has what internal/cases and internal/packs need to know about runs.

// Available counts the vantage points that could take part in a run of the organisation now.
func Available(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time) (int, error) {
	eligible, err := eligibleVantages(ctx, tx, orgID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, v := range eligible {
		if v.Available(now) {
			n++
		}
	}
	return n, nil
}

// QuotaExceeded reports whether the quotas allow no further run now, by the rules of Create. until is when they will, or zero if
// that depends on when other runs end.
func QuotaExceeded(ctx context.Context, tx store.Tx, orgID uuid.UUID, q policy.Quotas, now time.Time) (exceeded bool, until time.Time, err error) {
	pending, err := countOpenRuns(ctx, tx, orgID)
	if err != nil || pending >= q.MaxPendingRuns {
		return err == nil, time.Time{}, err
	}
	blocking, err := nthNewestRun(ctx, tx, orgID, q.MaxRunsPerHour, now.Add(-time.Hour))
	if err != nil || blocking == nil {
		return false, time.Time{}, err
	}
	return true, blocking.Add(time.Hour).UTC(), nil
}

// RunBody is a run as the API shows it in a case: each vantage point with its outcome, but without its observation, which
// only getRun has.
type RunBody = runBody

const selectRunBody = `
	select id, purpose, attempt, created_at, concluded_at, quorum_m, quorum_n, eligible_vantages, verdict, reason, applied, entry_seq,
		clean_streak, netguard
	from public.runs `

// Runs returns the runs with these ids.
func Runs(ctx context.Context, tx store.Tx, orgID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]RunBody, error) {
	runs, err := readRunBodies(ctx, tx, orgID, selectRunBody+`where org_id = $1 and id = any ($2)`, ids)
	byID := map[uuid.UUID]RunBody{}
	for _, r := range runs {
		byID[r.ID] = r
	}
	return byID, err
}

// RunsOfCase returns the runs of a case, the newest first, and one more than the page holds if there are more.
func RunsOfCase(ctx context.Context, tx store.Tx, orgID, caseID uuid.UUID, page httpx.Page) ([]RunBody, error) {
	var at *time.Time
	var id *uuid.UUID
	if page.After != nil {
		at, id = &page.After.Time, &page.After.ID
	}
	return readRunBodies(ctx, tx, orgID, selectRunBody+`
		where org_id = $1 and case_id = $2 and ($3::timestamptz is null or (created_at, id) < ($3, $4::uuid))
		order by created_at desc, id desc limit $5`, caseID, at, id, page.Limit+1)
}
