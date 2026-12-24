package verifier_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// These tests state what the verifier must refuse or report. They were added by the phase 2a security
// review and fail until the findings they prove are fixed. No vantage key is misused in any of them: the
// holder of the ledger key alone builds the unsupported conclusion from genuine observations.

func mustReject(t *testing.T, l *evidencetest.Ledger, p *evidence.Pack) {
	t.Helper()
	r, err := verifier.Verify(marshal(t, p), trust(l))
	var f *verifier.Failure
	if errors.As(err, &f) {
		t.Logf("rejected: %v", f)
		return
	}
	var out bytes.Buffer
	if err := r.WriteText(&out); err != nil {
		t.Fatal(err)
	}
	t.Errorf("the pack was accepted:\n%s", out.String())
}

func auditCase(l *evidencetest.Ledger) *evidencetest.Case {
	c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
	c.Reproduce(E, E, E)
	return c
}

// The unsigned bytes around a signed payload can be changed without a key, which gives one observation
// many envelope digests. One run must not count twice toward a closure because of that.
func TestAuditRewrappedObservationsAreNotDisjoint(t *testing.T) {
	l := evidencetest.NewReady(t, "audit-rewrap")
	c := auditCase(l)
	c.ClaimFix()
	n := 0
	var first evidence.Verdict
	onCase(l, evidence.CaseVerificationRun, func(e *evidence.CaseEvent) {
		n++
		switch n {
		case 1:
			first = *e.Verdict
		case 2:
			again := first
			again.Observations = nil
			for _, ref := range first.Observations {
				raw := append([]byte(" "), l.Observations[ref.EnvelopeDigest]...)
				ref.EnvelopeDigest = evidence.DigestOf(raw)
				l.Observations[ref.EnvelopeDigest] = raw
				again.Observations = append(again.Observations, ref)
			}
			e.Verdict = &again
		}
	})
	c.VerifyClean(3)
	c.Close()
	mustReject(t, l, l.Pack(1, 0))
}

// Clean observations from before a regression say nothing about the fix that was claimed after it.
func TestAuditObservationsFromBeforeTheFixCannotCloseACase(t *testing.T) {
	l := evidencetest.NewReady(t, "audit-replay")
	c := auditCase(l)
	c.ClaimFix()
	var old []*evidence.Verdict
	var firstAt, lastAt evidence.Time
	replay := false
	i := 0
	l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
		e, ok := p.(*evidence.CaseEvent)
		switch {
		case ok && e.Event == evidence.CaseVerificationRun && !replay:
			old = append(old, e.Verdict)
		case ok && e.Event == evidence.CaseVerificationRun:
			e.Verdict = old[i]
			i++
		case ok && e.Event == evidence.CaseClosedVerified && !replay:
			firstAt, lastAt = e.Closure.FirstCleanAt, e.Closure.LastCleanAt
		case ok && e.Event == evidence.CaseClosedVerified:
			e.Closure.FirstCleanAt, e.Closure.LastCleanAt = firstAt, lastAt
		}
		return keys
	}
	c.VerifyClean(3)
	c.Close()
	c.Regress()
	replay = true
	c.ClaimFix()
	for range 3 {
		c.Verify(C, C, C)
	}
	c.Close()
	mustReject(t, l, l.Pack(1, 0))
}

// A re-check has to rest on a new run.
func TestAuditRecheckNeedsItsOwnRun(t *testing.T) {
	l := evidencetest.NewReady(t, "audit-recheck")
	c := auditCase(l)
	c.ClaimFix()
	c.VerifyClean(3)
	c.Close()
	c.Recheck()
	last, err := l.Entries[len(l.Entries)-1].Statement()
	if err != nil {
		t.Fatal(err)
	}
	onCase(l, evidence.CaseRecheckClean, func(e *evidence.CaseEvent) { e.Verdict = evidence.VerdictOf(last) })
	l.Now = l.Now.Add(300 * 24 * time.Hour)
	c.Recheck()
	mustReject(t, l, l.Pack(1, 0))
}

// An ownership proof cannot be renewed with the observations that proved it a year earlier.
func TestAuditOwnershipRenewalNeedsItsOwnRun(t *testing.T) {
	l := evidencetest.NewReady(t, "audit-renewal")
	l.ProveDomain("example.com")
	last, err := l.Entries[len(l.Entries)-1].Statement()
	if err != nil {
		t.Fatal(err)
	}
	l.Now = l.Now.Add(365 * 24 * time.Hour)
	renewed := *last.(*evidence.OwnershipProof)
	renewed.Event = evidence.OwnershipRenewed
	renewed.ValidUntil = evidence.At(l.Now.Add(90 * 24 * time.Hour))
	l.Append(&renewed)
	mustReject(t, l, l.Pack(1, 0))
}

// Whoever passes a pack on needs no key to leave out the entries that section 8 requires.
func TestAuditWithheldClosureBeforeARecheckIsNoticed(t *testing.T) {
	l, m := evidencetest.FullScenario(t)
	p := l.Pack(m.Recheck, m.Recheck)
	for seq := m.Reproduced; seq < m.Recheck; seq++ {
		for _, e := range p.Entries {
			if e.Seq == seq {
				withhold(t, l, p, seq)
				break
			}
		}
	}
	mustReject(t, l, p)
}

// A closure whose entry lies before the range is still in effect in the range.
func TestAuditOverdueClosureBeforeTheRangeIsReported(t *testing.T) {
	l, m := evidencetest.FullScenario(t)
	opts := trust(l)
	asOf := l.Now.Add(1000 * 24 * time.Hour)
	opts.AsOf = &asOf
	r, err := verifier.Verify(marshal(t, l.Pack(m.Recheck, m.Recheck)), opts)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := r.WriteText(&out); err != nil {
		t.Fatal(err)
	}
	if len(r.StaleClosures) != 1 {
		t.Errorf("%d stale closures, want 1:\n%s", len(r.StaleClosures), out.String())
	}
}

// No approval, no action.
func TestAuditActionWithoutApproval(t *testing.T) {
	l := evidencetest.NewReady(t, "audit-action")
	c := auditCase(l)
	for _, event := range []evidence.ActionEventType{evidence.ActionProposed, evidence.ActionRejected, evidence.ActionExecuting, evidence.ActionSucceeded} {
		l.Append(&evidence.ActionEvent{
			Hostname: c.Hostname, ActionID: evidencetest.ID("action"), CaseID: c.ID, Event: event,
			IntentDigest: evidence.DigestOf([]byte("intent")),
			Connector:    evidence.Connector{ID: evidencetest.ID("connector"), Type: "webhook", ConfigVersion: 1},
		})
	}
	mustReject(t, l, l.Pack(1, 0))
}

// The number of eligible vantage points cannot exceed the number of enrolled ones.
func TestAuditEligibleVantagesAreEnrolled(t *testing.T) {
	l := evidencetest.NewReady(t, "audit-eligible")
	onCase(l, evidence.CaseReproductionVerdict, func(e *evidence.CaseEvent) { e.Verdict.EligibleVantages = 1000 })
	auditCase(l)
	mustReject(t, l, l.Pack(1, 0))
}
