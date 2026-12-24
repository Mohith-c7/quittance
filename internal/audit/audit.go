// Package audit keeps the append-only record of authentication and administration events.
package audit

import (
	"slices"
	"time"
	"uuid"
)

// Action names what happened. Clients filter by these values, so an existing one never changes meaning.
type Action string

const (
	SetupCompleted       Action = "setup.completed"
	SetupRefused         Action = "setup.refused"
	SignedIn             Action = "session.signed_in"
	SignInFailed         Action = "session.sign_in_failed"
	SignedOut            Action = "session.signed_out"
	SessionsRevoked      Action = "session.revoked"
	OrganizationSwitched Action = "session.organization_switched"
	PasswordChanged      Action = "user.password_changed"
	PasswordChangeFailed Action = "user.password_change_failed"
	PasswordReset        Action = "user.password_reset"
	MemberCreated        Action = "member.created"
	MemberRoleChanged    Action = "member.role_changed"
	MemberDisabled       Action = "member.disabled"
	MemberEnabled        Action = "member.enabled"
	APIKeyCreated        Action = "api_key.created"
	APIKeyRevoked        Action = "api_key.revoked"
	OrganizationCreated  Action = "organization.created"
	LedgerKeyRotated     Action = "ledger.key_rotated"
	CheckpointIssued     Action = "ledger.checkpoint_issued"
	PolicyChanged        Action = "policy.changed"
	DomainAdded          Action = "domain.added"
	DomainRemoved        Action = "domain.removed"
	HostnameAdded        Action = "hostname.added"
	HostnameRemoved      Action = "hostname.removed"
	VantageTokenCreated  Action = "vantage.token_created"
	VantageEnrolled      Action = "vantage.enrolled"
	VantageRevoked       Action = "vantage.revoked"
	PackCreated          Action = "pack.created"
	PackDownloaded       Action = "pack.downloaded"
	FindingFileUploaded  Action = "finding.file_uploaded"
)

var actions = []Action{
	SetupCompleted, SetupRefused, SignedIn, SignInFailed, SignedOut, SessionsRevoked, OrganizationSwitched,
	PasswordChanged, PasswordChangeFailed, PasswordReset,
	MemberCreated, MemberRoleChanged, MemberDisabled, MemberEnabled, APIKeyCreated, APIKeyRevoked, OrganizationCreated,
	LedgerKeyRotated, CheckpointIssued, PolicyChanged, DomainAdded, DomainRemoved, HostnameAdded, HostnameRemoved,
	VantageTokenCreated, VantageEnrolled, VantageRevoked, PackCreated, PackDownloaded, FindingFileUploaded,
}

// Actions returns every action.
func Actions() []Action { return slices.Clone(actions) }

// TargetType says what kind of thing an event is about.
type TargetType string

const (
	TargetUser         TargetType = "user"
	TargetAPIKey       TargetType = "api_key"
	TargetOrganization TargetType = "organization"
	// TargetDomain is the target of events about host names too. The details name the host name.
	TargetDomain  TargetType = "domain"
	TargetVantage TargetType = "vantage"
	TargetPack    TargetType = "pack"
)

// Event is one thing that happened. The address of the client and the request id come from the context.
type Event struct {
	// OrgID is the organisation of the transaction, or Nil in a transaction without one.
	OrgID  uuid.UUID
	At     time.Time
	Action Action
	// ActorID is the signed-in user, or Nil if nobody was signed in.
	ActorID    uuid.UUID
	TargetType TargetType
	TargetID   uuid.UUID
	// Details must never contain a secret, or text typed into a sign-in form: people type passwords into
	// the wrong field.
	Details map[string]string
}
