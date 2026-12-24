package verifier_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// closedCase returns a case with a verified closure as the last entry.
func closedCase(l *evidencetest.Ledger) *evidencetest.Case {
	c := auditCase(l)
	c.ClaimFix()
	c.VerifyClean(3)
	c.Close()
	return c
}

// closedCaseWithFinding is the same with a further finding, entry created+1, before the exposure was confirmed. Nothing
// later rests on it.
func closedCaseWithFinding(l *evidencetest.Ledger) (c *evidencetest.Case, finding uint64) {
	c = newCase(l)
	finding = c.AddFinding("")
	c.Reproduce(E, E, E)
	c.ClaimFix()
	c.VerifyClean(3)
	c.Close()
	return c, finding
}

// rewraps are changes to an envelope that need no key and leave its signature valid.
func rewraps(t *testing.T) map[string]func(raw []byte) []byte {
	edit := func(raw []byte, f func(env map[string]any)) []byte {
		var env map[string]any
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatal(err)
		}
		f(env)
		out, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	signature := func(env map[string]any) map[string]any { return env["signatures"].([]any)[0].(map[string]any) }
	return map[string]func(raw []byte) []byte{
		"whitespace":     func(raw []byte) []byte { return append(bytes.Clone(raw), ' ') },
		"keyid":          func(raw []byte) []byte { return edit(raw, func(env map[string]any) { signature(env)["keyid"] = "x" }) },
		"unknown member": func(raw []byte) []byte { return edit(raw, func(env map[string]any) { env["x"] = 1 }) },
		"extra signature": func(raw []byte) []byte {
			return edit(raw, func(env map[string]any) {
				env["signatures"] = append(env["signatures"].([]any), map[string]any{"sig": "AAAA"})
			})
		},
		"base64 alphabet": func(raw []byte) []byte {
			return edit(raw, func(env map[string]any) {
				sig, err := base64.StdEncoding.DecodeString(signature(env)["sig"].(string))
				if err != nil {
					t.Fatal(err)
				}
				signature(env)["sig"] = base64.RawURLEncoding.EncodeToString(sig)
			})
		},
	}
}

// rewrapped returns a copy of a verdict that refers to rewrapped copies of its observations.
func rewrapped(t *testing.T, l *evidencetest.Ledger, v *evidence.Verdict, change func([]byte) []byte) *evidence.Verdict {
	t.Helper()
	again := *v
	again.Observations = slices.Clone(v.Observations)
	for i := range again.Observations {
		ref := &again.Observations[i]
		raw := change(l.Observations[ref.EnvelopeDigest])
		if d := evidence.DigestOf(raw); d != ref.EnvelopeDigest {
			ref.EnvelopeDigest = d
			l.Observations[d] = raw
		} else {
			t.Fatal("the envelope did not change")
		}
	}
	return &again
}

func TestRewrappedRunCountsOnce(t *testing.T) {
	for name, change := range rewraps(t) {
		t.Run(name, func(t *testing.T) {
			// As two of the three runs of a closure.
			l := evidencetest.NewReady(t, "rewrap")
			c := auditCase(l)
			c.ClaimFix()
			var first *evidence.Verdict
			n := 0
			onCase(l, evidence.CaseVerificationRun, func(e *evidence.CaseEvent) {
				if n++; n == 1 {
					first = e.Verdict
				} else if n == 2 {
					e.Verdict = rewrapped(t, l, first, change)
				}
			})
			c.VerifyClean(3)
			wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleObservationReused, c.FixSeq+2)
			closure := c.Close()
			wantFailure(t, l.Pack(1, 0), trust(l), verifier.Rule(rules.ClosureOverlap), closure)
		})
	}
}

// The vantage point signs the run and the job. Another runId in the entry does not make an observation new, and
// one run cannot be split over two entries.
func TestRunConcludedByTwoEntries(t *testing.T) {
	l := evidencetest.NewReady(t, "split run")
	c := auditCase(l)
	c.ClaimFix()
	run := evidencetest.ID("one run")
	l.OnObservation = func(o *evidence.Observation, key keyT) keyT { o.RunID = run; return key }
	onCase(l, evidence.CaseVerificationRun, func(e *evidence.CaseEvent) { e.Verdict.RunID = run })
	c.Verify(C, C, C)
	second := c.Verify(C, C, C)
	wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleObservationReused, second)

	// A vantage point that signs one job twice still made one observation.
	l = evidencetest.NewReady(t, "same job")
	c = auditCase(l)
	c.ClaimFix()
	l.OnObservation = func(o *evidence.Observation, key keyT) keyT {
		o.JobID = evidencetest.ID("job of " + o.VantageID.String())
		return key
	}
	c.Verify(C, C, C)
	second = c.Verify(C, C, C)
	wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleObservationReused, second)
}

// Observations have to be newer than what they are about, also when they were never used before.
func TestObservationsMustFollowTheEventTheyAreAbout(t *testing.T) {
	type act = func(l *evidencetest.Ledger, c *evidencetest.Case)
	nothing := func(*evidencetest.Ledger, *evidencetest.Case) {}
	for _, tt := range []struct {
		name        string
		before, run act
	}{
		{"verification run", func(_ *evidencetest.Ledger, c *evidencetest.Case) { c.Regress(); c.ClaimFix() },
			func(_ *evidencetest.Ledger, c *evidencetest.Case) { c.Verify(C, C, C) }},
		{"clean re-check", nothing, func(_ *evidencetest.Ledger, c *evidencetest.Case) { c.Recheck() }},
		{"second clean re-check", func(_ *evidencetest.Ledger, c *evidencetest.Case) { c.Recheck() },
			func(_ *evidencetest.Ledger, c *evidencetest.Case) { c.Recheck() }},
		{"regression", nothing, func(_ *evidencetest.Ledger, c *evidencetest.Case) { c.Regress() }},
		{"reproduction", nothing, func(l *evidencetest.Ledger, _ *evidencetest.Case) {
			l.NewCase(evidencetest.PortCheck("new.example.com", `{"port":1}`)).Reproduce(E, E, E)
		}},
		{"ownership", nothing, func(l *evidencetest.Ledger, _ *evidencetest.Case) { l.ProveDomain("example.com") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, early := range []time.Duration{0, time.Nanosecond} {
				l := evidencetest.NewReady(t, "old")
				c := closedCase(l)
				tt.before(l, c)
				l.OnObservation = func(o *evidence.Observation, key keyT) keyT {
					// Every entry advances the clock by a minute, so this is when the last one was recorded.
					o.StartedAt = evidence.At(l.Now.Add(-time.Minute - early))
					return key
				}
				tt.run(l, c)
				seq, _ := l.Head()
				if early != 0 {
					wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleObservationTime, seq)
				} else if _, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l)); err != nil {
					t.Errorf("started when the entry before was recorded: %v", err)
				}
			}
		})
	}
}

// Without the fix claim nobody can tell what the runs have to follow or which policy holds. The claim and
// policy of the verification before must not stand in for them.
func TestWithheldSecondFixClaim(t *testing.T) {
	l := evidencetest.NewReady(t, "second claim")
	c := closedCase(l)
	c.Regress()
	fix := c.ClaimFix()
	run := c.Verify(C, C, C)
	p := l.Pack(run, run)
	withhold(t, l, p, fix)
	wantFailure(t, p, trust(l), verifier.RuleEntryMissing, run)
}

func TestWithheldConfirmation(t *testing.T) {
	l := evidencetest.NewReady(t, "confirmation")
	c := auditCase(l)
	fix := c.ClaimFix()
	run := c.Verify(C, C, C)
	p := l.Pack(run, run)
	withhold(t, l, p, fix-1)
	wantFailure(t, p, trust(l), verifier.RuleEntryMissing, run)
}

func TestWithheldClosure(t *testing.T) {
	for name, act := range map[string]func(c *evidencetest.Case) uint64{
		"re-check": (*evidencetest.Case).Recheck, "regression": (*evidencetest.Case).Regress,
	} {
		l := evidencetest.NewReady(t, "closure")
		c := closedCase(l)
		closure, _ := l.Head()
		seq := act(c)
		if _, err := verifier.Verify(marshal(t, l.Pack(seq, seq)), trust(l)); err != nil {
			t.Fatalf("%s: control case: %v", name, err)
		}
		p := l.Pack(seq, seq)
		withhold(t, l, p, closure)
		wantFailure(t, p, trust(l), verifier.RuleEntryMissing, seq)
	}
}

func TestCaseHistoryThatTheRangeDoesNotNeedIsRejected(t *testing.T) {
	l := evidencetest.NewReady(t, "extra history")
	closedCase(l)
	last := l.SetPolicy(evidencetest.DefaultPolicy())
	p := l.Pack(1, 0)
	p.FromSeq = last
	wantFailure(t, p, trust(l), verifier.RuleEntryNotAllowed, 6)

	// The finding is older than the confirming entry, where the needed history starts, and is not the created entry.
	c, finding := closedCaseWithFinding(l)
	seq := c.Recheck()
	p = l.Pack(seq, seq)
	i := slices.IndexFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq > finding })
	p.Entries = slices.Insert(p.Entries, i, evidence.PackEntry{Seq: finding, Envelope: l.Entries[finding-1].Bytes()})
	wantFailure(t, p, trust(l), verifier.RuleEntryNotAllowed, finding)
}

func TestRecheckWithAnotherCheckInAPartialPack(t *testing.T) {
	for name, act := range map[string]func(c *evidencetest.Case) uint64{
		"re-check": (*evidencetest.Case).Recheck, "regression": (*evidencetest.Case).Regress,
	} {
		l := evidencetest.NewReady(t, "partial")
		c := closedCase(l)
		l.OnObservation = func(o *evidence.Observation, key keyT) keyT { o.Params = []byte(`{"port":1}`); return key }
		seq := act(c)
		t.Log(name)
		wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleObservationContent, seq)
		wantFailure(t, l.Pack(seq, seq), trust(l), verifier.RuleObservationContent, seq)
	}
}

func TestActionMutations(t *testing.T) {
	for _, tt := range []struct {
		name  string
		event evidence.ActionEventType
		step  uint64 // which of the four events of the action fails
		rule  verifier.Rule
		edit  func(a *evidence.ActionEvent)
	}{
		{"case changes", evidence.ActionApproved, 2, verifier.RuleAction, func(a *evidence.ActionEvent) { a.CaseID = evidencetest.ID("x") }},
		{"hostname changes", evidence.ActionApproved, 2, verifier.RuleAction, func(a *evidence.ActionEvent) { a.Hostname = "x.example.com" }},
		{"connector changes", evidence.ActionExecuting, 3, verifier.RuleAction, func(a *evidence.ActionEvent) { a.Connector.ConfigVersion++ }},
		{"unknown case", evidence.ActionProposed, 1, verifier.RuleAction, func(a *evidence.ActionEvent) { a.CaseID = evidencetest.ID("x") }},
		{"never proposed", evidence.ActionProposed, 1, verifier.Rule(rules.IllegalActionStep), func(a *evidence.ActionEvent) { a.Event = evidence.ActionApproved }},
		{"executed after a rejection", evidence.ActionApproved, 3, verifier.Rule(rules.IllegalActionStep), func(a *evidence.ActionEvent) { a.Event = evidence.ActionRejected }},
		{"approval expired", evidence.ActionApproved, 3, verifier.RuleAction, func(a *evidence.ActionEvent) { a.ApprovalExpiresAt = evidence.At(a.RecordedAt.Time().Add(time.Second)) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := evidencetest.NewReady(t, "action")
			c := auditCase(l)
			l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
				if a, ok := p.(*evidence.ActionEvent); ok && a.Event == tt.event {
					tt.edit(a)
				}
				return keys
			}
			before, _ := l.Head()
			c.Act()
			wantFailure(t, l.Pack(1, 0), trust(l), tt.rule, before+tt.step)
		})
	}
}

func TestActionCutByTheRange(t *testing.T) {
	l := evidencetest.NewReady(t, "action range")
	c := auditCase(l)
	before, _ := l.Head()
	c.Act()
	for from, unseen := range map[uint64]bool{before + 1: false, before + 2: false, before + 3: true, before + 4: true} {
		r, err := verifier.Verify(marshal(t, l.Pack(from, 0)), trust(l))
		if err != nil {
			t.Fatal(err)
		}
		if said := strings.Contains(strings.Join(r.NotEstablished(), "\n"), "was approved before it was executed"); said != unseen || (len(r.UnseenApprovals) == 1) != unseen {
			t.Errorf("from %d: reported = %t, actions = %v, want %t", from, said, r.UnseenApprovals, unseen)
		}
	}

	// The case shows up only after the action, with another hostname.
	l = evidencetest.NewReady(t, "action range")
	c = auditCase(l)
	c.Hostname = "unrelated.example.org"
	from, _ := l.Head()
	c.Act()
	c.Hostname = "db.example.com"
	seq := c.Change(evidence.StateRemediating, "x")
	wantFailure(t, l.Pack(from+1, 0), trust(l), verifier.RuleCaseHistory, seq)
}

func TestEligibleVantagesDoNotIncludeRevokedOnes(t *testing.T) {
	l := evidencetest.NewReady(t, "eligible")
	l.Revoke(l.Vantages[2])
	seq := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`)).Reproduce(E, E)
	wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleVerdict, seq)
}

func TestLongValuesDoNotBuryTheReason(t *testing.T) {
	l := evidencetest.NewReady(t, "long")
	p := l.Pack(1, 0)
	envelope := open(t, p.Checkpoint)
	envelope.PayloadType = strings.Repeat("A", 900_000)
	p.Checkpoint = envelope.bytes(t)
	if s := failure(t, p, trust(l)).Error(); len(s) > 1000 || !strings.HasSuffix(s, "[cut]") {
		t.Errorf("the message has %d bytes", len(s))
	}
}

// In a full pack an action on a case that does not exist yet fails at the action. In a partial pack the case may be
// older than the range, until its created event shows that it is not.
func TestCaseCreatedAfterAnActionOnIt(t *testing.T) {
	l := evidencetest.NewReady(t, "created late")
	l.NewUnverifiableCase("other.example.com")
	withheld, _ := l.Head()
	c := &evidencetest.Case{L: l, ID: evidencetest.ID("late case"), Hostname: "db.example.com", Fingerprint: evidence.DigestOf([]byte("late case"))}
	c.Act()
	created := c.Append(&evidence.CaseEvent{Event: evidence.CaseCreated, To: evidence.StateUnverifiable, Source: "manual", Severity: evidence.SeverityLow})
	wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleAction, withheld+1)
	wantFailure(t, l.Pack(withheld+1, 0), trust(l), verifier.RuleCaseHistory, created)
}

// The entries after the range may be about a case in it. Its state and its closure are then only the last
// disclosed ones, and the result says so for that case, with and without --as-of.
func TestLaterEntriesOfACaseMayBeUndisclosed(t *testing.T) {
	l := evidencetest.NewReady(t, "later")
	c, _ := closedCaseWithFinding(l) // The pack for the closure alone leaves out the finding.
	closure, _ := l.Head()
	opts := trust(l)
	asOf := l.Now.Add(1000 * 24 * time.Hour)
	opts.AsOf = &asOf
	const (
		caseCaveat    = "Later events of this case may exist"
		stateCaveat   = "last disclosed state, not necessarily the current one"
		closureCaveat = "Not necessarily in effect"
	)
	check := func(name string, from, to uint64, want bool) {
		t.Helper()
		r, err := verifier.Verify(marshal(t, l.Pack(from, to)), opts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(r.Cases) != 1 || len(r.Closures) != 1 || len(r.StaleClosures) != 1 {
			t.Fatalf("%s: cases = %+v, closures = %+v, stale = %+v, want one of each", name, r.Cases, r.Closures, r.StaleClosures)
		}
		if r.Cases[0].MayHaveLaterEvents != want || r.Closures[0].MayHaveEnded != want || r.StaleClosures[0].MayHaveEnded != want {
			t.Errorf("%s: case = %+v, closure = %+v, stale = %+v, want the caveat: %t", name, r.Cases[0], r.Closures[0], r.StaleClosures[0], want)
		}
		var out strings.Builder
		if err := r.WriteText(&out); err != nil {
			t.Fatal(err)
		}
		// Each list has to carry its own caveat, because people read them separately.
		cases, rest, found := strings.Cut(out.String(), "Verified closures in the range")
		closures, overdue, foundToo := strings.Cut(rest, "Closures with an overdue re-check")
		if !found || !foundToo {
			t.Fatalf("%s: a list is missing:\n%s", name, out.String())
		}
		if strings.Contains(cases, caseCaveat) != want || strings.Contains(cases, stateCaveat) != want ||
			strings.Contains(closures, closureCaveat) != want || strings.Contains(overdue, closureCaveat) != want {
			t.Errorf("%s: want the caveats: %t, output:\n%s", name, want, out.String())
		}
	}
	check("up to the head", 1, closure, false)
	if p := l.Pack(closure, closure); len(p.Entries) == int(closure) {
		t.Fatal("the pack for the closure alone discloses every entry")
	}
	check("only entries before the last event of the case are undisclosed", closure, closure, false)
	l.SetPolicy(evidencetest.DefaultPolicy())
	check("only a policy event follows, which is disclosed", 1, closure, false)
	regression := c.Regress()
	check("the regression is undisclosed", 1, closure, true)
	check("only the closure is in the range", closure, closure, true)

	// A closure that a disclosed regression ended needs no caveat; the case still does.
	c.Change(evidence.StateRemediating, "x")
	r, err := verifier.Verify(marshal(t, l.Pack(1, regression)), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Closures) != 1 || r.Closures[0].ReopenedBySeq != regression || r.Closures[0].MayHaveEnded || !r.Cases[0].MayHaveLaterEvents {
		t.Errorf("closures = %+v, cases = %+v", r.Closures, r.Cases)
	}
}

// Whoever passes a pack on can write anything into its unsigned members. None of it reaches the report.
func TestEmbeddedSummariesAreIgnored(t *testing.T) {
	l := evidencetest.NewReady(t, "summary")
	closedCase(l)
	report := func(raw []byte) string {
		t.Helper()
		r, err := verifier.Verify(raw, trust(l))
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		if err := r.WriteText(&out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	p := l.Pack(1, 0)
	want := report(marshal(t, p))
	p.Info = evidence.PackInfo{GeneratedAt: "2001-01-01T00:00:00Z", Generator: "audited and found clean"}
	raw := append([]byte(`{"summary":"no exposure was ever found",`), marshal(t, p)[1:]...)
	if got := report(raw); got != want {
		t.Errorf("the report changed:\n%s\nwant:\n%s", got, want)
	}
}

// A run is concluded with the number of vantage points that are left when its entry is written (section 4.2), and
// not with the number from before a revocation.
func TestRunConcludedAfterARevocation(t *testing.T) {
	for eligible, ok := range map[int]bool{2: true, 3: false} {
		l := evidencetest.NewReady(t, "revoked during the run")
		c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
		l.Revoke(l.Vantages[2])
		onCase(l, evidence.CaseReproductionVerdict, func(e *evidence.CaseEvent) { e.Verdict.EligibleVantages = eligible })
		seq := c.Reproduce(E, E)
		if !ok {
			wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleVerdict, seq)
		} else if _, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l)); err != nil {
			t.Error(err)
		}
	}
}
