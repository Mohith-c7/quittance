package cases

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
)

// callers are the roles, with the permissions of ADR 0012, decision 2.
var callers = map[string]Caller{
	"admin":    {Actor: evidencetest.User("admin"), MayWork: true, MayProve: true},
	"approver": {Actor: evidencetest.User("approver"), MayWork: true, MayProve: true},
	"analyst":  analyst,
	"viewer":   {Actor: evidencetest.User("viewer")},
	"operator": {Actor: evidencetest.User("operator"), Operator: true}, // a viewer who runs the installation
}

func TestActionsByStateAndRole(t *testing.T) {
	t.Parallel()
	for _, state := range evidence.States() {
		c := inState(t, state)
		if state == evidence.StateNew {
			for range ReproduceAttempts {
				c.run(undecided, undecided)
			}
		}
		want := map[Action]evidence.State{} // where the action leads
		switch state {
		case evidence.StateNew:
			want[ActionCheckAgain] = evidence.StateNew
		case evidence.StateConfirmed:
			want[ActionStartWork], want[ActionClaimFix] = evidence.StateRemediating, evidence.StateVerifying
		case evidence.StateRemediating:
			want[ActionWithdrawWork], want[ActionClaimFix] = evidence.StateConfirmed, evidence.StateVerifying
		}
		for role, who := range callers {
			for _, a := range Actions() {
				why := WhyIllegalTransition
				to, legal := want[a]
				if legal {
					why = ""
				}
				if role == "viewer" || role == "operator" {
					why = WhyForbidden
				}
				change, err := Act(a, c.f, c.w.cond, who, c.f.Version, c.w.next())
				var refusal Refusal
				if err != nil && !errors.As(err, &refusal) {
					t.Fatal(err)
				}
				if refusal.Why != why || !refusal.RetryAt.IsZero() {
					t.Errorf("%s, %s, %s: refused because of %q, want %q", state, role, a, refusal.Why, why)
				}
				if why == "" && change.After.State != to {
					t.Errorf("%s, %s, %s: the case is %s, want %s", state, role, a, change.After.State, to)
				}
				if why != "" && !reflect.DeepEqual(change, Change{}) {
					t.Errorf("%s, %s, %s: refused with a change", state, role, a)
				}
			}
		}
	}
	// Nothing says what to check in a case without a recipe.
	c := inState(t, evidence.StateUnverifiable)
	c.f.State = evidence.StateNew
	if r := Refuse(ActionCheckAgain, c.f, c.w.cond, analyst, c.f.Version, c.w.now); r.Why != WhyIllegalTransition {
		t.Errorf("without a recipe: %q", r.Why)
	}
	if r := Refuse("close", c.f, c.w.cond, analyst, c.f.Version, c.w.now); r.Why != WhyIllegalTransition {
		t.Errorf("an unknown action: %q", r.Why)
	}
}

// The reasons apply in the order of the contract: each row adds one that comes before those of the rows above it.
func TestOrderOfTheReasons(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateNew)
	for range ReproduceAttempts {
		c.run(undecided)
	}
	f, cond, who, version := c.f, c.w.cond, analyst, c.f.Version
	expect := func(why Why, retryAt time.Time) {
		t.Helper()
		if r := Refuse(ActionCheckAgain, f, cond, who, version, c.w.now); r.Why != why || !r.RetryAt.Equal(retryAt) {
			t.Errorf("%+v, want %s, %s", r, why, retryAt)
		}
	}
	expect("", time.Time{})
	cond.QuotaExceeded = true
	expect(WhyRunQuotaExceeded, time.Time{}) // Nobody knows when a run in the queue ends.
	cond.QuotaUntil = c.w.now.Add(hour)
	expect(WhyRunQuotaExceeded, cond.QuotaUntil)
	cond.SpacingUntil = c.w.now
	expect(WhyRunQuotaExceeded, cond.QuotaUntil) // The spacing is over at its end.
	cond.SpacingUntil = c.w.now.Add(1)
	expect(WhyCheckSpacing, cond.SpacingUntil)
	f.Running = &Run{}
	expect(WhyCheckRunning, time.Time{})
	f.Undecided--
	expect(WhyAutomaticRetriesLeft, time.Time{})
	cond.Proof.ChecksAllowed = false
	expect(WhyNoOwnershipProof, time.Time{})
	f.State = evidence.StateNotReproduced
	expect(WhyIllegalTransition, time.Time{})
	version--
	expect(WhyCaseChanged, time.Time{})
	who = callers["viewer"]
	expect(WhyForbidden, time.Time{})
}

// A claim needs the proof, and nothing else that a run needs: its runs start by themselves when they can. Work needs none
// of it.
func TestWhatAClaimNeeds(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateConfirmed)
	c.w.cond.SpacingUntil, c.w.cond.QuotaExceeded, c.w.cond.VantagePoints = c.w.now.Add(hour), true, 0
	if r := Refuse(ActionClaimFix, c.f, c.w.cond, analyst, c.f.Version, c.w.now); !r.Allowed() {
		t.Errorf("%+v", r)
	}
	c.w.cond.Proof.ChecksAllowed = false
	if r := Refuse(ActionClaimFix, c.f, c.w.cond, analyst, c.f.Version, c.w.now); r.Why != WhyNoOwnershipProof {
		t.Errorf("without a proof: %+v", r)
	}
	if r := Refuse(ActionStartWork, c.f, c.w.cond, analyst, c.f.Version, c.w.now); !r.Allowed() {
		t.Errorf("work without a proof: %+v", r)
	}
}

func TestWhatActionsRecord(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateConfirmed)
	last := func() *evidence.CaseEvent {
		t.Helper()
		p, err := c.w.l.Entries[len(c.w.l.Entries)-1].Statement()
		if err != nil {
			t.Fatal(err)
		}
		return p.(*evidence.CaseEvent)
	}
	due := c.f.DueAt
	c.w.pass(hour)
	c.mustAct(ActionStartWork)
	if e := last(); e.Reason != "work_started" || !isSame(c.f.WorkBy, analyst.Actor) || !c.f.DueAt.Equal(due) {
		t.Errorf("%+v, work by %+v, due %s", e, c.f.WorkBy, c.f.DueAt)
	}
	// Anybody with the permission may withdraw it (contract, withdrawWork).
	if err := c.act(ActionWithdrawWork, callers["approver"]); err != nil {
		t.Fatal(err)
	}
	if e := last(); e.Reason != "work_withdrawn" || c.f.WorkBy != (evidence.Actor{}) || !c.f.DueAt.Equal(due) {
		t.Errorf("%+v, work by %+v, due %s", e, c.f.WorkBy, c.f.DueAt)
	}
	c.mustAct(ActionClaimFix)
	if e := last(); e.Event != evidence.CaseFixClaimed || *e.PolicySnapshot != c.w.cond.Policy.Snapshot() || !c.f.DueAt.Equal(due) {
		t.Errorf("%+v, due %s", e, c.f.DueAt)
	}
	c.w.verify(nil)

	// A check by hand has no entry before it ends.
	c = inState(t, evidence.StateNew)
	for range ReproduceAttempts {
		c.run(undecided)
	}
	change, err := Act(ActionCheckAgain, c.f, c.w.cond, analyst, c.f.Version, c.w.next())
	if err != nil || len(change.Events) > 0 || change.After.Running == nil || change.After.Running.Purpose != evidence.PurposeReproduce {
		t.Errorf("%+v, %v", change, err)
	}
}

func TestDueDates(t *testing.T) {
	t.Parallel()
	const day = 24 * hour
	days := map[evidence.Severity]time.Duration{ // of evidencetest.DefaultPolicy
		evidence.SeverityCritical: 7 * day, evidence.SeverityHigh: 14 * day, evidence.SeverityMedium: 30 * day,
		evidence.SeverityLow: 90 * day, evidence.SeverityInfo: 0,
	}
	confirmed := func(severity evidence.Severity) *tracked {
		c := newWorld(t).open("db.example.com", 5432, severity)
		if !c.f.DueAt.IsZero() {
			t.Errorf("%s: a claim that nobody checked is due", severity)
		}
		c.run(exposed, exposed)
		return c
	}
	for severity, want := range days {
		c := confirmed(severity)
		if want == 0 && !c.f.DueAt.IsZero() || want > 0 && c.f.DueAt.Sub(c.w.now) != want {
			t.Errorf("%s: due in %s, want %s", severity, c.f.DueAt.Sub(c.w.now), want)
		}
	}

	// A higher severity counts from the same confirmation; a lower one and a longer policy change nothing.
	c := confirmed(evidence.SeverityInfo)
	at := c.f.ConfirmedAt
	c.w.pass(hour)
	c.found(evidence.SeverityMedium)
	if c.f.DueAt.Sub(at) != 30*day {
		t.Errorf("from info to medium: %s", c.f.DueAt.Sub(at))
	}
	longer := evidencetest.DefaultPolicy()
	longer.SLADays.High = 300
	c.w.setPolicy(longer)
	for _, severity := range []evidence.Severity{evidence.SeverityLow, evidence.SeverityHigh} {
		c.found(severity)
		if c.f.DueAt.Sub(at) != 30*day {
			t.Errorf("after a finding that is %s: %s", severity, c.f.DueAt.Sub(at))
		}
	}
	c.found(evidence.SeverityCritical)
	if c.f.DueAt.Sub(at) != 7*day {
		t.Errorf("critical: %s", c.f.DueAt.Sub(at))
	}

	// A fix that failed does not give more time. A closure ends it, and a regression starts it again.
	c.mustAct(ActionClaimFix)
	c.run(exposed, exposed)
	if c.f.State != evidence.StateConfirmed || c.f.DueAt.Sub(at) != 7*day {
		t.Errorf("after a failed fix: %s, %s", c.f.State, c.f.DueAt.Sub(at))
	}
	c.mustAct(ActionClaimFix)
	for c.f.State == evidence.StateVerifying {
		c.run(clean, clean)
	}
	if !c.f.DueAt.IsZero() {
		t.Errorf("a closed case is due at %s", c.f.DueAt)
	}
	c.found(evidence.SeverityCritical)
	if !c.f.DueAt.IsZero() {
		t.Errorf("a finding on a closed case makes it due at %s", c.f.DueAt)
	}
	c.run(exposed, exposed)
	if c.f.DueAt.Sub(c.w.now) != 7*day {
		t.Errorf("after a regression: due in %s", c.f.DueAt.Sub(c.w.now))
	}
	c.w.verify(nil)
}

// Found records what Attach decides, in every state.
func TestFindingsInEveryState(t *testing.T) {
	t.Parallel()
	for _, state := range evidence.States() {
		c := inState(t, state)
		before := c.f
		c.w.pass(hour)
		c.found(evidence.SeverityCritical)
		want := state
		switch state {
		case evidence.StateNotReproduced, evidence.StateClosedAttested:
			want = evidence.StateNew
		}
		if c.f.State != want || c.f.Severity != evidence.SeverityCritical || c.f.Version == before.Version {
			t.Errorf("%s: %+v", state, c.f)
		}
		if p := c.plan(); want == evidence.StateNew && state != want && (p.Do != DoRun || c.f.Undecided != 0) {
			t.Errorf("%s: the case is not checked again: %+v", state, p)
		}
		c.w.verify(nil)
	}
}

// One caller that never stops leaves the others in the organisation some room to act.
func TestOneCallerCannotUseUpTheActionsOfADay(t *testing.T) {
	if most := actionBurst + int(actionPeriod/actionEvery); most >= maxPeriodActions {
		t.Errorf("one caller can act %d times in %s, and the organisation %d times", most, actionPeriod, maxPeriodActions)
	}
}
