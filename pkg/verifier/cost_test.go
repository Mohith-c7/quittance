package verifier_test

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// largePart is about the size in bytes of the large part of the packs below.
const largePart = 600_000

// largeParams is a JSON object of about 640 KB that is slow to bring into canonical form.
func largeParams() string {
	var b strings.Builder
	b.WriteString(`{"port":1`)
	for i := range 40 {
		fmt.Fprintf(&b, `,"x%d":[0.1%s]`, i, strings.Repeat(",0.1", 4000))
	}
	return b.String() + "}"
}

// strangers signs a statement of about 600 KB with as many keys as an envelope can have, none of them known.
func strangers(tb testing.TB, statement []byte) []byte {
	tb.Helper()
	var keys []keyT
	for i := range 16 {
		keys = append(keys, evidencetest.Key(fmt.Sprint("stranger ", i)))
	}
	payload := append([]byte(`{"x":"`+strings.Repeat("A", largePart)+`",`), statement[1:]...)
	env, err := evidence.SignEnvelope(evidence.PayloadType, payload, keys...)
	if err != nil {
		tb.Fatal(err)
	}
	return env.Bytes()
}

// largePacks are packs of a few MiB in which n small entries all have to do with one large part. If the large part
// is worked through again for each of them, the time grows with n times its size. rule is the expected failure.
var largePacks = map[string]struct {
	rule  verifier.Rule
	build func(tb testing.TB, l *evidencetest.Ledger, n int) *evidence.Pack
}{
	"reproductions that share an observation": {verifier.RuleObservationReused, func(_ testing.TB, l *evidencetest.Ledger, n int) *evidence.Pack {
		c := l.NewCase(evidencetest.PortCheck("db.example.com", largeParams()))
		verdict, _ := l.Run(evidence.PurposeReproduce, *c.Check, I)
		for range n {
			c.Append(&evidence.CaseEvent{Event: evidence.CaseReproductionVerdict, From: evidence.StateNew, To: evidence.StateNew, Verdict: verdict})
		}
		return l.Pack(1, 0)
	}},
	"ownership proofs that share an observation": {verifier.RuleObservationReused, func(_ testing.TB, l *evidencetest.Ledger, n int) *evidence.Pack {
		challenge := strings.Repeat("x", largePart)
		// Nothing but the reuse is wrong when all of it happens at one moment.
		l.OnObservation = func(o *evidence.Observation, key keyT) keyT {
			o.StartedAt = evidence.At(l.Now.Add(5 * time.Second))
			o.FinishedAt = o.StartedAt
			return key
		}
		verdict, _ := l.Run(evidence.PurposeOwnership, rules.Check{
			Recipe: evidence.Recipe{ID: evidence.OwnershipRecipe, Version: 1}, Target: "example.com",
			Params: jsontext.Value(`{"domain":"example.com","expected":"` + challenge + `"}`),
		}, C, C, C)
		at := l.Now
		for range n {
			l.Now = at
			l.Append(&evidence.OwnershipProof{
				Event: evidence.OwnershipFailed, Domain: "example.com", Method: "dns_txt",
				ChallengeDigest: evidence.DigestOf([]byte(challenge)), Verdict: verdict,
			})
		}
		return l.Pack(1, 0)
	}},
	"a case with large parameters": {"", func(_ testing.TB, l *evidencetest.Ledger, n int) *evidence.Pack {
		zeros := strings.Repeat("0", 4000)
		c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"x":[1.`+zeros+strings.Repeat(",1."+zeros, 150)+`]}`))
		c.Check.Params = jsontext.Value(`{"x":[1` + strings.Repeat(",1", 150) + `]}`)
		for range n {
			c.Reproduce(I)
		}
		return l.Pack(1, 0)
	}},
	"many ledger keys and a checkpoint signed by none": {verifier.RuleCheckpoint, func(tb testing.TB, l *evidencetest.Ledger, n int) *evidence.Pack {
		for range n {
			l.Rotate()
		}
		p := l.Pack(1, 0)
		p.Checkpoint = strangers(tb, l.Checkpoint().Payload())
		return p
	}},
	"many vantage points and a checkpoint signed by none": {verifier.RuleCheckpoint, func(tb testing.TB, l *evidencetest.Ledger, n int) *evidence.Pack {
		for i := range n {
			l.Enrol(fmt.Sprint("extra ", i), evidence.Operator)
		}
		p := l.Pack(1, 0)
		p.Checkpoint = strangers(tb, l.Checkpoint().Payload())
		return p
	}},
	"many vantage keys and an observation signed by none": {verifier.RuleSignature, func(tb testing.TB, l *evidencetest.Ledger, n int) *evidence.Pack {
		v := l.Vantages[0]
		for i := range n {
			l.Revoke(v)
			v.Key = evidencetest.Key(fmt.Sprint("extra ", i))
			l.Append(&evidence.KeyEvent{Event: evidence.KeyVantageEnrolled, Key: evidence.VantageKey(evidencetest.Public(v.Key), v.ID, v.Class)})
		}
		c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":1}`))
		onCase(l, evidence.CaseReproductionVerdict, func(e *evidence.CaseEvent) {
			ref := &e.Verdict.Observations[0]
			env, err := evidence.ParseEnvelope(l.Observations[ref.EnvelopeDigest])
			if err != nil {
				tb.Fatal(err)
			}
			raw := strangers(tb, env.Payload())
			ref.EnvelopeDigest = evidence.DigestOf(raw)
			l.Observations[ref.EnvelopeDigest] = raw
		})
		c.Reproduce(I)
		return l.Pack(1, 0)
	}},
}

// checkLargePack verifies a pack of largePacks and requires that nothing but the intended rule is broken.
func checkLargePack(tb testing.TB, name string, n int, data []byte, opts verifier.Options) {
	tb.Helper()
	_, err := verifier.Verify(data, opts)
	want, rule := largePacks[name].rule, verifier.Rule("")
	var f *verifier.Failure
	if errors.As(err, &f) {
		rule = f.Rule
	}
	if rule != want {
		tb.Fatalf("n = %d: error = %v, want rule %q", n, err, want)
	}
}

// A small pack must not keep the verifier busy for minutes. The time is measured by BenchmarkVerifyLargeParts. This
// test looks at the memory that is allocated, which does not depend on how busy the machine is: working through
// a large part again needs a new copy of it. Go counts allocations for the process as a whole, so each kind of pack is
// measured in a process of its own. That way they, and the other tests, can run at the same time.
func TestLargePartsAreNotWorkedThroughForEveryEntry(t *testing.T) {
	const few, many = 40, 240
	if name := os.Getenv(measuredPack); name != "" {
		fmt.Printf("%s%d\n", measuredPack, (allocatedFor(t, name, many)-allocatedFor(t, name, few))/(many-few))
		return
	}
	t.Parallel()
	for name := range largePacks {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestLargePartsAreNotWorkedThroughForEveryEntry$")
			cmd.Env = append(os.Environ(), measuredPack+"="+name)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			_, measured, _ := strings.Cut(string(out), measuredPack)
			line, _, _ := strings.Cut(measured, "\n")
			perEntry, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
			if err != nil {
				t.Fatalf("no measurement: %v\n%s", err, out)
			}
			t.Logf("%d bytes for each further entry", perEntry)
			if perEntry > largePart/4 {
				t.Errorf("each further entry makes the verifier allocate %d bytes; the large part has about %d", perEntry, largePart)
			}
		})
	}
}

// measuredPack is the environment variable that names the pack to measure, and what the measurement is printed after.
const measuredPack = "QUITTANCE_TEST_MEASURED_PACK"

// allocatedFor returns how many bytes this process allocates while it verifies a pack of largePacks.
func allocatedFor(t *testing.T, name string, n int) int64 {
	t.Helper()
	l := evidencetest.NewReady(t, "large")
	data, opts := marshal(t, largePacks[name].build(t, l, n)), trust(l)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	checkLargePack(t, name, n, data, opts)
	runtime.ReadMemStats(&after)
	return int64(after.TotalAlloc - before.TotalAlloc)
}

// BenchmarkVerifyLargeParts measures small hostile packs:
//
//	go test ./pkg/verifier -run '^$' -bench VerifyLargeParts -benchtime 1x
func BenchmarkVerifyLargeParts(b *testing.B) {
	for _, name := range slices.Sorted(maps.Keys(largePacks)) {
		for _, n := range []int{300, 600, 1200} {
			b.Run(fmt.Sprintf("%s/%d", name, n), func(b *testing.B) {
				l := evidencetest.NewReady(b, "large")
				data, err := largePacks[name].build(b, l, n).Marshal()
				if err != nil {
					b.Fatal(err)
				}
				key := l.Fingerprint()
				for b.Loop() {
					checkLargePack(b, name, n, data, verifier.Options{TrustedKey: &key})
				}
				b.ReportMetric(float64(len(data))/(1<<20), "MiB")
			})
		}
	}
}
