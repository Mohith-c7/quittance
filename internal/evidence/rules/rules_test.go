package rules_test

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

const (
	e = evidence.Exposed
	c = evidence.NotExposed
	i = evidence.Inconclusive
)

func wantViolation(t *testing.T, err error, code rules.Code) {
	t.Helper()
	var v *rules.Violation
	if !errors.As(err, &v) || v.Code != code {
		t.Errorf("error = %v, want %s", err, code)
	}
}

func votes(outcomes ...evidence.Outcome) []rules.Vote {
	var out []rules.Vote
	for n, o := range outcomes {
		out = append(out, rules.Vote{Vantage: evidencetest.ID(fmt.Sprint("v", n)), Outcome: o})
	}
	return out
}

func TestQuorum(t *testing.T) {
	const (
		quorum, split  = evidence.ReasonQuorum, evidence.ReasonSplit
		fewV, fewR     = evidence.ReasonInsufficientVantages, evidence.ReasonInsufficientResults
		notEnoughToRun = 1
	)
	tests := []struct {
		name     string
		m, n     int
		eligible int
		outcomes []evidence.Outcome
		verdict  evidence.Outcome
		reason   evidence.QuorumReason
	}{
		{"unanimous exposed", 2, 3, 3, []evidence.Outcome{e, e, e}, e, quorum},
		{"unanimous clean", 2, 3, 3, []evidence.Outcome{c, c, c}, c, quorum},
		{"exposed at exactly m", 2, 3, 3, []evidence.Outcome{e, e, c}, e, quorum},
		{"clean at exactly m", 2, 3, 3, []evidence.Outcome{c, c, i}, c, quorum},
		{"clean majority with one dissent", 2, 3, 3, []evidence.Outcome{c, c, e}, i, split},
		{"one of each", 2, 3, 3, []evidence.Outcome{e, c, i}, i, split},
		{"tie", 3, 4, 4, []evidence.Outcome{e, e, c, c}, i, split},
		{"exposed below m, rest inconclusive", 2, 3, 3, []evidence.Outcome{e, i, i}, i, split},
		{"clean below m", 2, 3, 3, []evidence.Outcome{c, i, i}, i, fewR},
		{"all inconclusive", 2, 3, 3, []evidence.Outcome{i, i, i}, i, fewR},
		{"no results", 2, 3, 3, nil, i, fewR},
		{"some vantage points did not answer", 2, 3, 3, []evidence.Outcome{c, c}, c, quorum},
		{"m above the vantage points", 2, 3, notEnoughToRun, []evidence.Outcome{e}, i, fewV},
		{"m above the vantage points, clean", 2, 3, notEnoughToRun, []evidence.Outcome{c}, i, fewV},
		{"no vantage point", 1, 1, 0, nil, i, fewV},
		{"exactly m vantage points", 2, 3, 2, []evidence.Outcome{c, c}, c, quorum},
		{"one of one exposed", 1, 1, 1, []evidence.Outcome{e}, e, quorum},
		{"one of one clean", 1, 1, 1, []evidence.Outcome{c}, c, quorum},
		{"one of one inconclusive", 1, 1, 1, []evidence.Outcome{i}, i, fewR},
		{"more eligible than n", 2, 3, 9, []evidence.Outcome{c, c, c}, c, quorum},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy := evidence.QuorumPolicy{M: tt.m, N: tt.n}
			// The order in which vantage points answer must not matter.
			for shift := range max(1, len(tt.outcomes)) {
				in := votes(append(slices.Clone(tt.outcomes[shift:]), tt.outcomes[:shift]...)...)
				verdict, reason, err := rules.Quorum(policy, tt.eligible, in)
				if err != nil || verdict != tt.verdict || reason != tt.reason {
					t.Errorf("Quorum(%v) = %s, %s, %v; want %s, %s", in, verdict, reason, err, tt.verdict, tt.reason)
				}
			}
		})
	}
}

func TestQuorumRejectsImpossibleRuns(t *testing.T) {
	duplicate := votes(c, c)
	duplicate[1].Vantage = duplicate[0].Vantage
	tests := []struct {
		name     string
		m, n     int
		eligible int
		votes    []rules.Vote
		code     rules.Code
	}{
		{"same vantage point twice", 2, 3, 3, duplicate, rules.DuplicateVantage},
		{"more observations than n", 2, 3, 5, votes(c, c, c, c), rules.TooManyObservations},
		{"more observations than eligible vantage points", 2, 3, 1, votes(c, c), rules.TooManyObservations},
		{"m is zero", 0, 3, 3, votes(c), rules.InvalidPolicy},
		{"m above n", 4, 3, 3, votes(c), rules.InvalidPolicy},
		{"no majority", 1, 2, 2, votes(c), rules.InvalidPolicy},
		{"half is not a majority", 2, 4, 4, votes(c), rules.InvalidPolicy},
		{"n is zero", 0, 0, 0, nil, rules.InvalidPolicy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := rules.Quorum(evidence.QuorumPolicy{M: tt.m, N: tt.n}, tt.eligible, tt.votes)
			wantViolation(t, err, tt.code)
		})
	}
}

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func check(params string) rules.Check {
	return rules.Check{Recipe: evidence.Recipe{ID: "tcp.port_open", Version: 1}, Params: jsontext.Value(params), Target: "db.example.com"}
}

// run makes a run at a time in minutes with one observation per outcome.
func run(seq uint64, minutes int, outcomes ...evidence.Outcome) rules.Run {
	r := rules.Run{Seq: seq, ID: evidencetest.ID(fmt.Sprint("run ", seq))}
	r.Verdict, _, _ = rules.Quorum(evidence.QuorumPolicy{M: 2, N: 3}, 3, votes(outcomes...))
	for n, o := range outcomes {
		r.Observations = append(r.Observations, rules.Observation{
			Digest: evidence.DigestOf(fmt.Appendf(nil, "%d %d", seq, n)), Check: check(`{"port":5432}`), Outcome: o,
			JobID:      evidencetest.ID(fmt.Sprint("job ", seq, n)),
			FinishedAt: start.Add(time.Duration(minutes)*time.Minute - time.Duration(n)*time.Second),
		})
	}
	return r
}

func TestStreakAndCountedRuns(t *testing.T) {
	tests := []struct {
		name    string
		runs    []rules.Run
		streaks []int
		counted []uint64
	}{
		{"no runs", nil, nil, nil},
		{"clean runs count", []rules.Run{run(1, 0, c, c, c), run(2, 1, c, c, i)}, []int{1, 2}, []uint64{1, 2}},
		{"inconclusive neither counts nor resets", []rules.Run{run(1, 0, c, c, c), run(2, 1, c, i, i), run(3, 2, i, i, i), run(4, 3, c, c, c)}, []int{1, 1, 1, 2}, []uint64{1, 4}},
		{"exposed verdict resets", []rules.Run{run(1, 0, c, c, c), run(2, 1, e, e, c), run(3, 2, c, c, c)}, []int{1, 0, 1}, []uint64{3}},
		{"one exposed observation resets although the verdict is inconclusive", []rules.Run{run(1, 0, c, c, c), run(2, 1, c, c, e), run(3, 2, c, c, c)}, []int{1, 0, 1}, []uint64{3}},
		{"reset at the end", []rules.Run{run(1, 0, c, c, c), run(2, 1, e, i, i)}, []int{1, 0}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			streak := 0
			for n, r := range tt.runs {
				if streak = rules.NextStreak(streak, r); streak != tt.streaks[n] {
					t.Errorf("streak after run %d = %d, want %d", r.Seq, streak, tt.streaks[n])
				}
			}
			var got []uint64
			for _, r := range rules.CountedRuns(tt.runs) {
				got = append(got, r.Seq)
			}
			if !slices.Equal(got, tt.counted) {
				t.Errorf("counted runs = %v, want %v", got, tt.counted)
			}
		})
	}
}

func TestEvaluateClosure(t *testing.T) {
	policy := evidence.PolicySnapshot{M: 2, N: 3, K: 3, MinIntervalSeconds: 3600, WindowSeconds: 86400}
	reproduced := run(5, -100, e, e, c)
	clean := func() []rules.Run {
		return []rules.Run{run(10, 0, c, c, c), run(11, 30, c, c, c), run(12, 60, c, c, i)}
	}
	alter := func(change func(o *rules.Observation)) []rules.Run {
		runs := clean()
		change(&runs[1].Observations[2])
		return runs
	}

	t.Run("closes", func(t *testing.T) {
		got, err := rules.EvaluateClosure(policy, reproduced, clean())
		if err != nil {
			t.Fatal(err)
		}
		if got.Policy != policy.Closure() || got.ReproducedBy.Seq != 5 ||
			!slices.Equal(got.Runs, []evidence.EntryRef{{Seq: 10}, {Seq: 11}, {Seq: 12}}) ||
			!got.FirstCleanAt.Time().Equal(start) || !got.LastCleanAt.Time().Equal(start.Add(time.Hour)) {
			t.Errorf("closure = %+v", got)
		}
	})
	t.Run("counts every clean run after the last reset", func(t *testing.T) {
		runs := append([]rules.Run{run(8, -20, c, c, c), run(9, -10, c, c, e)}, clean()...)
		runs = append(runs, run(13, 61, i, i, i), run(14, 62, c, c, c))
		got, err := rules.EvaluateClosure(policy, reproduced, runs)
		if err != nil || !slices.Equal(got.Runs, []evidence.EntryRef{{Seq: 10}, {Seq: 11}, {Seq: 12}, {Seq: 14}}) {
			t.Errorf("closure = %+v, %v", got, err)
		}
	})
	t.Run("parameters in another notation", func(t *testing.T) {
		if _, err := rules.EvaluateClosure(policy, reproduced, alter(func(o *rules.Observation) { o.Check = check(` { "port" : 5432 } `) })); err != nil {
			t.Error(err)
		}
	})
	t.Run("one run is enough when the policy says so", func(t *testing.T) {
		single := evidence.PolicySnapshot{M: 1, N: 1, K: 1, WindowSeconds: 1}
		if _, err := rules.EvaluateClosure(single, reproduced, clean()[:1]); err != nil {
			t.Error(err)
		}
	})

	overlapping := clean()
	overlapping[2].Observations[0] = overlapping[0].Observations[0]
	backwards := clean()
	backwards[0], backwards[2] = backwards[2], backwards[0]
	mixed := run(5, -100, e, e, c)
	mixed.Observations[1].Check = check(`{"port":1}`)
	invalid := policy
	invalid.K = 0
	tests := []struct {
		name       string
		policy     evidence.PolicySnapshot
		reproduced rules.Run
		runs       []rules.Run
		code       rules.Code
	}{
		{"no runs", policy, reproduced, nil, rules.ClosureTooFewRuns},
		{"one run short", policy, reproduced, clean()[:2], rules.ClosureTooFewRuns},
		{"a late exposed observation", policy, reproduced, append(clean(), run(13, 70, c, c, e)), rules.ClosureTooFewRuns},
		{"shared observation", policy, reproduced, overlapping, rules.ClosureOverlap},
		{"one second short", evidence.PolicySnapshot{M: 2, N: 3, K: 3, MinIntervalSeconds: 3601, WindowSeconds: 1}, reproduced, clean(), rules.ClosureInterval},
		{"runs in reverse", policy, reproduced, backwards, rules.ClosureInterval},
		{"other recipe", policy, reproduced, alter(func(o *rules.Observation) { o.Check.Recipe.ID = "http.path_exposed" }), rules.ClosureCheckMismatch},
		{"other version", policy, reproduced, alter(func(o *rules.Observation) { o.Check.Recipe.Version = 2 }), rules.ClosureCheckMismatch},
		{"other parameters", policy, reproduced, alter(func(o *rules.Observation) { o.Check = check(`{"port":5433}`) }), rules.ClosureCheckMismatch},
		{"other target", policy, reproduced, alter(func(o *rules.Observation) { o.Check.Target = "db2.example.com" }), rules.ClosureCheckMismatch},
		{"unreadable parameters", policy, reproduced, alter(func(o *rules.Observation) { o.Check = check(`{`) }), rules.ClosureCheckMismatch},
		{"reproduced without observations", policy, rules.Run{Seq: 5}, clean(), rules.ClosureCheckMismatch},
		{"reproduced with mixed checks", policy, mixed, clean(), rules.ClosureCheckMismatch},
		{"invalid policy", invalid, reproduced, clean(), rules.InvalidPolicy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := rules.EvaluateClosure(tt.policy, tt.reproduced, tt.runs)
			wantViolation(t, err, tt.code)
			if got != nil {
				t.Errorf("closure = %+v, want none", got)
			}
		})
	}
}

func TestCheckEqualKeepsLargeIntegersApart(t *testing.T) {
	if check(`{"n":9007199254740993}`).Equal(check(`{"n":9007199254740992}`)) {
		t.Error("two different integers beyond 2^53 are equal")
	}
	if !check(`{"a":1,"b":[1,2]}`).Equal(check(`{"b":[1,2],"a":1}`)) {
		t.Error("member order matters")
	}
	if check(`{"b":[2,1]}`).Equal(check(`{"b":[1,2]}`)) {
		t.Error("array order does not matter")
	}
}

func TestPreparedChecksCompareLikeOthers(t *testing.T) {
	a, same, other := check(`{"a":1,"b":[1,2]}`), check(` {"b":[1.0,2e0], "a":1}`), check(`{"a":1,"b":[1,3]}`)
	for name, tt := range map[string]struct {
		x, y rules.Check
		want bool
	}{
		"both, equal": {a.Prepared(), same.Prepared(), true}, "one, equal": {a.Prepared(), same, true}, "the other, equal": {a, same.Prepared(), true},
		"both, different": {a.Prepared(), other.Prepared(), false}, "one, different": {a.Prepared(), other, false},
	} {
		if got := tt.x.Equal(tt.y); got != tt.want {
			t.Errorf("%s: %t, want %t", name, got, tt.want)
		}
	}
	elsewhere := a
	elsewhere.Target = "x.example.com"
	if a.Prepared().Equal(elsewhere.Prepared()) {
		t.Error("checks of two targets are equal")
	}
}

// The legal transitions are written out again here, from the table in ARCHITECTURE.md section 4. Every
// other combination of event and states must be refused.
func TestTransitions(t *testing.T) {
	legal := map[string]bool{}
	for _, s := range []string{
		"created: > new", "created: > unverifiable",
		"reproduction_verdict: new > confirmed", "reproduction_verdict: new > not_reproduced", "reproduction_verdict: new > new",
		"state_changed: new > unverifiable", "state_changed: not_reproduced > new",
		"state_changed: confirmed > remediating", "state_changed: remediating > confirmed", "state_changed: verifying > confirmed",
		"fix_claimed: confirmed > verifying", "fix_claimed: remediating > verifying",
		"closed_verified: verifying > closed_verified", "regression: closed_verified > confirmed",
		"closure_attested: unverifiable > closed_attested", "recurrence: closed_attested > unverifiable",
		"closure_attested: new > closed_attested", "recurrence: closed_attested > new",
		"risk_accepted: confirmed > risk_accepted", "risk_accepted: remediating > risk_accepted", "risk_accepted: unverifiable > risk_accepted",
		"risk_acceptance_ended: risk_accepted > new",
	} {
		legal[s] = true
	}
	events := []evidence.CaseEventType{
		evidence.CaseCreated, evidence.CaseFindingAdded, evidence.CaseReproductionVerdict, evidence.CaseStateChanged,
		evidence.CaseFixClaimed, evidence.CaseVerificationRun, evidence.CaseClosedVerified, evidence.CaseRecheckClean,
		evidence.CaseRegression, evidence.CaseRiskAccepted, evidence.CaseRiskAcceptanceEnded, evidence.CaseClosureAttested,
		evidence.CaseRecurrence, evidence.CaseOwnerAssigned, evidence.CaseWatchSuspended, evidence.CaseWatchResumed,
	}
	accepted := 0
	for _, event := range events {
		for _, from := range append([]evidence.State{""}, evidence.States()...) {
			for _, to := range append([]evidence.State{""}, evidence.States()...) {
				err := rules.CheckTransition(event, from, to)
				space := " "
				if from == "" {
					space = ""
				}
				name := fmt.Sprintf("%s: %s%s> %s", event, from, space, to)
				if legal[name] {
					accepted++
					if err != nil {
						t.Errorf("%s: %v, want legal", name, err)
					}
				} else {
					if err == nil {
						t.Errorf("%s is accepted, want illegal", name)
						continue
					}
					wantViolation(t, err, rules.IllegalTransition)
				}
			}
		}
	}
	if accepted != len(legal) {
		t.Errorf("%d legal transitions were tried, want %d", accepted, len(legal))
	}
}

// A person may close a case that is new only after an attempt to reproduce it, and only if none decided.
func TestCheckAttestation(t *testing.T) {
	for _, tt := range []struct {
		from     evidence.State
		verdicts []evidence.Outcome
		ok       bool
	}{
		{evidence.StateNew, nil, false},
		{evidence.StateNew, []evidence.Outcome{i}, true},
		{evidence.StateNew, []evidence.Outcome{i, i, i}, true},
		{evidence.StateNew, []evidence.Outcome{e}, false},
		{evidence.StateNew, []evidence.Outcome{i, e}, false},
		{evidence.StateNew, []evidence.Outcome{e, i}, false},
		{evidence.StateNew, []evidence.Outcome{i, c}, false},
		{evidence.StateUnverifiable, nil, true},
	} {
		if err := rules.CheckAttestation(tt.from, tt.verdicts); !tt.ok {
			wantViolation(t, err, rules.AttestationUnsupported)
		} else if err != nil {
			t.Errorf("%s after %v: %v", tt.from, tt.verdicts, err)
		}
	}
}

// Only a case without a recipe can be unverifiable.
func TestCheckRecipe(t *testing.T) {
	const unverifiable = evidence.StateUnverifiable
	for _, from := range append(evidence.States(), "") {
		for _, to := range evidence.States() {
			if err := rules.CheckRecipe(false, from, to); err != nil {
				t.Errorf("without a recipe, %q to %q: %v", from, to, err)
			}
			if err := rules.CheckRecipe(true, from, to); from == unverifiable || to == unverifiable {
				wantViolation(t, err, rules.IllegalTransition)
			} else if err != nil {
				t.Errorf("with a recipe, %q to %q: %v", from, to, err)
			}
		}
	}
}

func TestCheckRecurrence(t *testing.T) {
	for _, from := range []evidence.State{evidence.StateNew, evidence.StateUnverifiable} {
		for _, to := range []evidence.State{evidence.StateNew, evidence.StateUnverifiable} {
			if err := rules.CheckRecurrence(from, to); from != to {
				wantViolation(t, err, rules.IllegalTransition)
			} else if err != nil {
				t.Errorf("%s: %v", from, err)
			}
		}
	}
}

func TestHighestSeverity(t *testing.T) {
	ascending := append([]evidence.Severity{""}, evidence.Severities()...)
	if want := []evidence.Severity{"", "info", "low", "medium", "high", "critical"}; !slices.Equal(ascending, want) {
		t.Fatalf("severities %q", ascending)
	}
	for i, a := range ascending {
		for j, b := range ascending {
			if got, want := rules.HighestSeverity(a, b), ascending[max(i, j)]; got != want {
				t.Errorf("%q and %q: %q, want %q", a, b, got, want)
			}
		}
	}
}

func TestStateRules(t *testing.T) {
	for outcome, want := range map[evidence.Outcome]evidence.State{
		e: evidence.StateConfirmed, c: evidence.StateNotReproduced, i: evidence.StateNew,
	} {
		if got := rules.StateAfterReproduction(outcome); got != want {
			t.Errorf("StateAfterReproduction(%s) = %s, want %s", outcome, got, want)
		}
	}
	for event, want := range map[evidence.CaseEventType]evidence.State{
		evidence.CaseVerificationRun: evidence.StateVerifying, evidence.CaseRecheckClean: evidence.StateClosedVerified, evidence.CaseFindingAdded: "",
	} {
		if got, ok := rules.RequiredState(event); got != want || ok != (want != "") {
			t.Errorf("RequiredState(%s) = %s, %t, want %s", event, got, ok, want)
		}
	}
}

// A case without a recipe has no runs, and nothing that only a run can lead to.
func TestCheckWithoutRecipe(t *testing.T) {
	const (
		unverifiable, isNew = evidence.StateUnverifiable, evidence.StateNew
		attested, accepted  = evidence.StateClosedAttested, evidence.StateRiskAccepted
	)
	for _, event := range []evidence.CaseEventType{
		evidence.CaseReproductionVerdict, evidence.CaseVerificationRun, evidence.CaseRecheckClean, evidence.CaseRegression,
	} {
		wantViolation(t, rules.CheckWithoutRecipe(event, "", ""), rules.RunWithoutRecipe)
		wantViolation(t, rules.CheckWithoutRecipe(event, isNew, isNew), rules.RunWithoutRecipe)
	}
	possible := map[rules.Transition]bool{
		{Event: evidence.CaseCreated, From: "", To: unverifiable}:               true,
		{Event: evidence.CaseClosureAttested, From: unverifiable, To: attested}: true,
		{Event: evidence.CaseRecurrence, From: attested, To: unverifiable}:      true,
		{Event: evidence.CaseRiskAccepted, From: unverifiable, To: accepted}:    true,
		{Event: evidence.CaseRiskAcceptanceEnded, From: accepted, To: isNew}:    true,
		{Event: evidence.CaseStateChanged, From: isNew, To: unverifiable}:       true,
		{Event: evidence.CaseFindingAdded}:                                      true,
		{Event: evidence.CaseOwnerAssigned}:                                     true,
		{Event: evidence.CaseWatchSuspended}:                                    true,
		{Event: evidence.CaseCreated, From: "", To: isNew}:                      true, // excluded by the form of the event
	}
	for tr := range possible {
		if err := rules.CheckWithoutRecipe(tr.Event, tr.From, tr.To); err != nil {
			t.Errorf("%+v: %v", tr, err)
		}
	}
	// Of the legal transitions, no other is possible.
	for _, event := range []evidence.CaseEventType{
		evidence.CaseCreated, evidence.CaseStateChanged, evidence.CaseFixClaimed, evidence.CaseClosedVerified, evidence.CaseRiskAccepted,
		evidence.CaseRiskAcceptanceEnded, evidence.CaseClosureAttested, evidence.CaseRecurrence,
	} {
		for _, from := range append(evidence.States(), "") {
			for _, to := range evidence.States() {
				tr := rules.Transition{Event: event, From: from, To: to}
				if rules.CheckTransition(event, from, to) == nil && !possible[tr] {
					wantViolation(t, rules.CheckWithoutRecipe(event, from, to), rules.IllegalTransition)
				}
			}
		}
	}
}

func TestCheckRun(t *testing.T) {
	created := rules.Check{Recipe: evidence.Recipe{ID: "tcp.port_open", Version: 1}, Params: []byte(`{"port":5432}`), Target: "db.example.com"}
	run := func(change func(c *rules.Check)) rules.Run {
		other := created
		change(&other)
		return rules.Run{Observations: []rules.Observation{{Check: created}, {Check: other}}}
	}
	for name, change := range map[string]func(c *rules.Check){
		"recipe":     func(c *rules.Check) { c.Recipe.ID = "http.path_exposed" },
		"version":    func(c *rules.Check) { c.Recipe.Version = 2 },
		"parameters": func(c *rules.Check) { c.Params = []byte(`{"port":5433}`) },
		"target":     func(c *rules.Check) { c.Target = "db2.example.com" },
	} {
		t.Log(name)
		wantViolation(t, rules.CheckRun(created, run(change)), rules.ObservationMismatch)
	}
	for name, ok := range map[string]rules.Run{
		"the same check":                 run(func(*rules.Check) {}),
		"parameters written another way": run(func(c *rules.Check) { c.Params = []byte(`{ "port": 5432 }`) }),
		"nobody answered":                {},
	} {
		if err := rules.CheckRun(created, ok); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
