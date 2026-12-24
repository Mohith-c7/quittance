package verifier_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

const ruleNoRecipe = verifier.Rule(rules.RunWithoutRecipe)

// checkedAnyway creates a case without a recipe and makes it new by way of a risk acceptance. From there a faulty server
// could check it like any other. The created entry is number 6.
func checkedAnyway(l *evidencetest.Ledger) *evidencetest.Case {
	c := l.NewUnverifiableCase("db.example.com")
	c.AcceptRisk()
	endRiskAcceptance(c)
	check := evidencetest.PortCheck("db.example.com", `{"port":5432}`)
	c.Check = &check
	return c
}

// A finding that maps to no recipe can reach only closed_attested (requirement E5.3).
func TestCaseWithoutARecipeIsNeverVerified(t *testing.T) {
	l := evidencetest.NewReady(t, "no recipe, but verified")
	c := checkedAnyway(l)
	reproduced := c.Reproduce(E, E, E)
	c.ClaimFix()
	run := c.Verify(C, C, C)
	c.VerifyClean(3)
	closed := c.Close()
	if c.State != evidence.StateClosedVerified {
		t.Fatalf("the case is %s", c.State)
	}
	recheck := c.Recheck()
	regression := c.Regress()
	wantFailure(t, l.Pack(1, 0), trust(l), ruleNoRecipe, reproduced)

	for name, seq := range map[string]uint64{
		"reproduction_verdict": reproduced, "verification_run": run, "recheck_clean": recheck, "regression": regression,
	} {
		t.Run(name, func(t *testing.T) {
			p := l.Pack(seq, seq)
			wantFailure(t, p, trust(l), ruleNoRecipe, reproduced) // the first run that the pack has to disclose
			for earlier := reproduced; earlier < seq; earlier++ {
				withhold(t, l, p, earlier)
			}
			f := failure(t, p, trust(l))
			if f.Rule != ruleNoRecipe || f.Seq != seq || !strings.Contains(f.Detail, "created without a recipe") || !strings.Contains(f.Detail, name) {
				t.Errorf("failure = %v, want rule %s at entry %d", f, ruleNoRecipe, seq)
			}
		})
	}
	t.Run("closed_verified", func(t *testing.T) {
		p := l.Pack(closed, closed)
		for earlier := reproduced; earlier < closed; earlier++ {
			withhold(t, l, p, earlier)
		}
		wantFailure(t, p, trust(l), verifier.Rule(rules.IllegalTransition), closed)
	})
}

// The runs are before the range and not disclosed, but the state that they led to shows that there were some.
func TestStatesThatACaseWithoutARecipeCannotHave(t *testing.T) {
	for name, act := range map[string]func(c *evidencetest.Case) uint64{
		"accepted after a confirmation": func(c *evidencetest.Case) uint64 {
			c.Reproduce(E, E, E)
			seq := c.AcceptRisk()
			endRiskAcceptance(c)
			c.Change(evidence.StateUnverifiable, "no_recipe")
			c.Attest()
			return seq
		},
		"new again after it was not reproduced": func(c *evidencetest.Case) uint64 {
			c.Reproduce(C, C, C)
			seq := c.Change(evidence.StateNew, "new_finding")
			c.Change(evidence.StateUnverifiable, "no_recipe")
			c.Attest()
			return seq
		},
		"attested from new": func(c *evidencetest.Case) uint64 {
			c.Reproduce(I, I, I)
			return c.Attest()
		},
		"recurred to new": func(c *evidencetest.Case) uint64 {
			c.Reproduce(I, I, I)
			c.Attest()
			seq := c.Recur()
			c.Change(evidence.StateUnverifiable, "no_recipe")
			c.Attest()
			return seq
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := evidencetest.NewReady(t, "impossible state")
			seq := act(checkedAnyway(l))
			run := uint64(9)
			p := l.Pack(seq, 0)
			if slices.ContainsFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq == run }) {
				withhold(t, l, p, run)
			}
			wantFailure(t, p, trust(l), verifier.Rule(rules.IllegalTransition), seq)
			wantFailure(t, l.Pack(1, 0), trust(l), ruleNoRecipe, run)
		})
	}
}

// Every kind of run of a case is held to the recipe, version, parameters and target of its created event.
func TestRunsMakeTheCheckOfTheCase(t *testing.T) {
	t.Parallel()
	confirmed := func(l *evidencetest.Ledger) *evidencetest.Case {
		c := newCase(l)
		c.Reproduce(E, E, E)
		return c
	}
	verifying := func(l *evidencetest.Ledger) *evidencetest.Case {
		c := confirmed(l)
		c.ClaimFix()
		return c
	}
	for _, kind := range []struct {
		name    string
		prepare func(l *evidencetest.Ledger) *evidencetest.Case
		run     func(c *evidencetest.Case) uint64
	}{
		{"reproduction", newCase, func(c *evidencetest.Case) uint64 { return c.Reproduce(E, E, E) }},
		{"undecided reproduction", newCase, func(c *evidencetest.Case) uint64 { return c.Reproduce(I, C, I) }},
		{"verification", verifying, func(c *evidencetest.Case) uint64 { return c.Verify(C, C, C) }},
		{"undecided verification", verifying, func(c *evidencetest.Case) uint64 { return c.Verify(I) }},
		{"re-check", closedCase, (*evidencetest.Case).Recheck},
		{"regression", closedCase, (*evidencetest.Case).Regress},
	} {
		for _, change := range []struct {
			name string
			f    func(o *evidence.Observation)
			ok   bool
		}{
			{"recipe", func(o *evidence.Observation) { o.Recipe.ID = "http.path_exposed" }, false},
			{"version", func(o *evidence.Observation) { o.Recipe.Version = 2 }, false},
			{"parameters", func(o *evidence.Observation) { o.Params = []byte(`{"port":1}`) }, false},
			{"target", func(o *evidence.Observation) { o.Target = "db2.example.com" }, false},
			{"nothing but the notation of the parameters", func(o *evidence.Observation) { o.Params = []byte(` { "port" : 5432 } `) }, true},
		} {
			t.Run(kind.name+"/"+change.name, func(t *testing.T) {
				t.Parallel()
				l := evidencetest.NewReady(t, "check of the case")
				c := kind.prepare(l)
				l.OnObservation = func(o *evidence.Observation, key keyT) keyT { change.f(o); return key }
				seq := kind.run(c)
				for _, p := range []*evidence.Pack{l.Pack(1, 0), l.Pack(seq, seq)} {
					if change.ok {
						verified(t, l, p, trust(l))
					} else {
						wantFailure(t, p, trust(l), verifier.RuleObservationContent, seq)
					}
				}
			})
		}
	}
}

// A pack with a run, a verified closure or an attestation of a case has its created entry. If somebody leaves it out,
// that is noticed. For any other event it is not needed, and the result says what is not known.
func TestCreatedEntryIsDisclosedWithWhatDependsOnIt(t *testing.T) {
	l := evidencetest.NewReady(t, "created")
	c := newCase(l)
	created, _ := l.Head()
	finding := c.AddFinding("")
	undecided := c.Reproduce(I, I, I)
	reproduced := c.Reproduce(E, E, E)
	remediating := c.Change(evidence.StateRemediating, "started")
	fix := c.ClaimFix()
	run := c.Verify(C, C, C)
	c.VerifyClean(3)
	closed := c.Close()
	recheck := c.Recheck()
	regression := c.Regress()
	accepted := c.AcceptRisk()
	ended := endRiskAcceptance(c)
	attempt := c.Reproduce(I, I, I)
	attested := c.Attest()
	recurred := c.Recur()
	old := l.NewUnverifiableCase("old.example.com")
	oldCreated, _ := l.Head()
	l.SetPolicy(evidencetest.DefaultPolicy())
	oldAttested := old.Attest()

	discloses := func(p *evidence.Pack, seq uint64) bool {
		return slices.ContainsFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq == seq })
	}
	for _, tt := range []struct {
		name                string
		seq, created, first uint64 // first is the first entry in the pack that depends on the created one
	}{
		{"undecided reproduction", undecided, created, undecided}, {"reproduction", reproduced, created, reproduced},
		{"verification run", run, created, reproduced}, {"verified closure", closed, created, reproduced},
		{"re-check", recheck, created, reproduced}, {"regression", regression, created, reproduced},
		{"attestation from new", attested, created, attempt}, {"attestation from unverifiable", oldAttested, oldCreated, oldAttested},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := l.Pack(tt.seq, tt.seq)
			if !discloses(p, tt.created) {
				t.Fatal("the pack lacks the created entry")
			}
			if r, out := verified(t, l, p, trust(l)); len(r.UnseenRecipes) != 0 || strings.Contains(out, "was created with a recipe") {
				t.Errorf("unseen = %v, output:\n%s", r.UnseenRecipes, out)
			}
			withhold(t, l, p, tt.created)
			wantFailure(t, p, trust(l), verifier.RuleEntryMissing, tt.first)
		})
	}
	for name, seq := range map[string]uint64{
		"finding": finding, "state change": remediating, "fix claim": fix, "risk acceptance": accepted,
		"end of a risk acceptance": ended, "recurrence": recurred,
	} {
		t.Run(name, func(t *testing.T) {
			p := l.Pack(seq, seq)
			if discloses(p, created) {
				t.Fatal("the pack has a created entry that nothing in it needs")
			}
			r, out := verified(t, l, p, trust(l))
			if !slices.Equal(r.UnseenRecipes, []evidence.ID{c.ID}) || !strings.Contains(out, "Whether case "+c.ID.String()+" was created with a recipe") {
				t.Errorf("unseen = %v, output:\n%s", r.UnseenRecipes, out)
			}
			// It does not belong in the pack either.
			i := slices.IndexFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq > created })
			p.Entries = slices.Insert(p.Entries, i, evidence.PackEntry{Seq: created, Envelope: l.Entries[created-1].Bytes()})
			wantFailure(t, p, trust(l), verifier.RuleEntryNotAllowed, created)
		})
	}
}
