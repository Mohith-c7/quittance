package evidencetest

import (
	"encoding/json/jsontext"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

// Short names for outcomes, for readable tests.
const (
	E = evidence.Exposed
	C = evidence.NotExposed
	I = evidence.Inconclusive
)

// User returns a signed-in user as the actor of an entry.
func User(name string) evidence.Actor {
	return evidence.Actor{Type: evidence.ActorUser, ID: ID("user " + name).String(), AuthMethod: evidence.AuthSession}
}

// PortCheck is a check for an open TCP port.
func PortCheck(target string, params string) rules.Check {
	return rules.Check{Recipe: evidence.Recipe{ID: "tcp.port_open", Version: 1}, Params: jsontext.Value(params), Target: target}
}

// Case is a case under construction. Its methods append the entries that an honest server would append.
type Case struct {
	L           *Ledger
	ID          evidence.ID
	Hostname    string
	Fingerprint evidence.Digest
	Check       *rules.Check
	State       evidence.State
	FixSeq      uint64 // the latest fix_claimed entry

	confirmedBy  rules.Run
	runs         []rules.Run
	attestedFrom evidence.State
}

// NewCase appends the created event of a case for check.
func (l *Ledger) NewCase(check rules.Check) *Case {
	l.TB.Helper()
	c := &Case{L: l, ID: l.nextName("case"), Hostname: check.Target, Check: &check}
	c.Fingerprint = evidence.DigestOf([]byte(c.ID.String()))
	c.move(&evidence.CaseEvent{
		Event: evidence.CaseCreated, To: evidence.StateNew, Source: "nuclei", Severity: evidence.SeverityHigh,
		Recipe: &check.Recipe, Params: check.Params,
	})
	return c
}

// NewUnverifiableCase appends the created event of a case that no recipe can check.
func (l *Ledger) NewUnverifiableCase(hostname string) *Case {
	l.TB.Helper()
	c := &Case{L: l, ID: l.nextName("case"), Hostname: hostname}
	c.Fingerprint = evidence.DigestOf([]byte(c.ID.String()))
	c.move(&evidence.CaseEvent{Event: evidence.CaseCreated, To: evidence.StateUnverifiable, Source: "manual", Severity: evidence.SeverityLow})
	return c
}

// Append adds an event of the case.
func (c *Case) Append(e *evidence.CaseEvent) uint64 {
	c.L.TB.Helper()
	e.Hostname, e.CaseID, e.Fingerprint = c.Hostname, c.ID, c.Fingerprint
	return c.L.Append(e)
}

func (c *Case) move(e *evidence.CaseEvent) uint64 {
	c.L.TB.Helper()
	e.From = c.State
	seq := c.Append(e)
	c.State = e.To
	return seq
}

// Change appends a plain state change.
func (c *Case) Change(to evidence.State, reason string) uint64 {
	c.L.TB.Helper()
	return c.move(&evidence.CaseEvent{Event: evidence.CaseStateChanged, To: to, Reason: reason})
}

// Reproduce runs the check and records the reproduction verdict.
func (c *Case) Reproduce(outcomes ...evidence.Outcome) uint64 {
	c.L.TB.Helper()
	verdict, run := c.L.Run(evidence.PurposeReproduce, *c.Check, outcomes...)
	seq := c.move(&evidence.CaseEvent{
		Event: evidence.CaseReproductionVerdict, To: rules.StateAfterReproduction(verdict.Verdict), Verdict: verdict,
	})
	run.Seq = seq
	if c.State == evidence.StateConfirmed {
		c.confirmedBy = run
	}
	return seq
}

// ClaimFix starts a verification under the policy in force.
func (c *Case) ClaimFix() uint64 {
	c.L.TB.Helper()
	snapshot := c.L.Policy.Snapshot()
	c.runs = nil
	c.FixSeq = c.move(&evidence.CaseEvent{Event: evidence.CaseFixClaimed, To: evidence.StateVerifying, PolicySnapshot: &snapshot, Actor: User("analyst")})
	return c.FixSeq
}

// Verify runs the check once for the current verification. A verdict of exposed is followed by the return
// to confirmed.
func (c *Case) Verify(outcomes ...evidence.Outcome) uint64 {
	c.L.TB.Helper()
	verdict, run := c.L.Run(evidence.PurposeVerifyFix, *c.Check, outcomes...)
	c.runs = append(c.runs, run)
	streak := len(rules.CountedRuns(c.runs))
	seq := c.Append(&evidence.CaseEvent{Event: evidence.CaseVerificationRun, Verdict: verdict, CleanStreak: &streak})
	c.runs[len(c.runs)-1].Seq = seq
	if verdict.Verdict == evidence.Exposed {
		c.Change(evidence.StateConfirmed, "verdict_exposed")
	}
	return seq
}

// VerifyClean makes n clean runs, half an hour apart.
func (c *Case) VerifyClean(n int) {
	c.L.TB.Helper()
	for range n {
		c.L.Now = c.L.Now.Add(30 * time.Minute)
		c.Verify(C, C, C)
	}
}

// Close records a verified closure from the runs so far. It does not check the closure rule, so that tests
// can record closures that break it.
func (c *Case) Close() uint64 {
	c.L.TB.Helper()
	counted := rules.CountedRuns(c.runs)
	closure := &evidence.Closure{
		Policy: c.L.Policy.Snapshot().Closure(), ReproducedBy: evidence.EntryRef{Seq: c.confirmedBy.Seq},
		FirstCleanAt: evidence.At(counted[0].Time()), LastCleanAt: evidence.At(counted[len(counted)-1].Time()),
	}
	for _, r := range counted {
		closure.Runs = append(closure.Runs, evidence.EntryRef{Seq: r.Seq})
	}
	return c.move(&evidence.CaseEvent{
		Event: evidence.CaseClosedVerified, To: evidence.StateClosedVerified, Closure: closure, NextRecheckDueAt: c.L.nextRecheck(),
	})
}

func (l *Ledger) nextRecheck() evidence.Time {
	return evidence.At(l.Now.Add(time.Duration(l.Policy.RecheckIntervalSeconds) * time.Second))
}

// Recheck records a clean re-check of a closed case.
func (c *Case) Recheck() uint64 {
	c.L.TB.Helper()
	verdict, _ := c.L.Run(evidence.PurposeRegression, *c.Check, C, C, C)
	return c.Append(&evidence.CaseEvent{Event: evidence.CaseRecheckClean, Verdict: verdict, NextRecheckDueAt: c.L.nextRecheck()})
}

// Regress records that a closed case is exposed again.
func (c *Case) Regress() uint64 {
	c.L.TB.Helper()
	verdict, run := c.L.Run(evidence.PurposeRegression, *c.Check, E, E, C)
	run.Seq = c.move(&evidence.CaseEvent{Event: evidence.CaseRegression, To: evidence.StateConfirmed, Verdict: verdict})
	c.confirmedBy = run
	return run.Seq
}

// AcceptRisk records a risk acceptance for 30 days.
func (c *Case) AcceptRisk() uint64 {
	c.L.TB.Helper()
	return c.move(&evidence.CaseEvent{
		Event: evidence.CaseRiskAccepted, To: evidence.StateRiskAccepted, Justification: "Legacy system, replaced next month.",
		ExpiresAt: evidence.At(c.L.Now.Add(30 * 24 * time.Hour)), Actor: User("approver"),
	})
}

// Attest records a closure on the statement of a person.
func (c *Case) Attest() uint64 {
	c.L.TB.Helper()
	c.attestedFrom = c.State
	return c.move(&evidence.CaseEvent{
		Event: evidence.CaseClosureAttested, To: evidence.StateClosedAttested, Justification: "Host was shut down.", Actor: User("approver"),
	})
}

// AddFinding records a further finding. An empty severity is left out, as before the member existed.
func (c *Case) AddFinding(severity evidence.Severity) uint64 {
	c.L.TB.Helper()
	return c.Append(&evidence.CaseEvent{Event: evidence.CaseFindingAdded, Source: "nuclei", Severity: severity})
}

// Recur returns the case to the state in which its closure was attested, because of a new finding.
func (c *Case) Recur() uint64 {
	c.L.TB.Helper()
	return c.move(&evidence.CaseEvent{Event: evidence.CaseRecurrence, To: c.attestedFrom})
}

// Act records an action on the case from proposal to success.
func (c *Case) Act() {
	c.L.TB.Helper()
	id := c.L.nextName("action")
	for _, event := range []evidence.ActionEventType{evidence.ActionProposed, evidence.ActionApproved, evidence.ActionExecuting, evidence.ActionSucceeded} {
		e := &evidence.ActionEvent{
			Hostname: c.Hostname, ActionID: id, CaseID: c.ID, Event: event, IntentDigest: evidence.DigestOf([]byte("intent " + id.String())),
			Connector: evidence.Connector{ID: ID("connector"), Type: "webhook", ConfigVersion: 1},
		}
		switch event {
		case evidence.ActionProposed:
			e.Actor = User("analyst")
		case evidence.ActionApproved:
			e.Actor = User("approver")
			e.ApprovalExpiresAt = evidence.At(c.L.Now.Add(time.Hour))
		case evidence.ActionSucceeded:
			e.ResultCode = "http_200"
		}
		c.L.Append(e)
	}
}

// ProveDomain records the challenge for a domain and its successful verification.
func (l *Ledger) ProveDomain(domain string) {
	l.TB.Helper()
	challenge := "quittance-challenge=" + evidence.DigestOf([]byte(domain)).String()[:43]
	proof := func(event evidence.OwnershipEventType) *evidence.OwnershipProof {
		return &evidence.OwnershipProof{Event: event, Domain: domain, Method: "dns_txt", ChallengeDigest: evidence.DigestOf([]byte(challenge))}
	}
	l.Append(proof(evidence.OwnershipIssued))
	verified := proof(evidence.OwnershipVerified)
	verified.Verdict, _ = l.Run(evidence.PurposeOwnership, rules.Check{
		Recipe: evidence.Recipe{ID: evidence.OwnershipRecipe, Version: 1}, Target: domain,
		Params: jsontext.Value(`{"domain":"` + domain + `","expected":"` + challenge + `"}`),
	}, E, E, E)
	verified.ValidUntil = evidence.At(l.Now.Add(time.Duration(l.Policy.ProofValiditySeconds) * time.Second))
	l.Append(verified)
}

// Marks are the entries of the full scenario that tests refer to.
type Marks struct {
	Reproduced, FixClaimed, FirstClosure, Recheck, Rotation, Regression, SecondClosure uint64
}

// FullScenario returns a ledger with every kind of entry: a proven domain; a case that is reproduced,
// remediated, verified closed, re-checked, reopened by a regression and closed again, with a ledger-key
// rotation during its second verification; an accepted risk; and an attested closure.
func FullScenario(tb testing.TB) (*Ledger, Marks) {
	tb.Helper()
	l := NewReady(tb, "acme")
	var m Marks
	l.ProveDomain("example.com")

	db := l.NewCase(PortCheck("db.example.com", `{"port":5432}`))
	m.Reproduced = db.Reproduce(E, E, I)
	db.Append(&evidence.CaseEvent{Event: evidence.CaseOwnerAssigned, TeamID: evidence.Team{Stated: true, ID: ID("team")}, Actor: User("analyst")})
	db.Change(evidence.StateRemediating, "action_proposed")
	db.Act()
	m.FixClaimed = db.ClaimFix()
	db.Verify(C, C, E) // one vantage point still sees it: inconclusive, and no clean streak
	db.VerifyClean(1)
	db.Verify(C, I, I) // inconclusive: neither counts nor resets
	db.VerifyClean(2)
	m.FirstClosure = db.Close()

	legacy := l.NewCase(PortCheck("legacy.example.com", `{"port":21,"controlPorts":[443]}`))
	legacy.Reproduce(E, E, E)
	legacy.AcceptRisk()
	old := l.NewUnverifiableCase("old.example.com")
	old.Append(&evidence.CaseEvent{Event: evidence.CaseOwnerAssigned, TeamID: evidence.Team{Stated: true}, Actor: User("analyst")})
	old.Attest()

	l.Now = l.Now.Add(23 * time.Hour)
	m.Recheck = db.Recheck()
	l.Now = l.Now.Add(23 * time.Hour)
	m.Regression = db.Regress()
	db.ClaimFix()
	db.VerifyClean(2)
	m.Rotation = l.Rotate()
	db.VerifyClean(1)
	m.SecondClosure = db.Close()
	return l, m
}
