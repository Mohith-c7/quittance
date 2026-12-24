package cases

import (
	"fmt"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
)

// The contract says of closesIfNextIsClean: "False if a slow run or clocks that differ by seconds could prevent it." A run that
// is still under way when the window of the attempt is over is such a slow run: an observation that ends now is too late.
func TestQANoPromiseOfAClosureAfterTheWindow(t *testing.T) {
	t.Parallel()
	c := verifyingWith(t, 2, hour, 24*hour)
	c.at(minute, clean, clean)
	c.w.now = c.f.Claim.EndsAt().Add(-3 * minute)
	started, err := c.f.started(c.w.cond, c.w.now)
	if err != nil {
		t.Fatal(err)
	}
	c.f = started
	if p := c.look(analyst).Progress; !p.ClosesIfNextIsClean {
		t.Fatalf("a run that has time enough: %+v", p)
	}
	c.w.now = c.f.Claim.EndsAt().Add(minute)
	promised := c.look(analyst).Progress.ClosesIfNextIsClean
	c.conclude(clean, clean)
	if promised && c.f.State != evidence.StateClosedVerified {
		t.Errorf("one minute after the end of the window the case was said to close if the run is clean; it was clean, and the case is %s", c.f.State)
	}
}

// ADR 0015, section 2: a new finding on a closed case is checked at once, a re-check that cannot tell is repeated after 5
// minutes, 30 minutes and 4 hours, and "failures before the finding do not delay it".
func TestQAFailuresBeforeAFindingDoNotDelayItsAnswer(t *testing.T) {
	t.Parallel()
	for failures := range 6 {
		c := inState(t, evidence.StateClosedVerified)
		policy := c.w.cond.Policy
		policy.RecheckIntervalSeconds = 30 * 24 * 3600
		c.w.setPolicy(policy)
		c.run(clean, clean) // The new interval counts from here.
		for range failures {
			c.run(undecided, undecided)
		}
		c.w.pass(hour)
		c.found(evidence.SeverityCritical)
		if p := c.plan(); !p.Due(c.w.now) {
			t.Fatalf("%d failures before the finding: %+v", failures, p)
		}
		c.run(undecided, undecided)
		if p := c.plan(); p.At.Sub(c.f.Last.EndedAt) != 5*minute {
			t.Errorf("%d failures before the finding: its first check could not tell, and the next is in %s, not in 5 minutes",
				failures, p.At.Sub(c.f.Last.EndedAt))
		}
	}
}

// ADR 0012, decision 18, and the reasons of the contract, written down a second time and compared for every combination of
// state, proof, vantage points, limits and caller.
func TestQANextStepAndActionsForEveryCombination(t *testing.T) {
	t.Parallel()
	type situation struct {
		state               evidence.State
		proof, run, used    bool
		points              int
		spacing, quota      bool
		work, prove, operat bool
	}
	expect := func(s situation) (step string, again Why) {
		you := func(may bool, move, who string) string {
			if may {
				return "you " + move
			}
			return "other " + move + " " + who
		}
		needs := map[evidence.State]bool{evidence.StateNew: true, evidence.StateConfirmed: true, evidence.StateRemediating: true,
			evidence.StateVerifying: true, evidence.StateClosedVerified: true}[s.state]
		switch {
		case needs && !s.proof:
			step = you(s.prove, "prove_domain", "role")
		case needs && s.points < 2:
			step = you(s.operat, "add_vantage_point", "operator")
		case s.state == evidence.StateNew && s.used && !s.run:
			step = you(s.work, "check_again", "role")
		case s.state == evidence.StateNew:
			step = "check reproduce"
		case s.state == evidence.StateConfirmed:
			step = you(s.work, "claim_fix", "role")
		case s.state == evidence.StateRemediating: // The caller is the person who started.
			step = you(s.work, "claim_fix", "role")
		case s.state == evidence.StateVerifying:
			step = "check verify_fix"
		case s.state == evidence.StateClosedVerified:
			step = "check regression"
		default:
			step = "nobody"
		}
		switch {
		case !s.work:
			again = WhyForbidden
		case s.state != evidence.StateNew:
			again = WhyIllegalTransition
		case !s.proof:
			again = WhyNoOwnershipProof
		case !s.used:
			again = WhyAutomaticRetriesLeft
		case s.run:
			again = WhyCheckRunning
		case s.spacing:
			again = WhyCheckSpacing
		case s.quota:
			again = WhyRunQuotaExceeded
		}
		return step, again
	}
	bools := []bool{false, true}
	n := 0
	for _, state := range evidence.States() {
		for _, used := range bools {
			if used && state != evidence.StateNew {
				continue
			}
			base := inState(t, state)
			if used {
				for range ReproduceAttempts {
					base.run(undecided)
				}
			}
			for _, run := range bools {
				facts := base.f
				if run {
					started, err := base.f.started(base.w.cond, base.w.now)
					if err != nil {
						continue // No run can be under way in this state.
					}
					facts = started
				}
				for bits := range 1 << 6 {
					on := func(i int) bool { return bits>>i&1 == 1 }
					for points := range 4 {
						s := situation{state, on(0), run, used, points, on(1), on(2), on(3), on(4), on(5)}
						cond := base.w.cond
						cond.Proof.ChecksAllowed, cond.VantagePoints, cond.QuotaExceeded = s.proof, points, s.quota
						if s.spacing {
							cond.SpacingUntil = base.w.now.Add(1)
						}
						who := Caller{Actor: analyst.Actor, MayWork: s.work, MayProve: s.prove, Operator: s.operat}
						shown := Look(facts, cond, who, base.w.now)
						got := string(shown.NextStep.Actor)
						switch shown.NextStep.Actor {
						case ActorYou:
							got += " " + string(shown.NextStep.Move)
						case ActorOther:
							got += " " + string(shown.NextStep.Move) + " " + string(shown.NextStep.Who)
						case ActorCheck:
							got += " " + string(shown.NextStep.Purpose)
						}
						step, again := expect(s)
						if got != step {
							t.Errorf("%+v: next step %q, want %q", s, got, step)
						}
						if why := shown.Actions[3].Refusal.Why; why != again {
							t.Errorf("%+v: check again %q, want %q", s, why, again)
						}
						may := func(states ...evidence.State) bool {
							for _, x := range states {
								if x == state {
									return s.work
								}
							}
							return false
						}
						for i, want := range []bool{may(evidence.StateConfirmed), may(evidence.StateRemediating),
							may(evidence.StateConfirmed, evidence.StateRemediating) && s.proof} {
							if shown.Actions[i].Refusal.Allowed() != want {
								t.Errorf("%+v: %s allowed %t", s, shown.Actions[i].Action, !want)
							}
						}
						// Nothing is started that could not decide, or without a proof.
						plan := Next(facts, cond, base.w.now)
						if plan.Do == DoRun && (!s.proof || points < 2 || run || used) {
							t.Errorf("%+v: %+v", s, plan)
						}
						n++
					}
				}
			}
		}
	}
	if n < 3000 {
		t.Errorf("only %d combinations", n)
	}
}

// For many policies, a fix that works is closed by exactly the runs that the policy asks for, never before the interval is
// over, inside the window, and the promise that the next run closes the case is kept each time.
func TestQAEveryPolicyClosesWithItsOwnNumbers(t *testing.T) {
	t.Parallel()
	for k := 1; k <= 6; k++ {
		for _, interval := range []time.Duration{0, time.Second, time.Minute, hour, 25 * hour} {
			for _, extra := range []time.Duration{10 * minute, 48 * hour} {
				name := fmt.Sprintf("k %d, interval %s, window %s", k, interval, interval+extra)
				c := verifyingWith(t, k, interval, interval+extra)
				claimed := c.f.Claim.Entry.At
				var ends []time.Time
				for c.f.State == evidence.StateVerifying {
					promised := c.look(analyst).Progress.ClosesIfNextIsClean
					if p := c.plan(); p.Do != DoRun {
						t.Fatalf("%s: after %d runs %+v", name, len(ends), p)
					}
					c.run(clean, clean)
					ends = append(ends, c.f.lastEnd(c))
					if promised && c.f.State != evidence.StateClosedVerified {
						t.Errorf("%s: the promise after %d runs was not kept", name, len(ends)-1)
					}
					if len(ends) > k+2 {
						t.Fatalf("%s: not closed after %d runs", name, len(ends))
					}
				}
				span := ends[len(ends)-1].Sub(ends[0])
				want := k
				if k == 1 && interval > 0 {
					want = 2
				}
				if c.f.State != evidence.StateClosedVerified || len(ends) != want || span < interval || ends[len(ends)-1].After(claimed.Add(interval+extra)) {
					t.Errorf("%s: %s after %d runs over %s", name, c.f.State, len(ends), span)
				}
				c.w.verify(nil)
			}
		}
	}
}

// lastEnd returns when the last observation of the last run ended, from the log of the test.
func (Facts) lastEnd(c *tracked) time.Time { return c.log[len(c.log)-1].finished }

// Only somebody who saw the newest state may act: every version but the current one is refused, before and after it.
func TestQAOnlyTheCurrentVersionActs(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateConfirmed)
	for _, version := range []uint64{0, 1, c.f.Version - 1, c.f.Version + 1, ^uint64(0)} {
		if _, err := Act(ActionClaimFix, c.f, c.w.cond, analyst, version, c.w.next()); err != (Refusal{Why: WhyCaseChanged}) {
			t.Errorf("version %d of %d: %v", version, c.f.Version, err)
		}
	}
	// Two people press at the same time. The second has seen the state before the first.
	seen := c.f.Version
	c.mustAct(ActionStartWork)
	other := Caller{Actor: evidencetest.User("other"), MayWork: true}
	if _, err := Act(ActionClaimFix, c.f, c.w.cond, other, seen, c.w.next()); err != (Refusal{Why: WhyCaseChanged}) {
		t.Errorf("the second person: %v", err)
	}
	if _, err := Act("close", c.f, c.w.cond, analyst, c.f.Version, c.w.next()); err == nil {
		t.Error("an unknown action was done")
	}
}
