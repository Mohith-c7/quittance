package evidence

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
)

// State is the state of a case. The legal moves between states are in the rules package.
type State string

const (
	StateNew            State = "new"
	StateConfirmed      State = "confirmed"
	StateNotReproduced  State = "not_reproduced"
	StateUnverifiable   State = "unverifiable"
	StateRemediating    State = "remediating"
	StateVerifying      State = "verifying"
	StateClosedVerified State = "closed_verified"
	StateClosedAttested State = "closed_attested"
	StateRiskAccepted   State = "risk_accepted"
)

// States lists every state.
func States() []State {
	return []State{StateNew, StateConfirmed, StateNotReproduced, StateUnverifiable, StateRemediating,
		StateVerifying, StateClosedVerified, StateClosedAttested, StateRiskAccepted}
}

type CaseEventType string

const (
	CaseCreated             CaseEventType = "created"
	CaseFindingAdded        CaseEventType = "finding_added"
	CaseReproductionVerdict CaseEventType = "reproduction_verdict"
	CaseStateChanged        CaseEventType = "state_changed"
	CaseFixClaimed          CaseEventType = "fix_claimed"
	CaseVerificationRun     CaseEventType = "verification_run"
	CaseClosedVerified      CaseEventType = "closed_verified"
	CaseRecheckClean        CaseEventType = "recheck_clean"
	CaseRegression          CaseEventType = "regression"
	CaseRiskAccepted        CaseEventType = "risk_accepted"
	CaseRiskAcceptanceEnded CaseEventType = "risk_acceptance_ended"
	CaseClosureAttested     CaseEventType = "closure_attested"
	CaseRecurrence          CaseEventType = "recurrence"
	CaseOwnerAssigned       CaseEventType = "owner_assigned"
	CaseWatchSuspended      CaseEventType = "watch_suspended"
	CaseWatchResumed        CaseEventType = "watch_resumed"
)

// Reasons with a fixed meaning.
const (
	ReasonExpired             = "expired"
	ReasonRevoked             = "revoked"
	ReasonVerificationStalled = "verification_stalled"
)

type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
	SeverityInfo     Severity = "info"
)

// Severities lists every severity in ascending order.
func Severities() []Severity {
	return []Severity{SeverityInfo, SeverityLow, SeverityMedium, SeverityHigh, SeverityCritical}
}

// caseEventMembers lists, for each event, the members it carries besides the common ones. A member that
// belongs to another event is rejected: a reader could take it for something the verifier has checked.
var caseEventMembers = map[CaseEventType][]string{
	CaseCreated:             {"to", "source", "severity"}, // and recipe and params when mapped
	CaseFindingAdded:        {"source"},
	CaseReproductionVerdict: {"from", "to", "verdict"},
	CaseStateChanged:        {"from", "to", "reason"},
	CaseFixClaimed:          {"from", "to", "policySnapshot"},
	CaseVerificationRun:     {"verdict", "cleanStreak"},
	CaseClosedVerified:      {"from", "to", "closure", "nextRecheckDueAt"},
	CaseRecheckClean:        {"verdict", "nextRecheckDueAt"},
	CaseRegression:          {"from", "to", "verdict"},
	CaseRiskAccepted:        {"from", "to", "justification", "expiresAt"},
	CaseRiskAcceptanceEnded: {"from", "to", "reason"},
	CaseClosureAttested:     {"from", "to", "justification"},
	CaseRecurrence:          {"from", "to"},
	CaseOwnerAssigned:       {"teamId"},
	CaseWatchSuspended:      {"reason"},
	CaseWatchResumed:        {"reason"},
}

// optionalCaseEventMembers lists, for each event, the members that it may carry or leave out.
var optionalCaseEventMembers = map[CaseEventType][]string{
	CaseFindingAdded: {"severity"}, // of the finding
}

// PolicySnapshot is the policy that governs one verification, recorded when the fix is claimed.
type PolicySnapshot struct {
	M                  int   `json:"m"`
	N                  int   `json:"n"`
	K                  int   `json:"k"`
	MinIntervalSeconds int64 `json:"minIntervalSeconds"`
	WindowSeconds      int64 `json:"windowSeconds"`
}

// Quorum returns the part that decides verdicts.
func (p PolicySnapshot) Quorum() QuorumPolicy { return QuorumPolicy{M: p.M, N: p.N} }

// Closure returns the part that decides closures.
func (p PolicySnapshot) Closure() ClosurePolicy {
	return ClosurePolicy{M: p.M, N: p.N, K: p.K, MinIntervalSeconds: p.MinIntervalSeconds}
}

// Validate applies the rules that hold for every policy.
func (p PolicySnapshot) Validate() error {
	return firstError(
		p.Closure().Validate(),
		require(p.WindowSeconds >= 1, "windowSeconds must be positive"),
	)
}

// ClosurePolicy is the policy a closure was decided under.
type ClosurePolicy struct {
	M                  int   `json:"m"`
	N                  int   `json:"n"`
	K                  int   `json:"k"`
	MinIntervalSeconds int64 `json:"minIntervalSeconds"`
}

// Validate applies the rules that hold for every policy.
func (p ClosurePolicy) Validate() error {
	return firstError(
		QuorumPolicy{M: p.M, N: p.N}.Validate(),
		require(p.K >= 1, "k must be at least 1"),
		require(p.MinIntervalSeconds >= 0, "minIntervalSeconds is negative"),
	)
}

// EntryRef points to another entry of the same ledger.
type EntryRef struct {
	Seq uint64 `json:"seq"`
}

// Closure is the basis of a verified closure.
type Closure struct {
	Policy       ClosurePolicy `json:"policy"`
	ReproducedBy EntryRef      `json:"reproducedBy"`
	Runs         []EntryRef    `json:"runs"`
	FirstCleanAt Time          `json:"firstCleanAt"`
	LastCleanAt  Time          `json:"lastCleanAt"`
}

func (c *Closure) validate() error {
	return firstError(
		c.Policy.Validate(),
		require(c.ReproducedBy.Seq >= 1, "closure.reproducedBy.seq must be at least 1"),
		require(len(c.Runs) > 0, "closure.runs is empty"),
		set("closure.firstCleanAt", c.FirstCleanAt),
		set("closure.lastCleanAt", c.LastCleanAt),
	)
}

// Team is the team a case is assigned to. Assigned to nobody is a statement of its own, so it differs from
// the zero value, which means that the event says nothing about teams.
type Team struct {
	Stated bool
	ID     ID // zero when the case is assigned to nobody
}

func (t Team) IsZero() bool { return !t.Stated }

func (t Team) MarshalJSON() ([]byte, error) {
	if t.ID.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(t.ID)
}

func (t *Team) UnmarshalJSON(b []byte) error {
	*t = Team{Stated: true}
	if string(b) == "null" {
		return nil
	}
	return json.Unmarshal(b, &t.ID)
}

// CaseEvent records one step in the life of a case. Which optional members are present depends on Event.
type CaseEvent struct {
	// Hostname is the subject of the Statement.
	Hostname string `json:"-"`
	EntryHeader
	CaseID           ID              `json:"caseId"`
	Fingerprint      Digest          `json:"fingerprint"`
	Event            CaseEventType   `json:"event"`
	From             State           `json:"from,omitzero"`
	To               State           `json:"to,omitzero"`
	Source           string          `json:"source,omitzero"`
	Recipe           *Recipe         `json:"recipe,omitzero"`
	Params           jsontext.Value  `json:"params,omitzero"`
	Severity         Severity        `json:"severity,omitzero"`
	Verdict          *Verdict        `json:"verdict,omitzero"`
	Reason           string          `json:"reason,omitzero"`
	PolicySnapshot   *PolicySnapshot `json:"policySnapshot,omitzero"`
	CleanStreak      *int            `json:"cleanStreak,omitzero"`
	Closure          *Closure        `json:"closure,omitzero"`
	NextRecheckDueAt Time            `json:"nextRecheckDueAt,omitzero"`
	Justification    string          `json:"justification,omitzero"`
	ExpiresAt        Time            `json:"expiresAt,omitzero"`
	TeamID           Team            `json:"teamId,omitzero"`
}

func (*CaseEvent) PredicateType() string { return TypeCaseEvent }
func (e *CaseEvent) Subject() Subject    { return nameSubject(e.Hostname) }

func (e *CaseEvent) Validate() error {
	if err := firstError(
		CheckHostname(e.Hostname),
		e.validate(),
		set("caseId", e.CaseID),
		set("fingerprint", e.Fingerprint),
	); err != nil {
		return err
	}
	allowed, known := caseEventMembers[e.Event]
	if !known {
		return fmt.Errorf("event has the unknown value %q", string(e.Event))
	}
	for _, s := range []State{e.From, e.To} {
		if s != "" && !slices.Contains(States(), s) {
			return fmt.Errorf("from or to has the unknown value %q", string(s))
		}
	}
	if e.Event == CaseCreated && e.To == StateNew {
		allowed = append(slices.Clone(allowed), "recipe", "params")
	}
	for _, m := range []struct {
		name    string
		present bool
	}{
		{"from", e.From != ""}, {"to", e.To != ""}, {"source", e.Source != ""},
		{"recipe", e.Recipe != nil}, {"params", len(e.Params) > 0}, {"severity", e.Severity != ""},
		{"verdict", e.Verdict != nil}, {"reason", e.Reason != ""}, {"policySnapshot", e.PolicySnapshot != nil},
		{"cleanStreak", e.CleanStreak != nil}, {"closure", e.Closure != nil},
		{"nextRecheckDueAt", !e.NextRecheckDueAt.IsZero()}, {"justification", e.Justification != ""},
		{"expiresAt", !e.ExpiresAt.IsZero()}, {"teamId", !e.TeamID.IsZero()},
	} {
		if slices.Contains(optionalCaseEventMembers[e.Event], m.name) {
			continue
		}
		if want := slices.Contains(allowed, m.name); want && !m.present {
			return fmt.Errorf("event %s needs the member %s", e.Event, m.name)
		} else if !want && m.present {
			return fmt.Errorf("event %s must not have the member %s", e.Event, m.name)
		}
	}
	return e.validateMembers()
}

func (e *CaseEvent) validateMembers() error {
	if err := firstError(
		optionalText("source", e.Source, maxText),
		optionalText("reason", e.Reason, maxText),
		optionalText("justification", e.Justification, maxJustification),
	); err != nil {
		return err
	}
	if e.Severity != "" {
		if err := enum("severity", e.Severity, Severities()...); err != nil {
			return err
		}
	}
	if e.Event == CaseRiskAcceptanceEnded {
		if err := enum("reason", e.Reason, ReasonExpired, ReasonRevoked); err != nil {
			return err
		}
	}
	if e.Recipe != nil {
		if err := firstError(e.Recipe.validate(), object("params", e.Params)); err != nil {
			return err
		}
	}
	if e.Verdict != nil {
		if err := e.Verdict.validate(); err != nil {
			return err
		}
	}
	if e.PolicySnapshot != nil {
		if err := e.PolicySnapshot.Validate(); err != nil {
			return fmt.Errorf("policySnapshot: %w", err)
		}
	}
	if e.CleanStreak != nil && *e.CleanStreak < 0 {
		return fmt.Errorf("cleanStreak is negative")
	}
	if e.Closure != nil {
		return e.Closure.validate()
	}
	return nil
}
