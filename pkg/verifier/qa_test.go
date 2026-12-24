package verifier_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// A case is closed, a regression shows the exposure again, and a second closure is recorded without looking
// again: its runs cite the observations of the first verification, which are older than the regression and
// than the fix claim. Nothing observed supports the second closure, so it must not verify (E2.4).
func TestClosureMustNotReuseObservationsFromBeforeTheFixClaim(t *testing.T) {
	l := evidencetest.NewReady(t, "replay")
	c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
	c.Reproduce(E, E, E)
	c.ClaimFix()

	var old []*evidence.Verdict
	var first *evidence.Closure
	l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
		if e, ok := p.(*evidence.CaseEvent); ok && e.Event == evidence.CaseVerificationRun {
			old = append(old, e.Verdict)
		} else if ok && e.Event == evidence.CaseClosedVerified {
			first = e.Closure
		}
		return keys
	}
	c.VerifyClean(3)
	c.Close()
	l.Now = l.Now.Add(24 * time.Hour)
	c.Regress()
	fix := c.ClaimFix()

	n := 0
	l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
		if e, ok := p.(*evidence.CaseEvent); ok && e.Event == evidence.CaseVerificationRun {
			e.Verdict = old[n]
			n++
		} else if ok && e.Event == evidence.CaseClosedVerified {
			e.Closure.FirstCleanAt, e.Closure.LastCleanAt = first.FirstCleanAt, first.LastCleanAt
		}
		return keys
	}
	c.VerifyClean(3)
	closure := c.Close()

	r, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l))
	var f *verifier.Failure
	if !errors.As(err, &f) {
		s := r.Closures[1]
		t.Fatalf("the closure at entry %d was verified: fix claimed by entry %d, but its runs %v were observed from %s to %s, before the regression at entry %d",
			closure, fix, s.RunSeqs, s.FirstCleanAt, s.LastCleanAt, s.ReproducedBySeq)
	}
	if f.Seq <= fix || f.Seq > closure {
		t.Errorf("failure = %v, want it at the reused run or the closure (entries %d to %d)", f, fix+1, closure)
	}
}

// Section 3: the subject of an action-event is the hostname of its case.
func TestActionMustNameTheHostnameOfItsCase(t *testing.T) {
	l := evidencetest.NewReady(t, "action host")
	c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
	c.Reproduce(E, E, E)
	before, _ := l.Head()
	c.Hostname = "unrelated.example.org"
	c.Act()
	r, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l))
	if err == nil {
		t.Fatalf("an action for case %s (%s) was accepted with the subject %s", r.Cases[0].ID, r.Cases[0].Hostname, c.Hostname)
	}
	var f *verifier.Failure
	if !errors.As(err, &f) || f.Seq != before+1 {
		t.Errorf("failure = %v, want it at entry %d", err, before+1)
	}
}

// A run that saw the exposure lies between the last counted run and the closure, and the pack leaves it out.
// The verifier cannot see that, but it must not vouch for the opposite: the last disclosed streak was signed
// before the gap and says nothing about it.
func TestGapBeforeTheClosureIsNotExplainedAway(t *testing.T) {
	l := evidencetest.NewReady(t, "late gap")
	c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
	c.Reproduce(E, E, E)
	c.ClaimFix()
	c.VerifyClean(3)
	var honest *evidence.Closure
	{ // the closure block as it would have been before the exposed run
		copied, state := *l, *c
		copied.Entries, state.L = slices.Clone(l.Entries), &copied
		copied.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
			honest = p.(*evidence.CaseEvent).Closure
			return keys
		}
		state.Close()
	}
	hidden := c.Verify(C, C, E)
	closure := c.Append(&evidence.CaseEvent{
		Event: evidence.CaseClosedVerified, From: evidence.StateVerifying, To: evidence.StateClosedVerified,
		Closure: honest, NextRecheckDueAt: evidence.At(l.Now.Add(24 * time.Hour)),
	})

	wantFailure(t, l.Pack(1, 0), trust(l), "closure-too-few-runs", closure) // control: disclosed, it is caught

	p := l.Pack(closure, closure)
	withhold(t, l, p, hidden)
	r, err := verifier.Verify(marshal(t, p), trust(l))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Closures) != 1 || !r.Closures[0].HistoryIncomplete || !r.Closures[0].LastRunsUnknown {
		t.Fatalf("closures = %+v, want one with an incomplete history and unknown last runs", r.Closures)
	}
	said := strings.Join(r.NotEstablished(), "\n")
	if want := "Undisclosed entries lie between the last disclosed run and the closure. One of them may be a run that saw the exposure"; !strings.Contains(said, want) {
		t.Errorf("entry %d is a withheld run with an exposed observation, but the result lacks %q:\n%s", hidden, want, said)
	}
	if strings.Contains(said, "The signed clean streak says") {
		t.Errorf("entry %d is a withheld run with an exposed observation, but the result relies on the streak:\n%s", hidden, said)
	}
}

// Section 8: before the range, only the history of a case with a verification in the range may be disclosed.
func TestUnrelatedCaseEntryBeforeTheRangeIsRejected(t *testing.T) {
	l := evidencetest.NewReady(t, "extra")
	l.NewUnverifiableCase("private.example.com")
	seq, _ := l.Head()
	last := l.SetPolicy(evidencetest.DefaultPolicy())
	p := l.Pack(last, last)
	i := slices.IndexFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq > seq })
	p.Entries = slices.Insert(p.Entries, i, evidence.PackEntry{Seq: seq, Envelope: l.Entries[seq-1].Bytes()})
	if _, err := verifier.Verify(marshal(t, p), trust(l)); err == nil {
		t.Errorf("entry %d, about a case with no entry in the range %d to %d, was accepted", seq, last, last)
	}
}

// randomLedger plays an honest server with several cases whose entries interleave, key rotations, vantage
// points that come and go, and policy changes.
func randomLedger(t *testing.T, seed uint64) (*evidencetest.Ledger, []*evidencetest.Case) {
	t.Helper()
	rnd := rand.New(rand.NewPCG(seed, 1))
	l := evidencetest.NewReady(t, fmt.Sprint("random ", seed))
	var cases []*evidencetest.Case
	clean := map[*evidencetest.Case]int{}
	undecided := map[*evidencetest.Case]bool{} // there was an attempt since the case became new
	enrolled := 0
	for step := 0; len(l.Entries) < 130; step++ {
		l.Now = l.Now.Add(time.Duration(rnd.IntN(3600)) * time.Second)
		switch rnd.IntN(12) {
		case 0:
			l.Rotate()
			continue
		case 1:
			gone := rnd.IntN(3)
			l.Revoke(l.Vantages[gone])
			l.Vantages = slices.Delete(l.Vantages, gone, gone+1)
			enrolled++
			l.Enrol(fmt.Sprint("new ", enrolled), evidence.Operator)
			continue
		case 2:
			// The builder closes under the policy of the moment, so it must not change during a verification.
			if !slices.ContainsFunc(cases, func(c *evidencetest.Case) bool { return c.State == evidence.StateVerifying }) {
				p := evidencetest.DefaultPolicy()
				p.ClosureK, p.RecheckIntervalSeconds = 2+rnd.IntN(2), int64(3600+rnd.IntN(90000))
				l.SetPolicy(p)
			}
			continue
		case 3:
			l.ProveDomain("example.com")
			continue
		}
		if len(cases) < 4 {
			host := fmt.Sprintf("h%d.example.com", len(cases))
			if rnd.IntN(4) == 0 {
				cases = append(cases, l.NewUnverifiableCase(host))
			} else {
				cases = append(cases, l.NewCase(evidencetest.PortCheck(host, `{"port":5432}`)))
			}
			continue
		}
		c := cases[rnd.IntN(len(cases))]
		// Finish most verifications that were started, or few ledgers would have a closure.
		if i := slices.IndexFunc(cases, func(c *evidencetest.Case) bool { return c.State == evidence.StateVerifying }); i >= 0 && rnd.IntN(3) > 0 {
			c = cases[i]
		}
		switch c.State {
		case evidence.StateNew:
			if c.Check == nil {
				c.Change(evidence.StateUnverifiable, "no_recipe")
			} else if undecided[c] && rnd.IntN(2) == 0 {
				c.Attest()
				undecided[c] = false
			} else {
				c.Reproduce([][]evidence.Outcome{{E, E, E}, {E, E, E}, {C, C, C}, {E, C, I}, {}}[rnd.IntN(5)]...)
				undecided[c] = c.State == evidence.StateNew
			}
		case evidence.StateNotReproduced:
			c.Change(evidence.StateNew, "new_finding")
		case evidence.StateConfirmed, evidence.StateRemediating:
			switch rnd.IntN(6) {
			case 0:
				c.AcceptRisk()
			case 1:
				if c.State == evidence.StateConfirmed {
					c.Change(evidence.StateRemediating, "started")
				} else {
					c.Change(evidence.StateConfirmed, "withdrawn")
				}
			case 2:
				c.Act()
			default:
				c.ClaimFix()
				clean[c] = 0
			}
		case evidence.StateVerifying:
			switch n := rnd.IntN(12); {
			case clean[c] >= l.Policy.ClosureK && n > 2:
				c.Close()
			case n == 0:
				c.Change(evidence.StateConfirmed, evidence.ReasonVerificationStalled)
			case n == 1:
				c.Verify(C, C, E)
				clean[c] = 0
			case n == 2:
				c.Verify(C, I, I)
			case n == 3:
				c.Verify(E, E, E)
			default:
				l.Now = l.Now.Add(time.Hour)
				c.Verify(C, C, C)
				clean[c]++
			}
		case evidence.StateClosedVerified:
			if rnd.IntN(2) == 0 {
				c.Regress()
			} else {
				c.Recheck()
			}
		case evidence.StateUnverifiable:
			c.Attest()
		case evidence.StateClosedAttested:
			c.AddFinding(evidence.Severities()[rnd.IntN(5)])
			c.Recur()
		case evidence.StateRiskAccepted:
			c.State = evidence.StateNew
			c.Append(&evidence.CaseEvent{Event: evidence.CaseRiskAcceptanceEnded, From: evidence.StateRiskAccepted, To: evidence.StateNew, Reason: evidence.ReasonExpired})
		}
	}
	return l, cases
}

// What an honest server writes must verify, whatever the interleaving and wherever the range is cut, and the
// reported states must be the real ones.
func TestRandomHonestLedgersVerify(t *testing.T) {
	t.Parallel()
	var closures, attested atomic.Int64
	inParallel(t, "seed", 5, func(t *testing.T, i int) {
		seed := uint64(i)
		l, cases := randomLedger(t, seed)
		head, _ := l.Head()
		for _, env := range l.Entries {
			p, err := env.Statement()
			if err != nil {
				t.Fatal(err)
			}
			if e, ok := p.(*evidence.CaseEvent); ok && e.Event == evidence.CaseClosureAttested && e.From == evidence.StateNew {
				attested.Add(1)
			}
		}
		rnd := rand.New(rand.NewPCG(seed, 2))
		opts := trust(l)
		for i := range 12 {
			from := 1 + rnd.Uint64N(head)
			to := from + rnd.Uint64N(head-from+1)
			if i == 0 {
				from = 1
			}
			if i%3 == 0 {
				to = head
			}
			r, err := verifier.Verify(marshal(t, l.Pack(from, to)), opts)
			if err != nil {
				t.Fatalf("seed %d, range %d to %d: %v", seed, from, to, err)
			}
			if to != head {
				continue
			}
			for _, got := range r.Cases {
				for _, c := range cases {
					if c.ID == got.ID && got.State != c.State && (from == 1 || got.State != "") {
						t.Errorf("seed %d, range %d to %d: case %s is %q, want %q", seed, from, to, c.Hostname, got.State, c.State)
					}
				}
			}
			if from == 1 {
				closures.Add(int64(len(r.Closures)))
			}
		}
	})
	if closures.Load() < 5 || attested.Load() < 3 {
		t.Errorf("the random ledgers had only %d closures and %d attestations of new cases; the test proves little", closures.Load(), attested.Load())
	}
}

// Dropping any one observation or any one entry of a pack with every unsigned list kept consistent fails,
// and so does putting back an entry of another position.
func TestEveryEntryAndObservationIsNeeded(t *testing.T) {
	t.Parallel()
	l, _ := evidencetest.FullScenario(t)
	opts := trust(l)
	head, _ := l.Head()
	pack := l.Pack(1, 0)
	inParallel(t, "entry", int(head), func(t *testing.T, i int) {
		p := clone(pack)
		p.Entries = slices.Delete(p.Entries, i, i+1)
		if f := failure(t, p, opts); f.Rule != verifier.RuleEntryMissing || f.Seq != uint64(i+1) {
			t.Errorf("entry %d dropped: %v", i+1, f)
		}
		p = clone(pack)
		other := (i + 7) % int(head)
		p.Entries[i].Envelope, p.Chain[i] = p.Entries[other].Envelope, p.Chain[other]
		if f := failure(t, p, opts); f.Rule != verifier.RuleChainPosition || f.Seq != uint64(i+1) {
			t.Errorf("entry %d replaced by entry %d: %v", i+1, other+1, f)
		}
	})
	inParallel(t, "observation", len(pack.Observations), func(t *testing.T, i int) {
		p := clone(pack)
		p.Observations = slices.Delete(p.Observations, i, i+1)
		if f := failure(t, p, opts); f.Rule != verifier.RuleObservationMissing || f.Seq == 0 || f.Observation.IsZero() {
			t.Errorf("observation %d dropped: %v", i, f)
		}
	})
}

// The verifier must accept a pack in any JSON layout and either base64 alphabet, and ignore members it does
// not know; it must refuse a member name that occurs twice.
func TestPackLayouts(t *testing.T) {
	l, _ := evidencetest.FullScenario(t)
	data := marshal(t, l.Pack(1, 0))
	verify := func(raw []byte) error {
		_, err := verifier.Verify(raw, trust(l))
		return err
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, data, "", "\t"); err != nil {
		t.Fatal(err)
	}
	var p map[string]any
	if err := json.Unmarshal(data, &p); err != nil {
		t.Fatal(err)
	}
	p["future"] = map[string]any{"x": []any{1, nil}}
	delete(p, "info") // informational
	urlSafe := func(v any) string {
		raw, err := base64.StdEncoding.DecodeString(v.(string))
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	p["checkpoint"] = urlSafe(p["checkpoint"])
	for i, o := range p["observations"].([]any) {
		p["observations"].([]any)[i] = urlSafe(o)
	}
	for _, e := range p["entries"].([]any) {
		e.(map[string]any)["envelope"] = urlSafe(e.(map[string]any)["envelope"])
	}
	relaid, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string][]byte{"indented": indented.Bytes(), "URL-safe, unknown members, no info": relaid} {
		if err := verify(raw); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, raw := range map[string][]byte{
		"orgId twice":     append([]byte(`{"orgId":"`+l.OrgID.String()+`",`), data[1:]...),
		"byte order mark": append([]byte("\xef\xbb\xbf"), data...),
		"two packs":       append(bytes.Clone(data), data...),
		"cut short":       data[:len(data)-1],
		"empty":           nil,
	} {
		var f *verifier.Failure
		if err := verify(raw); !errors.As(err, &f) || f.Rule != verifier.RulePackFormat {
			t.Errorf("%s: %v, want a pack-format failure", name, err)
		}
	}
}

// Random damage to the text of a pack must give an ordinary failure or leave the verified content alone,
// never a panic.
func TestRandomDamageNeverPanics(t *testing.T) {
	t.Parallel()
	l := evidencetest.NewReady(t, "damage")
	c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
	c.Reproduce(E, E, E)
	c.ClaimFix()
	c.VerifyClean(3)
	c.Close()
	data, opts := marshal(t, l.Pack(1, 0)), trust(l)
	infoAt := bytes.LastIndex(data, []byte(`"info"`))
	rnd := rand.New(rand.NewPCG(1, 1))
	type damaged struct {
		at      int
		changed []byte
	}
	var packs []damaged
	for range 500 {
		changed := bytes.Clone(data)
		at := rnd.IntN(infoAt)
		switch rnd.IntN(3) {
		case 0:
			changed[at] ^= 1 << rnd.IntN(8)
		case 1:
			changed = slices.Delete(changed, at, min(at+1+rnd.IntN(200), infoAt))
		case 2:
			changed = slices.Insert(changed, at, data[at:min(at+1+rnd.IntN(200), infoAt)]...)
		}
		packs = append(packs, damaged{at, changed})
	}
	inParallel(t, "damage", len(packs), func(t *testing.T, i int) {
		at, changed := packs[i].at, packs[i].changed
		r, err := verifier.Verify(changed, opts)
		if err == nil {
			// Only encodings that decode to the same bytes may pass: the closure must be untouched.
			if len(r.Closures) != 1 || r.OrgID != l.OrgID || r.HeadSeq != uint64(len(l.Entries)) {
				t.Fatalf("damage at byte %d changed the result: %+v", at, r)
			}
		} else if f := (*verifier.Failure)(nil); !errors.As(err, &f) || f.Rule == "" || f.Step < 1 || f.Step > 8 {
			t.Fatalf("damage at byte %d: %v", at, err)
		}
	})
}

func TestConcurrentVerificationsDoNotInterfere(t *testing.T) {
	l, _ := evidencetest.FullScenario(t)
	good, opts := marshal(t, l.Pack(1, 0)), trust(l)
	bad := l.Pack(1, 0)
	bad.Observations = bad.Observations[1:]
	broken := marshal(t, bad)
	text := func() (string, error) {
		r, err := verifier.Verify(good, opts)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		return b.String(), r.WriteText(&b)
	}
	want, err := text()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for n := range 8 {
		wg.Go(func() {
			if n%2 == 1 {
				if _, err := verifier.Verify(broken, opts); err == nil {
					t.Error("the broken pack was accepted")
				}
				return
			}
			if got, err := text(); err != nil || got != want {
				t.Errorf("another result: %v", err)
			}
		})
	}
	wg.Wait()
}

func TestTimeBoundaries(t *testing.T) {
	check := evidencetest.PortCheck("db.example.com", `{"port":5432}`)
	t.Run("closure interval", func(t *testing.T) {
		for _, tt := range []struct {
			gap time.Duration
			ok  bool
		}{{time.Hour, true}, {time.Hour - time.Nanosecond, false}} {
			l := evidencetest.NewReady(t, "interval")
			p := evidencetest.DefaultPolicy()
			p.ClosureK = 2
			l.SetPolicy(p)
			c := l.NewCase(check)
			c.Reproduce(E, E, E)
			c.ClaimFix()
			at := l.Now
			c.Verify(C, C, C)
			l.Now = at.Add(tt.gap)
			c.Verify(C, C, C)
			closure := c.Close()
			_, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l))
			var f *verifier.Failure
			if tt.ok && err != nil {
				t.Errorf("%s: %v", tt.gap, err)
			} else if !tt.ok && (!errors.As(err, &f) || f.Rule != "closure-interval-too-short" || f.Seq != closure) {
				t.Errorf("%s: %v, want closure-interval-too-short", tt.gap, err)
			}
		}
	})
	t.Run("equal recordedAt and an observation that ends as it is recorded", func(t *testing.T) {
		l := evidencetest.NewReady(t, "equal")
		l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
			if e, ok := p.(*evidence.CaseEvent); ok && e.Verdict != nil {
				raw := l.Observations[e.Verdict.Observations[0].EnvelopeDigest]
				env, err := evidence.ParseEnvelope(raw)
				if err != nil {
					t.Fatal(err)
				}
				s, err := env.Statement()
				if err != nil {
					t.Fatal(err)
				}
				e.RecordedAt = s.(*evidence.Observation).FinishedAt
			}
			return keys
		}
		c := l.NewCase(check)
		l.Now = l.Now.Add(-time.Minute) // the case was recorded at this very time
		c.Reproduce(E, E, E)
		if _, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l)); err != nil {
			t.Error(err)
		}
	})
	t.Run("ownership proof of exactly 90 days", func(t *testing.T) {
		l := evidencetest.NewReady(t, "ninety")
		l.ProveDomain("example.com") // the default policy asks for the maximum
		if _, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l)); err != nil {
			t.Error(err)
		}
	})
}

func TestReturningVantagePointWithANewKey(t *testing.T) {
	check := evidencetest.PortCheck("db.example.com", `{"port":5432}`)
	l := evidencetest.NewReady(t, "return")
	old := *l.Vantages[2]
	l.Revoke(l.Vantages[2])
	next := evidencetest.Key("second key")
	l.Append(&evidence.KeyEvent{Event: evidence.KeyVantageEnrolled, Key: evidence.VantageKey(evidencetest.Public(next), old.ID, old.Class)})
	l.Vantages[2].Key = next
	c := l.NewCase(check)
	c.Reproduce(E, E, E)
	if _, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l)); err != nil {
		t.Fatalf("new key: %v", err)
	}
	l.Vantages[2].Key = old.Key
	seq := l.NewCase(check).Reproduce(E, E, E)
	wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleKeyNotActive, seq)
}

func TestSelfConsistentCheckStillFindsForgedEntries(t *testing.T) {
	l := evidencetest.NewReady(t, "untrusted")
	seq := l.Append(&evidence.PolicyEvent{Event: evidence.PolicySet, Policy: l.Policy}, evidencetest.Key("x"))
	wantFailure(t, l.Pack(1, 0), verifier.Options{}, verifier.RuleSignature, seq)
	l = evidencetest.NewReady(t, "untrusted")
	p := l.Pack(1, 0)
	p.Checkpoint = evidencetest.NewReady(t, "other").Checkpoint().Bytes()
	wantFailure(t, p, verifier.Options{}, verifier.RuleCheckpoint, 0)
}
