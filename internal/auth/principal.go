package auth

import (
	"context"
	"slices"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Principal is the authenticated caller of a request.
type Principal struct {
	// UserID is the signed-in person, or Nil if the caller is an API key.
	UserID uuid.UUID
	// APIKeyID is the API key, or Nil if the caller is a signed-in person.
	APIKeyID uuid.UUID
	// OrgID is the organisation the request acts in, and Role the caller's role there. They are empty for an
	// operator who belongs to no organisation.
	OrgID uuid.UUID
	Role  Role

	Operator           bool
	MustChangePassword bool

	session session
}

func (p Principal) isAPIKey() bool { return p.APIKeyID != uuid.Nil() }

// Actor names the caller in a ledger entry. For somebody who has not been authenticated it is empty, which no entry
// accepts.
func (p Principal) Actor() evidence.Actor {
	switch {
	case p.isAPIKey():
		return evidence.Actor{Type: evidence.ActorAPIKey, ID: p.APIKeyID.String(), AuthMethod: evidence.AuthAPIKey}
	case p.UserID != uuid.Nil():
		return evidence.Actor{Type: evidence.ActorUser, ID: p.UserID.String(), AuthMethod: evidence.AuthSession}
	}
	return evidence.Actor{}
}

// Can reports whether the caller holds the permission. It is false for a permission that is not in the table.
func (p Principal) Can(permission Permission) bool {
	g, ok := grantFor(permission)
	switch {
	case !ok || p.MustChangePassword:
		return false
	case g.SessionOnly && (p.isAPIKey() || p.UserID == uuid.Nil()):
		return false
	case g.Operator:
		return p.Operator
	}
	return p.OrgID != uuid.Nil() && slices.Contains(g.Roles, p.Role)
}

// permissions returns everything the caller may do.
func (p Principal) permissions() []Permission {
	out := []Permission{}
	for _, g := range grants {
		if p.Can(g.Permission) {
			out = append(out, g.Permission)
		}
	}
	return out
}

type principalKey struct{}

// PrincipalFrom returns the caller. On a public route it is the zero Principal, which can do nothing.
func PrincipalFrom(ctx context.Context) Principal {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p
}

// OrgFrom returns the organisation the request acts in.
func OrgFrom(ctx context.Context) uuid.UUID { return PrincipalFrom(ctx).OrgID }
