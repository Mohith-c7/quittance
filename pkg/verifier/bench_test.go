package verifier_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// packShapes build valid ledgers of at least n entries: one as an honest server writes it, and ones that a hostile
// holder of the ledger key would choose to keep the verifier busy. They return the first entry of the range to verify.
var packShapes = map[string]func(l *evidencetest.Ledger, n int) uint64{
	"closures": func(l *evidencetest.Ledger, n int) uint64 {
		for i := 0; len(l.Entries) < n; i++ {
			c := l.NewCase(evidencetest.PortCheck(fmt.Sprintf("h%d.example.com", i), `{"port":5432}`))
			c.Reproduce(E, E, E)
			c.ClaimFix()
			c.VerifyClean(3)
			c.Close()
		}
		return 1
	},
	// Half of the entries replace the key of one vantage point; the others each refer to one of its observations.
	"keys of one vantage point": func(l *evidencetest.Ledger, n int) uint64 {
		v := l.Vantages[0]
		for i := range n / 4 {
			l.Revoke(v)
			v.Key = evidencetest.Key(fmt.Sprint("extra ", i))
			l.Append(&evidence.KeyEvent{Event: evidence.KeyVantageEnrolled, Key: evidence.VantageKey(evidencetest.Public(v.Key), v.ID, v.Class)})
		}
		c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
		for len(l.Entries) < n {
			c.Reproduce(I)
		}
		return 1
	},
	// Half of the entries enrol another vantage point.
	"vantage points": func(l *evidencetest.Ledger, n int) uint64 {
		for i := range n / 2 {
			l.Enrol(fmt.Sprint("extra ", i), evidence.Operator)
		}
		c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
		for len(l.Entries) < n {
			c.Reproduce(I)
		}
		return 1
	},
	// Half of the entries set another policy, and every run was made under the first.
	"policies": func(l *evidencetest.Ledger, n int) uint64 {
		first := l.Policy
		for i := range n / 2 {
			p := first
			p.QuorumM, p.QuorumN = i+3, i+3
			l.SetPolicy(p)
		}
		l.Policy = first
		c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
		for len(l.Entries) < n {
			c.Reproduce(I)
		}
		return 1
	},
	// An undisclosed entry before every run of one long verification.
	"withheld entries": func(l *evidencetest.Ledger, n int) uint64 {
		c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`))
		c.Reproduce(E, E)
		c.ClaimFix()
		for len(l.Entries) < n-1 {
			l.NewUnverifiableCase("other.example.com")
			c.Verify(C, C)
		}
		return c.Close()
	},
}

// BenchmarkVerify measures how verification time grows with the size of a pack:
//
//	go test ./pkg/verifier -run '^$' -bench 'Verify$' -benchtime 1x
func BenchmarkVerify(b *testing.B) {
	for _, name := range []string{"closures", "keys of one vantage point", "vantage points", "policies", "withheld entries"} {
		for _, n := range []int{1250, 2500, 5000} {
			b.Run(fmt.Sprintf("%s/%d", name, n), func(b *testing.B) {
				l := evidencetest.NewReady(b, "bench")
				pack := l.Pack(packShapes[name](l, n), 0)
				data, err := pack.Marshal()
				if err != nil {
					b.Fatal(err)
				}
				key := l.Fingerprint()
				for b.Loop() {
					if _, err := verifier.Verify(data, verifier.Options{TrustedKey: &key}); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(len(l.Entries)), "entries")
				b.ReportMetric(float64(len(pack.Observations)), "observations")
				b.ReportMetric(float64(len(data))/(1<<20), "MiB")
			})
		}
	}
}

// The holder of the ledger key can replace the key of a vantage point as often as he likes. That must not multiply
// the signature checks of every observation: such a pack takes about as long as one with as many keys that belong to
// different vantage points. The limit is far from both sides, because the machine may be busy: 1 is expected, and
// trying every key on every observation gives several dozen.
func TestManyVantageKeysDoNotSlowVerificationDown(t *testing.T) {
	t.Parallel()
	shapes := []string{"vantage points", "keys of one vantage point"}
	data, opts, fastest := make([][]byte, 2), make([]verifier.Options, 2), make([]time.Duration, 2)
	inParallel(t, "build", len(shapes), func(t *testing.T, i int) {
		l := evidencetest.NewReady(t, "slow")
		data[i], opts[i] = marshal(t, l.Pack(packShapes[shapes[i]](l, 1250), 0)), trust(l)
	})
	if t.Failed() {
		return
	}
	// The two take turns, so that whatever else the machine does slows both down.
	for range 3 {
		for i := range shapes {
			start := time.Now()
			if _, err := verifier.Verify(data[i], opts[i]); err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); fastest[i] == 0 || d < fastest[i] {
				fastest[i] = d
			}
		}
	}
	ordinary, hostile := fastest[0], fastest[1]
	if hostile > 8*ordinary {
		t.Errorf("a pack with many keys for one vantage point took %s, one with many vantage points %s", hostile, ordinary)
	}
}
