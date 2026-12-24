package cases

import (
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// One observation must not make a quorum of two, whatever names of vantage points the verdict gives it. Conclude promises
// an error for a verdict that does not follow from its observations, and the ledger cannot take the entry back.
func TestAuditOneObservationCountsForOneVantagePoint(t *testing.T) {
	c := newWorld(t).open("db.example.com", 5432, evidence.SeverityHigh)
	c.wait()
	ended := c.observe(exposed, undecided) // 2 of 3 have to agree, and only one saw it.
	ended.Verdict.Observations[1].EnvelopeDigest = ended.Verdict.Observations[0].EnvelopeDigest
	ended.Verdict.Observations[1].Outcome = exposed
	ended.Observations[1] = ended.Observations[0]
	ended.Verdict.Verdict, ended.Verdict.Reason = exposed, evidence.ReasonQuorum
	c.w.pass(5 * time.Second)

	change, applied, err := Conclude(c.f, c.w.cond, ended, c.w.next())
	if err != nil {
		return
	}
	t.Errorf("applied %t: the case is %s with one observation (job %s) counted twice", applied, change.After.State, ended.Observations[0].JobID)
	c.store(change, evidence.SystemActor())
	head, _ := c.w.l.Head()
	key := c.w.l.Fingerprint()
	data, err := c.w.l.Pack(1, head).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.Verify(data, verifier.Options{TrustedKey: &key}); err != nil {
		t.Logf("and no pack with this entry verifies any more: %v", err)
	}
}
