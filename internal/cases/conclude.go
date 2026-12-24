package cases

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

// ReasonStillExposed is recorded when a verification run sees the exposure at quorum.
const ReasonStillExposed = "still_exposed"

// Concluded is a run of a case that has ended.
type Concluded struct {
	// Run is what was stored when the run was created.
	Run Run
	// Verdict is the block to record. Observations has what it refers to, in the same order.
	Verdict      evidence.Verdict
	Observations []SignedObservation
}

// SignedObservation is an observation with the members that say who made it and in which run. All of it has to come from
// the statement that the vantage point signed: Conclude compares it with what the verdict says about it.
type SignedObservation struct {
	rules.Observation
	RunID, VantageID evidence.ID
}

// Conclude returns what a run does to its case. A run that the case no longer waits for changes nothing: the case has left
// the state that it was made for, or the run has been concluded before. applied is then false, and the run is kept
// without an entry. An applied re-check that could not tell has no entry either.
//
// An error means that the run must not be recorded as it is: the verdict does not follow from the observations, or one
// of them breaks a bound of evidence-spec.md, section 4.2. internal/checks refuses those when they arrive. What needs the
// envelope, the keys or other cases is left to it: the signature, the organisation, the operator class, and that no other
// run has the same id or an observation with the same jobId.
func Conclude(f Facts, c Conditions, ended Concluded, next Entry) (change Change, applied bool, err error) {
	unchanged := Change{After: f}
	if f.Running != nil && f.Running.ID.IsZero() {
		return Change{}, false, errors.New("cases: the run under way was stored without an id")
	}
	if f.Running == nil || ended.Run.ID != f.Running.ID || ended.Run.State != f.State || ended.Run.Entered != f.Entered.Seq {
		return unchanged, false, nil
	}
	run, err := f.check(ended, next)
	if err != nil {
		return Change{}, false, fmt.Errorf("cases: run %s: %w", ended.Verdict.RunID, err)
	}
	change = unchanged
	after := &change.After
	after.Running = nil
	after.Last = &LastRun{CreatedAt: ended.Run.CreatedAt, EndedAt: next.At, SawExposure: sawExposure(run)}
	switch {
	case run.Verdict != evidence.Inconclusive, f.Watch != nil && f.Watch.FindingAt.After(ended.Run.CreatedAt):
		after.Undecided = 0
	default:
		after.Undecided++
	}
	switch f.State {
	case evidence.StateNew:
		err = change.reproduced(run, ended.Verdict, c, next)
	case evidence.StateVerifying:
		err = change.verified(run, ended.Verdict, c, next)
	default:
		err = change.rechecked(run, ended, c, next)
	}
	if err != nil {
		return Change{}, false, err
	}
	return change, true, nil
}

// check requires that the run can be recorded, and that its verdict is the one that its observations give.
func (f Facts) check(ended Concluded, next Entry) (rules.Run, error) {
	verdict := ended.Verdict
	run := rules.Run{Seq: next.Seq, ID: verdict.RunID, Verdict: verdict.Verdict}
	purpose, ok := f.purpose()
	switch {
	case !ok:
		return run, fmt.Errorf("no run can decide a case that is %s", f.State)
	case ended.Run.Purpose != purpose || verdict.Purpose != purpose:
		return run, fmt.Errorf("it was made for %s and its verdict is for %s, but a case that is %s needs %s",
			ended.Run.Purpose, verdict.Purpose, f.State, purpose)
	case verdict.RunID != ended.Run.ID:
		return run, fmt.Errorf("its verdict is that of run %s", verdict.RunID)
	case verdict.Policy != ended.Run.Quorum:
		return run, errors.New("its quorum is not the one that it was created with")
	case f.State == evidence.StateVerifying && verdict.Policy != f.Claim.Policy.Quorum():
		return run, errors.New("its quorum is not that of the fix claim")
	case len(verdict.Observations) != len(ended.Observations):
		return run, fmt.Errorf("its verdict refers to %d observations, but there are %d", len(verdict.Observations), len(ended.Observations))
	}
	var votes []rules.Vote
	jobs := map[evidence.ID]bool{}
	for i, ref := range verdict.Observations {
		o := ended.Observations[i]
		if o.Digest != ref.EnvelopeDigest || o.Outcome != ref.Outcome {
			return run, fmt.Errorf("its verdict does not repeat what observation %s says", o.Digest)
		}
		// Each vote needs an observation of its own, by the vantage point that signed it.
		switch {
		case o.RunID != ended.Run.ID:
			return run, fmt.Errorf("observation %s was made in run %s", o.Digest, o.RunID)
		case o.VantageID != ref.VantageID:
			return run, fmt.Errorf("observation %s was made by vantage point %s, but its verdict attributes it to %s", o.Digest, o.VantageID, ref.VantageID)
		case jobs[o.JobID]:
			return run, fmt.Errorf("two of its observations answer job %s", o.JobID)
		}
		jobs[o.JobID] = true
		if o.FinishedAt.After(next.At) {
			return run, fmt.Errorf("observation %s was finished after the entry", o.Digest)
		}
		run.Observations = append(run.Observations, o.Observation)
		votes = append(votes, rules.Vote{Vantage: o.VantageID, Outcome: o.Outcome})
	}
	since := f.Entered.At
	if f.State == evidence.StateClosedVerified {
		since = f.Watch.Since
	}
	if err := errors.Join(rules.CheckObservedSince(run, since), rules.CheckRun(*f.Check, run)); err != nil {
		return run, err
	}
	outcome, reason, err := rules.Quorum(verdict.Policy, verdict.EligibleVantages, votes)
	if err != nil {
		return run, err
	}
	if outcome != verdict.Verdict || reason != verdict.Reason {
		return run, fmt.Errorf("its verdict is %s (%s), but its observations give %s (%s)", verdict.Verdict, verdict.Reason, outcome, reason)
	}
	return run, nil
}

func (c *Change) reproduced(run rules.Run, verdict evidence.Verdict, cond Conditions, next Entry) error {
	at, err := c.append(next, &evidence.CaseEvent{
		Event: evidence.CaseReproductionVerdict, To: rules.StateAfterReproduction(run.Verdict), Verdict: &verdict,
	})
	if err != nil {
		return err
	}
	if c.After.State == evidence.StateConfirmed {
		c.After.confirm(run, at, cond.Policy)
	}
	if c.After.Last != nil {
		c.After.Last.Entry = at
	}
	return nil
}

func (c *Change) verified(run rules.Run, verdict evidence.Verdict, cond Conditions, next Entry) error {
	claim := *c.After.Claim // The caller keeps its facts, so they must not change.
	c.After.Claim = &claim
	streak := rules.NextStreak(len(claim.Counted), run)
	at, err := c.append(next, &evidence.CaseEvent{Event: evidence.CaseVerificationRun, Verdict: &verdict, CleanStreak: &streak})
	if err != nil {
		return err
	}
	claim.Counted, claim.LastRun = rules.CountRun(slices.Clip(claim.Counted), run), at
	c.After.Last.Entry = at
	if run.Verdict == evidence.Exposed {
		_, err := c.append(next, &evidence.CaseEvent{
			Event: evidence.CaseStateChanged, To: evidence.StateConfirmed, Reason: ReasonStillExposed,
		})
		return err
	}
	// Only a clean run can close the case. The window is measured like the interval, on the observations: one that ended
	// too late is recorded, and the attempt has then stalled.
	if run.Verdict != evidence.NotExposed || run.Time().After(claim.EndsAt()) {
		return nil
	}
	closure, err := rules.EvaluateClosure(claim.Policy, c.After.Confirmed, claim.Counted)
	if violation, ok := errors.AsType[*rules.Violation](err); ok &&
		(violation.Code == rules.ClosureTooFewRuns || violation.Code == rules.ClosureInterval) {
		return nil // Not yet.
	}
	if err != nil {
		return fmt.Errorf("cases: %w", err)
	}
	due := next.At.Add(seconds(cond.Policy.RecheckIntervalSeconds))
	if _, err := c.append(next, &evidence.CaseEvent{
		Event: evidence.CaseClosedVerified, To: evidence.StateClosedVerified, Closure: closure, NextRecheckDueAt: evidence.At(due),
	}); err != nil {
		return err
	}
	c.After.Watch = &Watch{Since: next.At, DueAt: due}
	return nil
}

func (c *Change) rechecked(run rules.Run, ended Concluded, cond Conditions, next Entry) error {
	switch run.Verdict {
	case evidence.Exposed:
		at, err := c.append(next, &evidence.CaseEvent{Event: evidence.CaseRegression, To: evidence.StateConfirmed, Verdict: &ended.Verdict})
		if err != nil {
			return err
		}
		c.After.confirm(run, at, cond.Policy)
	case evidence.NotExposed:
		watch := Watch{Since: next.At, DueAt: next.At.Add(seconds(cond.Policy.RecheckIntervalSeconds))}
		if finding := c.After.Watch.FindingAt; finding.After(ended.Run.CreatedAt) {
			watch.FindingAt = finding // It arrived when the run was under way, so the run does not answer it.
		}
		at, err := c.append(next, &evidence.CaseEvent{
			Event: evidence.CaseRecheckClean, Verdict: &ended.Verdict, NextRecheckDueAt: evidence.At(watch.DueAt),
		})
		if err != nil {
			return err
		}
		c.After.Watch, c.After.Last.Entry = &watch, at
	}
	// A re-check that could not tell changes nothing on the ledger. The closure is then overdue for one, which the
	// verifier reports.
	return nil
}

func sawExposure(run rules.Run) bool {
	return slices.ContainsFunc(run.Observations, func(o rules.Observation) bool { return o.Outcome == evidence.Exposed })
}
