package verifier_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Most of the time of these tests goes into signatures and JSON, thousands of times over. They therefore build a ledger
// and its pack once, change copies of the pack, and use every processor.

// clone returns a copy of a pack whose lists can be changed. The envelopes are shared and must be replaced, not edited.
func clone(p *evidence.Pack) *evidence.Pack {
	c := *p
	c.Chain, c.Entries, c.Observations = slices.Clone(p.Chain), slices.Clone(p.Entries), slices.Clone(p.Observations)
	return &c
}

// inParallel calls f for every number below n, in a few subtests that run at the same time, and waits for them.
func inParallel(t *testing.T, name string, n int, f func(t *testing.T, i int)) {
	t.Helper()
	const parts = 12
	t.Run(name, func(t *testing.T) {
		for part := range min(parts, n) {
			t.Run(fmt.Sprint(part+1), func(t *testing.T) {
				t.Parallel()
				for i := part; i < n; i += parts {
					f(t, i)
				}
			})
		}
	})
}
