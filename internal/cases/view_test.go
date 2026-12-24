package cases

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

func (c *tracked) look(who Caller) Shown { return Look(c.f, c.w.cond, who, c.w.now) }

// ADR 0012, decision 18: the situations of the table for somebody who may do everything and for somebody who may do
// nothing.
func TestNextStep(t *testing.T) {
	t.Parallel()
	everything := analyst
	everything.Operator = true
	person := evidencetest.User("daniel")
	role := func(m Move) NextStep { return NextStep{Actor: ActorOther, Move: m, Who: WhoRole} }
	you := func(m Move) NextStep { return NextStep{Actor: ActorYou, Move: m} }
	nobody := func(reason string) NextStep { return NextStep{Actor: ActorNobody, Reason: reason} }
	usedUp := func(c *tracked) {
		for range ReproduceAttempts {
			c.run(undecided)
		}
	}
	for name, tt := range map[string]struct {
		state   evidence.State
		prepare func(c *tracked)
		want    NextStep
		viewer  NextStep
	}{
		"new, retries used up":    {evidence.StateNew, usedUp, you(MoveCheckAgain), role(MoveCheckAgain)},
		"confirmed":               {evidence.StateConfirmed, nil, you(MoveClaimFix), role(MoveClaimFix)},
		"remediating by yourself": {evidence.StateRemediating, nil, you(MoveClaimFix), NextStep{Actor: ActorOther, Move: MoveClaimFix, Who: WhoPerson, Person: analyst.Actor}},
		"remediating by another person": {evidence.StateRemediating, func(c *tracked) { c.f.WorkBy = person },
			NextStep{Actor: ActorOther, Move: MoveClaimFix, Who: WhoPerson, Person: person},
			NextStep{Actor: ActorOther, Move: MoveClaimFix, Who: WhoPerson, Person: person}},
		"not reproduced":  {evidence.StateNotReproduced, nil, nobody("not_reproduced"), nobody("not_reproduced")},
		"unverifiable":    {evidence.StateUnverifiable, nil, nobody("no_recipe"), nobody("no_recipe")},
		"closed attested": {evidence.StateClosedAttested, nil, nobody("closed_attested"), nobody("closed_attested")},
		"risk accepted":   {evidence.StateRiskAccepted, nil, nobody("risk_accepted"), nobody("risk_accepted")},
	} {
		c := inState(t, tt.state)
		if tt.prepare != nil {
			tt.prepare(c)
		}
		if got := c.look(everything).NextStep; got != tt.want {
			t.Errorf("%s: %+v, want %+v", name, got, tt.want)
		}
		if got := c.look(callers["viewer"]).NextStep; got != tt.viewer {
			t.Errorf("%s, for a viewer: %+v, want %+v", name, got, tt.viewer)
		}
	}

	// Somebody who started work and has lost the role since cannot go on.
	c := inState(t, evidence.StateRemediating)
	lost := Caller{Actor: analyst.Actor}
	if got := c.look(lost).NextStep; got != role(MoveClaimFix) {
		t.Errorf("without the role: %+v", got)
	}

	// The states that wait for a run show when it comes, and that it is under way.
	for state, purpose := range purposes {
		c := inState(t, state)
		want := NextStep{Actor: ActorCheck, Purpose: purpose, At: c.plan().At}
		if got := c.look(everything).NextStep; got != want {
			t.Errorf("%s: %+v, want %+v", state, got, want)
		}
		c.w.now = c.plan().At.Add(minute)
		if got := c.look(everything).NextStep; !got.At.Equal(c.w.now) {
			t.Errorf("%s: an overdue run is planned for %s, which is past", state, got.At)
		}
		c.carry()
		want = NextStep{Actor: ActorCheck, Purpose: purpose, Running: true}
		if got := c.look(callers["viewer"]).NextStep; got != want {
			t.Errorf("%s, run under way: %+v, want %+v", state, got, want)
		}
	}
}

// When the proof is back, the time of the next check is shown at once and not only after the scheduler has recorded that the
// watch goes on.
func TestTheNextCheckIsShownBeforeTheWatchIsResumed(t *testing.T) {
	t.Parallel()
	for _, state := range []evidence.State{evidence.StateVerifying, evidence.StateClosedVerified} {
		c := inState(t, state)
		c.w.loseProof()
		c.carry()
		c.w.regainProof()
		before := c.look(analyst)
		if p := c.carry(); p.Do != DoResume {
			t.Fatalf("%s: %+v", state, p)
		}
		after := c.look(analyst)
		if before.NextStep != after.NextStep || before.NextStep.Actor != ActorCheck || before.NextStep.At.IsZero() {
			t.Errorf("%s: %+v before, %+v after", state, before.NextStep, after.NextStep)
		}
		if state == evidence.StateVerifying && (before.Progress.NextRunAt.IsZero() || *before.Progress != *after.Progress) {
			t.Errorf("%+v before, %+v after", before.Progress, after.Progress)
		}
	}
}

// The first two rows of the table concern every state that needs a check, and no other. The proof comes before the
// vantage points.
func TestNextStepWhenChecksCannotRun(t *testing.T) {
	t.Parallel()
	needing := []evidence.State{evidence.StateNew, evidence.StateConfirmed, evidence.StateRemediating, evidence.StateVerifying, evidence.StateClosedVerified}
	for _, state := range evidence.States() {
		c := inState(t, state)
		needs := slices.Contains(needing, state)
		expect := func(who Caller, want NextStep) {
			t.Helper()
			if !needs && want.Actor != ActorNobody {
				want = NextStep{Actor: ActorNobody, Reason: c.look(analyst).NextStep.Reason}
			}
			if got := c.look(who).NextStep; got != want {
				t.Errorf("%s: %+v, want %+v", state, got, want)
			}
		}
		c.w.cond.VantagePoints = 1
		expect(analyst, NextStep{Actor: ActorOther, Move: MoveAddVantagePoint, Who: WhoOperator})
		expect(callers["operator"], NextStep{Actor: ActorYou, Move: MoveAddVantagePoint})
		if s := c.look(analyst); !s.BlockedSince.IsZero() {
			t.Errorf("%s: blocked without vantage points", state)
		}
		c.w.pass(hour)
		c.w.loseProof()
		lost := c.w.now
		c.w.pass(hour)
		expect(analyst, NextStep{Actor: ActorYou, Move: MoveProveDomain})
		expect(callers["operator"], NextStep{Actor: ActorOther, Move: MoveProveDomain, Who: WhoRole})
		if s := c.look(analyst); needs != s.BlockedSince.Equal(lost) || needs == s.BlockedSince.IsZero() {
			t.Errorf("%s: blocked since %s, want %s: %t", state, s.BlockedSince, lost, needs)
		}
	}
}

func TestBlockedSinceTheCaseNeedsACheck(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.cond.Proof = Proof{} // never proven
	w.pass(hour)
	c := w.open("db.example.com", 5432, evidence.SeverityHigh)
	if s := c.look(analyst); !s.BlockedSince.Equal(c.f.Created.At) || s.Reproduce != ReproduceBlocked {
		t.Errorf("%s, %s", s.BlockedSince, s.Reproduce)
	}
	c = inState(t, evidence.StateNotReproduced)
	c.w.loseProof()
	c.w.pass(hour)
	c.found(evidence.SeverityHigh)
	if s := c.look(analyst); !s.BlockedSince.Equal(c.f.Entered.At) {
		t.Errorf("%s, want %s", s.BlockedSince, c.f.Entered.At)
	}
}

func TestReproduceStatus(t *testing.T) {
	t.Parallel()
	for _, state := range evidence.States() {
		if s := inState(t, state).look(analyst); (s.Reproduce != "") != (state == evidence.StateNew) {
			t.Errorf("%s: %q", state, s.Reproduce)
		}
	}
	c := inState(t, evidence.StateNew)
	expect := func(when string, want ReproduceStatus) {
		t.Helper()
		if got := c.look(analyst).Reproduce; got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
	}
	expect("before the first run", ReproduceRetrying)
	for range ReproduceAttempts - 1 {
		c.run(exposed)
		expect("with retries left", ReproduceRetrying)
	}
	proof := c.w.cond.Proof
	c.w.cond.Proof = Proof{EndedAt: c.w.now}
	expect("with retries left and no proof", ReproduceBlocked)
	c.w.cond.Proof = proof
	c.run(exposed, clean, undecided)
	expect("the last run saw it once", ReproducePartially)
	c.w.cond.Proof = Proof{EndedAt: c.w.now}
	expect("retries used up and no proof", ReproducePartially) // No automatic run waits for the proof.
	c.w.cond.Proof = proof
	c.mustAct(ActionCheckAgain)
	expect("a run by hand", ReproduceRetrying)
	c.conclude(clean)
	expect("the last run did not see it", ReproduceExhausted)
}

func show(chain [6]Link) string {
	var b strings.Builder
	for _, l := range chain {
		fmt.Fprintf(&b, "%s", l.State)
		if l.Holds {
			b.WriteString("+")
		}
		if !l.Entry.IsZero() {
			b.WriteString("#")
		}
		b.WriteString(" ")
	}
	return strings.TrimSpace(b.String())
}

// The chain of every state. A plus means that the link holds, a hash that it names an entry.
func TestChain(t *testing.T) {
	t.Parallel()
	const start = "recorded+# recorded+# "
	lose := func(c *tracked) { c.w.loseProof() }
	for name, tt := range map[string]struct {
		state   evidence.State
		prepare func(c *tracked)
		want    string
	}{
		"new":               {evidence.StateNew, nil, start + "in_progress not_reached not_reached not_reached"},
		"new, one attempt":  {evidence.StateNew, func(c *tracked) { c.run(exposed) }, start + "in_progress# not_reached not_reached not_reached"},
		"new, undecided":    {evidence.StateNew, func(c *tracked) { c.f.Undecided = ReproduceAttempts - 1; c.f.Last = &LastRun{}; c.run(undecided) }, start + "undecided# not_reached not_reached not_reached"},
		"new, never proven": {evidence.StateNew, func(c *tracked) { c.w.cond.Proof = Proof{} }, "recorded+# blocked not_reached not_reached not_reached not_reached"},
		"new, proof lost after an attempt": {evidence.StateNew, func(c *tracked) { c.run(undecided); lose(c) },
			"recorded+# blocked# undecided# not_reached not_reached not_reached"},
		"not reproduced":             {evidence.StateNotReproduced, nil, start + "recorded# not_reached not_reached not_reached"},
		"not reproduced, proof lost": {evidence.StateNotReproduced, lose, "recorded+# not_reached# recorded# not_reached not_reached not_reached"},
		"unverifiable":               {evidence.StateUnverifiable, nil, start + "not_reached not_reached not_reached not_reached"},
		"confirmed":                  {evidence.StateConfirmed, nil, start + "exposed+# not_reached not_reached not_reached"},
		"remediating":                {evidence.StateRemediating, nil, start + "exposed+# in_progress# not_reached not_reached"},
		"verifying":                  {evidence.StateVerifying, nil, start + "exposed+# recorded+# in_progress not_reached"},
		"verifying, one run":         {evidence.StateVerifying, func(c *tracked) { c.run(clean, clean) }, start + "exposed+# recorded+# counting# not_reached"},
		"verifying, proof lost":      {evidence.StateVerifying, lose, "recorded+# blocked# exposed+# recorded+# in_progress not_reached"},
		"stalled": {evidence.StateVerifying, func(c *tracked) { c.run(clean, clean); c.w.now = c.f.Claim.EndsAt(); c.carry() },
			start + "exposed+# not_reached not_reached not_reached"},
		"closed verified": {evidence.StateClosedVerified, nil, start + "exposed+# recorded+# recorded+# closed_verified+#"},
		"closed verified, re-check that could not tell": {evidence.StateClosedVerified, func(c *tracked) { c.run(exposed) },
			start + "exposed+# recorded+# recorded+# closed_verified+#"},
		"reopened":        {evidence.StateClosedVerified, func(c *tracked) { c.run(exposed, exposed) }, start + "exposed+# not_reached not_reached not_reached"},
		"closed attested": {evidence.StateClosedAttested, nil, start + "undecided not_reached not_reached recorded#"},
		"risk accepted":   {evidence.StateRiskAccepted, nil, start + "exposed+# not_reached not_reached not_reached"},
	} {
		c := inState(t, tt.state)
		if tt.prepare != nil {
			tt.prepare(c)
		}
		got := c.look(analyst).Chain
		if show(got) != tt.want {
			t.Errorf("%s:\n%s, want\n%s", name, show(got), tt.want)
		}
		for i, link := range []LinkName{LinkClaim, LinkOwnership, LinkReproduction, LinkAction, LinkVerification, LinkClosure} {
			if got[i].Name != link {
				t.Errorf("%s: link %d is %s", name, i, got[i].Name)
			}
		}
	}

	// The entries of a closed case are those on which the closure rests, also after re-checks.
	c := inState(t, evidence.StateClosedVerified)
	c.run(clean, clean)
	closure := c.w.verify(nil).Closures[0]
	links := c.look(analyst).Chain
	if links[2].Entry.Seq != closure.ReproducedBySeq || links[4].Entry.Seq != closure.RunSeqs[2] || links[5].Entry.Seq != closure.Seq {
		t.Errorf("%+v, but the closure is %+v", links, closure)
	}
	for _, link := range links {
		p, err := c.w.l.Entries[link.Entry.Seq-1].Statement()
		if err != nil {
			t.Fatal(err)
		}
		if at := p.(evidence.LedgerPredicate).Header().RecordedAt.Time(); link.Name != LinkOwnership && !at.Equal(link.Entry.At) {
			t.Errorf("%s: entry %d is of %s, not %s", link.Name, link.Entry.Seq, at, link.Entry.At)
		}
	}
	// Cases without a recipe that phase 5 lets a person close or accept have no run to show.
	c = inState(t, evidence.StateUnverifiable)
	for state, want := range map[evidence.State]string{
		evidence.StateClosedAttested: start + "not_reached not_reached not_reached recorded#",
		evidence.StateRiskAccepted:   start + "not_reached not_reached not_reached not_reached",
	} {
		c.f.State = state
		if got := show(c.look(analyst).Chain); got != want {
			t.Errorf("%s without a recipe: %s", state, got)
		}
	}
}

func TestProgress(t *testing.T) {
	t.Parallel()
	for _, state := range evidence.States() {
		if p := inState(t, state).look(analyst).Progress; (p != nil) != (state == evidence.StateVerifying) {
			t.Errorf("%s: %+v", state, p)
		}
	}
	c := inState(t, evidence.StateVerifying)
	claim := *c.f.Claim
	expect := func(when string, runs int, first time.Time, closes bool) *Progress {
		t.Helper()
		p := c.look(analyst).Progress
		if p.CleanRuns != runs || !p.FirstCleanAt.Equal(first) || p.ClosesIfNextIsClean != closes {
			t.Errorf("%s: %+v, want %d clean runs since %s, closes %t", when, p, runs, first, closes)
		}
		if p.Claim != claim.Entry || p.Rule != claim.Policy || !p.EndsAt.Equal(claim.Entry.At.Add(7*24*hour)) {
			t.Errorf("%s: %+v", when, p)
		}
		return p
	}
	expect("before the first run", 0, time.Time{}, false)
	c.run(clean, clean)
	first := c.f.Claim.Counted[0].Time()
	expect("one clean run", 1, first, false)
	c.run(clean, clean)
	if p := expect("two clean runs", 2, first, true); !p.NextRunAt.Equal(c.plan().At) || p.NextRunAt.IsZero() {
		t.Errorf("the next run is at %s, planned at %s", p.NextRunAt, c.plan().At)
	}
	vantagePoints := c.w.cond.VantagePoints
	c.w.cond.VantagePoints = 1
	if p := expect("too few vantage points", 2, first, false); !p.NextRunAt.IsZero() {
		t.Errorf("a run is planned at %s without vantage points", p.NextRunAt)
	}
	c.w.cond.VantagePoints = vantagePoints
	proof := c.w.cond.Proof
	c.w.cond.Proof.ChecksAllowed = false
	if p := expect("blocked", 2, first, false); !p.NextRunAt.IsZero() {
		t.Errorf("a run is planned at %s without a proof", p.NextRunAt)
	}
	c.w.cond.Proof = proof
	c.wait()
	if p := expect("a run under way", 2, first, true); !p.NextRunAt.IsZero() {
		t.Errorf("a run is planned at %s while one is under way", p.NextRunAt)
	}
	c.conclude(clean, clean, exposed)
	expect("somebody saw it", 0, time.Time{}, false)

	// It is no promise if the run could end after the window, or if clocks that differ a little could spoil it.
	c = verifyingWith(t, 2, hour, 24*hour)
	c.run(clean, clean)
	if p := c.look(analyst).Progress; !p.ClosesIfNextIsClean {
		t.Errorf("the second of two runs: %+v", p)
	}
	c.w.cond.SpacingUntil = c.f.Claim.EndsAt().Add(-minute)
	if p := c.look(analyst).Progress; p.ClosesIfNextIsClean || p.NextRunAt.IsZero() {
		t.Errorf("a run just before the end: %+v", p)
	}
	c = verifyingWith(t, 2, hour, hour+runAllowance+10*time.Second)
	c.run(clean, clean)
	if p := c.look(analyst).Progress; p.ClosesIfNextIsClean || p.NextRunAt.Sub(p.FirstCleanAt) != hour+3*time.Second {
		t.Errorf("a run without a margin for clocks: %+v", p)
	}
	// Nobody knows when a run ends that takes longer than it should. An observation after the window is too late.
	c = verifyingWith(t, 2, hour, 24*hour)
	c.run(clean, clean)
	c.wait()
	created, end := c.w.now, c.f.Claim.EndsAt()
	for _, tt := range []struct {
		now  time.Time
		want bool
	}{
		{created, true}, {created.Add(runAllowance), true}, {created.Add(hour), true}, {end.Add(-runAllowance), true},
		{end.Add(1 - runAllowance), false}, {end, false}, {end.Add(48 * hour), false},
	} {
		c.w.now = tt.now
		if p := c.look(analyst).Progress; p.ClosesIfNextIsClean != tt.want {
			t.Errorf("a run under way for %s, %s before the end: closes %t", tt.now.Sub(created), end.Sub(tt.now), p.ClosesIfNextIsClean)
		}
	}
	c = verifyingWith(t, 1, 0, 24*hour)
	if p := c.look(analyst).Progress; !p.ClosesIfNextIsClean {
		t.Errorf("one run without an interval: %+v", p)
	}
	c = verifyingWith(t, 1, hour, 24*hour)
	if p := c.look(analyst).Progress; p.ClosesIfNextIsClean {
		t.Errorf("one run cannot span an interval: %+v", p)
	}
}

func TestOverdueAndViews(t *testing.T) {
	t.Parallel()
	const day = 24 * hour
	for state, want := range map[evidence.State][]View{
		evidence.StateNew:            {ViewOpen, ViewAll},
		evidence.StateConfirmed:      {ViewOpen, ViewYours, ViewOverdue, ViewAll},
		evidence.StateNotReproduced:  {ViewAll},
		evidence.StateUnverifiable:   {ViewOpen, ViewAll},
		evidence.StateRemediating:    {ViewOpen, ViewYours, ViewOverdue, ViewAll},
		evidence.StateVerifying:      {ViewOpen, ViewOverdue, ViewAll},
		evidence.StateClosedVerified: {ViewOnWatch, ViewAll},
		evidence.StateClosedAttested: {ViewAll},
		evidence.StateRiskAccepted:   {ViewAll},
	} {
		c := inState(t, state)
		c.w.pass(15 * day)
		s := c.look(analyst)
		if !reflect.DeepEqual(s.Views, want) || s.Overdue != slices.Contains(want, ViewOverdue) || s.Overdue == s.DueAt.IsZero() {
			t.Errorf("%s: %v, due %s, overdue %t, want %v", state, s.Views, s.DueAt, s.Overdue, want)
		}
		if slices.Contains(c.look(callers["viewer"]).Views, ViewYours) {
			t.Errorf("%s: it is the move of a viewer", state)
		}
	}
	c := inState(t, evidence.StateConfirmed)
	c.w.now = c.f.DueAt
	if s := c.look(analyst); s.Overdue {
		t.Error("overdue at the due date, not after it")
	}
	c.w.pass(1)
	if s := c.look(analyst); !s.Overdue {
		t.Error("not overdue after the due date")
	}
	// A closed case whose watch is suspended stays where people look for it, and says what it needs.
	c = inState(t, evidence.StateClosedVerified)
	c.w.loseProof()
	if s := c.look(analyst); !reflect.DeepEqual(s.Views, []View{ViewOnWatch, ViewAll}) || s.NextStep.Move != MoveProveDomain || s.BlockedSince.IsZero() {
		t.Errorf("%v, %+v", s.Views, s.NextStep)
	}
}

func TestLookShowsEveryAction(t *testing.T) {
	t.Parallel()
	c := inState(t, evidence.StateConfirmed)
	want := []ActionState{
		{ActionStartWork, Refusal{}}, {ActionWithdrawWork, Refusal{Why: WhyIllegalTransition}},
		{ActionClaimFix, Refusal{}}, {ActionCheckAgain, Refusal{Why: WhyIllegalTransition}},
	}
	if got := c.look(analyst).Actions; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	const always = "times_from_signer people_attested_by_server"
	port, path := inState(t, evidence.StateNew).f, Facts{}
	path.Check = new(*port.Check)
	path.Check.Recipe = pathRecipe
	alias := path
	alias.Check = new(*port.Check)
	alias.Check.Recipe = aliasRecipe
	for name, tt := range map[string]struct {
		f    Facts
		o    Observed
		want string
	}{
		"no recipe":         {Facts{}, Observed{}, "no_check " + always},
		"nothing observed":  {port, Observed{}, always},
		"port":              {port, Observed{Reasons: []recipes.Reason{recipes.ReasonConnectionRefused}}, "vantage_points_of_installation port_only " + always},
		"port, no answer":   {port, Observed{Reasons: []recipes.Reason{recipes.ReasonFiltered}}, "vantage_points_of_installation filtered_may_be_open_elsewhere port_only " + always},
		"one vantage point": {path, Observed{Reasons: []recipes.Reason{recipes.ReasonNotFound}, SingleVantagePoint: true}, "single_vantage_point vantage_points_of_installation " + always},
		"access denied":     {path, Observed{Reasons: []recipes.Reason{recipes.ReasonAccessDenied}}, "vantage_points_of_installation refused_may_be_public_elsewhere " + always},
		"alias":             {alias, Observed{Reasons: []recipes.Reason{recipes.ReasonAliasTargetExists}}, "vantage_points_of_installation takeover_not_tested " + always},
		"no alias":          {alias, Observed{Reasons: []recipes.Reason{recipes.ReasonNoAlias}}, "vantage_points_of_installation takeover_not_tested alias_may_be_hidden " + always},
		"development":       {path, Observed{Reasons: []recipes.Reason{recipes.ReasonNotFound}, Relaxed: true}, "vantage_points_of_installation relaxed_network_rules " + always},
	} {
		var got []string
		for _, l := range Limits(tt.f, tt.o) {
			got = append(got, string(l))
		}
		if strings.Join(got, " ") != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
}
