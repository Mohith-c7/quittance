package verifier_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

const (
	E = evidencetest.E
	C = evidencetest.C
	I = evidencetest.I
)

func marshal(t *testing.T, p *evidence.Pack) []byte {
	t.Helper()
	data, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func trust(l *evidencetest.Ledger) verifier.Options {
	key := l.Fingerprint()
	return verifier.Options{TrustedKey: &key}
}

func TestVerifyFullScenario(t *testing.T) {
	l, m := evidencetest.FullScenario(t)
	head, _ := l.Head()
	first := evidence.Fingerprint(evidencetest.Public(evidencetest.Key("acme ledger 1")))
	for name, tt := range map[string]struct {
		trusted evidence.Digest
		index   int
	}{"genesis key trusted": {first, 0}, "rotated key trusted": {l.Fingerprint(), 1}} {
		t.Run(name, func(t *testing.T) {
			r, err := verifier.Verify(marshal(t, l.Pack(1, 0)), verifier.Options{TrustedKey: &tt.trusted})
			if err != nil {
				t.Fatal(err)
			}
			if r.Status != verifier.Verified || r.OrgID != l.OrgID || r.TrustedKey != tt.index || r.Undisclosed != 0 {
				t.Errorf("result = %+v", r)
			}
			if len(r.Lineage) != 2 || r.Lineage[0].Fingerprint != first || r.Lineage[0].FromSeq != 1 || r.Lineage[0].ToSeq != m.Rotation ||
				r.Lineage[1].FromSeq != m.Rotation+1 || r.Lineage[1].ToSeq != 0 {
				t.Errorf("lineage = %+v", r.Lineage)
			}
			if r.FromSeq != 1 || r.ToSeq != head || r.HeadSeq != head || r.Checkpoint.Seq != head {
				t.Errorf("range %d to %d, head %d, checkpoint %d", r.FromSeq, r.ToSeq, r.HeadSeq, r.Checkpoint.Seq)
			}
			states := map[string]evidence.State{}
			for _, c := range r.Cases {
				states[c.Hostname] = c.State
			}
			if len(states) != 3 || states["db.example.com"] != evidence.StateClosedVerified ||
				states["legacy.example.com"] != evidence.StateRiskAccepted || states["old.example.com"] != evidence.StateClosedAttested {
				t.Errorf("states = %v", states)
			}
			if len(r.Closures) != 2 {
				t.Fatalf("closures = %+v", r.Closures)
			}
			a, b := r.Closures[0], r.Closures[1]
			if a.Seq != m.FirstClosure || a.ReproducedBySeq != m.Reproduced || a.ReopenedBySeq != m.Regression || a.Rechecks != 1 || len(a.RunSeqs) != 3 ||
				a.Policy != (evidence.ClosurePolicy{M: 2, N: 3, K: 3, MinIntervalSeconds: 3600}) || a.HistoryIncomplete ||
				!slices.Equal(a.OperatorClasses, []evidence.OperatorClass{evidence.BuiltIn, evidence.Operator}) {
				t.Errorf("first closure = %+v", a)
			}
			if b.Seq != m.SecondClosure || b.ReproducedBySeq != m.Regression || b.ReopenedBySeq != 0 {
				t.Errorf("second closure = %+v", b)
			}
			if r.Observations != len(l.Observations) || len(r.Observers) != 3 || !r.NoIndependentObserver || len(r.RelaxedObservations) != 0 {
				t.Errorf("observations = %d, observers = %+v, no independent observer = %t, relaxed = %v",
					r.Observations, r.Observers, r.NoIndependentObserver, r.RelaxedObservations)
			}
		})
	}
}

// Every possible range of the ledger gives a pack that verifies: the selection of BuildPack is enough for
// every check, wherever a case, a verification or a key's use is cut.
func TestVerifyEveryRange(t *testing.T) {
	t.Parallel()
	l, m := evidencetest.FullScenario(t)
	head, _ := l.Head()
	inParallel(t, "from", int(head), func(t *testing.T, i int) {
		from := uint64(i + 1)
		for to := from; to <= head; to++ {
			// Most ranges differ little. Take all short ones and those that end at an interesting entry.
			if to > from+2 && to != head && to != m.FirstClosure && to != m.Regression {
				continue
			}
			r, err := verifier.Verify(marshal(t, l.Pack(from, to)), trust(l))
			if err != nil {
				t.Fatalf("range %d to %d: %v", from, to, err)
			}
			if r.Undisclosed > 0 != strings.Contains(strings.Join(r.NotEstablished(), "\n"), "undisclosed entries") {
				t.Errorf("range %d to %d: undisclosed entries are not reported", from, to)
			}
		}
	})
}

func TestUndisclosedEntriesDuringAVerificationAreReported(t *testing.T) {
	l := evidencetest.NewReady(t, "gap")
	c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
	c.Reproduce(E, E, E)
	c.ClaimFix()
	c.VerifyClean(2)
	other := l.NewUnverifiableCase("old.example.com")
	c.Verify(C, I, I)
	other.Attest()
	c.VerifyClean(1)
	closure := c.Close()
	for _, tt := range []struct {
		from uint64
		gap  bool
	}{{1, false}, {closure, true}} {
		r, err := verifier.Verify(marshal(t, l.Pack(tt.from, closure)), trust(l))
		if err != nil {
			t.Fatal(err)
		}
		// The pack cannot show that the entries it leaves out are not about the case, and the result says so.
		reported := strings.Contains(strings.Join(r.NotEstablished(), "\n"), "between the fix claim and the closure")
		if len(r.Closures) != 1 || r.Closures[0].HistoryIncomplete != tt.gap || reported != tt.gap {
			t.Errorf("from %d: closures = %+v, reported = %t, want %t", tt.from, r.Closures, reported, tt.gap)
		}
	}
	// Leaving out a run that counts is noticed, because the signed clean streak does not fit.
	p := l.Pack(closure, closure)
	first := c.FixSeq + 1
	p.Entries = slices.DeleteFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq == first })
	wantFailure(t, p, trust(l), verifier.RuleObservationUnused, 0)
	withhold(t, l, p, first)
	wantFailure(t, p, trust(l), verifier.RuleEntryMissing, closure)
}

func TestVerifyWithoutTrustedKey(t *testing.T) {
	l, _ := evidencetest.FullScenario(t)
	r, err := verifier.Verify(marshal(t, l.Pack(1, 0)), verifier.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != verifier.SelfConsistentOnly || r.TrustedKey != -1 || r.Cases != nil || r.Closures != nil {
		t.Errorf("result = %+v", r)
	}
	var out bytes.Buffer
	if err := r.WriteText(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "SELF-CONSISTENT ONLY — signer not authenticated\n") || strings.Contains(out.String(), "VERIFIED\n") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestRelaxedObservationsAreReported(t *testing.T) {
	l := evidencetest.NewReady(t, "relaxed")
	l.OnObservation = func(o *evidence.Observation, key keyT) keyT {
		if o.VantageID == l.Vantages[1].ID {
			o.Netguard = evidence.NetguardRelaxed
		}
		return key
	}
	l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`)).Reproduce(E, E, E)
	r, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := r.WriteText(&out); err != nil {
		t.Fatal(err)
	}
	if len(r.RelaxedObservations) != 1 || !strings.Contains(out.String(), "netguard: relaxed") ||
		!strings.Contains(out.String(), r.RelaxedObservations[0].String()) {
		t.Errorf("relaxed = %v, output:\n%s", r.RelaxedObservations, out.String())
	}
}

func TestStaleClosures(t *testing.T) {
	l := evidencetest.NewReady(t, "stale")
	c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
	c.Reproduce(E, E, E)
	c.ClaimFix()
	c.VerifyClean(3)
	c.Close()
	due := func() time.Time { return l.Now.Add(-time.Minute).Add(24 * time.Hour) } // set by the last entry
	stale := func(asOf time.Time) int {
		t.Helper()
		opts := trust(l)
		opts.AsOf = &asOf
		r, err := verifier.Verify(marshal(t, l.Pack(1, 0)), opts)
		if err != nil {
			t.Fatal(err)
		}
		return len(r.StaleClosures)
	}
	firstDue := due()
	if n := stale(firstDue); n != 0 {
		t.Errorf("%d stale closures at the due time, want 0", n)
	}
	if n := stale(firstDue.Add(time.Second)); n != 1 {
		t.Errorf("%d stale closures after the due time, want 1", n)
	}
	c.Recheck()
	if n := stale(firstDue.Add(time.Second)); n != 0 {
		t.Errorf("%d stale closures after a re-check, want 0", n)
	}
	if n := stale(due().Add(time.Second)); n != 1 {
		t.Errorf("%d stale closures after the re-check is overdue as well, want 1", n)
	}
	c.Regress()
	if n := stale(due().Add(time.Hour)); n != 0 {
		t.Errorf("%d stale closures after the case was reopened, want 0", n)
	}
}

func TestEarlierCheckpoint(t *testing.T) {
	l := evidencetest.NewReady(t, "checkpoint")
	early := l.Checkpoint()
	l.ProveDomain("example.com")
	atRotation := l.Rotate()
	l.ProveDomain("example.org")
	opts := trust(l)
	opts.EarlierCheckpoint = early.Bytes()
	r, err := verifier.Verify(marshal(t, l.Pack(1, 0)), opts)
	if err != nil {
		t.Fatal(err)
	}
	if r.EarlierCheckpoint == nil || r.EarlierCheckpoint.Seq != 5 || atRotation != 8 {
		t.Errorf("earlier checkpoint = %+v", r.EarlierCheckpoint)
	}
}

// Section 6 of the specification: a checkpoint is signed by the key that would sign the next entry. After a
// rotation that is the incoming key, so that a retired key, which may have leaked, is never needed or accepted again.
func TestCheckpointAtARotationIsSignedByTheIncomingKey(t *testing.T) {
	l := evidencetest.NewReady(t, "rotation at the head")
	outgoing := l.Key
	seq := l.Rotate()
	_, head := l.Head()
	checkpoint := func(key keyT) []byte {
		t.Helper()
		env, err := evidence.Sign(&evidence.Checkpoint{HeadHash: head, OrgID: l.OrgID, Seq: seq, IssuedAt: evidence.At(l.Now)}, key)
		if err != nil {
			t.Fatal(err)
		}
		return env.Bytes()
	}
	incoming, retired := checkpoint(l.Key), checkpoint(outgoing)

	p := l.Pack(1, 0)
	p.Checkpoint = incoming
	if _, err := verifier.Verify(marshal(t, p), trust(l)); err != nil {
		t.Errorf("signed by the incoming key: %v", err)
	}
	p.Checkpoint = retired
	wantFailure(t, p, trust(l), verifier.RuleCheckpoint, 0)

	// The same for a checkpoint that was handed out while the rotation was the head.
	l.ProveDomain("example.com")
	opts := trust(l)
	opts.EarlierCheckpoint = incoming
	if r, err := verifier.Verify(marshal(t, l.Pack(1, 0)), opts); err != nil {
		t.Errorf("earlier checkpoint signed by the incoming key: %v", err)
	} else if r.EarlierCheckpoint == nil || r.EarlierCheckpoint.Seq != seq {
		t.Errorf("earlier checkpoint = %+v, want entry %d", r.EarlierCheckpoint, seq)
	}
	opts.EarlierCheckpoint = retired
	wantFailure(t, l.Pack(1, 0), opts, verifier.RuleEarlierCheckpoint, 0)
}

var update = flag.Bool("update", false, "write the golden pack again")

// The golden pack is what an earlier build of this package produced. Packs that were handed out must keep
// verifying, so a change that breaks this test needs a new format version, not new golden files.
func TestGoldenPackKeepsVerifying(t *testing.T) {
	packFile, keyFile, checkpointFile := filepath.Join("testdata", "golden-pack.json"), filepath.Join("testdata", "golden-key.txt"), filepath.Join("testdata", "golden-checkpoint.json")
	if *update {
		l, _ := evidencetest.FullScenario(t)
		early := evidencetest.New(t, "acme")
		for _, env := range l.Entries[:12] {
			early.AppendEnvelope(env)
		}
		for name, data := range map[string][]byte{
			packFile:       marshal(t, l.Pack(1, 0)),
			keyFile:        []byte(evidence.FormatFingerprint(evidence.Fingerprint(evidencetest.Public(early.Key))) + "\n"),
			checkpointFile: early.Checkpoint().Bytes(),
		} {
			if err := os.WriteFile(name, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	var stdout, stderr bytes.Buffer
	code := verifier.Command([]string{packFile, "--trusted-key", keyFile, "--checkpoint", checkpointFile, "--as-of", "2026-02-01T00:00:00Z"}, &stdout, &stderr)
	if code != verifier.ExitVerified {
		t.Fatalf("exit code %d\n%s%s", code, stdout.String(), stderr.String())
	}
	for _, want := range []string{
		"VERIFIED\n", "Verified closures in the range: 2", "REOPENED by the regression", "no independent observer",
		"Earlier checkpoint: entry 12", "as of 2026-02-01T00:00:00Z: 1", "closed on the statement of a person, not verified",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("the output lacks %q:\n%s", want, stdout.String())
		}
	}
}
