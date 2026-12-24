package cases

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

// ReasonNewFinding is the reason recorded when a finding returns a case that was not reproduced to new.
const ReasonNewFinding = "new_finding"

// Step is one ledger entry about a case. From and To are empty if the entry does not change the state.
type Step struct {
	Event    evidence.CaseEventType
	From, To evidence.State
	Reason   string
}

// Effect is what a finding does to its case: the entries to append, in order, and the run to start afterwards.
type Effect struct {
	Steps []Step
	Run   evidence.Purpose // empty if there is nothing to run
}

// Open returns the effect of a finding whose fingerprint no case has. The first finding of a case is part of the
// created entry.
func Open(m Mapping) (Effect, error) {
	if m.Verifiable() {
		return legal(Effect{[]Step{{Event: evidence.CaseCreated, To: evidence.StateNew}}, evidence.PurposeReproduce})
	}
	return legal(Effect{Steps: []Step{{Event: evidence.CaseCreated, To: evidence.StateUnverifiable}}})
}

// Attach returns the effect of a further finding on a case in the given state. A finding is a claim: it can ask for a
// new look, but it never confirms an exposure and never reopens a verified closure. Only an observation does.
// attestedFrom is the state in which the closure of a closed_attested case was attested; for other states it is not
// looked at.
func Attach(state, attestedFrom evidence.State) (Effect, error) {
	if !slices.Contains(evidence.States(), state) {
		return Effect{}, fmt.Errorf("cases: a finding cannot be added to a case in the unknown state %q", string(state))
	}
	effect := Effect{Steps: []Step{{Event: evidence.CaseFindingAdded}}}
	switch state {
	case evidence.StateNotReproduced:
		effect.Steps = append(effect.Steps, Step{evidence.CaseStateChanged, state, evidence.StateNew, ReasonNewFinding})
		effect.Run = evidence.PurposeReproduce
	case evidence.StateClosedAttested:
		// The case goes back to where it was attested. One that has a recipe is then checked again.
		if attestedFrom == "" {
			return Effect{}, errors.New("cases: the state in which the closure was attested is not given")
		}
		effect.Steps = append(effect.Steps, Step{Event: evidence.CaseRecurrence, From: state, To: attestedFrom})
		if attestedFrom == evidence.StateNew {
			effect.Run = evidence.PurposeReproduce
		}
	case evidence.StateClosedVerified:
		effect.Run = evidence.PurposeRegression
	}
	return legal(effect)
}

// legal checks an effect against the state machine that the offline verifier uses.
func legal(e Effect) (Effect, error) {
	for _, s := range e.Steps {
		if s.To == "" {
			continue
		}
		if err := rules.CheckTransition(s.Event, s.From, s.To); err != nil {
			return Effect{}, fmt.Errorf("cases: %w", err)
		}
	}
	return e, nil
}
