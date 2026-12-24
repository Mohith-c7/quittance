package main

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// cutOff matches the errors of work that was interrupted on purpose, and of a run that a server with a slower clock leaves to the
// next round.
var cutOff = regexp.MustCompile(`context canceled|context deadline exceeded|conn closed|i/o timeout|after the time that the entry would get`)

// legal is the part of the state machine in ARCHITECTURE.md, section 4, that this phase can reach, as event, from and to.
var legal = []string{
	"created  new",
	"reproduction_verdict new confirmed", "reproduction_verdict new not_reproduced", "reproduction_verdict new new",
	"state_changed not_reproduced new",
	"state_changed confirmed remediating", "state_changed remediating confirmed",
	"fix_claimed confirmed verifying", "fix_claimed remediating verifying",
	"closed_verified verifying closed_verified", "state_changed verifying confirmed",
	"regression closed_verified confirmed",
}

// cleanRun is a run that counts for a closure.
type cleanRun struct {
	began, ended time.Time
}

// audited is what the ledger has said about a case so far.
type audited struct {
	state     evidence.State
	params    []byte
	recipe    evidence.Recipe
	hostname  string
	claimed   time.Time
	rule      evidence.PolicySnapshot
	streak    []cleanRun
	suspended bool
	// must is the only event that may come next, with its reason, because the last one obliges the server to it.
	must string
	// since is when the state began that the next run is about.
	since time.Time
}

// supported is the closure rule, E7.1.
func (c *audited) supported() bool {
	if len(c.streak) < c.rule.K || len(c.streak) == 0 {
		return false
	}
	first, last := c.streak[0].ended, c.streak[len(c.streak)-1].ended
	return last.Sub(first) >= time.Duration(c.rule.MinIntervalSeconds)*time.Second &&
		!last.After(c.claimed.Add(time.Duration(c.rule.WindowSeconds)*time.Second))
}

// audit goes through the ledger of an organisation and returns the number of its entries.
func (s *soak) audit(o *soakOrg) int {
	s.t.Helper()
	entries := s.fake.Entries(o.id)
	cases := map[evidence.ID]*audited{}
	used := map[int]bool{}
	type interval struct{ from, to time.Time }
	var proven []interval
	for _, e := range entries {
		wrong := func(format string, args ...any) {
			s.t.Helper()
			s.t.Errorf("%s, entry %d at %s: %s", o.slug, e.Seq, e.RecordedAt.Format(time.DateTime), fmt.Sprintf(format, args...))
		}
		if p, ok := e.Predicate.(*evidence.OwnershipProof); ok {
			if p.Event != evidence.OwnershipIssued && len(proven) > 0 { // Any other event ends what was before.
				if last := &proven[len(proven)-1]; last.to.After(e.RecordedAt) {
					last.to = e.RecordedAt
				}
			}
			if p.Event == evidence.OwnershipVerified || p.Event == evidence.OwnershipRenewed {
				proven = append(proven, interval{e.RecordedAt, p.ValidUntil.Time()})
			}
			if p.Verdict != nil {
				s.auditVerdict(p.Verdict, used, wrong)
			}
			continue
		}
		p, ok := e.Predicate.(*evidence.CaseEvent)
		if !ok {
			continue
		}
		c := cases[p.CaseID]
		if c == nil {
			c = &audited{hostname: p.Hostname, params: p.Params}
			if p.Recipe != nil {
				c.recipe = *p.Recipe
			}
			cases[p.CaseID] = c
		}
		name := string(p.Event)
		if p.Reason != "" {
			name += " " + p.Reason
		}
		if c.must != "" && c.must != name {
			wrong("%s, but the entry before demands %s", name, c.must)
		}
		c.must = ""
		s.did[string(p.Event)]++
		if p.Event == evidence.CaseStateChanged {
			s.did[p.Reason]++
		}
		if p.To != "" {
			if move := fmt.Sprintf("%s %s %s", p.Event, p.From, p.To); !slices.Contains(legal, move) || p.From != c.state {
				wrong("the move %q of a case that is %s", move, c.state)
			}
		}
		var run cleanRun
		var exposed int
		if p.Verdict != nil {
			run, exposed = s.auditVerdict(p.Verdict, used, wrong)
			for _, ref := range p.Verdict.Observations {
				job := s.log[s.sent[ref.EnvelopeDigest]].job
				if job.Target != c.hostname || job.Recipe != c.recipe || !bytes.Equal(job.Params, c.params) {
					wrong("the run has checked %s %s with %s, the case is about %s %s with %s", job.Recipe.ID, job.Target, job.Params, c.recipe.ID, c.hostname, c.params)
				}
			}
			if len(p.Verdict.Observations) > 0 && run.began.Before(c.since) {
				wrong("an observation began at %s, before what it answers, at %s", run.began, c.since)
			}
		}
		verdict := evidence.Outcome("")
		if p.Verdict != nil {
			verdict = p.Verdict.Verdict
		}
		switch p.Event {
		case evidence.CaseReproductionVerdict:
			want := map[evidence.Outcome]evidence.State{evidence.Exposed: "confirmed", evidence.NotExposed: "not_reproduced", evidence.Inconclusive: "new"}[verdict]
			if p.To != want {
				wrong("the verdict %s leads to %s", verdict, p.To)
			}
		case evidence.CaseFixClaimed:
			c.claimed, c.rule, c.streak, c.since = e.RecordedAt, *p.PolicySnapshot, nil, e.RecordedAt
		case evidence.CaseVerificationRun:
			if c.state != evidence.StateVerifying || p.Verdict.Policy.M != c.rule.M || p.Verdict.Policy.N != c.rule.N {
				wrong("a verification run of a case that is %s, with the quorum %v instead of %d of %d", c.state, p.Verdict.Policy, c.rule.M, c.rule.N)
			}
			if exposed > 0 { // E7.2
				c.streak = nil
			}
			if verdict == evidence.NotExposed {
				c.streak = append(c.streak, run)
			}
			if p.CleanStreak == nil {
				wrong("a verification run without a streak")
			} else if *p.CleanStreak != len(c.streak) {
				wrong("the streak has %d runs, not %d", len(c.streak), *p.CleanStreak)
			}
			switch {
			case verdict == evidence.Exposed:
				c.must = "state_changed still_exposed"
			case c.supported():
				c.must = "closed_verified"
			}
		case evidence.CaseClosedVerified:
			if !c.supported() {
				wrong("a closure on %d runs: %v, rule %+v, claimed at %s", len(c.streak), c.streak, c.rule, c.claimed)
			}
			c.since = e.RecordedAt
		case evidence.CaseRecheckClean:
			if c.state != evidence.StateClosedVerified || verdict != evidence.NotExposed {
				wrong("a clean re-check with the verdict %s of a case that is %s", verdict, c.state)
			}
			c.since = e.RecordedAt
		case evidence.CaseRegression:
			if verdict != evidence.Exposed {
				wrong("a regression with the verdict %s", verdict)
			}
		case evidence.CaseStateChanged:
			if p.Reason == evidence.ReasonVerificationStalled && e.RecordedAt.Before(c.claimed.Add(time.Duration(c.rule.WindowSeconds)*time.Second)) {
				wrong("the attempt has stalled before its window was over")
			}
		case evidence.CaseWatchSuspended, evidence.CaseWatchResumed:
			if c.suspended == (p.Event == evidence.CaseWatchSuspended) || c.state != evidence.StateVerifying && c.state != evidence.StateClosedVerified {
				wrong("%s of a case that is %s", p.Event, c.state)
			}
			c.suspended = p.Event == evidence.CaseWatchSuspended
		}
		if p.To != "" && p.To != c.state {
			c.state, c.suspended = p.To, false
			if p.To == evidence.StateNew {
				c.since = e.RecordedAt
			}
		}
	}
	for id, c := range cases {
		if c.must != "" {
			s.t.Errorf("%s: case %s ends where %s has to follow", o.slug, id, c.must)
		}
	}
	shown := s.cases(o)
	if len(shown) != len(cases) {
		s.t.Errorf("%s: %d cases on the ledger, %d shown", o.slug, len(cases), len(shown))
	}
	for _, c := range shown {
		id, err := evidence.ParseID(c["id"].(string))
		if err != nil || cases[id] == nil || string(cases[id].state) != c["state"] {
			s.t.Errorf("%s: case %s is shown as %s: %v", o.slug, c["id"], c["state"], err)
		}
	}
	// No active check without a proof (E3.3). The servers' clocks differ by less than a second.
	for _, seen := range s.log {
		if seen.org == o.id && seen.job.Recipe.ID != evidence.OwnershipRecipe && !slices.ContainsFunc(proven, func(i interval) bool {
			return !seen.leased.Before(i.from.Add(-time.Second)) && seen.leased.Before(i.to.Add(time.Second))
		}) {
			s.t.Errorf("%s: %s was checked at %s without a proof", o.slug, seen.job.Target, seen.leased)
		}
	}
	return len(entries)
}

// auditVerdict works out the verdict again from what the vantage points have really seen, by the rule in ARCHITECTURE.md, section 6.
func (s *soak) auditVerdict(v *evidence.Verdict, used map[int]bool, wrong func(string, ...any)) (run cleanRun, exposed int) {
	s.t.Helper()
	clean := 0
	voted := map[evidence.ID]bool{}
	for _, ref := range v.Observations {
		i, known := s.sent[ref.EnvelopeDigest]
		if !known || used[i] {
			wrong("an observation that nobody made, or that another entry rests on: %s", ref.EnvelopeDigest)
			continue
		}
		used[i] = true
		seen := s.log[i]
		if evidence.ID(seen.job.RunID) != v.RunID || evidence.ID(seen.job.VantageID) != ref.VantageID || voted[ref.VantageID] || seen.outcome != ref.Outcome {
			wrong("the observation of run %s by %s: %s is recorded for run %s by %s: %s", seen.job.RunID, seen.job.VantageID, seen.outcome, v.RunID, ref.VantageID, ref.Outcome)
		}
		voted[ref.VantageID] = true
		switch seen.outcome {
		case evidence.Exposed:
			exposed++
		case evidence.NotExposed:
			clean++
		}
		if run.began.IsZero() || seen.began.Before(run.began) {
			run.began = seen.began
		}
		if seen.ended.After(run.ended) {
			run.ended = seen.ended
		}
	}
	want := evidence.Inconclusive
	if exposed >= v.Policy.M {
		want = evidence.Exposed
	} else if exposed == 0 && clean >= v.Policy.M {
		want = evidence.NotExposed
	}
	if v.Verdict != want {
		wrong("the verdict is %s, but %d saw the exposure and %d did not, with the quorum %v", v.Verdict, exposed, clean, v.Policy)
	}
	return run, exposed
}
