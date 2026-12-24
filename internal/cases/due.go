package cases

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/store"
)

// isDue selects the cases that the scheduler has to look at: $2 is the time and $3 the policy in force. A case that waits for a
// time is looked at once after every change of the policy, on whose spacing, quotas and intervals the time depends.
const isDue = `(c.next_at <= $2 or c.next_at is not null and c.planned_seq < $3)`

// dueCases returns first the cases for which people wait, and then the re-checks. Among those with the same time the first is
// the one that was not checked for the longest, so that a quota that is too small for all does not leave out always the same.
func dueCases(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, policyVersion uint64, limit int) ([]*stored, error) {
	return queryCases(ctx, tx, orgID, `and `+isDue+`
		order by c.state = 'closed_verified', c.next_at, c.last_run_at nulls first, c.id limit $4`, now, policyVersion, limit)
}

// Whatever follows implements assets.Cases. It only notes that the scheduler has to look at the cases: a proof can concern
// thousands of them, and the entries about them would hold up everybody.

const lookNow = `update public.cases set next_at = $3 where org_id = $1 and domain_id = $2 and state in ('new', 'verifying', 'closed_verified') and recipe is not null`

// needsCheckSQL is Facts.needsCheck.
const needsCheckSQL = `(c.state in ('confirmed', 'remediating') or c.state in ('new', 'verifying', 'closed_verified') and c.recipe is not null)`

// allowedSQL is assets.Proof.ChecksAllowed, given the row p of ownership_proofs of the domain, if there is one. $2 is the time.
const allowedSQL = `coalesce(p.state = 'valid' and p.expires_at > $2, false)`

const joinProof = ` left join public.ownership_proofs p on p.org_id = c.org_id and p.domain_id = c.domain_id `

func collectCounts[K comparable](rows pgx.Rows, err error) (map[K]int, error) {
	if err != nil {
		return nil, fmt.Errorf("count cases: %w", err)
	}
	counts := map[K]int{}
	var key K
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&key, &n}, func() error {
		counts[key] = n
		return nil
	}); err != nil {
		return nil, fmt.Errorf("count cases: %w", err)
	}
	return counts, nil
}
