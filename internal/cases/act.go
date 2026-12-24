package cases

import (
	"fmt"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Action is something that a person can do to a case.
type Action string

const (
	ActionStartWork    Action = "start_work"
	ActionWithdrawWork Action = "withdraw_work"
	ActionClaimFix     Action = "claim_fix"
	ActionCheckAgain   Action = "check_again"
)

// Actions lists every action in the order in which the API shows them.
func Actions() []Action {
	return []Action{ActionStartWork, ActionWithdrawWork, ActionClaimFix, ActionCheckAgain}
}

// Reasons recorded when work starts and ends.
const (
	ReasonWorkStarted   = "work_started"
	ReasonWorkWithdrawn = "work_withdrawn"
)

// Why is the reason why an action is refused, which is also the code of the answer. The list is closed.
type Why string

const (
	WhyForbidden            Why = "forbidden"
	WhyCaseChanged          Why = "case_changed"
	WhyIllegalTransition    Why = "illegal_transition"
	WhyNoOwnershipProof     Why = "no_ownership_proof"
	WhyAutomaticRetriesLeft Why = "automatic_retries_left"
	WhyCheckRunning         Why = "check_running"
	WhyCheckSpacing         Why = "check_spacing"
	WhyRunQuotaExceeded     Why = "run_quota_exceeded"
)

// Refusal says why an action is not possible. The zero value means that it is.
type Refusal struct {
	Why Why
	// RetryAt is when it will be possible, for check_spacing, and for run_quota_exceeded if that is known.
	RetryAt time.Time
}

func (r Refusal) Allowed() bool { return r.Why == "" }

func (r Refusal) Error() string { return "the action is refused: " + string(r.Why) }

// Caller is who asks. The permissions are those of ADR 0012, decision 2; internal/auth maps roles to
// them.
type Caller struct {
	Actor evidence.Actor
	// MayWork is case.work, and MayProve is domain.manage.
	MayWork, MayProve bool
	// Operator is vantage.manage.
	Operator bool
}

// Refuse returns the first reason why the caller cannot do the action now. version is the one that the caller has seen.
func Refuse(a Action, f Facts, c Conditions, who Caller, version uint64, now time.Time) Refusal {
	switch {
	case !who.MayWork:
		return Refusal{Why: WhyForbidden}
	case version != f.Version:
		return Refusal{Why: WhyCaseChanged}
	case !f.allows(a):
		return Refusal{Why: WhyIllegalTransition}
	case a == ActionStartWork, a == ActionWithdrawWork:
		return Refusal{}
	case !c.Proof.ChecksAllowed:
		return Refusal{Why: WhyNoOwnershipProof}
	case a == ActionClaimFix:
		return Refusal{} // The scheduler starts its runs, within the limits of traffic.
	case f.Undecided < ReproduceAttempts:
		return Refusal{Why: WhyAutomaticRetriesLeft}
	case f.Running != nil:
		return Refusal{Why: WhyCheckRunning}
	case now.Before(c.SpacingUntil):
		return Refusal{WhyCheckSpacing, c.SpacingUntil}
	case c.QuotaExceeded:
		return Refusal{WhyRunQuotaExceeded, c.QuotaUntil}
	}
	return Refusal{}
}

func (f Facts) allows(a Action) bool {
	switch a {
	case ActionStartWork:
		return f.State == evidence.StateConfirmed
	case ActionWithdrawWork:
		return f.State == evidence.StateRemediating
	case ActionClaimFix:
		return f.State == evidence.StateConfirmed || f.State == evidence.StateRemediating
	case ActionCheckAgain:
		return f.State == evidence.StateNew && f.Check != nil
	}
	return false
}

// Act does what the caller asks, or returns a Refusal as its error. The change of check_again has no events: the run has
// its entry when it ends, and After.Running is what to store with it, together with the id that the caller gives it.
func Act(a Action, f Facts, c Conditions, who Caller, version uint64, next Entry) (Change, error) {
	if refusal := Refuse(a, f, c, who, version, next.At); !refusal.Allowed() {
		return Change{}, refusal
	}
	change := Change{After: f}
	var err error
	switch a {
	case ActionStartWork:
		_, err = change.append(next, &evidence.CaseEvent{
			Event: evidence.CaseStateChanged, To: evidence.StateRemediating, Reason: ReasonWorkStarted,
		})
		change.After.WorkBy = who.Actor
	case ActionWithdrawWork:
		_, err = change.append(next, &evidence.CaseEvent{
			Event: evidence.CaseStateChanged, To: evidence.StateConfirmed, Reason: ReasonWorkWithdrawn,
		})
	case ActionClaimFix:
		snapshot := c.Policy.Snapshot()
		_, err = change.append(next, &evidence.CaseEvent{
			Event: evidence.CaseFixClaimed, To: evidence.StateVerifying, PolicySnapshot: &snapshot,
		})
		change.After.Claim = &Claim{Entry: change.After.Entered, Policy: snapshot}
	case ActionCheckAgain:
		change.After, err = f.started(c, next.At)
	default:
		err = fmt.Errorf("cases: unknown action %q", a)
	}
	if err != nil {
		return Change{}, err
	}
	return change, nil
}
