package verifier_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

const ruleAttestation = verifier.Rule(rules.AttestationUnsupported)

func newCase(l *evidencetest.Ledger) *evidencetest.Case {
	return l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
}

// endRiskAcceptance records that the acceptance of a risk expired, which makes the case new.
func endRiskAcceptance(c *evidencetest.Case) uint64 {
	c.State = evidence.StateNew
	return c.Append(&evidence.CaseEvent{
		Event: evidence.CaseRiskAcceptanceEnded, From: evidence.StateRiskAccepted, To: evidence.StateNew, Reason: evidence.ReasonExpired,
	})
}

func verified(t *testing.T, l *evidencetest.Ledger, p *evidence.Pack, opts verifier.Options) (*verifier.Result, string) {
	t.Helper()
	r, err := verifier.Verify(marshal(t, p), opts)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := r.WriteText(&out); err != nil {
		t.Fatal(err)
	}
	return r, out.String()
}

// A person closes a case that nobody could reproduce. That is a legal end, and never a verified one.
func TestAttestationOfACaseThatStaysNew(t *testing.T) {
	t.Parallel()
	l := evidencetest.NewReady(t, "attested")
	c := newCase(l)
	c.Reproduce(I, I, I)
	c.Reproduce(E, C, I)
	c.Reproduce()
	c.Attest()
	opts := trust(l)
	asOf := l.Now.Add(1000 * 24 * time.Hour)
	opts.AsOf = &asOf
	r, out := verified(t, l, l.Pack(1, 0), opts)
	if len(r.Cases) != 1 || r.Cases[0].State != evidence.StateClosedAttested || len(r.UnseenReproductions) != 0 {
		t.Errorf("cases = %+v, unseen = %v", r.Cases, r.UnseenReproductions)
	}
	if len(r.Closures) != 0 || len(r.StaleClosures) != 0 || !strings.Contains(out, "closed on the statement of a person, not verified") ||
		!strings.Contains(out, "Verified closures in the range: 0") {
		t.Errorf("the attestation counts as a verified closure:\n%s", out)
	}

	// A new finding makes it new, not unverifiable, and it is checked again like any other.
	c.AddFinding(evidence.SeverityHigh)
	c.Recur()
	if r, _ = verified(t, l, l.Pack(1, 0), opts); r.Cases[0].State != evidence.StateNew {
		t.Errorf("after the recurrence the case is %s", r.Cases[0].State)
	}
	c.Reproduce(I, I, I)
	c.Attest()
	c.Recur()
	c.Reproduce(E, E, E)
	if r, _ = verified(t, l, l.Pack(1, 0), opts); r.Cases[0].State != evidence.StateConfirmed {
		t.Errorf("after the reproduction the case is %s", r.Cases[0].State)
	}

	// The pack for any part of it has what the verifier needs.
	head, _ := l.Head()
	inParallel(t, "from", int(head), func(t *testing.T, i int) {
		from := uint64(i + 1)
		for to := from; to <= head; to++ {
			if _, err := verifier.Verify(marshal(t, l.Pack(from, to)), opts); err != nil {
				t.Errorf("range %d to %d: %v", from, to, err)
			}
		}
	})
}

func TestUnsupportedAttestations(t *testing.T) {
	const illegal = verifier.Rule(rules.IllegalTransition)
	for _, tt := range []struct {
		name  string
		build func(l *evidencetest.Ledger) uint64
		rule  verifier.Rule
	}{
		{"nobody tried to reproduce it", func(l *evidencetest.Ledger) uint64 { return newCase(l).Attest() }, ruleAttestation},
		{"the attempts are older than the last time it became new", func(l *evidencetest.Ledger) uint64 {
			c := newCase(l)
			c.Reproduce(I, I, I)
			c.Reproduce(C, C, C)
			c.Change(evidence.StateNew, "new_finding")
			return c.Attest()
		}, ruleAttestation},
		{"the attempts were used by an earlier attestation", func(l *evidencetest.Ledger) uint64 {
			c := newCase(l)
			c.Reproduce(I, I, I)
			c.Attest()
			c.Recur()
			return c.Attest()
		}, ruleAttestation},
		{"the case was confirmed", func(l *evidencetest.Ledger) uint64 {
			c := newCase(l)
			c.Reproduce(E, E, E)
			c.State = evidence.StateNew
			return c.Attest()
		}, illegal},
		{"attested by the system", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseClosureAttested, func(e *evidence.CaseEvent) { e.Actor = evidence.SystemActor() })
			c := newCase(l)
			c.Reproduce(I, I, I)
			return c.Attest()
		}, verifier.RuleActor},
		{"a case attested as new recurs as unverifiable", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseRecurrence, func(e *evidence.CaseEvent) { e.To = evidence.StateUnverifiable })
			c := newCase(l)
			c.Reproduce(I, I, I)
			c.Attest()
			return c.Recur()
		}, illegal},
		{"a case attested as unverifiable recurs as new", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseRecurrence, func(e *evidence.CaseEvent) { e.To = evidence.StateNew })
			c := l.NewUnverifiableCase("old.example.com")
			c.Attest()
			return c.Recur()
		}, illegal},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := evidencetest.NewReady(t, "unsupported attestation")
			seq := tt.build(l)
			wantFailure(t, l.Pack(1, 0), trust(l), tt.rule, seq)
		})
	}
}

// What a pack leaves out about the attempts is noticed where it can be, and reported where it cannot.
func TestWithheldAttemptsBeforeAnAttestation(t *testing.T) {
	l := evidencetest.NewReady(t, "withheld attempts")
	c := newCase(l)
	created, _ := l.Head()
	exposed := c.Reproduce(E, E, E)
	c.AcceptRisk()
	becameNew := endRiskAcceptance(c)
	first := c.Reproduce(I, I, I)
	other := l.NewUnverifiableCase("old.example.com")
	second := c.Reproduce(I, C, I)
	attested := c.Attest()

	r, out := verified(t, l, l.Pack(1, 0), trust(l))
	if len(r.UnseenReproductions) != 0 || strings.Contains(out, "last became new") {
		t.Errorf("nothing is left out, but the result says so:\n%s", out)
	}
	// The entry about another case is not disclosed. The verifier cannot know that it is about another one.
	r, out = verified(t, l, l.Pack(attested, attested), trust(l))
	if !slices.Equal(r.UnseenReproductions, []evidence.ID{c.ID}) || !strings.Contains(out, "That no run decided case "+c.ID.String()) {
		t.Errorf("unseen = %v, output:\n%s", r.UnseenReproductions, out)
	}

	p := l.Pack(attested, attested)
	withhold(t, l, p, second)
	if r, _ = verified(t, l, p, trust(l)); !slices.Equal(r.UnseenReproductions, []evidence.ID{c.ID}) {
		t.Errorf("unseen = %v", r.UnseenReproductions)
	}
	withhold(t, l, p, first)
	wantFailure(t, p, trust(l), ruleAttestation, attested)

	p = l.Pack(attested, attested)
	withhold(t, l, p, becameNew)
	// The created entry made the case new too, so nothing disclosed contradicts it. The result says what may be missing.
	if r, _ = verified(t, l, p, trust(l)); !slices.Equal(r.UnseenReproductions, []evidence.ID{c.ID}) {
		t.Errorf("unseen = %v", r.UnseenReproductions)
	}
	withhold(t, l, p, created)
	wantFailure(t, p, trust(l), verifier.RuleEntryMissing, first)

	// With the older history in its place, the run that saw the exposure counts against the attestation.
	for _, seq := range []uint64{exposed, created} {
		full := l.Pack(1, 0)
		i := slices.IndexFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq > seq })
		p.Entries = slices.Insert(p.Entries, i, full.Entries[seq-1])
		entry, err := l.Entries[seq-1].Statement()
		if err != nil {
			t.Fatal(err)
		}
		if v := evidence.VerdictOf(entry); v != nil {
			for _, ref := range v.Observations {
				p.Observations = append(p.Observations, l.Observations[ref.EnvelopeDigest])
			}
		}
	}
	wantFailure(t, p, trust(l), ruleAttestation, attested)

	// The history of an unverifiable case is not needed, except for its created entry, and so does not belong in the pack.
	seq := other.Attest()
	if p := l.Pack(seq, seq); slices.ContainsFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq > 5 && e.Seq < seq && e.Seq != first+1 }) {
		t.Error("the pack for the attestation of an unverifiable case has older case events")
	}
}

// A finding can raise the severity of its case, and never lower it. An event without the member changes nothing.
func TestSeverityOfACase(t *testing.T) {
	l := evidencetest.NewReady(t, "severity")
	c := l.NewUnverifiableCase("old.example.com") // low
	created, _ := l.Head()
	for _, tt := range []struct{ added, want evidence.Severity }{
		{"", evidence.SeverityLow}, {evidence.SeverityInfo, evidence.SeverityLow}, {evidence.SeverityHigh, evidence.SeverityHigh},
		{"", evidence.SeverityHigh}, {evidence.SeverityMedium, evidence.SeverityHigh}, {evidence.SeverityCritical, evidence.SeverityCritical},
	} {
		c.AddFinding(tt.added)
		r, out := verified(t, l, l.Pack(1, 0), trust(l))
		if got := r.Cases[0]; got.Severity != tt.want || got.SeverityMayBeHigher || !strings.Contains(out, "    severity: "+string(tt.want)+"\n") {
			t.Errorf("after a finding of severity %q: %+v, want %s, output:\n%s", tt.added, got, tt.want, out)
		}
	}
	// Parts of the history show only a lower bound, and the result says so.
	for _, tt := range []struct {
		from, to uint64
		want     evidence.Severity
		text     string
	}{
		{1, created + 2, evidence.SeverityLow, "severity: at least low, as far as disclosed"},
		{created + 3, created + 5, evidence.SeverityHigh, "severity: at least high, as far as disclosed"},
		{created + 4, created + 4, "", "severity: not shown by the disclosed entries"},
		{created + 6, created + 6, evidence.SeverityCritical, "severity: at least critical, as far as disclosed"},
	} {
		r, out := verified(t, l, l.Pack(tt.from, tt.to), trust(l))
		if got := r.Cases[0]; got.Severity != tt.want || !got.SeverityMayBeHigher || !strings.Contains(out, tt.text) {
			t.Errorf("range %d to %d: %+v, want %q, output:\n%s", tt.from, tt.to, got, tt.want, out)
		}
	}
	// The created entry is disclosed, but not everything after it.
	n := newCase(l) // high
	n.Reproduce(I, I, I)
	c.AddFinding("")
	seq := n.Attest()
	r, _ := verified(t, l, l.Pack(seq, seq), trust(l))
	if got := r.Cases[0]; got.Severity != evidence.SeverityHigh || !got.SeverityMayBeHigher || got.MayHaveLaterEvents {
		t.Errorf("history with a gap: %+v", got)
	}
}

// Attempts count for one attestation. If the recurrence between two is withheld, the second has nothing to rest on.
func TestAttemptsAreNotUsedByTwoAttestations(t *testing.T) {
	l := evidencetest.NewReady(t, "used twice")
	c := newCase(l)
	first, _ := l.Head()
	c.Reproduce(I, I, I)
	c.Attest()
	recurrence := c.Recur()
	c.Reproduce(I, I, I)
	attested := c.Attest()

	p := l.Pack(first, attested)
	p.FromSeq = attested
	withhold(t, l, p, recurrence)
	withhold(t, l, p, recurrence+1)
	wantFailure(t, p, trust(l), verifier.RuleEntryMissing, attested)
}

// A case with a recipe can be checked, so it never becomes unverifiable. Otherwise that would be a way to attest its
// closure without an attempt to reproduce it.
func TestCaseWithARecipeIsNeverUnverifiable(t *testing.T) {
	const illegal = verifier.Rule(rules.IllegalTransition)
	l := evidencetest.NewReady(t, "detour")
	c := newCase(l)
	moved := c.Change(evidence.StateUnverifiable, "no_recipe")
	c.Attest()
	wantFailure(t, l.Pack(1, 0), trust(l), illegal, moved)

	// The same for an exposure that was confirmed.
	l = evidencetest.NewReady(t, "detour of a confirmed case")
	c = newCase(l)
	created, _ := l.Head()
	c.Reproduce(E, E, E)
	c.AcceptRisk()
	ended := endRiskAcceptance(c)
	moved = c.Change(evidence.StateUnverifiable, "no_recipe")
	attested := c.Attest()
	recurred := c.Recur()
	wantFailure(t, l.Pack(1, 0), trust(l), illegal, moved)
	wantFailure(t, l.Pack(created+1, 0), trust(l), illegal, moved)
	// The pack for the attestation has the created entry, wherever the range begins.
	for from, at := range map[uint64]uint64{ended: moved, moved: moved, attested: attested} {
		wantFailure(t, l.Pack(from, recurred), trust(l), illegal, at)
	}
	// A pack without the attestation need not have it. Then nothing disclosed shows the recipe, and the result says so.
	for from, to := range map[uint64]uint64{ended: moved, moved: moved, recurred: recurred} {
		r, out := verified(t, l, l.Pack(from, to), trust(l))
		if !slices.Equal(r.UnseenRecipes, []evidence.ID{c.ID}) || !strings.Contains(out, "Whether case "+c.ID.String()+" was created with a recipe") {
			t.Errorf("range %d to %d: unseen = %v, output:\n%s", from, to, r.UnseenRecipes, out)
		}
	}

	// The move itself is withheld, and shows only in the state that a later event starts from.
	l = evidencetest.NewReady(t, "detour in a gap")
	c = newCase(l)
	first := c.Reproduce(E, E, E)
	c.AcceptRisk()
	endRiskAcceptance(c)
	moved = c.Change(evidence.StateUnverifiable, "no_recipe")
	accepted := c.AcceptRisk()
	endRiskAcceptance(c)
	confirmed := c.Reproduce(E, E, E)
	c.ClaimFix()
	run := c.Verify(C, C, C)
	p := l.Pack(first, run)
	p.FromSeq = run
	withhold(t, l, p, moved)
	withhold(t, l, p, confirmed)
	wantFailure(t, p, trust(l), illegal, accepted)
}

// A case without a recipe passes through new when a risk acceptance ends, and goes back to unverifiable.
func TestCaseWithoutARecipeReturnsToUnverifiable(t *testing.T) {
	l := evidencetest.NewReady(t, "no recipe")
	c := l.NewUnverifiableCase("old.example.com")
	created, _ := l.Head()
	c.AcceptRisk()
	endRiskAcceptance(c)
	c.Change(evidence.StateUnverifiable, "no_recipe")
	attested := c.Attest()
	r, out := verified(t, l, l.Pack(created, 0), trust(l))
	if r.Cases[0].State != evidence.StateClosedAttested || len(r.UnseenRecipes) != 0 || strings.Contains(out, "was created with a recipe") {
		t.Errorf("cases = %+v, unseen = %v, output:\n%s", r.Cases, r.UnseenRecipes, out)
	}
	// The pack for the attestation alone shows it as well. One for what comes after need not, and says so.
	if r, _ = verified(t, l, l.Pack(attested, attested), trust(l)); len(r.UnseenRecipes) != 0 {
		t.Errorf("unseen = %v", r.UnseenRecipes)
	}
	c.Recur()
	if r, _ = verified(t, l, l.Pack(attested+1, 0), trust(l)); !slices.Equal(r.UnseenRecipes, []evidence.ID{c.ID}) {
		t.Errorf("unseen = %v", r.UnseenRecipes)
	}
}

// Entries that are not disclosed may hold another attestation, so a recurrence after them is taken over as signed. The
// created entry settles it all the same: a case without a recipe cannot have been attested from new.
func TestRecurrenceAfterAGapIsTakenOver(t *testing.T) {
	l := evidencetest.NewReady(t, "recurrence after a gap")
	c := l.NewUnverifiableCase("db.example.com")
	created, _ := l.Head()
	c.Attest()
	first := c.Recur()
	c.AcceptRisk()
	endRiskAcceptance(c)
	check := evidencetest.PortCheck("db.example.com", `{"port":5432}`)
	c.Check = &check
	c.Reproduce(I, I, I)
	second := c.Attest() // from new
	recurred := c.Recur()
	c.Reproduce(E, E, E)
	fix := c.ClaimFix()
	run := c.Verify(C, C, C)

	p := l.Pack(created, run)
	p.FromSeq = run
	for seq := first; seq <= second; seq++ {
		withhold(t, l, p, seq)
	}
	withhold(t, l, p, fix)
	wantFailure(t, p, trust(l), verifier.Rule(rules.IllegalTransition), recurred)

	r, _ := verified(t, l, l.Pack(recurred, recurred), trust(l))
	if r.Cases[0].State != evidence.StateNew || !slices.Equal(r.UnseenRecipes, []evidence.ID{c.ID}) {
		t.Errorf("cases = %+v, unseen = %v", r.Cases, r.UnseenRecipes)
	}
}
