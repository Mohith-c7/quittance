package cases

import (
	"fmt"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

// The decisions about a case are in facts.go, schedule.go, conclude.go, act.go and view.go. They are functions of Facts,
// Conditions and the time that the caller gives: whoever calls them reads the facts after taking the lock of the ledger,
// appends the events of the Change and stores its After in the same transaction. docs/decisions/0015-case-decisions.md
// has the reasons.

// Entry is an entry of the ledger and the time under its signature. For a decision that appends, it is the entry that
// comes next: the head plus one, and the time that the ledger will write.
type Entry struct {
	Seq uint64
	At  time.Time
}

func (e Entry) IsZero() bool { return e.Seq == 0 }

// Facts is what the decisions know about one case. "Since it became so" means since Entered.
type Facts struct {
	State evidence.State
	// Entered is the entry that brought the case into its state. A reproduction verdict that leaves a case new does not
	// count. It tells two stays in one state apart.
	Entered  Entry
	Version  uint64 // the newest entry of the case
	Created  Entry
	Severity evidence.Severity
	// Check is what the created event says to check. It is nil for a case without a recipe.
	Check *rules.Check

	// Running is the run under way that was created since the case became so, or nil.
	Running *Run
	// Last is the last run that was applied since the case became so, or nil.
	Last *LastRun
	// Undecided counts the runs in a row up to Last that ended without a verdict, since the case became so. On a closed case
	// a finding starts the count again: only failures of the runs created after it delay its answer.
	Undecided int
	// Suspended is the watch_suspended entry that no watch_resumed followed since the case became so.
	Suspended Entry

	// Confirmed is the run that last confirmed the exposure, by a reproduction or a regression. Its Seq is the entry.
	Confirmed   rules.Run
	ConfirmedAt time.Time
	// DueAt is when the policy wants the case closed. Zero if there is no such time.
	DueAt time.Time

	WorkBy evidence.Actor // who started work; only while remediating
	Claim  *Claim         // only while verifying and closed_verified
	Watch  *Watch         // only while closed_verified
}

// LastRun is what matters about a run that has ended.
type LastRun struct {
	CreatedAt, EndedAt time.Time
	// SawExposure is set if at least one vantage point reported the exposure.
	SawExposure bool
	Entry       Entry // zero for a re-check that could not tell, which has no entry
}

// Claim is a claimed fix and the attempt to verify it.
type Claim struct {
	Entry  Entry
	Policy evidence.PolicySnapshot
	// Counted are the clean runs since the last observation that saw the exposure.
	Counted []rules.Run
	LastRun Entry // the last verification_run; zero before the first
}

// EndsAt is when the attempt has stalled unless the case is closed. The window is part of the snapshot, so a change
// of the policy does not move it.
func (c Claim) EndsAt() time.Time { return c.Entry.At.Add(seconds(c.Policy.WindowSeconds)) }

// Watch is the regression watch over a verified closure.
type Watch struct {
	// Since is when the closure or the latest clean re-check was recorded. A re-check must be newer.
	Since time.Time
	DueAt time.Time // the nextRecheckDueAt of that entry
	// FindingAt is when the latest finding arrived that no re-check created after it has answered, or zero.
	FindingAt time.Time
}

// Run is what has to be stored with a run when it is created, to decide later what its verdict is for.
type Run struct {
	// ID is the runId, which the vantage points sign. The decisions make no ids: whoever stores a new run sets it, and
	// Conclude refuses a run without one. The time does not identify a run, because that of the ledger can stand still.
	ID      evidence.ID
	Purpose evidence.Purpose
	// State and Entered name the stay of the case that the run is about. The state alone is not enough: a case can leave
	// it and come back while a run is under way.
	State     evidence.State
	Entered   uint64
	Quorum    evidence.QuorumPolicy // stays as it is when the policy changes
	CreatedAt time.Time
}

// Conditions are facts from outside the case.
type Conditions struct {
	Proof Proof
	// Policy is the policy in force.
	Policy evidence.Policy
	// VantagePoints counts those that report and whose clock is within the bound.
	VantagePoints int
	// SpacingUntil is until when the host name must be left alone after its last check. Zero or past if it need not.
	SpacingUntil time.Time
	// QuotaExceeded is set if the quota of runs is used up, and QuotaUntil is when it no longer is, if that is known.
	QuotaExceeded bool
	QuotaUntil    time.Time
}

// Proof is the proof of the domain. internal/assets decides whether it holds.
type Proof struct {
	ChecksAllowed bool
	// EndedAt is when checks stopped being allowed, also by removing the domain. Zero if they never were.
	EndedAt time.Time
	Entry   Entry // the entry that last proved, renewed or ended it, or zero
}

// Change is what a decision does to a case.
type Change struct {
	// Events are the entries to append, in this order and without others between them. The caller adds the host name, the
	// id and the fingerprint of the case, the header and the actor: the person who acted, or the system.
	Events []*evidence.CaseEvent
	After  Facts
}

// purposes says which run a state needs. The other states need none that starts by itself.
var purposes = map[evidence.State]evidence.Purpose{
	evidence.StateNew:            evidence.PurposeReproduce,
	evidence.StateVerifying:      evidence.PurposeVerifyFix,
	evidence.StateClosedVerified: evidence.PurposeRegression,
}

// purpose returns the run that decides the case in its state, if one does.
func (f Facts) purpose() (evidence.Purpose, bool) {
	p, ok := purposes[f.State]
	return p, ok && f.Check != nil
}

// needsCheck reports whether the case cannot go on, or its closure be watched, without a check. A claim starts one, so a
// confirmed case needs it too (ADR 0012, decision 18).
func (f Facts) needsCheck() bool {
	_, runs := f.purpose()
	return runs || f.State == evidence.StateConfirmed || f.State == evidence.StateRemediating
}

// quorum returns the quorum of the next run. That of a verification was fixed when the fix was claimed.
func (f Facts) quorum(c Conditions) evidence.QuorumPolicy {
	if f.State == evidence.StateVerifying {
		return f.Claim.Policy.Quorum()
	}
	return c.Policy.Quorum()
}

// started returns the case with a new run under way, which has no id yet.
func (f Facts) started(c Conditions, now time.Time) (Facts, error) {
	purpose, ok := f.purpose()
	if !ok || f.Running != nil {
		return Facts{}, fmt.Errorf("cases: a case that is %s cannot start a run now", f.State)
	}
	f.Running = &Run{Purpose: purpose, State: f.State, Entered: f.Entered.Seq, Quorum: f.quorum(c), CreatedAt: now}
	return f, nil
}

// append adds an event to the change. It moves the case if the event has a target state.
func (c *Change) append(next Entry, e *evidence.CaseEvent) (Entry, error) {
	at := Entry{Seq: next.Seq + uint64(len(c.Events)), At: next.At}
	if e.To != "" {
		e.From = c.After.State
		if err := rules.CheckTransition(e.Event, e.From, e.To); err != nil {
			return Entry{}, fmt.Errorf("cases: %w", err)
		}
		if e.To != e.From {
			c.After.enter(e.To, at)
		}
	}
	c.Events = append(c.Events, e)
	c.After.Version = at.Seq
	return at, nil
}

// enter begins a new stay in a state. What belongs to the previous one ends with it, also a suspension: whether checks
// are allowed is looked at again as soon as the new state needs one.
func (f *Facts) enter(state evidence.State, at Entry) {
	f.State, f.Entered = state, at
	f.Running, f.Last, f.Undecided, f.Suspended, f.WorkBy = nil, nil, 0, Entry{}, evidence.Actor{}
	if state != evidence.StateVerifying && state != evidence.StateClosedVerified {
		f.Claim = nil
	}
	f.Watch = nil
	if !hasDueDate(state) {
		f.DueAt = time.Time{}
	}
}

// confirm notes the run that the entry at has recorded and that confirmed the exposure. The time to close it starts again.
func (f *Facts) confirm(run rules.Run, at Entry, policy evidence.Policy) {
	f.Confirmed, f.ConfirmedAt = run, at.At
	f.DueAt = dueAt(at.At, f.Severity, policy.SLADays)
}

// hasDueDate reports whether the policy sets a time to close a case in this state: it is confirmed and not closed.
func hasDueDate(state evidence.State) bool {
	return state == evidence.StateConfirmed || state == evidence.StateRemediating || state == evidence.StateVerifying
}

// dueAt returns the end of the days that the policy gives for the severity, or zero for info, which has none.
func dueAt(confirmed time.Time, severity evidence.Severity, days evidence.SLADays) time.Time {
	var n int
	switch severity {
	case evidence.SeverityCritical:
		n = days.Critical
	case evidence.SeverityHigh:
		n = days.High
	case evidence.SeverityMedium:
		n = days.Medium
	case evidence.SeverityLow:
		n = days.Low
	default:
		return time.Time{}
	}
	return confirmed.Add(time.Duration(n) * 24 * time.Hour)
}

func seconds(n int64) time.Duration { return time.Duration(n) * time.Second }

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
