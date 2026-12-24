package cases

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

// What each verdict does in each state that has runs.
func TestConclusions(t *testing.T) {
	t.Parallel()
	const reproduction, verification = evidence.CaseReproductionVerdict, evidence.CaseVerificationRun
	for _, tt := range []struct {
		state    evidence.State
		outcomes []evidence.Outcome
		to       evidence.State
		events   []evidence.CaseEventType
		reason   string // of the last event
		streak   int
	}{
		{evidence.StateNew, []evidence.Outcome{exposed, exposed, clean}, evidence.StateConfirmed, []evidence.CaseEventType{reproduction}, "", 0},
		{evidence.StateNew, []evidence.Outcome{clean, clean, undecided}, evidence.StateNotReproduced, []evidence.CaseEventType{reproduction}, "", 0},
		{evidence.StateNew, []evidence.Outcome{exposed, clean, clean}, evidence.StateNew, []evidence.CaseEventType{reproduction}, "", 0},
		{evidence.StateNew, nil, evidence.StateNew, []evidence.CaseEventType{reproduction}, "", 0},
		// The verification has one clean run before.
		{evidence.StateVerifying, []evidence.Outcome{clean, clean, undecided}, evidence.StateVerifying, []evidence.CaseEventType{verification}, "", 2},
		{evidence.StateVerifying, []evidence.Outcome{clean, undecided, undecided}, evidence.StateVerifying, []evidence.CaseEventType{verification}, "", 1},
		{evidence.StateVerifying, []evidence.Outcome{clean, clean, exposed}, evidence.StateVerifying, []evidence.CaseEventType{verification}, "", 0},
		{evidence.StateVerifying, []evidence.Outcome{exposed, exposed, clean}, evidence.StateConfirmed,
			[]evidence.CaseEventType{verification, evidence.CaseStateChanged}, "still_exposed", 0},
		{evidence.StateClosedVerified, []evidence.Outcome{clean, clean, clean}, evidence.StateClosedVerified, []evidence.CaseEventType{evidence.CaseRecheckClean}, "", 0},
		{evidence.StateClosedVerified, []evidence.Outcome{exposed, clean, clean}, evidence.StateClosedVerified, nil, "", 0},
		{evidence.StateClosedVerified, []evidence.Outcome{exposed, exposed, clean}, evidence.StateConfirmed, []evidence.CaseEventType{evidence.CaseRegression}, "", 0},
	} {
		c := inState(t, tt.state)
		if tt.state == evidence.StateVerifying {
			c.run(clean, clean)
		}
		before := c.f
		c.wait()
		ended := c.observe(tt.outcomes...)
		c.w.pass(5 * time.Second)
		change, applied, err := Conclude(c.f, c.w.cond, ended, c.w.next())
		if err != nil || !applied {
			t.Errorf("%s %v: %t, %v", tt.state, tt.outcomes, applied, err)
			continue
		}
		var events []evidence.CaseEventType
		for _, e := range change.Events {
			events = append(events, e.Event)
			if e.CleanStreak != nil && *e.CleanStreak != tt.streak {
				t.Errorf("%s %v: streak %d, want %d", tt.state, tt.outcomes, *e.CleanStreak, tt.streak)
			}
		}
		if change.After.State != tt.to || !reflect.DeepEqual(events, tt.events) {
			t.Errorf("%s %v: %s by %v, want %s by %v", tt.state, tt.outcomes, change.After.State, events, tt.to, tt.events)
		}
		if n := len(change.Events); n > 0 && change.Events[n-1].Reason != tt.reason {
			t.Errorf("%s %v: reason %q", tt.state, tt.outcomes, change.Events[n-1].Reason)
		}
		if change.After.Running != nil {
			t.Errorf("%s %v: a run is still under way", tt.state, tt.outcomes)
		}
		if tt.to == evidence.StateConfirmed && tt.reason == "" && (change.After.Confirmed.Seq != change.After.Version || !change.After.ConfirmedAt.Equal(c.w.now)) {
			t.Errorf("%s %v: confirmed by %d at %s", tt.state, tt.outcomes, change.After.Confirmed.Seq, change.After.ConfirmedAt)
		}
		if tt.reason == ReasonStillExposed && !reflect.DeepEqual(change.After.Confirmed, before.Confirmed) {
			t.Errorf("a failed fix replaced the entry that confirmed the exposure")
		}
		c.store(change, evidence.SystemActor())
		c.w.verify(nil)
	}
}

// A verdict for a state that the case has left changes nothing, also if the case is back in that state (ARCHITECTURE.md,
// section 4). Nor does a run that is reported twice.
func TestAVerdictThatComesTooLateIsIgnored(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateVerifying)
	c.wait()
	late := c.observe(exposed, exposed, exposed)
	ignored := func(when string) {
		t.Helper()
		before := c.f
		change, applied, err := Conclude(c.f, c.w.cond, late, c.w.next())
		if err != nil || applied || len(change.Events) > 0 || !reflect.DeepEqual(change.After, before) {
			t.Errorf("%s: applied %t, %d events, %v", when, applied, len(change.Events), err)
		}
	}
	// The case leaves the state while the run is under way. Nothing does this today; phase 5 may.
	change := Change{After: c.f}
	if _, err := change.append(c.w.next(), &evidence.CaseEvent{
		Event: evidence.CaseStateChanged, To: evidence.StateConfirmed, Reason: evidence.ReasonVerificationStalled,
	}); err != nil {
		t.Fatal(err)
	}
	c.store(change, evidence.SystemActor())
	ignored("after leaving the state")
	c.w.pass(minute)
	c.mustAct(ActionClaimFix)
	ignored("in a second attempt")
	stay := c.f
	c.f.Running = &late.Run // As if the caller had not noticed that the run belongs to the first attempt.
	ignored("in a second attempt, given as its run")
	c.f = stay
	c.wait()
	ignored("with another run under way")
	c.conclude(clean, clean)
	late = c.allRuns[len(c.allRuns)-1]
	ignored("a second time")
	c.w.verify(nil)
}

func TestARunThatCannotBeRecordedIsRefused(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change func(c *tracked, r *Concluded)
		want   string
	}{
		"another verdict":          {func(_ *tracked, r *Concluded) { r.Verdict.Verdict = exposed }, "its verdict is exposed"},
		"another reason":           {func(_ *tracked, r *Concluded) { r.Verdict.Reason = evidence.ReasonSplit }, "its verdict is"},
		"another purpose":          {func(_ *tracked, r *Concluded) { r.Verdict.Purpose = evidence.PurposeReproduce }, "needs verify_fix"},
		"made for another purpose": {func(_ *tracked, r *Concluded) { r.Run.Purpose = evidence.PurposeRegression }, "needs verify_fix"},
		"another quorum":           {func(_ *tracked, r *Concluded) { r.Verdict.Policy = evidence.QuorumPolicy{M: 1, N: 1} }, "its quorum"},
		"quorum of the policy": {func(_ *tracked, r *Concluded) {
			q := evidence.QuorumPolicy{M: 1, N: 1}
			r.Verdict.Policy, r.Run.Quorum = q, q
		}, "that of the fix claim"},
		"an observation is missing": {func(_ *tracked, r *Concluded) { r.Observations = r.Observations[1:] }, "refers to 3 observations"},
		"another observation":       {func(_ *tracked, r *Concluded) { r.Observations[0].Digest = evidence.Digest{} }, "does not repeat"},
		"another outcome":           {func(_ *tracked, r *Concluded) { r.Observations[0].Outcome = exposed }, "does not repeat"},
		"older than the claim":      {func(c *tracked, r *Concluded) { r.Observations[0].StartedAt = c.f.Claim.Entry.At.Add(-1) }, "observation-time"},
		"finished after the entry":  {func(c *tracked, r *Concluded) { r.Observations[0].FinishedAt = c.w.now.Add(1) }, "finished after"},
		"another target":            {func(_ *tracked, r *Concluded) { r.Observations[0].Check.Target = "www.example.com" }, "observation-mismatch"},
		"two by one vantage point": {func(_ *tracked, r *Concluded) {
			r.Verdict.Observations[1].VantageID = r.Verdict.Observations[0].VantageID
			r.Observations[1].VantageID = r.Observations[0].VantageID
		}, "duplicate-vantage"},
		"attributed to another vantage point": {func(_ *tracked, r *Concluded) {
			r.Verdict.Observations[1].VantageID = evidencetest.ID("another")
		}, "attributes it to"},
		"one observation twice": {func(_ *tracked, r *Concluded) {
			r.Verdict.Observations[1].EnvelopeDigest, r.Observations[1] = r.Verdict.Observations[0].EnvelopeDigest, r.Observations[0]
		}, "attributes it to"},
		"two answers to one job": {func(_ *tracked, r *Concluded) { r.Observations[1].JobID = r.Observations[0].JobID }, "answer job"},
		"of another run":         {func(_ *tracked, r *Concluded) { r.Observations[2].RunID = evidencetest.ID("another") }, "was made in run"},
		"verdict of another run": {func(_ *tracked, r *Concluded) { r.Verdict.RunID = evidencetest.ID("another") }, "is that of run"},
		"more than are eligible": {func(_ *tracked, r *Concluded) { r.Verdict.EligibleVantages = 2 }, "too-many-observations"},
	} {
		c := inState(t, evidence.StateVerifying)
		c.wait()
		ended := c.observe(clean, clean, clean)
		c.w.pass(5 * time.Second)
		if _, _, err := Conclude(c.f, c.w.cond, ended, c.w.next()); err != nil {
			t.Fatal(err)
		}
		tt.change(c, &ended)
		if change, applied, err := Conclude(c.f, c.w.cond, ended, c.w.next()); err == nil || applied || len(change.Events) > 0 || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: applied %t, %v", name, applied, err)
		}
	}
}

// The time of the ledger stands still while the clock is behind its last entry. Two runs then have the same time, and the
// result of the first, delivered again, must not become that of the second.
func TestARunIsKnownByItsIDAndNotByItsTime(t *testing.T) {
	t.Parallel()
	c := verifyingWith(t, 4, 0, 24*hour)
	c.w.pass(runLead)
	now := c.w.now
	started := func() {
		change, err := Carry(Plan{Do: DoRun}, c.f, c.w.cond, c.w.next())
		if err != nil {
			t.Fatal(err)
		}
		c.store(change, evidence.SystemActor())
	}
	started()
	first := c.observe(clean, clean)
	for i := range first.Observations { // Finished at the time at which the clock stands.
		first.Observations[i].FinishedAt = now
	}
	conclude := func() (Change, bool) {
		change, applied, err := Conclude(c.f, c.w.cond, first, c.w.next())
		if err != nil {
			t.Fatal(err)
		}
		return change, applied
	}
	change, applied := conclude()
	if !applied {
		t.Fatal("the first run was not applied")
	}
	c.f = change.After
	started()
	if !c.f.Running.CreatedAt.Equal(first.Run.CreatedAt) || c.f.Running.ID == first.Run.ID {
		t.Fatalf("%+v and %+v", c.f.Running, first.Run)
	}
	if change, applied := conclude(); applied || len(change.Events) > 0 || len(change.After.Claim.Counted) != 1 {
		t.Errorf("the first run was applied again: %d clean runs", len(change.After.Claim.Counted))
	}
	c.f.Running.ID = evidence.ID{}
	if _, applied, err := Conclude(c.f, c.w.cond, first, c.w.next()); err == nil || applied {
		t.Errorf("a run without an id: applied %t, %v", applied, err)
	}
}

// A re-check has to be newer than the closure and the re-check before it, although the case entered its state long ago.
func TestARecheckMustBeNewerThanTheLastOne(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateClosedVerified)
	c.run(clean, clean)
	c.wait()
	ended := c.observe(clean, clean)
	ended.Observations[0].StartedAt = c.f.Watch.Since.Add(-1)
	c.w.pass(5 * time.Second)
	_, _, err := Conclude(c.f, c.w.cond, ended, c.w.next())
	if v, ok := errors.AsType[*rules.Violation](err); !ok || v.Code != rules.ObservationTime {
		t.Errorf("%v", err)
	}
}

// verifyingWith returns a case at the start of a verification that needs k clean runs over the interval.
func verifyingWith(t *testing.T, k int, interval, window time.Duration) *tracked {
	t.Helper()
	w := newWorld(t)
	w.setPolicy(withPolicy(k, interval, window))
	c := w.open("db.example.com", 5432, evidence.SeverityHigh)
	c.run(exposed, exposed)
	c.mustAct(ActionClaimFix)
	return c
}

// at runs a check that starts at the given time after the claim. Its observations end 2 seconds later. It does not ask for the
// plan, because the boundaries lie where no run would be planned.
func (c *tracked) at(after time.Duration, outcomes ...evidence.Outcome) {
	c.w.t.Helper()
	c.w.now = c.f.Claim.Entry.At.Add(after)
	started, err := c.f.started(c.w.cond, c.w.now)
	if err != nil {
		c.w.t.Fatal(err)
	}
	c.f = started
	c.conclude(outcomes...)
}

func (c *tracked) want(state evidence.State, cleanRuns int, when string) {
	c.w.t.Helper()
	got := 0
	if c.f.Claim != nil {
		got = len(c.f.Claim.Counted)
	}
	if c.f.State != state || got != cleanRuns {
		c.w.t.Errorf("%s: the case is %s with %d clean runs, want %s with %d", when, c.f.State, got, state, cleanRuns)
	}
}

func TestClosureNeedsExactlyKRuns(t *testing.T) {
	t.Parallel()
	c := verifyingWith(t, 3, hour, 24*hour)
	c.at(minute, clean, clean)
	c.at(2*hour, clean, clean) // The interval is over, but this is the second run.
	c.want(evidence.StateVerifying, 2, "K - 1 runs")
	c.at(3*hour, clean, clean)
	c.want(evidence.StateClosedVerified, 3, "K runs")
	if r := c.w.verify(nil); len(r.Closures) != 1 || len(r.Closures[0].RunSeqs) != 3 {
		t.Errorf("%+v", r.Closures)
	}
}

func TestClosureNeedsExactlyTheInterval(t *testing.T) {
	t.Parallel()
	c := verifyingWith(t, 2, hour, 24*hour)
	c.at(minute, clean, clean)
	c.at(minute+hour-1, clean, clean) // One nanosecond is missing.
	c.want(evidence.StateVerifying, 2, "just below the interval")
	c.at(minute+hour+minute, clean, clean)
	c.want(evidence.StateClosedVerified, 3, "above the interval")
	c.w.verify(nil)

	c = verifyingWith(t, 2, hour, 24*hour)
	c.at(minute, clean, clean)
	c.at(minute+hour, clean, clean)
	c.want(evidence.StateClosedVerified, 2, "exactly the interval")
	if r := c.w.verify(nil); len(r.Closures) != 1 || r.Closures[0].LastCleanAt.Sub(r.Closures[0].FirstCleanAt) != hour {
		t.Errorf("%+v", r.Closures)
	}
}

func TestOneExposedObservationInACleanRunStartsTheCountAgain(t *testing.T) {
	t.Parallel()
	c := verifyingWith(t, 2, hour, 24*hour)
	c.at(minute, clean, clean, clean)
	c.at(2*hour, clean, clean, exposed) // Two of three agree that it is gone. It would have closed the case.
	c.want(evidence.StateVerifying, 0, "with one exposed observation")
	c.at(3*hour, clean, clean, clean)
	c.want(evidence.StateVerifying, 1, "the first run after it") // The interval begins again too.
	c.at(4*hour, clean, clean, clean)
	c.want(evidence.StateClosedVerified, 2, "the second run after it")
	c.w.verify(nil)
}

func TestWindowThatEndsInTheSameSecondAsTheLastRun(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		late time.Duration
		want evidence.State
	}{
		"in time to the nanosecond":         {0, evidence.StateClosedVerified},
		"one microsecond late, same second": {time.Microsecond, evidence.StateVerifying},
	} {
		c := verifyingWith(t, 2, hour, 24*hour)
		c.at(minute, clean, clean)
		c.at(24*hour-2*time.Second+tt.late, clean, clean) // The observations end 2 seconds after the start.
		c.want(tt.want, 2, name)
		if end := c.f.Claim.EndsAt(); !end.Before(c.w.now) {
			t.Fatalf("%s: the run was recorded at %s, before the end %s", name, c.w.now, end)
		}
		if tt.want == evidence.StateVerifying {
			if p := c.carry(); p.Do != DoStall || c.f.State != evidence.StateConfirmed {
				t.Errorf("%s: %+v, %s", name, p, c.f.State)
			}
		}
		c.w.verify(nil)
	}
}

// A verification keeps the policy of its claim, whatever the policy becomes (ADR 0008, section 7).
func TestAPolicyChangeDoesNotTouchARunningVerification(t *testing.T) {
	t.Parallel()
	c := verifyingWith(t, 2, hour, 24*hour)
	end := c.f.Claim.EndsAt()
	c.at(minute, clean, clean)
	easier := withPolicy(1, 0, hour)
	easier.QuorumM, easier.QuorumN = 1, 1
	c.w.setPolicy(easier)
	c.at(2*minute, clean, undecided)
	c.want(evidence.StateVerifying, 1, "one of three under the new policy")
	c.at(3*minute, clean, clean)
	c.want(evidence.StateVerifying, 2, "two runs under the old policy")
	if !c.f.Claim.EndsAt().Equal(end) {
		t.Errorf("the window moved from %s to %s", end, c.f.Claim.EndsAt())
	}
	c.at(2*hour, clean, clean)
	c.want(evidence.StateClosedVerified, 3, "after the interval of the old policy")
	c.w.verify(nil)
	// The watch follows the policy in force, and a run under way keeps the one that it was created under.
	c.wait()
	if c.f.Running.Quorum.M != 1 {
		t.Errorf("the re-check has the quorum %+v", c.f.Running.Quorum)
	}
	c.w.setPolicy(withPolicy(3, hour, 24*hour))
	c.conclude(exposed)
	c.want(evidence.StateConfirmed, 0, "a re-check with a quorum of one")
	c.w.verify(nil)
}

// Two answers from the same facts must not share memory. The slice of clean runs has room for one more when it holds three.
func TestTwoConclusionsFromTheSameFactsAreIndependent(t *testing.T) {
	t.Parallel()
	c := verifyingWith(t, 10, 0, 24*hour)
	for i := range 3 {
		c.at(time.Duration(i+1)*minute, clean, clean)
	}
	c.f.Claim.Counted = append(make([]rules.Run, 0, 8), c.f.Claim.Counted...)
	c.wait()
	one := c.observe(clean, clean)
	other := c.f // The same facts, but for the run under way.
	other.Running = new(*c.f.Running)
	other.Running.ID = evidence.ID{}
	c.f, other = other, c.f
	two := c.observe(clean, clean)
	c.f, other = other, c.f
	c.w.pass(20 * time.Second)
	first, _, err := Conclude(c.f, c.w.cond, one, c.w.next())
	if err != nil {
		t.Fatal(err)
	}
	if second, _, err := Conclude(other, c.w.cond, two, c.w.next()); err != nil || second.After.Claim.Counted[3].ID != two.Verdict.RunID ||
		one.Verdict.RunID == two.Verdict.RunID {
		t.Fatalf("%+v, %v", second.After.Claim, err)
	}
	if got := first.After.Claim.Counted[3].ID; got != one.Verdict.RunID {
		t.Errorf("the first answer now has run %s instead of %s", got, one.Verdict.RunID)
	}
}

func TestDecisionsLeaveTheFactsOfTheCallerAlone(t *testing.T) {
	t.Parallel()
	c := verifyingWith(t, 3, 0, 24*hour)
	c.at(minute, clean, clean)
	c.at(2*minute, clean, clean)
	before := *c.f.Claim
	f := c.f
	c.at(3*minute, clean, clean)
	if !reflect.DeepEqual(*f.Claim, before) || len(f.Claim.Counted) != 2 || f.State != evidence.StateVerifying {
		t.Errorf("the facts changed: %+v", f)
	}
	f = c.f
	c.w.pass(hour)
	c.found(evidence.SeverityLow)
	if !f.Watch.FindingAt.IsZero() || c.f.Watch.FindingAt.IsZero() {
		t.Errorf("the finding is at %s before and %s after", f.Watch.FindingAt, c.f.Watch.FindingAt)
	}
}
