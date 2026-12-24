package cases

import (
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/internal/policy"
)

const minute, hour = time.Minute, time.Hour

func TestOnlyStatesThatARunDecidesPlanOne(t *testing.T) {
	t.Parallel()
	want := map[evidence.State]evidence.Purpose{
		evidence.StateNew: evidence.PurposeReproduce, evidence.StateVerifying: evidence.PurposeVerifyFix,
		evidence.StateClosedVerified: evidence.PurposeRegression,
	}
	for _, state := range evidence.States() {
		c := inState(t, state)
		p := c.plan()
		if purpose, runs := want[state]; runs != (p.Do == DoRun) || p.Purpose != purpose || p.Wait != "" {
			t.Errorf("%s: %+v", state, p)
		}
		if p.Do == DoNothing {
			if _, err := Carry(p, c.f, c.w.cond, c.w.next()); err == nil {
				t.Errorf("%s: nothing to do was carried out", state)
			}
		}
	}
	// A case without a recipe is new only after a risk acceptance ended. Nothing says what to check.
	c := inState(t, evidence.StateUnverifiable)
	c.f.State = evidence.StateNew
	if p := c.plan(); p.Do != DoNothing || p.Wait != "" {
		t.Errorf("new without a recipe: %+v", p)
	}
}

// What stops a run, in every state that needs one. The proof comes first: nobody may check then, however much there is
// to do.
func TestWhatStopsARun(t *testing.T) {
	t.Parallel()
	noProof := func(c *tracked) { c.w.cond.Proof = Proof{EndedAt: c.w.now} }
	suspended := func(c *tracked) { noProof(c); c.carry() }
	for name, tt := range map[string]struct {
		prepare func(c *tracked)
		wait    Wait
		do      map[evidence.State]Do // DoNothing if absent
	}{
		"no proof, not on the ledger yet": {noProof, WaitProof, map[evidence.State]Do{
			evidence.StateVerifying: DoSuspend, evidence.StateClosedVerified: DoSuspend}},
		"run under way":                 {func(c *tracked) { c.wait() }, WaitRunning, nil},
		"run under way without a proof": {func(c *tracked) { c.wait(); noProof(c) }, WaitRunning, nil},
		"too few vantage points": {func(c *tracked) { c.w.cond.VantagePoints = 1 }, WaitVantagePoints, map[evidence.State]Do{
			evidence.StateVerifying: DoStall}},
		"quota of unknown end": {func(c *tracked) { c.w.now = c.plan().At; c.w.cond.QuotaExceeded = true }, WaitQuota, map[evidence.State]Do{
			evidence.StateVerifying: DoStall}},
	} {
		for _, state := range []evidence.State{evidence.StateNew, evidence.StateVerifying, evidence.StateClosedVerified} {
			c := inState(t, state)
			tt.prepare(c)
			want := DoNothing
			if do, ok := tt.do[state]; ok {
				want = do
			}
			if p := c.plan(); p.Do != want || p.Wait != tt.wait {
				t.Errorf("%s, %s: %+v, want %s waiting for %s", name, state, p, want, tt.wait)
			}
		}
	}
	// Once the suspension is recorded, a closed case waits and an attempt runs out of time.
	c := inState(t, evidence.StateClosedVerified)
	suspended(c)
	if p := c.plan(); p.Do != DoNothing || p.Wait != WaitProof {
		t.Errorf("closed and suspended: %+v", p)
	}
	c = inState(t, evidence.StateVerifying)
	suspended(c)
	if p := c.plan(); p.Do != DoStall || !p.At.Equal(c.f.Claim.EndsAt()) || p.Wait != WaitProof {
		t.Errorf("verifying and suspended: %+v", p)
	}
}

// An attempt needs as many vantage points as its claim fixed, whatever the policy has become.
func TestVantagePointsForTheQuorumOfTheClaim(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateVerifying)
	easier := c.w.cond.Policy
	easier.QuorumM, easier.QuorumN = 1, 1
	c.w.setPolicy(easier)
	c.w.cond.VantagePoints = 1
	if p := c.plan(); p.Wait != WaitVantagePoints || c.look(analyst).NextStep.Move != MoveAddVantagePoint {
		t.Errorf("%+v, %+v", p, c.look(analyst).NextStep)
	}
}

func TestLimitsOfTrafficDelayARun(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateNew)
	at := c.plan().At
	for name, tt := range map[string]struct {
		cond func(*Conditions)
		want time.Time
	}{
		"spacing over":     {func(c *Conditions) { c.SpacingUntil = at.Add(-minute) }, at},
		"spacing":          {func(c *Conditions) { c.SpacingUntil = at.Add(minute) }, at.Add(minute)},
		"quota":            {func(c *Conditions) { c.QuotaExceeded, c.QuotaUntil = true, at.Add(hour) }, at.Add(hour)},
		"quota free again": {func(c *Conditions) { c.QuotaExceeded, c.QuotaUntil = true, at.Add(-minute) }, at},
		"both": {func(c *Conditions) {
			c.SpacingUntil, c.QuotaExceeded, c.QuotaUntil = at.Add(2*hour), true, at.Add(hour)
		}, at.Add(2 * hour)},
	} {
		cond := c.w.cond
		tt.cond(&cond)
		if p := Next(c.f, cond, c.w.now); p.Do != DoRun || !p.At.Equal(tt.want) {
			t.Errorf("%s: %+v, want %s", name, p, tt.want)
		}
	}
}

func TestReproductionIsRetriedAndThenLeftToAPerson(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateNew)
	if p := c.plan(); !p.At.Equal(c.f.Created.At.Add(5 * time.Second)) {
		t.Errorf("the first run is planned %s after the finding", p.At.Sub(c.f.Created.At))
	}
	c.run(undecided, undecided, undecided)
	for _, want := range []time.Duration{5 * minute, 30 * minute, 4 * hour} {
		if p := c.plan(); p.Do != DoRun || p.At.Sub(c.f.Last.EndedAt) != want {
			t.Errorf("after %d attempts: %+v, %s after the last", c.f.Undecided, p, p.At.Sub(c.f.Last.EndedAt))
		}
		c.run(clean, undecided)
	}
	if p := c.plan(); p.Do != DoNothing || p.Wait != WaitPerson || c.runs != ReproduceAttempts {
		t.Errorf("after %d runs: %+v", c.runs, p)
	}
	// A run by hand that cannot tell does not bring back automatic ones.
	c.mustAct(ActionCheckAgain)
	c.conclude(undecided)
	if p := c.plan(); p.Do != DoNothing || p.Wait != WaitPerson {
		t.Errorf("after the run by hand: %+v", p)
	}
	c.mustAct(ActionCheckAgain)
	c.conclude(exposed, exposed)
	if c.f.State != evidence.StateConfirmed {
		t.Errorf("the case is %s", c.f.State)
	}
	c.w.verify(nil)
}

// A case that was not reproduced gets all its attempts again with a new finding.
func TestANewFindingStartsReproductionAgain(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateNotReproduced)
	c.w.pass(hour)
	c.found(evidence.SeverityLow)
	if p := c.plan(); c.f.State != evidence.StateNew || p.Do != DoRun || !p.At.Equal(c.w.now.Add(runLead)) || c.f.Undecided != 0 {
		t.Errorf("%s, %+v", c.f.State, p)
	}
}

func withPolicy(k int, interval, window time.Duration) evidence.Policy {
	p := evidencetest.DefaultPolicy()
	p.ClosureK, p.ClosureMinIntervalSeconds, p.VerificationWindowSeconds = k, int64(interval/time.Second), int64(window/time.Second)
	return p
}

func TestSpacingOfVerificationRuns(t *testing.T) {
	t.Parallel()
	const s = time.Second
	for name, tt := range map[string]struct {
		k                int
		interval, window time.Duration
		// want has the start of each run after the claim, if every run is clean and ends 2 seconds after its start.
		want []time.Duration
	}{
		"default":                 {3, hour, 7 * 24 * hour, []time.Duration{5 * s, 30*minute + 7*s, 61*minute + 7*s}},
		"two runs":                {2, hour, 24 * hour, []time.Duration{5 * s, 61*minute + 7*s}},
		"one run and an interval": {1, hour, 24 * hour, []time.Duration{5 * s, 61*minute + 7*s}},
		"one run":                 {1, 0, 24 * hour, []time.Duration{5 * s}},
		"no interval":             {3, 0, 24 * hour, []time.Duration{5 * s, 65 * s, 125 * s}},
		"narrow window":           {2, hour, hour + 3*minute - 30*s, []time.Duration{5 * s, 60*minute + 30*s}},
		"narrowest window":        {2, hour, hour + minute, []time.Duration{5 * s, 60*minute + 7*s}},
	} {
		w := newWorld(t)
		w.setPolicy(withPolicy(tt.k, tt.interval, tt.window))
		c := w.open("db.example.com", 5432, evidence.SeverityHigh)
		c.run(exposed, exposed)
		c.mustAct(ActionClaimFix)
		claimed := w.now
		for i, want := range tt.want {
			if c.f.State != evidence.StateVerifying {
				t.Fatalf("%s: closed after %d runs", name, i)
			}
			if p := c.plan(); p.Do != DoRun || p.At.Sub(claimed) != want {
				t.Errorf("%s: run %d: %+v, %s after the claim, want %s", name, i+1, p, p.At.Sub(claimed), want)
			}
			c.wait()
			w.cond.SpacingUntil = w.now.Add(minute)
			c.conclude(clean, clean)
		}
		if c.f.State != evidence.StateClosedVerified {
			t.Errorf("%s: the case is %s", name, c.f.State)
		}
		w.verify(nil)
	}
}

// Every policy that leaves half an hour beside what the runs need lets a fix that works be verified.
func TestCleanRunsFitIntoTheWindow(t *testing.T) {
	t.Parallel()
	mapping, err := newMapper(t).Port(22)
	if err != nil {
		t.Fatal(err)
	}
	check := rules.Check{Recipe: mapping.Recipe, Params: mapping.Params, Target: "db.example.com"}.Prepared()
	tried := 0
	for _, k := range []int{1, 2, 3, 10, 100} {
		for _, interval := range []time.Duration{0, time.Second, hour, 7 * 24 * hour, 30 * 24 * hour} {
			for _, spacing := range []time.Duration{10 * time.Second, minute, 24 * hour} {
				// Runs wait for the later of their place in the interval and the spacing.
				settings := policy.Default()
				settings.Policy = withPolicy(k, interval, interval+time.Duration(k)*(spacing+10*time.Second)+hour/2)
				settings.Quotas.MinCheckSpacing = int64(spacing / time.Second)
				if len(settings.Validate()) > 0 {
					continue
				}
				tried++
				at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
				f := Facts{State: evidence.StateVerifying, Entered: Entry{9, at}, Version: 9, Check: &check,
					Confirmed: rules.Run{Seq: 8, Observations: []rules.Observation{{Check: check}}},
					Claim:     &Claim{Entry: Entry{9, at}, Policy: settings.Policy.Snapshot()}}
				cond := Conditions{Proof: Proof{ChecksAllowed: true}, Policy: settings.Policy, VantagePoints: 3}
				for run := range 2 * k {
					if f.State != evidence.StateVerifying {
						break
					}
					p := Next(f, cond, at)
					if p.Do != DoRun {
						t.Errorf("k %d, interval %s, spacing %s: run %d: %+v", k, interval, spacing, run+1, p)
						break
					}
					at = later(at, p.At)
					change, err := Carry(p, f, cond, Entry{f.Version + 1, at})
					if err != nil {
						t.Fatal(err)
					}
					cond.SpacingUntil = at.Add(spacing)
					change.After.Running.ID = evidence.ID{1, byte(run >> 8), byte(run)}
					ended := syntheticRun(*change.After.Running, check, run, clean, clean)
					at = at.Add(5 * time.Second)
					if change, _, err = Conclude(change.After, cond, ended, Entry{f.Version + 1, at}); err != nil {
						t.Fatal(err)
					}
					f = change.After
				}
				if f.State != evidence.StateClosedVerified {
					t.Errorf("k %d, interval %s, spacing %s: the case is %s", k, interval, spacing, f.State)
				}
			}
		}
	}
	if tried < 50 {
		t.Errorf("only %d policies were tried", tried)
	}
}

// syntheticRun ends a run without a ledger. number tells the runs of a test apart.
func syntheticRun(run Run, check rules.Check, number int, outcomes ...evidence.Outcome) Concluded {
	ended := Concluded{Run: run, Verdict: evidence.Verdict{
		RunID: run.ID, Purpose: run.Purpose, Policy: run.Quorum, EligibleVantages: 3,
	}}
	var votes []rules.Vote
	for i, outcome := range outcomes {
		vantage, digest := evidence.ID{2, byte(i)}, evidence.Digest{3, byte(number >> 8), byte(number), byte(i)}
		votes = append(votes, rules.Vote{Vantage: vantage, Outcome: outcome})
		ended.Verdict.Observations = append(ended.Verdict.Observations, evidence.ObservationRef{
			EnvelopeDigest: digest, VantageID: vantage, OperatorClass: evidence.Operator, Outcome: outcome})
		ended.Observations = append(ended.Observations, SignedObservation{rules.Observation{
			Digest: digest, JobID: evidence.ID{4, byte(number >> 8), byte(number), byte(i)}, Check: check, Outcome: outcome,
			StartedAt: run.CreatedAt, FinishedAt: run.CreatedAt.Add(2 * time.Second)}, run.ID, vantage})
	}
	ended.Verdict.Verdict, ended.Verdict.Reason, _ = rules.Quorum(run.Quorum, 3, votes)
	return ended
}

// A run that cannot tell is repeated soon, at growing distances, and does not move the clean runs apart.
func TestUndecidedVerificationRunsAreRepeated(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateVerifying)
	c.run(clean, clean, clean)
	for _, want := range []time.Duration{0, 5 * minute, 30 * minute, 4 * hour, 4 * hour} {
		if p := c.plan(); want > 0 && p.At.Sub(c.f.Last.EndedAt) != want {
			t.Errorf("after %d: %s, want %s", c.f.Undecided, p.At.Sub(c.f.Last.EndedAt), want)
		}
		c.run(clean, undecided, undecided)
	}
	c.run(clean, clean)
	c.run(clean, clean)
	if c.f.State != evidence.StateClosedVerified {
		t.Errorf("the case is %s", c.f.State)
	}
	c.w.verify(nil)
}

func TestAnAttemptStalls(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateVerifying)
	c.run(clean, clean, clean)
	end := c.f.Claim.EndsAt()
	c.w.now = end.Add(-1)
	if p := c.plan(); p.Do != DoRun {
		t.Errorf("just before the end: %+v", p)
	}
	c.w.now = end
	due := c.f.DueAt
	if p := c.carry(); p.Do != DoStall {
		t.Errorf("at the end: %+v", p)
	}
	last := c.w.l.Entries[len(c.w.l.Entries)-1]
	if e, err := last.Statement(); err != nil || e.(*evidence.CaseEvent).Reason != "verification_stalled" {
		t.Errorf("the entry is %+v, %v", e, err)
	}
	if c.f.State != evidence.StateConfirmed || c.f.Claim != nil || !c.f.DueAt.Equal(due) {
		t.Errorf("%+v", c.f)
	}
	c.w.verify(nil)
}

// A run that is under way when the window ends is awaited, because its observations may lie inside.
func TestAnAttemptWaitsForItsLastRun(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateVerifying)
	c.wait()
	c.w.now = c.f.Claim.EndsAt().Add(minute)
	if p := c.plan(); p.Do != DoNothing || p.Wait != WaitRunning {
		t.Errorf("with a run under way: %+v", p)
	}
	c.conclude(undecided)
	if p := c.plan(); p.Do != DoStall || !p.Due(c.w.now) {
		t.Errorf("after it: %+v", p)
	}
}

func TestNoRunStartsWhenTheWindowIsNearlyOver(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateVerifying)
	c.wait()
	c.w.now = c.f.Claim.EndsAt().Add(-2 * minute)
	c.conclude(undecided)
	if p := c.plan(); p.Do != DoStall || p.Wait != WaitWindow || !p.At.Equal(c.f.Claim.EndsAt()) {
		t.Errorf("%+v", p)
	}
}

func TestSuspensionAndResumption(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateVerifying)
	c.run(clean, clean, clean)
	c.w.pass(20 * minute)
	c.w.loseProof()
	if p := c.carry(); p.Do != DoSuspend || c.f.Suspended.IsZero() || c.f.State != evidence.StateVerifying {
		t.Errorf("%+v, %+v", p, c.f.Suspended)
	}
	c.w.pass(2 * hour)
	c.w.regainProof()
	if p := c.carry(); p.Do != DoResume || !c.f.Suspended.IsZero() {
		t.Errorf("%+v, %+v", p, c.f.Suspended)
	}
	// The attempt goes on where it was: the clean run still counts, and the next is due.
	if p := c.plan(); p.Do != DoRun || !p.Due(c.w.now) || len(c.f.Claim.Counted) != 1 {
		t.Errorf("after resuming: %+v, %d clean runs", p, len(c.f.Claim.Counted))
	}
	c.run(clean, clean)
	c.run(clean, clean)
	if c.f.State != evidence.StateClosedVerified {
		t.Errorf("the case is %s", c.f.State)
	}

	// A closed case resumes with its re-check as planned, or at once if that time has passed.
	due := c.f.Watch.DueAt
	c.w.loseProof()
	c.carry()
	c.w.regainProof()
	c.carry()
	if p := c.plan(); p.Do != DoRun || !p.At.Equal(due) || p.Due(c.w.now) {
		t.Errorf("before the re-check: %+v, want %s", p, due)
	}
	c.w.loseProof()
	c.carry()
	c.w.now = due.Add(hour)
	c.w.regainProof()
	c.carry()
	if p := c.plan(); p.Do != DoRun || !p.Due(c.w.now) {
		t.Errorf("after the re-check was due: %+v", p)
	}
	c.w.verify(nil)
}

// An attempt that runs out of time while checks are suspended ends, and its suspension with it.
func TestAStalledAttemptEndsItsSuspension(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateVerifying)
	c.w.loseProof()
	c.carry()
	if p := c.wait(); p.Do != DoStall || c.f.State != evidence.StateConfirmed || !c.f.Suspended.IsZero() {
		t.Errorf("%+v, %s, %+v", p, c.f.State, c.f.Suspended)
	}
	c.w.regainProof()
	if p := c.plan(); p.Do != DoNothing {
		t.Errorf("%+v", p)
	}
	c.w.verify(nil)
}

// A new case waits for the proof without an entry and starts at once when it holds (E5.3).
func TestANewCaseWaitsForTheProof(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.loseProof()
	c := w.open("db.example.com", 5432, evidence.SeverityHigh)
	if p := c.plan(); p.Do != DoNothing || p.Wait != WaitProof {
		t.Errorf("%+v", p)
	}
	w.pass(30 * 24 * hour)
	w.regainProof()
	if p := c.plan(); p.Do != DoRun || !p.Due(w.now) {
		t.Errorf("with the proof: %+v", p)
	}
}

func TestRechecks(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateClosedVerified)
	interval := 24 * hour
	if p := c.plan(); p.At.Sub(c.w.now) != interval {
		t.Errorf("the first re-check is planned in %s", p.At.Sub(c.w.now))
	}
	// A changed interval counts from the next re-check on (ADR 0008, section 7).
	changed := c.w.cond.Policy
	changed.RecheckIntervalSeconds = 2 * 3600
	c.w.setPolicy(changed)
	due := c.f.Watch.DueAt
	if p := c.plan(); !p.At.Equal(due) {
		t.Errorf("a policy change moved the re-check to %s", p.At)
	}
	c.run(clean, clean)
	if p := c.plan(); p.At.Sub(c.w.now) != 2*hour {
		t.Errorf("the next re-check is planned in %s", p.At.Sub(c.w.now))
	}
	// Undecided ones are repeated soon, and then in the usual rhythm. The ledger keeps the time that was missed.
	version, due := c.f.Version, c.f.Watch.DueAt
	c.run(undecided)
	for _, want := range []time.Duration{5 * minute, 30 * minute, 2 * hour, 2 * hour, 2 * hour} {
		if p := c.plan(); p.Do != DoRun || p.At.Sub(c.f.Last.EndedAt) != want {
			t.Errorf("after %d: in %s, want %s", c.f.Undecided, p.At.Sub(c.f.Last.EndedAt), want)
		}
		c.run(exposed, clean, clean)
	}
	if c.f.Version != version || c.f.State != evidence.StateClosedVerified || !c.f.Watch.DueAt.Equal(due) {
		t.Errorf("undecided re-checks changed the case: %+v", c.f)
	}
	c.run(clean, clean)
	if c.f.Undecided != 0 || c.f.Watch.DueAt.Sub(c.w.now) != 2*hour {
		t.Errorf("%d undecided, next in %s", c.f.Undecided, c.f.Watch.DueAt.Sub(c.w.now))
	}
	c.run(exposed, exposed)
	if c.f.State != evidence.StateConfirmed {
		t.Errorf("the case is %s", c.f.State)
	}
	c.w.verify(nil)
}

// Failures before a finding do not count for it, nor does a run that began before it (ADR 0015, section 2). Otherwise its
// answer could wait for a whole re-check interval, while the case is shown as closed.
func TestOnlyFailuresAfterAFindingDelayItsAnswer(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateClosedVerified)
	policy := c.w.cond.Policy
	policy.RecheckIntervalSeconds = 90 * 24 * 3600
	c.w.setPolicy(policy)
	c.run(clean, clean)
	for range 4 {
		c.run(undecided)
	}
	c.wait()
	c.w.pass(time.Second)
	c.found(evidence.SeverityCritical)
	c.conclude(undecided) // It began before the finding.
	if p := c.plan(); !p.Due(c.w.now) || c.f.Undecided != 0 {
		t.Errorf("%+v after %d failures", p, c.f.Undecided)
	}
	// Another finding between the retries starts them again.
	for range 2 {
		for _, want := range []time.Duration{5 * minute, 30 * minute, 4 * hour, 90 * 24 * hour} {
			c.run(undecided)
			if p := c.plan(); p.At.Sub(c.f.Last.EndedAt) != want {
				t.Errorf("after %d failures: in %s, want %s", c.f.Undecided, p.At.Sub(c.f.Last.EndedAt), want)
			}
		}
		c.w.pass(hour)
		c.found(evidence.SeverityLow)
	}
	c.w.verify(nil)
}

func TestANewFindingOnAClosedCaseIsCheckedAtOnce(t *testing.T) {
	t.Parallel()
	dueNow := func(c *tracked, when string) {
		t.Helper()
		if p := c.plan(); p.Do != DoRun || !p.Due(c.w.now) || c.f.State != evidence.StateClosedVerified {
			t.Errorf("%s: %s, %+v", when, c.f.State, p)
		}
	}
	c := inState(t, evidence.StateClosedVerified)
	c.w.pass(hour)
	c.found(evidence.SeverityCritical)
	dueNow(c, "after the finding")
	c.run(clean, clean)
	if p := c.plan(); p.Due(c.w.now) || !c.f.Watch.FindingAt.IsZero() {
		t.Errorf("after a clean re-check: %+v", p)
	}
	// A finding that arrives while a re-check is under way is not answered by it.
	c.wait()
	c.w.pass(time.Second)
	c.found(evidence.SeverityLow)
	c.conclude(clean, clean)
	// The next one must be newer than this, also by a clock that is a little behind.
	if p := c.plan(); !p.At.Equal(c.w.now.Add(runLead)) {
		t.Errorf("directly after a re-check that began before the finding: %+v", p)
	}
	c.w.pass(runLead)
	dueNow(c, "after a re-check that began before the finding")
	// One that arrives after failures does not wait for the next retry, and a failure does not answer it.
	c.run(undecided)
	if p := c.plan(); p.Due(c.w.now) || p.At.Sub(c.f.Last.EndedAt) != 5*minute {
		t.Errorf("after an undecided re-check: %+v", p)
	}
	c.w.pass(time.Second)
	c.found(evidence.SeverityLow)
	dueNow(c, "after a finding between two retries")
	c.wait()
	c.w.pass(time.Second)
	c.found(evidence.SeverityLow)
	c.conclude(undecided)
	dueNow(c, "after an undecided re-check that began before the finding")
	c.run(exposed, exposed)
	if c.f.State != evidence.StateConfirmed {
		t.Errorf("the case is %s", c.f.State)
	}
	c.w.verify(nil)
}
