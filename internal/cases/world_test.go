package cases

import (
	"crypto/ed25519"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

const (
	exposed   = evidence.Exposed
	clean     = evidence.NotExposed
	undecided = evidence.Inconclusive
)

// world does what the server will do: it asks the decisions, appends their events to a real ledger and keeps the facts
// that they return. Its clock is moved by the tests only.
type world struct {
	t     testing.TB
	l     *evidencetest.Ledger
	now   time.Time
	cond  Conditions
	cases []*tracked
	runs  int // how many have an id
	// skew, if set, returns how far the clock of a vantage point is off in the next observation.
	skew func() time.Duration
}

// tracked is a case with a log of what happened to it that does not come from the decisions.
type tracked struct {
	w        *world
	f        Facts
	id       evidence.ID
	hostname string
	log      []logged
	runs     int
	// allRuns is every run that was concluded, to conclude one a second time.
	allRuns []Concluded
}

// logged is a run with what its vantage points saw, or a fix claim.
type logged struct {
	purpose  evidence.Purpose // empty for a claim
	policy   evidence.PolicySnapshot
	at       time.Time
	outcomes []evidence.Outcome
	finished time.Time
}

func newWorld(t testing.TB) *world {
	t.Helper()
	w := &world{t: t, l: evidencetest.NewReady(t, "acme")}
	w.l.ProveDomain("example.com")
	w.now = w.l.Now
	head, _ := w.l.Head()
	w.cond = Conditions{Proof: Proof{ChecksAllowed: true, Entry: Entry{head, w.now}}, Policy: w.l.Policy, VantagePoints: len(w.l.Vantages)}
	return w
}

func (w *world) pass(d time.Duration) { w.now = w.now.Add(d) }

func (w *world) next() Entry {
	head, _ := w.l.Head()
	return Entry{Seq: head + 1, At: w.now}
}

func (w *world) setPolicy(p evidence.Policy) {
	w.t.Helper()
	w.l.Now = w.now
	w.l.SetPolicy(p)
	w.cond.Policy = p
}

func (w *world) loseProof() {
	w.t.Helper()
	w.l.Now = w.now
	seq := w.l.Append(&evidence.OwnershipProof{
		Event: evidence.OwnershipExpired, Domain: "example.com", Method: "dns_txt", ChallengeDigest: evidence.DigestOf([]byte("challenge")),
	})
	w.cond.Proof = Proof{EndedAt: w.now, Entry: Entry{seq, w.now}}
}

func (w *world) regainProof() {
	w.t.Helper()
	w.l.Now = w.now
	// The builder lets three vantage points prove a domain, so the run has the quorum of the first policy.
	inForce, first := w.l.Policy, evidencetest.DefaultPolicy()
	w.l.Policy.QuorumM, w.l.Policy.QuorumN = first.QuorumM, first.QuorumN
	w.l.ProveDomain("example.com")
	w.l.Policy = inForce
	w.now = w.l.Now
	head, _ := w.l.Head()
	w.cond.Proof = Proof{ChecksAllowed: true, Entry: Entry{head, w.now}}
}

// open opens a case about a port, or one without a recipe if port is 0.
func (w *world) open(hostname string, port int, severity evidence.Severity) *tracked {
	w.t.Helper()
	mapping := Unverifiable()
	if port != 0 {
		var err error
		if mapping, err = newMapper(w.t).Port(port); err != nil {
			w.t.Fatal(err)
		}
	}
	change, err := Opened(mapping, hostname, SourceManual, severity, w.next())
	if err != nil {
		w.t.Fatal(err)
	}
	c := &tracked{w: w, id: evidencetest.ID("case " + hostname), hostname: hostname}
	w.cases = append(w.cases, c)
	c.store(change, evidence.SystemActor())
	return c
}

// store appends the events of a change, in the way that the server does.
func (c *tracked) store(change Change, actor evidence.Actor) {
	c.w.t.Helper()
	before := c.f
	for _, e := range change.Events {
		e.Hostname, e.CaseID, e.Fingerprint = c.hostname, c.id, evidence.DigestOf([]byte(c.hostname))
		e.Actor = actor
		c.w.l.Now = c.w.now // The builder advances its clock with every entry.
		if seq := c.w.l.Append(e); seq > change.After.Version {
			c.w.t.Fatalf("event %s has the number %d, but the case is at version %d", e.Event, seq, change.After.Version)
		}
	}
	if head, _ := c.w.l.Head(); len(change.Events) > 0 && head != change.After.Version {
		c.w.t.Fatalf("the case is at version %d after entry %d", change.After.Version, head)
	}
	c.w.identify(change.After.Running)
	if len(change.Events) == 0 && (change.After.State != before.State || change.After.Version != before.Version) {
		c.w.t.Fatalf("a change without an entry moves the case from %s to %s", before.State, change.After.State)
	}
	c.f = change.After
}

// identify gives a new run its id, as the server does when it stores the run.
func (w *world) identify(r *Run) {
	if r != nil && r.ID.IsZero() {
		w.runs++
		r.ID = evidencetest.ID(fmt.Sprint("stored run ", w.runs))
	}
}

func (c *tracked) plan() Plan { return Next(c.f, c.w.cond, c.w.now) }

// carry carries out the plan, which must be due.
func (c *tracked) carry() Plan {
	c.w.t.Helper()
	p := c.plan()
	if !p.Due(c.w.now) {
		c.w.t.Fatalf("%s: nothing is due at %s: %+v", c.f.State, c.w.now, p)
	}
	change, err := Carry(p, c.f, c.w.cond, c.w.next())
	if err != nil {
		c.w.t.Fatal(err)
	}
	c.store(change, evidence.SystemActor())
	return p
}

// wait moves the clock to the time of the plan, if that is not past, and carries it out.
func (c *tracked) wait() Plan {
	c.w.t.Helper()
	c.w.now = later(c.w.now, c.plan().At)
	return c.carry()
}

// observe lets vantage points make one observation each for the run under way.
func (c *tracked) observe(outcomes ...evidence.Outcome) Concluded {
	c.w.t.Helper()
	w := c.w
	w.identify(c.f.Running) // Tests that ask for a run without a plan do not store it.
	run := *c.f.Running
	inForce := w.l.Policy
	w.l.Policy.QuorumM, w.l.Policy.QuorumN = run.Quorum.M, run.Quorum.N
	defer func() { w.l.Policy, w.l.OnObservation = inForce, nil }()
	var signed []evidence.Observation
	w.l.OnObservation = func(o *evidence.Observation, key ed25519.PrivateKey) ed25519.PrivateKey {
		o.RunID = run.ID
		if w.skew != nil {
			off := w.skew()
			o.StartedAt, o.FinishedAt = evidence.At(o.StartedAt.Time().Add(off)), evidence.At(o.FinishedAt.Time().Add(off))
		}
		signed = append(signed, *o)
		return key
	}
	w.l.Now = w.now
	verdict, observed := w.l.Run(run.Purpose, *c.f.Check, outcomes...)
	verdict.RunID = run.ID
	ended := Concluded{Run: run, Verdict: *verdict}
	for i, o := range observed.Observations {
		ended.Observations = append(ended.Observations, SignedObservation{o, signed[i].RunID, signed[i].VantageID})
	}
	return ended
}

// finished returns when the last observation of a run ended.
func (e Concluded) finished() (at time.Time) {
	for _, o := range e.Observations {
		at = later(at, o.FinishedAt)
	}
	return at
}

// conclude ends the run under way with the given outcomes, five seconds later.
func (c *tracked) conclude(outcomes ...evidence.Outcome) {
	c.w.t.Helper()
	ended := c.observe(outcomes...)
	c.w.pass(5 * time.Second)
	c.record(ended, outcomes)
}

func (c *tracked) record(ended Concluded, outcomes []evidence.Outcome) {
	c.w.t.Helper()
	change, applied, err := Conclude(c.f, c.w.cond, ended, c.w.next())
	if err != nil || !applied {
		c.w.t.Fatalf("%s: applied %t, %v", c.f.State, applied, err)
	}
	c.log = append(c.log, logged{
		purpose: ended.Run.Purpose, at: c.w.now, outcomes: outcomes, finished: ended.finished(),
		policy: evidence.PolicySnapshot{M: ended.Run.Quorum.M, N: ended.Run.Quorum.N},
	})
	c.store(change, evidence.SystemActor())
	c.runs++
	c.allRuns = append(c.allRuns, ended)
}

// run waits for the next run and ends it.
func (c *tracked) run(outcomes ...evidence.Outcome) {
	c.w.t.Helper()
	if p := c.wait(); p.Do != DoRun {
		c.w.t.Fatalf("%s: the plan is %+v, not a run", c.f.State, p)
	}
	c.conclude(outcomes...)
}

var analyst = Caller{Actor: evidencetest.User("analyst"), MayWork: true, MayProve: true}

func (c *tracked) act(a Action, who Caller) error {
	c.w.t.Helper()
	change, err := Act(a, c.f, c.w.cond, who, c.f.Version, c.w.next())
	if err != nil {
		return err
	}
	if a == ActionClaimFix {
		c.log = append(c.log, logged{at: c.w.now, policy: c.w.cond.Policy.Snapshot()})
	}
	c.store(change, who.Actor)
	return nil
}

func (c *tracked) mustAct(a Action) {
	c.w.t.Helper()
	if err := c.act(a, analyst); err != nil {
		c.w.t.Fatal(err)
	}
}

func (c *tracked) found(severity evidence.Severity) {
	c.w.t.Helper()
	change, err := Found(c.f, c.w.cond, SourceNuclei, severity, c.w.next())
	if err != nil {
		c.w.t.Fatal(err)
	}
	c.store(change, evidence.SystemActor())
}

// verify checks packs of the ledger with the offline verifier, and that it finds the cases in the states that the
// decisions gave them. rnd, if given, chooses ranges other than the whole ledger too.
func (w *world) verify(rnd *rand.Rand) *verifier.Result {
	w.t.Helper()
	w.l.Now = w.now
	head, _ := w.l.Head()
	key := w.l.Fingerprint()
	check := func(from, to uint64) *verifier.Result {
		data, err := w.l.Pack(from, to).Marshal()
		if err != nil {
			w.t.Fatal(err)
		}
		result, err := verifier.Verify(data, verifier.Options{TrustedKey: &key})
		if err != nil {
			w.t.Fatalf("entries %d to %d: %v", from, to, err)
		}
		return result
	}
	if rnd != nil {
		for range 3 {
			from := 1 + rnd.Uint64N(head)
			check(from, from+rnd.Uint64N(head-from+1))
		}
	}
	result := check(1, head)
	for _, c := range w.cases {
		i := slices.IndexFunc(result.Cases, func(s verifier.CaseSummary) bool { return s.ID == c.id })
		if i < 0 {
			w.t.Fatalf("the ledger does not have case %s", c.hostname)
		}
		if s := result.Cases[i]; s.State != c.f.State || s.Severity != c.f.Severity || s.LastSeq != c.f.Version {
			w.t.Errorf("%s: the ledger says %s, %s, entry %d; the facts %s, %s, entry %d",
				c.hostname, s.State, s.Severity, s.LastSeq, c.f.State, c.f.Severity, c.f.Version)
		}
	}
	return result
}

// inState returns a case that got into the state in the ordinary way, in a world of its own.
func inState(t testing.TB, state evidence.State) *tracked {
	t.Helper()
	w := newWorld(t)
	if state == evidence.StateUnverifiable {
		return w.open("old.example.com", 0, evidence.SeverityHigh)
	}
	c := w.open("db.example.com", 5432, evidence.SeverityHigh)
	switch state {
	case evidence.StateNew:
		return c
	case evidence.StateNotReproduced:
		c.run(clean, clean, clean)
		return c
	case evidence.StateClosedAttested, evidence.StateRiskAccepted:
		// Phase 5 decides how a case gets there. How it looks and that nothing starts by itself is decided already.
		from, event := evidence.StateNew, evidence.CaseClosureAttested
		if state == evidence.StateRiskAccepted {
			c.run(exposed, exposed, exposed)
			from, event = evidence.StateConfirmed, evidence.CaseRiskAccepted
		} else {
			for range ReproduceAttempts {
				c.run(undecided, undecided, undecided)
			}
		}
		if c.f.State != from {
			t.Fatalf("the case is %s", c.f.State)
		}
		change := Change{After: c.f}
		e := &evidence.CaseEvent{Event: event, To: state, Justification: "A reason."}
		if event == evidence.CaseRiskAccepted {
			e.ExpiresAt = evidence.At(w.now.Add(24 * time.Hour))
		}
		if _, err := change.append(w.next(), e); err != nil {
			t.Fatal(err)
		}
		c.store(change, evidencetest.User("approver"))
		return c
	}
	c.run(exposed, exposed, exposed)
	switch state {
	case evidence.StateRemediating:
		c.mustAct(ActionStartWork)
	case evidence.StateVerifying, evidence.StateClosedVerified:
		c.mustAct(ActionClaimFix)
		for state == evidence.StateClosedVerified && c.f.State == evidence.StateVerifying {
			c.run(clean, clean, clean)
		}
	}
	if c.f.State != state {
		t.Fatalf("the case is %s, not %s", c.f.State, state)
	}
	return c
}

func TestInStateReachesEveryState(t *testing.T) {
	t.Parallel()
	for _, state := range evidence.States() {
		c := inState(t, state)
		if c.f.State != state {
			t.Errorf("%s, not %s", c.f.State, state)
		}
		c.w.verify(nil)
	}
}
