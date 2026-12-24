// Package rules holds the rules that turn observations into conclusions: the quorum verdict, the closure
// rule and the legal transitions of a case (docs/architecture/evidence-spec.md, section 7). The server
// decides with these functions and the offline verifier checks with the same ones. They are pure.
package rules

import (
	"encoding/json/jsontext"
	"fmt"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Code names the rule that was broken.
type Code string

const (
	InvalidPolicy          Code = "invalid-policy"
	DuplicateVantage       Code = "duplicate-vantage"
	TooManyObservations    Code = "too-many-observations"
	IllegalTransition      Code = "illegal-transition"
	ClosureTooFewRuns      Code = "closure-too-few-runs"
	ClosureOverlap         Code = "closure-overlapping-observations"
	ClosureInterval        Code = "closure-interval-too-short"
	ClosureCheckMismatch   Code = "closure-check-mismatch"
	ObservationTime        Code = "observation-time"
	IllegalActionStep      Code = "illegal-action-step"
	AttestationUnsupported Code = "attestation-unsupported"
	RunWithoutRecipe       Code = "run-without-recipe"
	ObservationMismatch    Code = "observation-mismatch"
)

// Violation is a broken rule.
type Violation struct {
	Code   Code
	Detail string
}

func (v *Violation) Error() string { return string(v.Code) + ": " + v.Detail }

func violation(code Code, format string, args ...any) error {
	return &Violation{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Vote is the outcome that one vantage point reported in a run.
type Vote struct {
	Vantage evidence.ID
	Outcome evidence.Outcome
}

// Quorum computes the verdict of one run. eligible is the number of distinct vantage points that could
// have taken part. An error means that the input is not a possible run; it never stands for a verdict.
func Quorum(policy evidence.QuorumPolicy, eligible int, votes []Vote) (evidence.Outcome, evidence.QuorumReason, error) {
	if err := policy.Validate(); err != nil {
		return "", "", violation(InvalidPolicy, "%v", err)
	}
	if len(votes) > policy.N || len(votes) > eligible {
		return "", "", violation(TooManyObservations, "%d observations in a run of at most %d vantage points, %d of them eligible",
			len(votes), policy.N, eligible)
	}
	seen := map[evidence.ID]bool{}
	exposed, clean := 0, 0
	for _, v := range votes {
		if seen[v.Vantage] {
			return "", "", violation(DuplicateVantage, "vantage point %s has two observations in one run", v.Vantage)
		}
		seen[v.Vantage] = true
		switch v.Outcome {
		case evidence.Exposed:
			exposed++
		case evidence.NotExposed:
			clean++
		}
	}
	switch {
	case eligible < policy.M:
		return evidence.Inconclusive, evidence.ReasonInsufficientVantages, nil
	case exposed >= policy.M:
		return evidence.Exposed, evidence.ReasonQuorum, nil
	case clean >= policy.M && exposed == 0:
		return evidence.NotExposed, evidence.ReasonQuorum, nil
	case exposed > 0:
		return evidence.Inconclusive, evidence.ReasonSplit, nil
	default:
		return evidence.Inconclusive, evidence.ReasonInsufficientResults, nil
	}
}

// Check is what an observation looked at. Two observations are comparable only if their checks are equal.
type Check struct {
	Recipe evidence.Recipe
	Params jsontext.Value
	Target string

	params evidence.Digest // of the canonical form of Params; zero until Prepared works it out
}

// Prepared returns the check with the canonical form of its parameters worked out. Parameters can be large, and a
// check that is compared many times has to be prepared, or every comparison takes time in proportion to their
// size. Params must not be changed afterwards.
func (c Check) Prepared() Check {
	c.params, _ = c.paramsDigest()
	return c
}

// paramsDigest identifies the parameters as a JSON value. It reports false when they have no canonical form.
func (c Check) paramsDigest() (evidence.Digest, bool) {
	if !c.params.IsZero() {
		return c.params, true
	}
	canonical := c.Params.Clone()
	// Integers stay exact: the canonical form would round those beyond 2^53.
	if canonical.Canonicalize(jsontext.CanonicalizeRawInts(false)) != nil {
		return evidence.Digest{}, false
	}
	return evidence.DigestOf(canonical), true
}

// Equal compares parameters as JSON values: member order, whitespace and number notation do not matter.
func (c Check) Equal(other Check) bool {
	if c.Recipe != other.Recipe || c.Target != other.Target {
		return false
	}
	a, ok := c.paramsDigest()
	b, otherOK := other.paramsDigest()
	return ok && otherOK && a == b
}

// Observation is the part of an observation that the rules use.
type Observation struct {
	// Digest is the envelope digest. It names the observation in messages but does not identify it: the bytes
	// around the signed payload can be changed without a key, which gives a new digest.
	Digest evidence.Digest
	// JobID is under the signature of the vantage point and identifies the observation.
	JobID                 evidence.ID
	Check                 Check
	Outcome               evidence.Outcome
	StartedAt, FinishedAt time.Time
}

// Run is one concluded run of a case: the ledger entry that records it, its verdict and its observations.
type Run struct {
	Seq          uint64
	ID           evidence.ID // the runId, which every observation of the run repeats under its signature
	Verdict      evidence.Outcome
	Observations []Observation
}

// Time is when the run ended: the latest finish of its observations.
func (r Run) Time() time.Time {
	var t time.Time
	for _, o := range r.Observations {
		if o.FinishedAt.After(t) {
			t = o.FinishedAt
		}
	}
	return t
}

// CheckObservedSince requires that every observation of a run started at or after the event that the run has
// to say something about: the fix claim, the closure, the challenge. There is no tolerance for clocks that
// differ, as there is none for an observation that finishes after its entry was recorded.
func CheckObservedSince(run Run, since time.Time) error {
	for _, o := range run.Observations {
		if o.StartedAt.Before(since) {
			return violation(ObservationTime, "observation %s was started at %s, before %s, so it cannot support this entry",
				o.Digest, evidence.At(o.StartedAt), evidence.At(since))
		}
	}
	return nil
}

// CheckRun requires that every observation of a run of a case was made with the check that the created event of the
// case names. A case that was created without a recipe has no check and no runs: see CheckWithoutRecipe.
func CheckRun(created Check, run Run) error {
	for _, o := range run.Observations {
		if !o.Check.Equal(created) {
			return violation(ObservationMismatch,
				"observation %s differs in recipe, version, parameters or target from the check that the case was created with", o.Digest)
		}
	}
	return nil
}

func (r Run) sawExposure() bool {
	for _, o := range r.Observations {
		if o.Outcome == evidence.Exposed {
			return true
		}
	}
	return false
}

// NextStreak returns the clean streak after run, given the streak before it. Any exposed observation
// resets it, also when the verdict is inconclusive. Other inconclusive runs leave it unchanged.
func NextStreak(streak int, run Run) int {
	switch {
	case run.sawExposure():
		return 0
	case run.Verdict == evidence.NotExposed:
		return streak + 1
	default:
		return streak
	}
}

// CountedRuns returns the runs that count toward closure: the clean ones after the last reset. runs are the
// verification runs since the fix was claimed, in ledger order.
func CountedRuns(runs []Run) []Run {
	var counted []Run
	for _, r := range runs {
		counted = CountRun(counted, r)
	}
	return counted
}

// CountRun returns the runs that count after run, given those that counted before it. Whoever needs them after
// every run uses it, because CountedRuns goes through all runs each time.
func CountRun(counted []Run, run Run) []Run {
	switch n := NextStreak(len(counted), run); {
	case n == 0:
		return nil
	case n > len(counted):
		return append(counted, run)
	}
	return counted
}

// EvaluateClosure applies the closure rule. policy is the snapshot recorded when the fix was claimed,
// reproduced the run that most recently confirmed the exposure, and verifications the verification runs since
// the fix was claimed, in ledger order. It returns the closure block to record, or a *Violation that says why
// the case cannot be closed.
func EvaluateClosure(policy evidence.PolicySnapshot, reproduced Run, verifications []Run) (*evidence.Closure, error) {
	if err := policy.Validate(); err != nil {
		return nil, violation(InvalidPolicy, "%v", err)
	}
	counted := CountedRuns(verifications)
	if len(counted) < policy.K {
		return nil, violation(ClosureTooFewRuns, "%d clean runs since the last exposed observation, need %d", len(counted), policy.K)
	}
	if len(reproduced.Observations) == 0 {
		return nil, violation(ClosureCheckMismatch, "entry %d, which confirmed the exposure, has no observations", reproduced.Seq)
	}
	want := reproduced.Observations[0].Check
	for _, o := range reproduced.Observations {
		if !o.Check.Equal(want) {
			return nil, violation(ClosureCheckMismatch, "the observations of entry %d were not made with one check", reproduced.Seq)
		}
	}
	runs, jobs := map[evidence.ID]uint64{}, map[evidence.ID]uint64{} // the entry that used each
	closure := &evidence.Closure{Policy: policy.Closure(), ReproducedBy: evidence.EntryRef{Seq: reproduced.Seq}}
	for _, r := range counted {
		closure.Runs = append(closure.Runs, evidence.EntryRef{Seq: r.Seq})
		if seq, used := runs[r.ID]; used {
			return nil, violation(ClosureOverlap, "entries %d and %d record the same run %s", seq, r.Seq, r.ID)
		}
		runs[r.ID] = r.Seq
		for _, o := range r.Observations {
			if seq, used := jobs[o.JobID]; used {
				return nil, violation(ClosureOverlap, "the observation of job %s is used by entries %d and %d", o.JobID, seq, r.Seq)
			}
			jobs[o.JobID] = r.Seq
			if !o.Check.Equal(want) {
				return nil, violation(ClosureCheckMismatch,
					"an observation of entry %d differs in recipe, version, parameters or target from the check that confirmed the exposure in entry %d",
					r.Seq, reproduced.Seq)
			}
		}
	}
	first, last := counted[0].Time(), counted[len(counted)-1].Time()
	if span := int64(last.Sub(first) / time.Second); last.Before(first) || span < policy.MinIntervalSeconds {
		return nil, violation(ClosureInterval, "the clean runs span %d seconds, need %d", span, policy.MinIntervalSeconds)
	}
	closure.FirstCleanAt, closure.LastCleanAt = evidence.At(first), evidence.At(last)
	return closure, nil
}
