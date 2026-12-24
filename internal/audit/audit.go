// Package audit keeps the append-only record of authentication and administration events.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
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
)

var actions = []Action{
	SetupCompleted, SetupRefused, SignedIn, SignInFailed, SignedOut, SessionsRevoked, OrganizationSwitched,
	PasswordChanged, PasswordChangeFailed, PasswordReset,
	MemberCreated, MemberRoleChanged, MemberDisabled, MemberEnabled, APIKeyCreated, APIKeyRevoked, OrganizationCreated,
	LedgerKeyRotated, CheckpointIssued, PolicyChanged, DomainAdded, DomainRemoved, HostnameAdded, HostnameRemoved,
	VantageTokenCreated, VantageEnrolled, VantageRevoked,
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

// Record adds an event in the transaction of the change that it describes, so that neither exists without
// the other.
func Record(ctx context.Context, tx store.Tx, e Event) error {
	details, err := json.Marshal(e.Details)
	if err != nil {
		return fmt.Errorf("encode details of audit event %s: %w", e.Action, err)
	}
	if e.Details == nil {
		details = []byte("{}")
	}
	var targetType *string
	if e.TargetType != "" {
		targetType = new(string(e.TargetType))
	}
	var clientIP *netip.Addr
	if ip := httpx.ClientIP(ctx); ip.IsValid() {
		clientIP = &ip
	}
	var requestID *string
	if id := httpx.RequestID(ctx); id != "" {
		requestID = &id
	}
	if _, err := tx.Exec(ctx, `
		insert into public.audit_events
			(id, org_id, occurred_at, action, actor_user_id, target_type, target_id, details, client_ip, request_id)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		uuid.NewV7(), orNull(e.OrgID), e.At, string(e.Action), orNull(e.ActorID), targetType, orNull(e.TargetID),
		string(details), clientIP, requestID,
	); err != nil {
		return fmt.Errorf("record audit event %s: %w", e.Action, err)
	}
	return nil
}

func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil() {
		return nil
	}
	return &id
}
