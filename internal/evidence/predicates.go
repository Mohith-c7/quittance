package evidence

import (
	"crypto/ed25519"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxText          = 500
	maxJustification = 2000

	// MaxProofValiditySeconds is 90 days, the longest an ownership proof may be valid.
	MaxProofValiditySeconds = 90 * 24 * 60 * 60

	// OwnershipRecipe is the only recipe that can prove control of a domain.
	OwnershipRecipe = "ownership.dns_txt"
)

// Outcome is the result of one observation, and of a quorum over several.
type Outcome string

const (
	Exposed      Outcome = "exposed"
	NotExposed   Outcome = "not_exposed"
	Inconclusive Outcome = "inconclusive"
)

// OperatorClass says who runs a vantage point.
type OperatorClass string

const (
	BuiltIn  OperatorClass = "built_in"
	Operator OperatorClass = "operator"
)

// Netguard says whether the address-range checks were in force when an observation was made.
type Netguard string

const (
	NetguardEnforced Netguard = "enforced"
	NetguardRelaxed  Netguard = "relaxed"
)

func enum[T ~string](member string, value T, allowed ...T) error {
	if slices.Contains(allowed, value) {
		return nil
	}
	return fmt.Errorf("%s has the unknown value %q", member, string(value))
}

func text(member, value string, limit int) error {
	if value == "" {
		return fmt.Errorf("%s is empty", member)
	}
	return optionalText(member, value, limit)
}

func optionalText(member, value string, limit int) error {
	if utf8.RuneCountInString(value) > limit {
		return fmt.Errorf("%s is longer than %d characters", member, limit)
	}
	return nil
}

func families(member string, values []string) error {
	for i, f := range values {
		if (f != "ipv4" && f != "ipv6") || slices.Contains(values[:i], f) {
			return fmt.Errorf("%s must list ipv4 and ipv6 at most once each", member)
		}
	}
	return nil
}

func set(member string, v interface{ IsZero() bool }) error {
	if v.IsZero() {
		return fmt.Errorf("%s is not set", member)
	}
	return nil
}

func object(member string, v jsontext.Value) error {
	return require(v.Kind() == jsontext.KindBeginObject, member+" must be a JSON object")
}

// CheckHostname accepts a name in the only form evidence uses: A-labels, lowercase, no trailing dot.
func CheckHostname(name string) error {
	if name == "" || len(name) > 253 {
		return fmt.Errorf("%q is not a hostname: it must have 1 to 253 characters", name)
	}
	for label := range strings.SplitSeq(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' ||
			strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			return fmt.Errorf("%q is not a hostname in lowercase A-label form", name)
		}
	}
	return nil
}

// Recipe names one version of a check.
type Recipe struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

func (r Recipe) validate() error {
	return firstError(
		require(r.ID != "" && len(r.ID) <= 64 && strings.Trim(r.ID, "abcdefghijklmnopqrstuvwxyz0123456789_.") == "",
			fmt.Sprintf("recipe id %q is not valid", r.ID)),
		require(r.Version >= 1, "recipe version must be at least 1"),
	)
}

// Control records the control steps of an observation.
type Control struct {
	Resolver          string `json:"resolver"`
	Resolved          bool   `json:"resolved"`
	EndpointReachable *bool  `json:"endpointReachable,omitzero"`
	// EndpointFamilies are those in which the control endpoint accepted a connection (recipes.md, section 1.2).
	EndpointFamilies []string `json:"endpointFamilies,omitzero"`
}

// Observation is what one vantage point saw. It is signed by that vantage point and is not a ledger entry.
type Observation struct {
	OrgID         ID             `json:"orgId"`
	RunID         ID             `json:"runId"`
	JobID         ID             `json:"jobId"`
	VantageID     ID             `json:"vantageId"`
	Recipe        Recipe         `json:"recipe"`
	Params        jsontext.Value `json:"params"`
	Target        string         `json:"target"`
	StartedAt     Time           `json:"startedAt"`
	FinishedAt    Time           `json:"finishedAt"`
	Outcome       Outcome        `json:"outcome"`
	OutcomeReason string         `json:"outcomeReason"`
	Control       Control        `json:"control"`
	Facts         jsontext.Value `json:"facts"`
	Netguard      Netguard       `json:"netguard"`
	AgentVersion  string         `json:"agentVersion"`
}

func (*Observation) PredicateType() string { return TypeObservation }
func (o *Observation) Subject() Subject    { return nameSubject(o.Target) }

func (o *Observation) Validate() error {
	return firstError(
		set("orgId", o.OrgID), set("runId", o.RunID), set("jobId", o.JobID), set("vantageId", o.VantageID),
		o.Recipe.validate(),
		object("params", o.Params),
		CheckHostname(o.Target),
		set("startedAt", o.StartedAt), set("finishedAt", o.FinishedAt),
		require(!o.FinishedAt.t.Before(o.StartedAt.t), "finishedAt is before startedAt"),
		enum("outcome", o.Outcome, Exposed, NotExposed, Inconclusive),
		text("outcomeReason", o.OutcomeReason, maxText),
		optionalText("control.resolver", o.Control.Resolver, maxText),
		families("control.endpointFamilies", o.Control.EndpointFamilies),
		object("facts", o.Facts),
		enum("netguard", o.Netguard, NetguardEnforced, NetguardRelaxed),
		text("agentVersion", o.AgentVersion, maxText),
	)
}

// Position is the place of an entry in its ledger. It is covered by the signature on the entry.
type Position struct {
	OrgID         ID     `json:"orgId"`
	Seq           uint64 `json:"seq"`
	PrevEntryHash Digest `json:"prevEntryHash"`
}

type ActorType string

const (
	ActorSystem  ActorType = "system"
	ActorUser    ActorType = "user"
	ActorAPIKey  ActorType = "api_key"
	ActorVantage ActorType = "vantage"
)

type AuthMethod string

const (
	AuthSession AuthMethod = "session"
	AuthAPIKey  AuthMethod = "api_key"
	AuthNone    AuthMethod = "none"
)

// Actor is who caused an entry, as asserted by the server.
type Actor struct {
	Type       ActorType  `json:"type"`
	ID         string     `json:"id"`
	AuthMethod AuthMethod `json:"authMethod"`
}

// SystemActor is the server acting on its own.
func SystemActor() Actor { return Actor{Type: ActorSystem, ID: "system", AuthMethod: AuthNone} }

// EntryHeader holds the members common to every ledger entry.
type EntryHeader struct {
	Ledger     Position `json:"ledger"`
	RecordedAt Time     `json:"recordedAt"`
	Actor      Actor    `json:"actor"`
}

// Header gives access to the common members of any ledger predicate.
func (h *EntryHeader) Header() *EntryHeader { return h }

func (h *EntryHeader) validate() error {
	return firstError(
		set("ledger.orgId", h.Ledger.OrgID),
		require(h.Ledger.Seq >= 1, "ledger.seq must be at least 1"),
		set("recordedAt", h.RecordedAt),
		enum("actor.type", h.Actor.Type, ActorSystem, ActorUser, ActorAPIKey, ActorVantage),
		text("actor.id", h.Actor.ID, maxText),
		enum("actor.authMethod", h.Actor.AuthMethod, AuthSession, AuthAPIKey, AuthNone),
	)
}

// QuorumPolicy asks for M agreeing vantage points out of at most N.
type QuorumPolicy struct {
	M int `json:"m"`
	N int `json:"n"`
}

// Validate requires a majority, so that two contradicting verdicts are impossible.
func (p QuorumPolicy) Validate() error {
	if p.M < 1 || p.M > p.N || (p.N != 1 && p.M <= p.N-p.M) {
		return fmt.Errorf("quorum %d of %d is not valid: it needs 1 <= m <= n and a majority", p.M, p.N)
	}
	return nil
}

// Purpose is why a run was made.
type Purpose string

const (
	PurposeOwnership  Purpose = "ownership"
	PurposeReproduce  Purpose = "reproduce"
	PurposeVerifyFix  Purpose = "verify_fix"
	PurposeRegression Purpose = "regression"
)

// QuorumReason explains a verdict.
type QuorumReason string

const (
	ReasonQuorum               QuorumReason = "quorum"
	ReasonSplit                QuorumReason = "split"
	ReasonInsufficientVantages QuorumReason = "insufficient_vantages"
	ReasonInsufficientResults  QuorumReason = "insufficient_results"
)

// ObservationRef points to an observation by the digest of its envelope and repeats what the verdict uses.
type ObservationRef struct {
	EnvelopeDigest Digest        `json:"envelopeDigest"`
	VantageID      ID            `json:"vantageId"`
	OperatorClass  OperatorClass `json:"operatorClass"`
	Outcome        Outcome       `json:"outcome"`
}

// Verdict is the conclusion of one run and the observations it rests on.
type Verdict struct {
	RunID   ID      `json:"runId"`
	Purpose Purpose `json:"purpose"`
	// Policy is the policy the run was made under. A shortage of vantage points never changes it; it
	// shows in EligibleVantages.
	Policy           QuorumPolicy     `json:"policy"`
	EligibleVantages int              `json:"eligibleVantages"`
	Observations     []ObservationRef `json:"observations"`
	Verdict          Outcome          `json:"verdict"`
	Reason           QuorumReason     `json:"reason"`
}

func (v *Verdict) validate() error {
	if err := firstError(
		set("verdict.runId", v.RunID),
		enum("verdict.purpose", v.Purpose, PurposeOwnership, PurposeReproduce, PurposeVerifyFix, PurposeRegression),
		v.Policy.Validate(),
		require(v.EligibleVantages >= 0, "verdict.eligibleVantages is negative"),
		enum("verdict.verdict", v.Verdict, Exposed, NotExposed, Inconclusive),
		enum("verdict.reason", v.Reason, ReasonQuorum, ReasonSplit, ReasonInsufficientVantages, ReasonInsufficientResults),
	); err != nil {
		return err
	}
	for _, o := range v.Observations {
		if err := firstError(
			set("verdict.observations.envelopeDigest", o.EnvelopeDigest),
			set("verdict.observations.vantageId", o.VantageID),
			enum("verdict.observations.operatorClass", o.OperatorClass, BuiltIn, Operator),
			enum("verdict.observations.outcome", o.Outcome, Exposed, NotExposed, Inconclusive),
		); err != nil {
			return err
		}
	}
	return nil
}

// KeyRole separates the keys that sign the ledger from those that sign observations.
type KeyRole string

const (
	RoleLedger  KeyRole = "ledger"
	RoleVantage KeyRole = "vantage"
)

type KeyEventType string

const (
	KeyGenesis          KeyEventType = "genesis"
	KeyLedgerKeyRotated KeyEventType = "ledger_key_rotated"
	KeyVantageEnrolled  KeyEventType = "vantage_enrolled"
	KeyVantageRevoked   KeyEventType = "vantage_revoked"
)

// Key is a public key named by a key event.
type Key struct {
	Fingerprint   Digest        `json:"fingerprint"`
	PublicKey     Base64        `json:"publicKey"`
	Role          KeyRole       `json:"role"`
	VantageID     ID            `json:"vantageId,omitzero"`
	OperatorClass OperatorClass `json:"operatorClass,omitzero"`
}

// LedgerKey describes a key that signs ledger entries.
func LedgerKey(key ed25519.PublicKey) Key {
	return Key{Fingerprint: Fingerprint(key), PublicKey: Base64(key), Role: RoleLedger}
}

// VantageKey describes a key that signs observations.
func VantageKey(key ed25519.PublicKey, vantageID ID, class OperatorClass) Key {
	return Key{Fingerprint: Fingerprint(key), PublicKey: Base64(key), Role: RoleVantage, VantageID: vantageID, OperatorClass: class}
}

// Public returns the key in the form the signature functions take.
func (k Key) Public() ed25519.PublicKey { return ed25519.PublicKey(k.PublicKey) }

// KeyEvent introduces or withdraws a key.
type KeyEvent struct {
	EntryHeader
	Event KeyEventType `json:"event"`
	Key   Key          `json:"key"`
}

func (*KeyEvent) PredicateType() string { return TypeKeyEvent }
func (e *KeyEvent) Subject() Subject    { return nameSubject("org:" + e.Ledger.OrgID.String()) }

func (e *KeyEvent) Validate() error {
	if err := firstError(
		e.validate(),
		enum("event", e.Event, KeyGenesis, KeyLedgerKeyRotated, KeyVantageEnrolled, KeyVantageRevoked),
		require(len(e.Key.PublicKey) == ed25519.PublicKeySize, "key.publicKey must have 32 bytes"),
	); err != nil {
		return err
	}
	if e.Key.Fingerprint != Fingerprint(e.Key.Public()) {
		return fmt.Errorf("key.fingerprint does not match key.publicKey")
	}
	if e.Event == KeyGenesis || e.Event == KeyLedgerKeyRotated {
		return firstError(
			enum("key.role", e.Key.Role, RoleLedger),
			require(e.Key.VantageID.IsZero() && e.Key.OperatorClass == "", "a ledger key has no vantageId or operatorClass"),
		)
	}
	return firstError(
		enum("key.role", e.Key.Role, RoleVantage),
		set("key.vantageId", e.Key.VantageID),
		enum("key.operatorClass", e.Key.OperatorClass, BuiltIn, Operator),
	)
}

// SLADays is the time allowed to close a case, by severity.
type SLADays struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
}

// Policy is the policy of an organisation.
type Policy struct {
	QuorumM                   int     `json:"quorumM"`
	QuorumN                   int     `json:"quorumN"`
	ClosureK                  int     `json:"closureK"`
	ClosureMinIntervalSeconds int64   `json:"closureMinIntervalSeconds"`
	VerificationWindowSeconds int64   `json:"verificationWindowSeconds"`
	RecheckIntervalSeconds    int64   `json:"recheckIntervalSeconds"`
	ProofValiditySeconds      int64   `json:"proofValiditySeconds"`
	FourEyes                  bool    `json:"fourEyes"`
	SLADays                   SLADays `json:"slaDays"`
}

func (p Policy) Validate() error {
	s := p.SLADays
	return firstError(
		p.Quorum().Validate(),
		require(p.ClosureK >= 1, "closureK must be at least 1"),
		require(p.ClosureMinIntervalSeconds >= 0, "closureMinIntervalSeconds is negative"),
		require(p.VerificationWindowSeconds >= 1, "verificationWindowSeconds must be positive"),
		require(p.RecheckIntervalSeconds >= 1, "recheckIntervalSeconds must be positive"),
		require(p.ProofValiditySeconds >= 1 && p.ProofValiditySeconds <= MaxProofValiditySeconds,
			fmt.Sprintf("proofValiditySeconds must be 1 to %d", MaxProofValiditySeconds)),
		require(min(s.Critical, s.High, s.Medium, s.Low) >= 0, "slaDays has a negative value"),
	)
}

// Quorum returns the part of the policy that decides verdicts.
func (p Policy) Quorum() QuorumPolicy { return QuorumPolicy{M: p.QuorumM, N: p.QuorumN} }

// Snapshot returns the part of the policy that is fixed when a verification starts.
func (p Policy) Snapshot() PolicySnapshot {
	return PolicySnapshot{
		M: p.QuorumM, N: p.QuorumN, K: p.ClosureK,
		MinIntervalSeconds: p.ClosureMinIntervalSeconds, WindowSeconds: p.VerificationWindowSeconds,
	}
}

type PolicyEventType string

// PolicySet is the only kind of policy event.
const PolicySet PolicyEventType = "policy_set"

// PolicyEvent puts a policy in force.
type PolicyEvent struct {
	EntryHeader
	Event  PolicyEventType `json:"event"`
	Policy Policy          `json:"policy"`
}

func (*PolicyEvent) PredicateType() string { return TypePolicyEvent }
func (e *PolicyEvent) Subject() Subject    { return nameSubject("org:" + e.Ledger.OrgID.String()) }

func (e *PolicyEvent) Validate() error {
	return firstError(e.validate(), enum("event", e.Event, PolicySet), e.Policy.Validate())
}

type OwnershipEventType string

const (
	OwnershipIssued    OwnershipEventType = "issued"
	OwnershipVerified  OwnershipEventType = "verified"
	OwnershipFailed    OwnershipEventType = "failed"
	OwnershipRenewed   OwnershipEventType = "renewed"
	OwnershipExpired   OwnershipEventType = "expired"
	OwnershipSuspended OwnershipEventType = "suspended"
)

// OwnershipProof records the life of a proof that the organisation controls a domain.
type OwnershipProof struct {
	EntryHeader
	Event  OwnershipEventType `json:"event"`
	Domain string             `json:"domain"`
	Method string             `json:"method"`
	// ChallengeDigest is the SHA-256 of the text the organisation has to publish.
	ChallengeDigest Digest   `json:"challengeDigest"`
	Verdict         *Verdict `json:"verdict,omitzero"`
	ValidUntil      Time     `json:"validUntil,omitzero"`
}

func (*OwnershipProof) PredicateType() string { return TypeOwnershipProof }
func (e *OwnershipProof) Subject() Subject    { return nameSubject(e.Domain) }

func (e *OwnershipProof) Validate() error {
	if err := firstError(
		e.validate(),
		enum("event", e.Event, OwnershipIssued, OwnershipVerified, OwnershipFailed, OwnershipRenewed, OwnershipExpired, OwnershipSuspended),
		CheckHostname(e.Domain),
		enum("method", e.Method, "dns_txt"),
		set("challengeDigest", e.ChallengeDigest),
	); err != nil {
		return err
	}
	proven := e.Event == OwnershipVerified || e.Event == OwnershipRenewed
	if concluded := proven || e.Event == OwnershipFailed; concluded != (e.Verdict != nil) {
		return fmt.Errorf("verdict must be present for verified, failed and renewed, and only for them")
	}
	if proven && e.ValidUntil.IsZero() {
		return fmt.Errorf("validUntil is required for %s", e.Event)
	}
	if e.Verdict != nil {
		return e.Verdict.validate()
	}
	return nil
}

type ActionEventType string

const (
	ActionProposed  ActionEventType = "proposed"
	ActionApproved  ActionEventType = "approved"
	ActionRejected  ActionEventType = "rejected"
	ActionExpired   ActionEventType = "expired"
	ActionVoided    ActionEventType = "voided"
	ActionExecuting ActionEventType = "executing"
	ActionSucceeded ActionEventType = "succeeded"
	ActionFailed    ActionEventType = "failed"
)

// Connector identifies what an action runs through. It never carries configuration.
type Connector struct {
	ID            ID     `json:"id"`
	Type          string `json:"type"`
	ConfigVersion int    `json:"configVersion"`
}

// ActionEvent records the life of a proposed remediation.
type ActionEvent struct {
	// Hostname is the subject of the Statement: the hostname of the case.
	Hostname string `json:"-"`
	EntryHeader
	ActionID          ID              `json:"actionId"`
	CaseID            ID              `json:"caseId"`
	Event             ActionEventType `json:"event"`
	IntentDigest      Digest          `json:"intentDigest"`
	Connector         Connector       `json:"connector"`
	ApprovalExpiresAt Time            `json:"approvalExpiresAt,omitzero"`
	ResultCode        string          `json:"resultCode,omitzero"`
}

func (*ActionEvent) PredicateType() string  { return TypeActionEvent }
func (e *ActionEvent) Subject() Subject     { return nameSubject(e.Hostname) }
func (e *ActionEvent) setSubject(s Subject) { e.Hostname = s.Name }
func (e *CaseEvent) setSubject(s Subject)   { e.Hostname = s.Name }
func (c *Checkpoint) setSubject(s Subject)  { c.HeadHash = s.Digest }

func (e *ActionEvent) Validate() error {
	return firstError(
		CheckHostname(e.Hostname),
		e.validate(),
		set("actionId", e.ActionID), set("caseId", e.CaseID),
		enum("event", e.Event, ActionProposed, ActionApproved, ActionRejected, ActionExpired, ActionVoided, ActionExecuting, ActionSucceeded, ActionFailed),
		set("intentDigest", e.IntentDigest),
		set("connector.id", e.Connector.ID),
		text("connector.type", e.Connector.Type, maxText),
		require(e.Connector.ConfigVersion >= 1, "connector.configVersion must be at least 1"),
		optionalText("resultCode", e.ResultCode, maxText),
	)
}

// Checkpoint commits to the head of a ledger. It is signed by the ledger key but is not a ledger entry.
type Checkpoint struct {
	// HeadHash is the digest of the subject: the hash of the entry at Seq.
	HeadHash Digest `json:"-"`
	OrgID    ID     `json:"orgId"`
	Seq      uint64 `json:"seq"`
	IssuedAt Time   `json:"issuedAt"`
}

func (*Checkpoint) PredicateType() string { return TypeCheckpoint }
func (c *Checkpoint) Subject() Subject {
	return Subject{Name: "ledger:" + c.OrgID.String(), Digest: c.HeadHash}
}

func (c *Checkpoint) Validate() error {
	return firstError(
		set("orgId", c.OrgID),
		require(c.Seq >= 1, "seq must be at least 1"),
		set("issuedAt", c.IssuedAt),
		set("the subject digest", c.HeadHash),
	)
}
