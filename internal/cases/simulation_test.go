package cases

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
)

// The simulation lives through random histories of a few cases: observations that are partly wrong or missing, people who
// claim fixes that are none, policy changes, lost proofs, new findings, and a scheduler that is often late. Everything goes to
// a real ledger. After every step, what the case is and what a person sees is compared with what the log of raw
// observations allows. known works that out on its own, without the decisions and the rules that they use.

// known is what the log of a case proves.
type known struct {
	confirmed bool // a quorum saw the exposure, and no closure is supported since
	dismissed bool // the last reproduction decided that it is not there
	closed    bool // enough clean runs since the last claim, and no quorum saw it since
	cleanRuns int  // since the last claim and the last exposed observation
	firstAt   time.Time
}

func (c *tracked) known() known {
	var k known
	var claim *logged
	var last time.Time
	for i, e := range c.log {
		if e.purpose == "" {
			claim, k.cleanRuns, k.firstAt = &c.log[i], 0, time.Time{}
			continue
		}
		seen, notSeen := 0, 0
		for _, o := range e.outcomes {
			if o == exposed {
				seen++
			}
			if o == clean {
				notSeen++
			}
		}
		if seen >= e.policy.M {
			k.confirmed, k.dismissed, k.closed = true, false, false
			claim, k.cleanRuns, k.firstAt = nil, 0, time.Time{}
			continue
		}
		decidedClean := seen == 0 && notSeen >= e.policy.M
		switch e.purpose {
		case evidence.PurposeReproduce:
			k.dismissed = decidedClean
		case evidence.PurposeVerifyFix:
			if claim == nil || e.policy.M != claim.policy.M || e.policy.N != claim.policy.N {
				panic("a verification run without its claim")
			}
			if seen > 0 {
				k.cleanRuns, k.firstAt = 0, time.Time{}
			}
			if decidedClean {
				if k.cleanRuns++; k.cleanRuns == 1 {
					k.firstAt = e.finished
				}
				last = e.finished
				p := claim.policy
				if k.cleanRuns >= p.K && last.Sub(k.firstAt) >= time.Duration(p.MinIntervalSeconds)*time.Second &&
					!last.After(claim.at.Add(time.Duration(p.WindowSeconds)*time.Second)) {
					k.closed, k.confirmed = true, false
				}
			}
		}
	}
	return k
}

type simulation struct {
	*world
	rnd      *rand.Rand
	truth    map[*tracked]bool // whether the exposure is there
	noise    map[*tracked]int  // how unreliable its observations are
	checked  map[*tracked]time.Time
	promised map[*tracked]bool // the last look said that a clean run would close the case
	seen     map[string]int
}

func (s *simulation) chance(percent int) bool { return s.rnd.IntN(100) < percent }

func (s *simulation) outcomes(c *tracked) []evidence.Outcome {
	lies := s.noise[c] // in percent; twice as many cannot tell, and as many do not answer
	var out []evidence.Outcome
	for range min(c.f.Running.Quorum.N, len(s.l.Vantages)) {
		o := clean
		if s.truth[c] {
			o = exposed
		}
		switch n := s.rnd.IntN(100); {
		case n < lies:
			o = map[evidence.Outcome]evidence.Outcome{clean: exposed, exposed: clean}[o]
		case n < 3*lies:
			o = undecided
		case n < 4*lies:
			continue // no answer
		}
		out = append(out, o)
	}
	return out
}

func (s *simulation) randomPolicy() evidence.Policy {
	p := evidencetest.DefaultPolicy()
	quorum := []evidence.QuorumPolicy{{M: 1, N: 1}, {M: 2, N: 2}, {M: 2, N: 3}, {M: 2, N: 3}, {M: 3, N: 3}}[s.rnd.IntN(5)]
	p.QuorumM, p.QuorumN, p.ClosureK = quorum.M, quorum.N, 1+s.rnd.IntN(4)
	p.ClosureMinIntervalSeconds = int64(s.rnd.IntN(4)) * 3600
	p.VerificationWindowSeconds = p.ClosureMinIntervalSeconds + 1800 + s.rnd.Int64N(5*24*3600)
	p.RecheckIntervalSeconds = 3600 + s.rnd.Int64N(48*3600)
	return p
}

func (s *simulation) openAnother(port int) {
	c := s.open(fmt.Sprintf("host%d.example.com", len(s.cases)), port, evidence.Severities()[s.rnd.IntN(5)])
	s.truth[c], s.noise[c] = s.chance(75), 8
}

func (s *simulation) step(c *tracked) {
	n := s.rnd.IntN(100)
	if n < 60 {
		c = s.urgent() // Otherwise the clock runs ahead of the other cases, and hardly any fix is verified in time.
	}
	before, entries := c.f, len(s.l.Entries)
	defer func() { s.count(c, before, len(s.l.Entries)-entries) }()
	switch {
	case n < 68:
		s.goOn(c)
	case n < 82:
		s.person(c)
	case n < 86:
		c.found(evidence.Severities()[s.rnd.IntN(5)])
		if s.chance(20) {
			s.truth[c] = true
		}
	case n < 88:
		s.setPolicy(s.randomPolicy())
	case n < 91:
		if s.cond.Proof.ChecksAllowed {
			s.loseProof()
		} else {
			s.regainProof()
		}
	case n < 93:
		s.cond.VantagePoints = 1 + s.rnd.IntN(3)
	case n < 95:
		if len(c.allRuns) > 0 { // The same run once more, as after a lost answer.
			ended := c.allRuns[s.rnd.IntN(len(c.allRuns))]
			change, applied, err := Conclude(c.f, s.cond, ended, s.next())
			if applied || err != nil || len(change.Events) > 0 || !reflect.DeepEqual(change.After, c.f) {
				s.t.Fatalf("a run was applied twice: %v", err)
			}
		}
	case n < 97:
		s.truth[c] = !s.truth[c]
	case n < 99:
		s.noise[c] = []int{0, 3, 8, 8, 22}[s.rnd.IntN(5)]
	default:
		s.pass(time.Duration(s.rnd.Int64N(int64(12 * hour))))
	}
}

// urgent returns the case that a scheduler would look at next.
func (s *simulation) urgent() *tracked {
	return slices.MinFunc(s.cases, func(a, b *tracked) int { return s.nextAt(a).Compare(s.nextAt(b)) })
}

func (s *simulation) nextAt(c *tracked) time.Time {
	p := c.plan()
	switch {
	case c.f.Running != nil:
		return c.f.Running.CreatedAt
	case p.Do == DoNothing:
		return s.now.Add(1000 * 24 * hour)
	}
	return p.At
}

// goOn ends the run under way or carries out the plan, now or when it is due.
func (s *simulation) goOn(c *tracked) {
	if c.f.Running != nil {
		s.finish(c)
		return
	}
	p := c.plan()
	if p.Do == DoNothing {
		return
	}
	if !p.Due(s.now) {
		s.now = p.At
		if s.chance(20) {
			s.pass(time.Duration(s.rnd.Int64N(int64(hour)))) // The scheduler is late.
		}
	}
	if s.cond.SpacingUntil = s.checked[c]; s.cond.SpacingUntil.IsZero() {
		s.cond.SpacingUntil = s.now
	}
	if p = c.plan(); !p.Due(s.now) {
		return
	}
	c.carry()
	if p.Do == DoRun {
		s.started(c)
	}
}

func (s *simulation) started(c *tracked) {
	switch {
	case !s.cond.Proof.ChecksAllowed:
		s.t.Fatalf("a run of a %s case without a proof of the domain", c.f.State)
	case s.now.Before(s.checked[c]):
		s.t.Fatalf("a run %s before the spacing is over", s.checked[c].Sub(s.now))
	case c.f.Running.Purpose == evidence.PurposeVerifyFix && !s.now.Before(c.f.Claim.EndsAt()):
		s.t.Fatal("a run after the end of its attempt")
	}
	s.checked[c] = s.now.Add(time.Minute)
}

func (s *simulation) finish(c *tracked) {
	outcomes := s.outcomes(c)
	ended := c.observe(outcomes...)
	// What a person was told holds for a run that ends within the allowance, or soon after they looked if it is slow.
	allowed := c.f.Running.CreatedAt.Add(runAllowance)
	promised := c.f.State == evidence.StateVerifying && s.promised[c] && ended.Verdict.Verdict == clean &&
		(s.now.Add(5*time.Second).Before(allowed) || s.now.After(allowed))
	if promised && s.now.After(allowed) {
		s.seen["promise for a slow run"]++
	}
	s.pass(5*time.Second + time.Duration(s.rnd.Int64N(int64(minute))))
	c.record(ended, outcomes)
	if promised {
		s.seen["promise"]++
		if c.f.State != evidence.StateClosedVerified {
			s.t.Error("a clean run did not close the case, although the person was told so")
		}
	}
}

// person tries any action in any role, sometimes with a page that is old.
func (s *simulation) person(c *tracked) {
	s.cond.SpacingUntil = s.checked[c]
	a := Actions()[s.rnd.IntN(4)]
	for _, offered := range c.look(analyst).Actions {
		if offered.Refusal.Allowed() && s.chance(40) {
			a = offered.Action
		}
	}
	who := []Caller{analyst, analyst, analyst, callers["admin"], callers["viewer"]}[s.rnd.IntN(5)]
	version := c.f.Version
	if s.chance(5) {
		version--
	}
	shown := c.look(who).Actions
	refusal := shown[slices.Index(Actions(), a)].Refusal
	before := c.f
	change, err := Act(a, c.f, s.cond, who, version, s.next())
	var refused Refusal
	switch {
	case errors.As(err, &refused):
		if !reflect.DeepEqual(c.f, before) || version == c.f.Version && refused != refusal {
			s.t.Fatalf("%s: refused because of %+v, shown was %+v", a, refused, refusal)
		}
		s.seen["refused: "+string(refused.Why)]++
		return
	case err != nil:
		s.t.Fatal(err)
	case !refusal.Allowed() || version != c.f.Version || !who.MayWork:
		s.t.Fatalf("%s was done, although it is refused because of %+v", a, refusal)
	}
	if a == ActionClaimFix {
		c.log = append(c.log, logged{at: s.now, policy: s.cond.Policy.Snapshot()})
		s.truth[c] = s.chance(25) // Most fixes work.
	}
	c.store(change, who.Actor)
	if a == ActionCheckAgain {
		s.seen["check again"]++
		s.started(c)
	}
}

func (s *simulation) count(c *tracked, before Facts, entries int) {
	if before.State != c.f.State {
		s.seen[fmt.Sprintf("%s to %s", before.State, c.f.State)]++
		if entries == 0 {
			s.t.Fatalf("%s became %s without an entry", before.State, c.f.State)
		}
	}
	if before.Suspended != c.f.Suspended && before.State == c.f.State {
		s.seen[fmt.Sprintf("suspended %t", !c.f.Suspended.IsZero())]++
	}
	if before.Claim != nil && c.f.Claim != nil && len(before.Claim.Counted) > 0 && len(c.f.Claim.Counted) == 0 {
		s.seen["count started again"]++
	}
}

// compare holds the case and what everybody sees of it against the log.
func (s *simulation) compare(c *tracked) {
	k := c.known()
	fail := func(format string, args ...any) {
		s.t.Helper()
		s.t.Fatalf("%s, %s: %s\nknown %+v\nfacts %+v", c.hostname, s.now, fmt.Sprintf(format, args...), k, c.f)
	}
	hasRecipe := c.f.Check != nil
	switch c.f.State {
	case evidence.StateConfirmed, evidence.StateRemediating, evidence.StateVerifying:
		if !k.confirmed || k.closed {
			fail("no quorum supports the state")
		}
	case evidence.StateClosedVerified:
		if !k.closed {
			fail("the runs do not support the closure")
		}
	case evidence.StateNotReproduced:
		if !k.dismissed {
			fail("no quorum dismissed the claim")
		}
	case evidence.StateNew:
		if k.confirmed || k.closed || !hasRecipe {
			fail("the runs have decided more than the state says")
		}
	case evidence.StateUnverifiable:
		if hasRecipe || len(c.log) > 0 {
			fail("a case with a recipe or runs is unverifiable")
		}
	default:
		fail("phase 4 has no way to this state")
	}
	s.cond.SpacingUntil = s.checked[c]
	for role, who := range callers {
		shown := c.look(who)
		for _, l := range shown.Chain {
			switch {
			case l.State == LinkClosedVerified && !k.closed,
				l.State == LinkExposed && !k.confirmed && !k.closed,
				l.Name == LinkVerification && l.Holds && !k.closed,
				l.Name == LinkReproduction && l.Holds && !k.confirmed && !k.closed,
				l.Name == LinkOwnership && l.Holds && !s.cond.Proof.ChecksAllowed:
				fail("the chain shows %s as %s", l.Name, l.State)
			}
		}
		if p := shown.Progress; p != nil && (p.CleanRuns != k.cleanRuns || !p.FirstCleanAt.Equal(k.firstAt)) {
			fail("%d clean runs since %s are shown", p.CleanRuns, p.FirstCleanAt)
		}
		if p := shown.Progress; p != nil && !s.now.Before(p.EndsAt) {
			if c.f.Running != nil {
				s.seen["run under way after the window"]++
			}
			if p.ClosesIfNextIsClean {
				fail("a closure is promised after the end of the window at %s", p.EndsAt)
			}
		}
		if shown.Overdue && (!k.confirmed || shown.DueAt.IsZero()) {
			fail("overdue without a confirmation")
		}
		if role == "viewer" && shown.NextStep.Actor == ActorYou {
			fail("a viewer is asked to act: %+v", shown.NextStep)
		}
		if at := shown.NextStep.At; !at.IsZero() && (at.Before(s.now) || !s.cond.Proof.ChecksAllowed || c.f.Running != nil) {
			fail("a run is shown for %s", at)
		}
		// Somebody can always go on, or a run is planned or under way, or the case is at rest.
		for _, a := range shown.Actions {
			if step := shown.NextStep; step.Actor == ActorYou && string(step.Move) == string(a.Action) && !a.Refusal.Allowed() &&
				a.Refusal.Why != WhyCheckSpacing {
				fail("the next step is %s, which is refused because of %s", a.Action, a.Refusal.Why)
			}
		}
	}
	s.promised[c] = c.f.State == evidence.StateVerifying && c.look(analyst).Progress.ClosesIfNextIsClean
}

func TestSimulatedHistories(t *testing.T) {
	t.Parallel()
	const histories, steps = 16, 1500
	seen := map[string]int{}
	var mu sync.Mutex
	t.Run("history", func(t *testing.T) {
		for seed := range uint64(histories) {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				s := &simulation{world: newWorld(t), rnd: rand.New(rand.NewPCG(seed, 4)), truth: map[*tracked]bool{}, noise: map[*tracked]int{},
					checked: map[*tracked]time.Time{}, promised: map[*tracked]bool{}, seen: map[string]int{}}
				// Clocks of vantage points differ by less than the lead of a run.
				s.skew = func() time.Duration { return time.Duration(s.rnd.Int64N(int64(6*time.Second))) - 3*time.Second }
				s.openAnother(0)
				for i := range steps {
					if i%250 == 0 {
						s.openAnother([]int{22, 3389, 5432}[s.rnd.IntN(3)])
					}
					c := s.cases[s.rnd.IntN(len(s.cases))]
					s.step(c)
					for _, c := range s.cases {
						s.compare(c)
					}
				}
				result := s.verify(s.rnd)
				s.seen["closures"] = len(result.Closures)
				mu.Lock()
				defer mu.Unlock()
				for what, n := range s.seen {
					seen[what] += n
				}
			})
		}
	})
	t.Logf("%d steps: %v", histories*steps, seen)
	// A simulation in which something never happens proves nothing about it.
	for what, least := range map[string]int{
		"closures": 50, "new to confirmed": 20, "new to not_reproduced": 5, "run under way after the window": 5, "not_reproduced to new": 5, "confirmed to remediating": 20,
		"remediating to confirmed": 10, "confirmed to verifying": 50, "remediating to verifying": 20, "verifying to closed_verified": 50,
		"verifying to confirmed": 50, "closed_verified to confirmed": 20, "suspended true": 10, "suspended false": 10,
		"count started again": 10, "check again": 5, "promise": 50, "refused: forbidden": 20, "refused: case_changed": 10,
		"refused: illegal_transition": 100, "refused: no_ownership_proof": 5, "refused: automatic_retries_left": 5,
	} {
		if seen[what] < least {
			t.Errorf("%q happened %d times in the simulation, want at least %d", what, seen[what], least)
		}
	}
}
