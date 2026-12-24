// Package tenancy manages organisations and their members, and the set-up of a new installation.
package tenancy

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
)

const maxName = 200

var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Options configures the service.
type Options struct {
	Store  *store.Store
	Clock  clock.Clock
	Logger *slog.Logger
	Hasher *auth.Hasher
	Ledger *ledger.Ledger
	// SetupToken authorises the set-up of a new installation.
	SetupToken string
	// Installation records on the ledger of a new organisation what already belongs to the installation: its vantage points.
	// It runs in the transaction that creates the organisation, after the first entries. It can be nil.
	Installation func(ctx context.Context, tx store.Tx, w *ledger.Writer) error
}

// Service serves the endpoints of this package.
type Service struct {
	st         *store.Store
	clk        clock.Clock
	logger     *slog.Logger
	hasher     *auth.Hasher
	ledger     *ledger.Ledger
	setupToken string
	setupLimit *auth.Limiter

	installation func(context.Context, store.Tx, *ledger.Writer) error
}

// New returns a service.
func New(o Options) *Service {
	return &Service{
		st: o.Store, clk: o.Clock, logger: o.Logger, hasher: o.Hasher, ledger: o.Ledger, setupToken: o.SetupToken,
		setupLimit: auth.NewLimiter(o.Clock, 10, 6*time.Second), installation: o.Installation,
	}
}

// startLedger gives a new organisation its ledger.
func (s *Service) startLedger(ctx context.Context, tx store.Tx, w *ledger.Writer, orgID uuid.UUID, actor evidence.Actor) error {
	if err := startLedger(ctx, tx, w, orgID, actor); err != nil || s.installation == nil {
		return err
	}
	return s.installation(ctx, tx, w)
}

func checkOrganization(v *httpx.Validator, nameField, name, slugField, slug string) {
	v.Text(name, nameField, maxName)
	v.Check(slugPattern.MatchString(slug), slugField, "Must have 1 to 63 lowercase letters, digits or hyphens, and not begin or end with a hyphen.")
}

const undefinedTable = "42P01"

var errSetupCompleted = errors.New("setup has already been completed")

// SetupNeeded reports whether the installation has no organisation yet. The server may start before the
// first migration, so a missing table means the same.
func SetupNeeded(ctx context.Context, st *store.Store) (bool, error) {
	needed, err := setupNeeded(ctx, st)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == undefinedTable {
		return true, nil
	}
	return needed, err
}

func setupNeeded(ctx context.Context, st *store.Store) (needed bool, err error) {
	err = st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		needed, err = noOrganization(ctx, tx)
		return err
	})
	return needed, err
}

// recordSetupRefusal records an attempt with a wrong token. It belongs to no organisation, as none exists yet.
func (s *Service) recordSetupRefusal(ctx context.Context) error {
	return s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		return audit.Record(ctx, tx, audit.Event{
			At: s.clk.Now(), Action: audit.SetupRefused, Details: map[string]string{"reason": "wrong_token"},
		})
	})
}

// setUp creates the first organisation and its admin, or returns errSetupCompleted if there is one already.
func (s *Service) setUp(ctx context.Context, name, slug string, operator auth.NewUser) (organization, error) {
	org := s.newOrganization(name, slug)
	err := s.st.TenantTx(ctx, org.ID, func(ctx context.Context, tx store.Tx) error {
		if err := lockSetup(ctx, tx); err != nil {
			return err
		}
		if none, err := noOrganization(ctx, tx); err != nil {
			return err
		} else if !none {
			return errSetupCompleted
		}
		// Before the first change, as the lock order of the ledger demands.
		w, err := s.ledger.Lock(ctx, tx, org.ID)
		if err != nil {
			return err
		}
		if err := insertOrganization(ctx, tx, org); err != nil {
			return err
		}
		userID, created, err := auth.CreateUser(ctx, tx, operator, org.CreatedAt)
		if err != nil {
			return err
		}
		if !created {
			return errors.New("an installation without organisations has a user with this address")
		}
		if _, err := insertMembership(ctx, tx, org.ID, userID, auth.Admin, org.CreatedAt); err != nil {
			return err
		}
		// Nobody is signed in during the setup, so the ledger names the system.
		if err := s.startLedger(ctx, tx, w, org.ID, evidence.SystemActor()); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			OrgID: org.ID, At: org.CreatedAt, Action: audit.SetupCompleted, ActorID: userID,
			TargetType: audit.TargetOrganization, TargetID: org.ID,
			Details: map[string]string{"name": org.Name, "slug": org.Slug},
		})
	})
	return org, err
}

func (s *Service) newOrganization(name, slug string) organization {
	return organization{ID: uuid.NewV7(), Slug: slug, Name: name, CreatedAt: s.clk.Now().Truncate(time.Microsecond)}
}

func (s *Service) createOrganization(ctx context.Context, actor auth.Principal, name, slug string) (organization, error) {
	org := s.newOrganization(name, slug)
	err := s.st.TenantTx(ctx, org.ID, func(ctx context.Context, tx store.Tx) error {
		w, err := s.ledger.Lock(ctx, tx, org.ID)
		if err != nil {
			return err
		}
		if err := insertOrganization(ctx, tx, org); err != nil {
			return err
		}
		if _, err := insertMembership(ctx, tx, org.ID, actor.UserID, auth.Admin, org.CreatedAt); err != nil {
			return err
		}
		if err := s.startLedger(ctx, tx, w, org.ID, actor.Actor()); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			OrgID: org.ID, At: org.CreatedAt, Action: audit.OrganizationCreated, ActorID: actor.UserID,
			TargetType: audit.TargetOrganization, TargetID: org.ID,
			Details: map[string]string{"name": org.Name, "slug": org.Slug},
		})
	})
	return org, err
}

var (
	errUserNotFound  = errors.New("no user has this address")
	errUserExists    = errors.New("a user has this address")
	errMemberExists  = errors.New("the user is a member")
	errAccountUnused = errors.New("the account has a temporary password")
	errLastAdmin     = errors.New("the organisation would have no admin")
)

// unconfirmedAccountError means that somebody other than the operator made the account that is to be added.
type unconfirmedAccountError struct{ account auth.Account }

func (unconfirmedAccountError) Error() string {
	return "the operator has not confirmed whose account it is"
}

type newMember struct {
	email string
	role  auth.Role
	// account is the account to create, or nil for a person who has one.
	account *auth.NewUser
	// confirmed says that the operator has checked whose the existing account is.
	confirmed bool
}

// addMember creates the membership, and the account if it is new. The caller must have checked that p may add an
// existing one.
func (s *Service) addMember(ctx context.Context, p auth.Principal, n newMember) (created member, err error) {
	now := s.clk.Now()
	err = s.st.TenantTx(ctx, p.OrgID, func(ctx context.Context, tx store.Tx) error {
		var userID uuid.UUID
		var existing auth.Account
		details := map[string]string{"role": string(n.role), "account": "new"}
		if n.account != nil {
			id, ok, err := auth.CreateUser(ctx, tx, *n.account, now)
			if err != nil {
				return err
			}
			if !ok {
				return errUserExists
			}
			userID = id
		} else {
			if existing, err = auth.FindAccount(ctx, tx, n.email); err != nil {
				return err
			}
			if existing.ID == uuid.Nil() {
				return errUserNotFound
			}
			userID = existing.ID
		}
		ok, err := insertMembership(ctx, tx, p.OrgID, userID, n.role, now)
		if err != nil {
			return err
		}
		if !ok {
			return errMemberExists
		}
		if n.account == nil {
			// The operator knows whose account it is if it is their own or they made it.
			known := p.UserID == existing.ID || p.UserID == existing.CreatedBy
			switch {
			case existing.TemporaryPassword:
				return errAccountUnused
			case !known && !n.confirmed:
				return unconfirmedAccountError{existing}
			}
			details["account"] = "existing"
			if !known {
				details["confirmed"] = "yes"
			}
		}
		if err := audit.Record(ctx, tx, audit.Event{
			OrgID: p.OrgID, At: now, Action: audit.MemberCreated, ActorID: p.UserID,
			TargetType: audit.TargetUser, TargetID: userID, Details: details,
		}); err != nil {
			return err
		}
		created, err = getMember(ctx, tx, p.OrgID, userID, "")
		return err
	})
	return created, err
}

// updateMember changes the role, the disabled state, or both. A new role and disabling end the user's sessions in
// this organisation.
func (s *Service) updateMember(ctx context.Context, tx store.Tx, p auth.Principal, userID uuid.UUID, role *auth.Role, disabled *bool) (member, error) {
	// Every update locks the admins first, in one order. Two admins who demote each other at the same time
	// then act one after the other, and the second sees what the first did.
	admins, err := lockAdmins(ctx, tx, p.OrgID)
	if err != nil {
		return member{}, err
	}
	m, err := getMember(ctx, tx, p.OrgID, userID, "for update of m")
	if err != nil {
		return member{}, err
	}

	newRole, newDisabled := m.Role, m.DisabledAt != nil
	if role != nil {
		newRole = *role
	}
	if disabled != nil {
		newDisabled = *disabled
	}
	roleChanged, disabledChanged := newRole != m.Role, newDisabled != (m.DisabledAt != nil)
	if !roleChanged && !disabledChanged {
		return m, nil
	}
	if (newRole != auth.Admin || newDisabled) && !slices.ContainsFunc(admins, func(id uuid.UUID) bool { return id != userID }) {
		return member{}, errLastAdmin
	}

	now := s.clk.Now()
	disabledAt := m.DisabledAt
	if disabledChanged {
		if disabledAt = nil; newDisabled {
			disabledAt = &now
		}
	}
	if err := setMembership(ctx, tx, p.OrgID, userID, newRole, disabledAt); err != nil {
		return member{}, err
	}
	event := audit.Event{OrgID: p.OrgID, At: now, ActorID: p.UserID, TargetType: audit.TargetUser, TargetID: userID}
	reason := ""
	if roleChanged {
		reason = "role_changed"
		event.Action = audit.MemberRoleChanged
		event.Details = map[string]string{"from": string(m.Role), "to": string(newRole)}
		if err := audit.Record(ctx, tx, event); err != nil {
			return member{}, err
		}
	}
	if disabledChanged {
		event.Action, event.Details = audit.MemberEnabled, nil
		if newDisabled {
			reason, event.Action = "member_disabled", audit.MemberDisabled
		}
		if err := audit.Record(ctx, tx, event); err != nil {
			return member{}, err
		}
	}
	if reason != "" {
		if err := auth.RevokeSessionsInOrg(ctx, tx, p, userID, now, reason); err != nil {
			return member{}, err
		}
	}
	return getMember(ctx, tx, p.OrgID, userID, "")
}
