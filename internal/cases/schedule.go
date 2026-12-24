package cases

import (
	"fmt"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// When runs start. docs/decisions/0015-case-decisions.md, section 2, gives the reasons in full.
const (
	// ReproduceAttempts is how often a new case is checked by itself. The last attempt starts 4 h 35 min after the first:
	// long enough to outlast a restart, a deployment and most outages, short enough that a person hears of a case that
	// cannot be decided on the same day.
	ReproduceAttempts = 4

	// Delays after a run that could not tell. The first is that of the largest error of a clock that recipes.md, section
	// 5.3, lets pass: observations by a clock that is behind may have been refused as older than the claim. The second
	// outlasts a rolling deployment and common DNS lifetimes, the third most outages.
	firstRetryDelay  = 5 * time.Minute
	secondRetryDelay = 30 * time.Minute
	laterRetryDelay  = 4 * time.Hour

	// runLead is the time between the entry that a run answers and the run. An observation that began before that entry,
	// by the clock of the vantage point, cannot be used (evidence-spec.md, section 4.2), and clocks differ a little.
	runLead = 5 * time.Second

	// intervalMargin is added to the minimum interval when the run is planned that can close a case. The interval is
	// measured by the clocks of the vantage points; without a margin, one second of difference would cost another run.
	intervalMargin = time.Minute

	// runAllowance is the time that a run may take until its last observation is finished: 45 s for a job
	// (internal/recipes), and the rest until a vantage point asks for it.
	runAllowance = 2 * time.Minute
)

// Do is what has to happen to a case without anybody asking for it.
type Do string

const (
	DoNothing Do = "nothing"
	DoRun     Do = "run"     // start a run
	DoStall   Do = "stall"   // end an attempt whose window is over
	DoSuspend Do = "suspend" // record that checks have stopped
	DoResume  Do = "resume"  // record that checks go on
)

// Wait says why the check that a case needs does not start.
type Wait string

const (
	WaitRunning       Wait = "running"        // a run is under way
	WaitProof         Wait = "proof"          // the proof of the domain does not hold
	WaitVantagePoints Wait = "vantage_points" // fewer are available than have to agree
	WaitQuota         Wait = "quota"          // the quota of runs is used up, nobody knows until when
	WaitPerson        Wait = "person"         // the automatic attempts are used up
	WaitWindow        Wait = "window"         // no further run would start before the attempt ends
)

// Reasons recorded with watch_suspended and watch_resumed.
const (
	ReasonNoOwnershipProof       = "no_ownership_proof"
	ReasonOwnershipProofRestored = "ownership_proof_restored"
)

// Plan is the next thing that happens to a case by itself. It changes with the facts and conditions, so whoever stores At
// to find the cases that are due works it out again whenever one of these changes.
type Plan struct {
	Do      Do
	At      time.Time        // zero if there is nothing to do
	Purpose evidence.Purpose // of the run, only for DoRun
	// Wait is set if the case needs a check that is not planned, also if Do is something else.
	Wait Wait
}

// Due reports whether the plan has to be carried out now.
func (p Plan) Due(now time.Time) bool { return p.Do != DoNothing && !now.Before(p.At) }

// Next returns what happens to the case next without anybody asking for it.
func Next(f Facts, c Conditions, now time.Time) Plan {
	purpose, ok := f.purpose()
	switch {
	case !ok:
		return Plan{Do: DoNothing}
	case f.Running != nil:
		// Its observations may lie inside the window, and it was made while the proof held. So everything waits for it.
		return Plan{Do: DoNothing, Wait: WaitRunning}
	case f.State == evidence.StateVerifying && !now.Before(f.Claim.EndsAt()):
		return Plan{Do: DoStall, At: f.Claim.EndsAt()}
	case f.watchable() && !c.Proof.ChecksAllowed && f.Suspended.IsZero():
		return Plan{Do: DoSuspend, At: now, Wait: WaitProof}
	case c.Proof.ChecksAllowed && !f.Suspended.IsZero():
		return Plan{Do: DoResume, At: now}
	case !c.Proof.ChecksAllowed:
		return f.withoutRun(WaitProof)
	}
	at, wait := f.nextRunAt(c)
	switch {
	case wait != "":
		return f.withoutRun(wait)
	case c.VantagePoints < f.quorum(c).M:
		// The verdict could only be inconclusive. Starting anyway would use up the attempts of a new case.
		return f.withoutRun(WaitVantagePoints)
	}
	at = later(at, c.SpacingUntil)
	if c.QuotaExceeded {
		at = later(at, c.QuotaUntil)
		if c.QuotaUntil.IsZero() && !at.After(now) {
			return f.withoutRun(WaitQuota)
		}
	}
	if f.State == evidence.StateVerifying && !at.Before(f.Claim.EndsAt()) {
		return f.withoutRun(WaitWindow)
	}
	return Plan{Do: DoRun, At: at, Purpose: purpose}
}

// watchable reports whether the ledger has to say when checks stop. It leads to expect them after a fix claim and after a
// closure. That a new case waits is shown by its reproduce status, and why, by the entries about the domain.
func (f Facts) watchable() bool {
	return f.State == evidence.StateVerifying || f.State == evidence.StateClosedVerified
}

// withoutRun is the plan of a case whose check cannot start. The window of an attempt goes on all the same.
func (f Facts) withoutRun(wait Wait) Plan {
	if f.State == evidence.StateVerifying {
		return Plan{Do: DoStall, At: f.Claim.EndsAt(), Wait: wait}
	}
	return Plan{Do: DoNothing, Wait: wait}
}

// nextRunAt returns when the state of the case wants the next run, before the limits of traffic.
func (f Facts) nextRunAt(c Conditions) (time.Time, Wait) {
	switch f.State {
	case evidence.StateNew:
		if f.Undecided >= ReproduceAttempts {
			return time.Time{}, WaitPerson
		}
		return later(f.Entered.At.Add(runLead), f.retryAt(laterRetryDelay)), ""
	case evidence.StateVerifying:
		return later(f.Claim.nextRunAt(), f.retryAt(laterRetryDelay)), ""
	default:
		return f.nextRecheckAt(seconds(c.Policy.RecheckIntervalSeconds)), ""
	}
}

// retryAt returns when to try again after the runs that could not tell, or zero if the last one could. rhythm is the delay
// once the quick retries are used up, and no delay is longer.
func (f Facts) retryAt(rhythm time.Duration) time.Time {
	delay := rhythm
	switch f.Undecided {
	case 0:
		return time.Time{}
	case 1:
		delay = min(firstRetryDelay, rhythm)
	case 2:
		delay = min(secondRetryDelay, rhythm)
	case 3:
		delay = min(laterRetryDelay, rhythm)
	}
	return f.Last.EndedAt.Add(delay)
}

// nextRunAt spreads K clean runs evenly over the minimum interval. The one that can close the case comes when the
// interval is over.
func (c Claim) nextRunAt() time.Time {
	clean := len(c.Counted)
	if clean == 0 {
		return c.Entry.At.Add(runLead)
	}
	first, interval := c.Counted[0].Time(), seconds(c.Policy.MinIntervalSeconds)
	if clean < c.Policy.K-1 {
		return first.Add(interval / time.Duration(c.Policy.K-1) * time.Duration(clean))
	}
	over := first.Add(interval)
	// If the window hardly leaves the time, a run without the margin is better than none.
	return later(over, earlier(over.Add(intervalMargin), c.EndsAt().Add(-runAllowance)))
}

// nextRecheckAt returns when a closed case is looked at again: at the time that the ledger states, or at once after a
// new finding. The watch has no last attempt. After the quick retries it goes back to its usual rhythm.
func (f Facts) nextRecheckAt(interval time.Duration) time.Time {
	at, finding := f.Watch.DueAt, f.Watch.FindingAt
	if !finding.IsZero() {
		at = later(earlier(at, finding), f.Watch.Since.Add(runLead))
		if f.Last == nil || finding.After(f.Last.CreatedAt) {
			return at // Nobody has looked since. The finding is news, so earlier failures do not delay it.
		}
	}
	return later(at, f.retryAt(interval))
}

// Carry carries out a plan that is due. A run has no entry before it ends; its Change has no events and After.Running is
// what to store with it, together with the id that the caller gives it.
func Carry(p Plan, f Facts, c Conditions, next Entry) (Change, error) {
	change := Change{After: f}
	var err error
	switch p.Do {
	case DoRun:
		change.After, err = f.started(c, next.At)
	case DoStall:
		_, err = change.append(next, &evidence.CaseEvent{
			Event: evidence.CaseStateChanged, To: evidence.StateConfirmed, Reason: evidence.ReasonVerificationStalled,
		})
	case DoSuspend:
		change.After.Suspended, err = change.append(next, &evidence.CaseEvent{Event: evidence.CaseWatchSuspended, Reason: ReasonNoOwnershipProof})
	case DoResume:
		_, err = change.append(next, &evidence.CaseEvent{Event: evidence.CaseWatchResumed, Reason: ReasonOwnershipProofRestored})
		change.After.Suspended = Entry{}
	default:
		err = fmt.Errorf("cases: the plan %q cannot be carried out", p.Do)
	}
	if err != nil {
		return Change{}, err
	}
	return change, nil
}
