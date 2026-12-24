package checks

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Request describes a run that is wanted.
type Request struct {
	// Subject says what is checked. Params may be in any form.
	Subject
	Recipe evidence.Recipe
	// Attempt says which reproduction, fix or watch of the case this is. It is 0 for ownership.
	Attempt int
	// AnswersState is the state that the domain or case is in, and AnswersSeq the entry that the run has to follow
	// (evidence-spec.md, section 4.2). No observation that started before that entry is accepted.
	AnswersState string
	AnswersSeq   uint64
	// Quorum is that of the policy snapshot for verify_fix. The zero value means the policy in force.
	Quorum evidence.QuorumPolicy
	// Recheck is set for the regular check of a proof that is valid. The quotas of runs, which the organisation sets itself, do
	// not hold it up. It counts for them all the same.
	Recheck bool
}

// Create makes a run with one job for each vantage point that can take part, but not more than the N of the quorum. w
// must come from tx. It fails with ErrNotAuthorised, ErrRunning, a *LimitError or a *recipes.ParamError if the run is not
// possible.
//
// Vantage points that do not report get a job too. They may be back in time, and the run says who did not answer.
func (s *Service) Create(ctx context.Context, tx store.Tx, w *ledger.Writer, req Request) (uuid.UUID, error) {
	none := uuid.Nil()
	orgID := w.OrgID()
	if s.handlers[req.Purpose] == nil {
		return none, fmt.Errorf("nobody handles runs for %s", req.Purpose)
	}
	if (req.Purpose == evidence.PurposeOwnership) != (req.Recipe.ID == evidence.OwnershipRecipe) {
		return none, fmt.Errorf("recipe %s cannot be used for %s", req.Recipe.ID, req.Purpose)
	}
	recipe, ok := s.recipes.Lookup(req.Recipe.ID, req.Recipe.Version)
	if !ok {
		return none, fmt.Errorf("recipe %s version %d is not offered", req.Recipe.ID, req.Recipe.Version)
	}
	var err error
	if req.Params, err = recipe.CanonicalParams(req.Params); err != nil {
		return none, err
	}
	if err := evidence.CheckHostname(req.Target); err != nil {
		return none, err
	}
	if err := s.authority.AuthoriseTarget(ctx, tx, orgID, req.Subject); err != nil {
		return none, err
	}
	current, err := policy.Get(ctx, tx, orgID)
	if err != nil {
		return none, err
	}
	if req.Quorum == (evidence.QuorumPolicy{}) {
		req.Quorum = current.Policy.Quorum()
	}
	if err := req.Quorum.Validate(); err != nil {
		return none, err
	}
	now := w.Now()
	if err := checkLimits(ctx, tx, orgID, req, current.Quotas, now); err != nil {
		return none, err
	}
	answered, err := ledger.ReadEntry(ctx, tx, orgID, req.AnswersSeq)
	if err != nil {
		return none, err
	}
	available := now
	if earliest := answered.RecordedAt.Add(StartDelay); earliest.After(now) {
		available = earliest
	}
	eligible, err := eligibleVantages(ctx, tx, orgID)
	if err != nil {
		return none, err
	}
	r := run{
		ID: uuid.NewV7(), Request: req, NotBefore: answered.RecordedAt, CreatedAt: now, Deadline: available.Add(RunTime),
	}
	if err := insertRun(ctx, tx, orgID, r); err != nil {
		return none, err
	}
	for _, v := range choose(eligible, req.Quorum.N, r.ID, now) {
		if err := insertJob(ctx, tx, orgID, r.ID, v.ID, available); err != nil {
			return none, err
		}
	}
	return r.ID, nil
}

// checkLimits applies the rule of one run at a time, the spacing and the quotas. The lock of the ledger keeps two requests from
// passing at the same time. The spacing of ownership checks is counted apart: they ask the name servers and not the host.
func checkLimits(ctx context.Context, tx store.Tx, orgID uuid.UUID, req Request, q policy.Quotas, now time.Time) error {
	running, err := isRunning(ctx, tx, orgID, req.Subject)
	if err != nil {
		return err
	}
	if running {
		return ErrRunning
	}
	last, err := lastRunOf(ctx, tx, orgID, req.Subject)
	if err != nil {
		return err
	}
	if last != nil {
		spacing := time.Duration(q.MinCheckSpacing) * time.Second
		if req.Purpose == evidence.PurposeOwnership {
			spacing = min(spacing, maxOwnershipSpacing)
		}
		if wait := last.Add(spacing).Sub(now); wait > 0 {
			return &LimitError{LimitSpacing, max(wait, time.Second)}
		}
	}
	if req.Recheck {
		return nil
	}
	pending, err := countOpenRuns(ctx, tx, orgID)
	if err != nil {
		return err
	}
	if pending >= q.MaxPendingRuns {
		return &LimitError{LimitQuota, time.Minute}
	}
	// The run that has to leave the window before there is room for another one.
	blocking, err := nthNewestRun(ctx, tx, orgID, q.MaxRunsPerHour, now.Add(-time.Hour))
	if err != nil {
		return err
	}
	if blocking != nil {
		return &LimitError{LimitQuota, max(blocking.Add(time.Hour).Sub(now), time.Second)}
	}
	return nil
}

// eligibleVantages returns the vantage points on whose observations an entry can rest: the ledger has their key as enrolled
// and not revoked, and the installation has not revoked them either. The second can be ahead of the first, because a
// revocation is written to one ledger after the other.
func eligibleVantages(ctx context.Context, tx store.Tx, orgID uuid.UUID) (map[uuid.UUID]Vantage, error) {
	keys, err := ledger.ReadVantageKeys(ctx, tx, orgID)
	if err != nil {
		return nil, err
	}
	active, err := activeVantages(ctx, tx)
	if err != nil {
		return nil, err
	}
	eligible := map[uuid.UUID]Vantage{}
	for _, v := range active {
		if key, ok := keys[evidence.ID(v.ID)]; ok && key.Public().Equal(v.PublicKey) && key.OperatorClass == v.Class {
			eligible[v.ID] = v
		}
	}
	return eligible, nil
}

// choose picks at most n vantage points: first those that can work now. Beyond that the choice differs from run to run, so
// that all of them get their turn.
func choose(eligible map[uuid.UUID]Vantage, n int, runID uuid.UUID, now time.Time) []Vantage {
	type candidate struct {
		Vantage
		available bool
		order     [sha256.Size]byte
	}
	var all []candidate
	for _, v := range eligible {
		all = append(all, candidate{v, v.Available(now), sha256.Sum256(append(runID[:], v.ID[:]...))})
	}
	slices.SortFunc(all, func(a, b candidate) int {
		if a.available != b.available {
			if a.available {
				return -1
			}
			return 1
		}
		return slices.Compare(a.order[:], b.order[:])
	})
	var chosen []Vantage
	for _, c := range all[:min(n, len(all))] {
		chosen = append(chosen, c.Vantage)
	}
	return chosen
}
