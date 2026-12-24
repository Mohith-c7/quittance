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

// Repeats reports whether a finding tells the ledger nothing new about its case: the source and a severity that is at least as
// high have been recorded, and it neither moves the case nor asks for a check that is not already wanted.
func Repeats(f Facts, sources []string, source string, severity evidence.Severity) bool {
	if !slices.Contains(sources, source) || rules.HighestSeverity(f.Severity, severity) != f.Severity {
		return false
	}
	switch f.State {
	case evidence.StateNotReproduced, evidence.StateClosedAttested:
		return false
	case evidence.StateClosedVerified:
		at := f.Watch.FindingAt
		return !at.IsZero() && (f.Last == nil || at.After(f.Last.CreatedAt)) // Nobody has looked since the last finding.
	}
	return true
}

// opens reports whether a finding makes a closed case an open one.
func opens(f Facts) (bool, error) {
	if slices.Contains(openStates, f.State) {
		return false, nil
	}
	effect, err := Attach(f.State, f.attestedFrom())
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(effect.Steps, func(s Step) bool { return slices.Contains(openStates, s.To) }), nil
}

// attestedFrom is the state in which the closure of the case was attested, if it was. It follows from the recipe:
// evidence-spec.md, section 4.6, leaves one state for each.
func (f Facts) attestedFrom() evidence.State {
	if f.Check != nil {
		return evidence.StateNew
	}
	return evidence.StateUnverifiable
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

// Opened returns the change of the first finding of a case.
func Opened(m Mapping, hostname, source string, severity evidence.Severity, next Entry) (Change, error) {
	effect, err := Open(m)
	if err != nil {
		return Change{}, err
	}
	created := &evidence.CaseEvent{Event: evidence.CaseCreated, To: effect.Steps[0].To, Source: source, Severity: severity}
	change := Change{After: Facts{Severity: severity, Created: next}}
	if m.Verifiable() {
		created.Recipe, created.Params = &m.Recipe, m.Params
		check := rules.Check{Recipe: m.Recipe, Params: m.Params, Target: hostname}.Prepared()
		change.After.Check = &check
	}
	if _, err := change.append(next, created); err != nil {
		return Change{}, err
	}
	return change, nil
}

// Found returns the change of a further finding, by the rules of Attach. The run that Attach asks for follows from the
// facts afterwards: Next plans it at once.
func Found(f Facts, c Conditions, source string, severity evidence.Severity, next Entry) (Change, error) {
	effect, err := Attach(f.State, f.attestedFrom())
	if err != nil {
		return Change{}, err
	}
	change := Change{After: f}
	after := &change.After
	for _, s := range effect.Steps {
		e := &evidence.CaseEvent{Event: s.Event, To: s.To, Reason: s.Reason}
		if s.Event == evidence.CaseFindingAdded {
			e.Source, e.Severity = source, severity
		}
		if _, err := change.append(next, e); err != nil {
			return Change{}, err
		}
	}
	after.Severity = rules.HighestSeverity(f.Severity, severity)
	if after.Severity != f.Severity && hasDueDate(after.State) {
		// A higher severity leaves less time, counted from the same confirmation. It never gives more: the policy may
		// have changed since, and a case keeps the due date that it has.
		due := dueAt(f.ConfirmedAt, after.Severity, c.Policy.SLADays)
		if after.DueAt.IsZero() || due.Before(after.DueAt) {
			after.DueAt = due
		}
	}
	if after.State == evidence.StateClosedVerified {
		watch := *after.Watch
		watch.FindingAt = next.At
		after.Watch, after.Undecided = &watch, 0
	}
	return change, nil
}
