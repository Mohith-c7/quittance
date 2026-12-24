package checks_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

// A vantage point gives back a lease late, for example because its last request hung: Agent.submit goes on until the lease has run out,
// and only then does Agent.work call Return. By then the same vantage point has leased the job again, in another slot or, for the
// one inside the server, in another server. The late return must not take that new lease away.
func TestQALateReturnDoesNotEndAnotherLease(t *testing.T) {
	e := newEnv(t)
	v := e.EnrolThree()[0]
	e.ready(target)
	first := v.MustLease()
	e.Clock.Advance(checks.LeaseTime)
	again := v.MustLease()
	if first.ID != again.ID {
		t.Fatal("another job")
	}
	if err := e.Checks.Return(e.Context(), v.ID, first.OrgID, first.ID, first.Attempt); err != nil {
		t.Fatal(err)
	}
	if err := v.Answer(again, v.Result(recipes.ReasonConnectionRefused)); err != nil {
		t.Errorf("the result of the second lease: %v", err)
	}
	if third := v.Lease(); third != nil {
		t.Error("the job is leased a third time, although the second lease is running")
	}
}

// ARCHITECTURE.md, section 6: results with values that recipes do not record are refused. A recipe records a resolver as an address
// with a port, and its own reasons.
func TestQAValuesThatNoRecipeRecords(t *testing.T) {
	e := newEnv(t)
	v := e.EnrolThree()[0]
	for name, change := range map[string]func(*evidence.Observation){
		"text instead of a resolver": func(o *evidence.Observation) { o.Control.Resolver = "aws_secret_access_key = canary/0123456789" },
		"reason of another recipe":   func(o *evidence.Observation) { o.OutcomeReason = string(recipes.ReasonCertificateValid) },
	} {
		t.Run(name, func(t *testing.T) {
			e.ready(strings.ReplaceAll(name, " ", "-") + ".example.com")
			job := v.MustLease()
			wantRefusal(t, e.Checks.Accept(e.Context(), v.ID, v.Sign(job, v.Result(recipes.ReasonConnectionRefused), change)), checks.RefusedMalformed)
		})
	}
}

// The largest envelope that is allowed is kept byte for byte, and one byte more is refused.
func TestQALargestEnvelope(t *testing.T) {
	e := newEnv(t)
	v := e.EnrolThree()[0]
	e.ready(target)
	job := v.MustLease()
	raw := v.Sign(job, v.Result(recipes.ReasonConnectionRefused), nil)
	padded := append(raw, bytes.Repeat([]byte{' '}, checks.MaxObservationBytes-len(raw))...)
	wantRefusal(t, e.Checks.Accept(e.Context(), v.ID, append(padded[:len(padded):len(padded)], '\n')), checks.RefusedMalformed)
	if err := e.Checks.Accept(e.Context(), v.ID, padded); err != nil {
		t.Fatal(err)
	}
	if got := e.DB.QueryAdmin(t, `select octet_length(envelope)::text from observations`); got != "262144" {
		t.Errorf("%s bytes are stored", got)
	}
	// The same observation in fewer bytes is another envelope, and the job has its result.
	wantRefusal(t, e.Checks.Accept(e.Context(), v.ID, raw), checks.RefusedAnswered)
}

// The lease ends exactly after LeaseTime, and the times of an observation may be exactly those of its bounds.
func TestQABoundariesOfTime(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	entry := e.Clock.Now()
	e.ready(target)
	exact := func(o *evidence.Observation) { o.StartedAt = evidence.At(entry) }
	jobs := []checks.Job{vantages[0].MustLease(), vantages[1].MustLease()}
	e.Clock.Advance(checks.LeaseTime - time.Microsecond)
	if err := e.Checks.Accept(e.Context(), vantages[0].ID, vantages[0].Sign(jobs[0], vantages[0].Result(recipes.ReasonConnectionRefused), exact)); err != nil {
		t.Errorf("in the last moment of the lease: %v", err)
	}
	e.Clock.Advance(time.Microsecond)
	wantRefusal(t, vantages[1].Answer(jobs[1], vantages[1].Result(recipes.ReasonConnectionRefused)), checks.RefusedNoLease)

	// So is the bound for clocks.
	v := vantages[2]
	for offset, ok := range map[time.Duration]bool{
		checks.ClockBound: true, -checks.ClockBound: true, checks.ClockBound + time.Microsecond: false, -checks.ClockBound - time.Microsecond: false,
	} {
		v.ClockOffset = offset
		if _, err := e.Checks.Lease(e.Context(), v.ID, v.Report()); (err == nil) != ok {
			t.Errorf("clock off by %s: %v", offset, err)
		}
	}
}

// An organisation that raises its quorum while a run is under way gets the verdict under the policy that the run was made with, and one
// that lowers it does not turn a run that was undecided into a decided one.
func TestQAPolicyChangesDuringARun(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Policy.QuorumM, s.Policy.QuorumN = 3, 3 })
	id := e.ready(target)
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Policy.QuorumM, s.Policy.QuorumN = 1, 1 })
	vantages[0].Work(recipes.ReasonConnectionRefused)
	vantages[1].Work(recipes.ReasonConnectionRefused)
	vantages[2].Work(recipes.ReasonResolverFailure)
	e.want(id, "inconclusive insufficient_results 3 t")
}
