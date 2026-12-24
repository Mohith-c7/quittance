package rules

import (
	"slices"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Transition is a legal move of a case and the ledger event that records it. The event is part of the rule:
// a closure recorded as a plain state change would escape the closure rule.
type Transition struct {
	Event    evidence.CaseEventType
	From, To evidence.State // From is empty for the first event of a case
}

// transitions is the state machine of ARCHITECTURE.md, section 4.
var transitions = map[Transition]bool{
	{evidence.CaseCreated, "", evidence.StateNew}:          true,
	{evidence.CaseCreated, "", evidence.StateUnverifiable}: true,

	{evidence.CaseReproductionVerdict, evidence.StateNew, evidence.StateConfirmed}:     true,
	{evidence.CaseReproductionVerdict, evidence.StateNew, evidence.StateNotReproduced}: true,
	{evidence.CaseReproductionVerdict, evidence.StateNew, evidence.StateNew}:           true, // inconclusive
	{evidence.CaseStateChanged, evidence.StateNew, evidence.StateUnverifiable}:         true, // see CheckRecipe
	{evidence.CaseStateChanged, evidence.StateNotReproduced, evidence.StateNew}:        true, // new finding

	{evidence.CaseStateChanged, evidence.StateConfirmed, evidence.StateRemediating}: true,
	{evidence.CaseStateChanged, evidence.StateRemediating, evidence.StateConfirmed}: true,
	{evidence.CaseFixClaimed, evidence.StateConfirmed, evidence.StateVerifying}:     true,
	{evidence.CaseFixClaimed, evidence.StateRemediating, evidence.StateVerifying}:   true,

	{evidence.CaseClosedVerified, evidence.StateVerifying, evidence.StateClosedVerified}: true,
	{evidence.CaseStateChanged, evidence.StateVerifying, evidence.StateConfirmed}:        true, // exposed or stalled
	{evidence.CaseRegression, evidence.StateClosedVerified, evidence.StateConfirmed}:     true,

	{evidence.CaseClosureAttested, evidence.StateUnverifiable, evidence.StateClosedAttested}: true,
	{evidence.CaseClosureAttested, evidence.StateNew, evidence.StateClosedAttested}:          true, // see CheckAttestation
	{evidence.CaseRecurrence, evidence.StateClosedAttested, evidence.StateUnverifiable}:      true, // see CheckRecurrence
	{evidence.CaseRecurrence, evidence.StateClosedAttested, evidence.StateNew}:               true,

	{evidence.CaseRiskAccepted, evidence.StateConfirmed, evidence.StateRiskAccepted}:    true,
	{evidence.CaseRiskAccepted, evidence.StateRemediating, evidence.StateRiskAccepted}:  true,
	{evidence.CaseRiskAccepted, evidence.StateUnverifiable, evidence.StateRiskAccepted}: true,
	{evidence.CaseRiskAcceptanceEnded, evidence.StateRiskAccepted, evidence.StateNew}:   true,
}

// CheckTransition returns a *Violation unless the event may move a case from one state to the other.
func CheckTransition(event evidence.CaseEventType, from, to evidence.State) error {
	if transitions[Transition{event, from, to}] {
		return nil
	}
	return violation(IllegalTransition, "event %s cannot move a case from %q to %q", event, from, to)
}

// CheckRecipe returns a *Violation if an event moves a case that has a recipe into or out of unverifiable. That state says
// that Quittance cannot check the case. Whether a case has a recipe is decided when it is created and never changes.
// CheckWithoutRecipe is the counterpart for the other cases.
func CheckRecipe(hasRecipe bool, from, to evidence.State) error {
	if hasRecipe && (from == evidence.StateUnverifiable || to == evidence.StateUnverifiable) {
		return violation(IllegalTransition, "the case has a recipe, so it cannot be %q", evidence.StateUnverifiable)
	}
	return nil
}

// statesAfterRuns are the states that a case can reach only through a run.
var statesAfterRuns = []evidence.State{evidence.StateConfirmed, evidence.StateNotReproduced, evidence.StateRemediating,
	evidence.StateVerifying, evidence.StateClosedVerified}

// CheckWithoutRecipe returns a *Violation unless the event is possible for a case that was created without a recipe.
// Nothing says what a run of such a case would have to check, so it has none and can never be verified. The other
// conditions follow from that. They matter to a verifier that does not see every entry of the case.
func CheckWithoutRecipe(event evidence.CaseEventType, from, to evidence.State) error {
	switch event {
	case evidence.CaseReproductionVerdict, evidence.CaseVerificationRun, evidence.CaseRecheckClean, evidence.CaseRegression:
		return violation(RunWithoutRecipe, "the case was created without a recipe, so it cannot have a run, but this %s records one", event)
	}
	for _, state := range []evidence.State{from, to} {
		if slices.Contains(statesAfterRuns, state) {
			return violation(IllegalTransition, "the case was created without a recipe, so it has no runs, and only a run leads to %q", state)
		}
	}
	// An attestation from new rests on runs, and a recurrence to new follows only such an attestation.
	if event == evidence.CaseClosureAttested && from == evidence.StateNew || event == evidence.CaseRecurrence && to == evidence.StateNew {
		return violation(IllegalTransition, "the case was created without a recipe, so its closure can be attested only from %q",
			evidence.StateUnverifiable)
	}
	return nil
}

// StateAfterReproduction returns where a reproduction verdict moves a new case.
func StateAfterReproduction(verdict evidence.Outcome) evidence.State {
	switch verdict {
	case evidence.Exposed:
		return evidence.StateConfirmed
	case evidence.NotExposed:
		return evidence.StateNotReproduced
	default:
		return evidence.StateNew
	}
}

// CheckAttestation returns a *Violation unless a person may attest the closure of a case in the state from.
// reproductions are the verdicts of the reproduction runs since the case last became new. An attestation must not
// stand in for a check that was not tried, or contradict one that decided. The server also requires that the retries
// are exhausted, which the ledger does not show.
func CheckAttestation(from evidence.State, reproductions []evidence.Outcome) error {
	if from != evidence.StateNew {
		return nil // CheckTransition says which other states are possible.
	}
	if len(reproductions) == 0 {
		return violation(AttestationUnsupported, "the case is new and no reproduction run was recorded since it last became so")
	}
	for _, verdict := range reproductions {
		if verdict != evidence.Inconclusive {
			return violation(AttestationUnsupported, "a reproduction run since the case last became new had the verdict %s", verdict)
		}
	}
	return nil
}

// CheckRecurrence returns a *Violation unless a case whose closure was attested in the state attestedFrom returns to
// the state to: the one it was attested in.
func CheckRecurrence(attestedFrom, to evidence.State) error {
	if to != attestedFrom {
		return violation(IllegalTransition, "the closure was attested when the case was %q, so a recurrence returns it there, not to %q", attestedFrom, to)
	}
	return nil
}

// HighestSeverity returns the higher of two severities. An empty one, which stands for none stated, is below all others.
func HighestSeverity(a, b evidence.Severity) evidence.Severity {
	if slices.Index(evidence.Severities(), b) > slices.Index(evidence.Severities(), a) {
		return b
	}
	return a
}

// RequiredState returns the state a case must be in for an event that does not change the state, or false
// when the event is possible in every state.
func RequiredState(event evidence.CaseEventType) (evidence.State, bool) {
	switch event {
	case evidence.CaseVerificationRun:
		return evidence.StateVerifying, true
	case evidence.CaseRecheckClean:
		return evidence.StateClosedVerified, true
	default:
		return "", false
	}
}

// actionSteps lists the events that may follow each event of an action. Nothing follows a final event, and
// nothing is executed that was not approved.
var actionSteps = map[evidence.ActionEventType][]evidence.ActionEventType{
	"":                       {evidence.ActionProposed},
	evidence.ActionProposed:  {evidence.ActionApproved, evidence.ActionRejected, evidence.ActionExpired, evidence.ActionVoided},
	evidence.ActionApproved:  {evidence.ActionExecuting, evidence.ActionExpired, evidence.ActionVoided},
	evidence.ActionExecuting: {evidence.ActionSucceeded, evidence.ActionFailed},
}

// CheckActionStep returns a *Violation unless next may follow last in the life of an action. last is empty
// when the action has no event yet.
func CheckActionStep(last, next evidence.ActionEventType) error {
	switch {
	case slices.Contains(actionSteps[last], next):
		return nil
	case last == "":
		return violation(IllegalActionStep, "an action cannot start with the event %s", next)
	default:
		return violation(IllegalActionStep, "event %s cannot follow event %s", next, last)
	}
}
