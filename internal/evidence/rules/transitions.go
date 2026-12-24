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
	{evidence.CaseStateChanged, evidence.StateNew, evidence.StateUnverifiable}:         true, // no recipe
	{evidence.CaseStateChanged, evidence.StateNotReproduced, evidence.StateNew}:        true, // new finding

	{evidence.CaseStateChanged, evidence.StateConfirmed, evidence.StateRemediating}: true,
	{evidence.CaseStateChanged, evidence.StateRemediating, evidence.StateConfirmed}: true,
	{evidence.CaseFixClaimed, evidence.StateConfirmed, evidence.StateVerifying}:     true,
	{evidence.CaseFixClaimed, evidence.StateRemediating, evidence.StateVerifying}:   true,

	{evidence.CaseClosedVerified, evidence.StateVerifying, evidence.StateClosedVerified}: true,
	{evidence.CaseStateChanged, evidence.StateVerifying, evidence.StateConfirmed}:        true, // exposed or stalled
	{evidence.CaseRegression, evidence.StateClosedVerified, evidence.StateConfirmed}:     true,

	{evidence.CaseClosureAttested, evidence.StateUnverifiable, evidence.StateClosedAttested}: true,
	{evidence.CaseRecurrence, evidence.StateClosedAttested, evidence.StateUnverifiable}:      true,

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
