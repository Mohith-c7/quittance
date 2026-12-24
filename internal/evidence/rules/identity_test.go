package rules_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

// The envelope digest is not under any signature, so it must not make one run or observation look like two.
func TestClosureIdentifiesRunsBySignedContent(t *testing.T) {
	policy := evidence.PolicySnapshot{M: 2, N: 3, K: 2, WindowSeconds: 1}
	reproduced := run(5, -100, e, e, e)
	sameRun := []rules.Run{run(10, 0, c, c, c), run(11, 1, c, c, c)}
	sameRun[1].ID = sameRun[0].ID
	_, err := rules.EvaluateClosure(policy, reproduced, sameRun)
	wantViolation(t, err, rules.ClosureOverlap)
	sameJob := []rules.Run{run(10, 0, c, c, c), run(11, 1, c, c, c)}
	sameJob[1].Observations[2].JobID = sameJob[0].Observations[0].JobID
	_, err = rules.EvaluateClosure(policy, reproduced, sameJob)
	wantViolation(t, err, rules.ClosureOverlap)
}

func TestCheckObservedSince(t *testing.T) {
	r := rules.Run{Observations: []rules.Observation{{StartedAt: start.Add(time.Second)}, {StartedAt: start}}}
	if err := rules.CheckObservedSince(r, start); err != nil {
		t.Errorf("a start at the very time: %v", err)
	}
	if err := rules.CheckObservedSince(r, time.Time{}); err != nil {
		t.Errorf("no known bound: %v", err)
	}
	wantViolation(t, rules.CheckObservedSince(r, start.Add(time.Nanosecond)), rules.ObservationTime)
}

// Every pair of events that is not listed here must be refused.
func TestActionSteps(t *testing.T) {
	legal := map[evidence.ActionEventType][]evidence.ActionEventType{
		"":          {"proposed"},
		"proposed":  {"approved", "rejected", "expired", "voided"},
		"approved":  {"executing", "expired", "voided"},
		"executing": {"succeeded", "failed"},
	}
	events := []evidence.ActionEventType{"", "proposed", "approved", "rejected", "expired", "voided", "executing", "succeeded", "failed"}
	for _, last := range events {
		for _, next := range events {
			err := rules.CheckActionStep(last, next)
			if slices.Contains(legal[last], next) {
				if err != nil {
					t.Errorf("%q then %q: %v", last, next, err)
				}
				continue
			}
			wantViolation(t, err, rules.IllegalActionStep)
		}
	}
}
