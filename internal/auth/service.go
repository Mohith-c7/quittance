package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Options configures the service.
type Options struct {
	Store  *store.Store
	Clock  clock.Clock
	Logger *slog.Logger
	Hasher *Hasher
	// A session ends when it has not been used for IdleTimeout, and at the latest after AbsoluteTimeout.
	IdleTimeout, AbsoluteTimeout time.Duration
	// InsecureCookies makes sessions work over plain HTTP. For development only.
	InsecureCookies bool
	// VantageOf finds the vantage point that has a credential. Only VantagePoint routes need it.
	VantageOf func(ctx context.Context, credential string) (id uuid.UUID, known bool, err error)
}

// Service authenticates callers and manages sessions and API keys.
type Service struct {
	st              *store.Store
	clk             clock.Clock
	logger          *slog.Logger
	hasher          *Hasher
	idle, absolute  time.Duration
	insecureCookies bool
	crossOrigin     *http.CrossOriginProtection
	perAddress      *Limiter
	perAccount      *Limiter
	vantageOf       func(context.Context, string) (uuid.UUID, bool, error)
}

// New returns a service.
func New(o Options) *Service {
	return &Service{
		st: o.Store, clk: o.Clock, logger: o.Logger, hasher: o.Hasher,
		idle: o.IdleTimeout, absolute: o.AbsoluteTimeout, insecureCookies: o.InsecureCookies,
		crossOrigin: http.NewCrossOriginProtection(),
		perAddress:  NewLimiter(o.Clock, 20, 6*time.Second),
		perAccount:  NewLimiter(o.Clock, 10, 30*time.Second),
		vantageOf:   o.VantageOf,
	}
}

// inOrg runs fn in the organisation, or without one if orgID is Nil.
func (s *Service) inOrg(ctx context.Context, orgID uuid.UUID, fn func(context.Context, store.Tx) error) error {
	if orgID == uuid.Nil() {
		return s.st.SystemTx(ctx, fn)
	}
	return s.st.TenantTx(ctx, orgID, fn)
}

var (
	errInvalidCredentials = errors.New("invalid credentials")
	errWrongPassword      = errors.New("the current password is wrong")
)

type rateLimitError struct{ retryAfter time.Duration }

func (rateLimitError) Error() string { return "rate limited" }

// findAccount returns the user with this address and the organisation that a sign-in enters. Either is empty if
// there is none.
func (s *Service) findAccount(ctx context.Context, email string) (u user, orgID uuid.UUID, err error) {
	err = s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if u, err = findUserByEmail(ctx, tx, email); err != nil {
			return err
		}
		memberships, err := membershipsOf(ctx, tx, u.id)
		if len(memberships) > 0 {
			orgID = memberships[0].ID
		}
		return err
	})
	return u, orgID, err
}

// signIn checks the credentials and creates a session. Everything that can be wrong with them gives
// errInvalidCredentials after the same steps: one look-up, one password hash, one event. Only the event
// says what was wrong.
//
// Of the attempts that a rate limit refuses, the first after each admitted one is recorded, so that a flood of
// them does not fill the log.
//
// previousToken is the session the browser had until now, which the new one replaces.
func (s *Service) signIn(ctx context.Context, email, password, previousToken string) (token string, err error) {
	if wait, first, ok := s.perAddress.take(AddressKey(httpx.ClientIP(ctx))); !ok {
		if first {
			// The address is what matters here, not the account that the last of many attempts happened to name.
			if err := s.recordSignInFailure(ctx, user{}, uuid.Nil(), "rate_limited"); err != nil {
				return "", err
			}
		}
		return "", rateLimitError{wait}
	}
	if wait, first, ok := s.perAccount.take("sign-in " + strings.ToLower(email)); !ok {
		if first {
			u, orgID, err := s.findAccount(ctx, email)
			if err != nil {
				return "", err
			}
			if err := s.recordSignInFailure(ctx, u, orgID, "rate_limited"); err != nil {
				return "", err
			}
		}
		return "", rateLimitError{wait}
	}

	u, orgID, err := s.findAccount(ctx, email)
	if err != nil {
		return "", err
	}
	matches, err := s.hasher.Verify(ctx, password, u.passwordHash)
	if err != nil {
		return "", err
	}
	reason := ""
	switch {
	case u.id == uuid.Nil():
		reason = "unknown_account"
	case !matches:
		reason = "wrong_password"
	case u.disabled, orgID == uuid.Nil() && !u.operator:
		reason = "account_disabled"
	}
	if reason == "" {
		now := s.clk.Now()
		err := s.inOrg(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
			// Since they were read, the password may have been changed or the member disabled, and all sessions ended.
			unchanged, err := lockUser(ctx, tx, u)
			if err == nil && unchanged && orgID != uuid.Nil() {
				unchanged, err = lockMembership(ctx, tx, orgID, u.id)
			}
			if err != nil {
				return err
			}
			if !unchanged {
				return errInvalidCredentials
			}
			if err := deleteStaleSessions(ctx, tx, now, hashToken(previousToken)); err != nil {
				return err
			}
			if token, err = s.createSession(ctx, tx, u.id, orgID, now); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{
				OrgID: orgID, At: now, Action: audit.SignedIn, ActorID: u.id, TargetType: audit.TargetUser, TargetID: u.id,
			})
		})
		if !errors.Is(err, errInvalidCredentials) {
			return token, err
		}
		reason = "account_changed"
	}
	if err := s.recordSignInFailure(ctx, u, orgID, reason); err != nil {
		return "", err
	}
	return "", errInvalidCredentials
}

func (s *Service) recordSignInFailure(ctx context.Context, u user, orgID uuid.UUID, reason string) error {
	event := audit.Event{OrgID: orgID, At: s.clk.Now(), Action: audit.SignInFailed, Details: map[string]string{"reason": reason}}
	if u.id != uuid.Nil() {
		event.TargetType, event.TargetID = audit.TargetUser, u.id
	}
	return s.inOrg(ctx, orgID, func(ctx context.Context, tx store.Tx) error { return audit.Record(ctx, tx, event) })
}

func (s *Service) createSession(ctx context.Context, tx store.Tx, userID, orgID uuid.UUID, now time.Time) (token string, err error) {
	token = NewToken()
	if err := insertSession(ctx, tx, hashToken(token), userID, orgID, now, now.Add(s.absolute)); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) signOut(ctx context.Context, p Principal) error {
	return s.inOrg(ctx, p.OrgID, func(ctx context.Context, tx store.Tx) error {
		if err := deleteSession(ctx, tx, p.session.id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			OrgID: p.OrgID, At: s.clk.Now(), Action: audit.SignedOut, ActorID: p.UserID, TargetType: audit.TargetUser, TargetID: p.UserID,
		})
	})
}

// changePassword ends every session of the user, including the current one, and returns the token of a new one.
// Someone who has taken over a session could guess the password here, so failures are recorded like those of a
// sign-in. It returns errUnauthenticated if the member has been disabled since the request was authenticated.
func (s *Service) changePassword(ctx context.Context, p Principal, current, next string) (token string, err error) {
	if wait, first, ok := s.perAccount.take("change " + p.UserID.String()); !ok {
		if first {
			if err := s.recordPasswordChangeFailure(ctx, p, "rate_limited"); err != nil {
				return "", err
			}
		}
		return "", rateLimitError{wait}
	}
	token, err = s.replacePassword(ctx, p, current, next)
	if errors.Is(err, errWrongPassword) {
		if err := s.recordPasswordChangeFailure(ctx, p, "wrong_password"); err != nil {
			return "", err
		}
	}
	return token, err
}

func (s *Service) recordPasswordChangeFailure(ctx context.Context, p Principal, reason string) error {
	return s.inOrg(ctx, p.OrgID, func(ctx context.Context, tx store.Tx) error {
		return audit.Record(ctx, tx, audit.Event{
			OrgID: p.OrgID, At: s.clk.Now(), Action: audit.PasswordChangeFailed, ActorID: p.UserID,
			TargetType: audit.TargetUser, TargetID: p.UserID, Details: map[string]string{"reason": reason},
		})
	})
}

func (s *Service) replacePassword(ctx context.Context, p Principal, current, next string) (token string, err error) {
	var u user
	if err := s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		u, err = findUserByID(ctx, tx, p.UserID)
		return err
	}); err != nil {
		return "", err
	}
	matches, err := s.hasher.Verify(ctx, current, u.passwordHash)
	if err != nil {
		return "", err
	}
	if !matches {
		return "", errWrongPassword
	}
	hash, err := s.hasher.Hash(ctx, next)
	if err != nil {
		return "", err
	}
	now := s.clk.Now()
	err = s.inOrg(ctx, p.OrgID, func(ctx context.Context, tx store.Tx) error {
		changed, err := updatePassword(ctx, tx, u, hash)
		if err != nil {
			return err
		}
		if !changed {
			return errWrongPassword // Another request changed it first.
		}
		// The new session begins in the organisation of the current one. An admin who changes the membership now either
		// waits and then ends the new session, or came first; if the member was disabled, the current session has ended.
		if p.OrgID != uuid.Nil() {
			if active, err := lockMembership(ctx, tx, p.OrgID, u.id); err != nil {
				return err
			} else if !active {
				return errUnauthenticated
			}
		}
		if err := audit.Record(ctx, tx, audit.Event{
			OrgID: p.OrgID, At: now, Action: audit.PasswordChanged, ActorID: u.id, TargetType: audit.TargetUser, TargetID: u.id,
		}); err != nil {
			return err
		}
		if err := revokeAllSessions(ctx, tx, p, u.id, now, "password_changed"); err != nil {
			return err
		}
		token, err = s.createSession(ctx, tx, u.id, p.OrgID, now)
		return err
	})
	return token, err
}

// ErrUnknownAccount means that nobody has the address.
var ErrUnknownAccount = errors.New("no account has this address")

// ResetPassword gives a person a new temporary password, which it returns, and ends all their sessions. It is for
// the operator of the host, not for the API: accounts are shared between organisations, so an admin who could do
// this would control people in others. The event is recorded where a sign-in of the person would be.
func (s *Service) ResetPassword(ctx context.Context, email string) (password string, err error) {
	u, orgID, err := s.findAccount(ctx, email)
	if err != nil {
		return "", err
	}
	if u.id == uuid.Nil() {
		return "", ErrUnknownAccount
	}
	password = rand.Text()
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return "", err
	}
	now := s.clk.Now()
	if err := s.inOrg(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		if err := setTemporaryPassword(ctx, tx, u.id, hash); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			OrgID: orgID, At: now, Action: audit.PasswordReset, TargetType: audit.TargetUser, TargetID: u.id,
		}); err != nil {
			return err
		}
		return revokeAllSessions(ctx, tx, Principal{OrgID: orgID}, u.id, now, "password_reset")
	}); err != nil {
		return "", err
	}
	return password, nil
}

// revokeAllSessions ends all sessions of a user, in whichever organisation they are active, and records why.
func revokeAllSessions(ctx context.Context, tx store.Tx, actor Principal, userID uuid.UUID, now time.Time, reason string) error {
	if had, err := deleteSessionsOf(ctx, tx, userID); err != nil || !had {
		return err
	}
	return recordRevocation(ctx, tx, actor, userID, now, reason)
}

// RevokeSessionsInOrg ends the sessions of a user that are active in the organisation of the actor, and records why.
// The others continue: they get nothing from this organisation, because the role is read anew for every request.
//
// The caller must have changed the membership in the same transaction. Whatever makes a session active in the
// organisation (sign-in, switch, password change) locks the membership too, so it either comes first, and this ends the
// session, or it waits and then finds the change.
func RevokeSessionsInOrg(ctx context.Context, tx store.Tx, actor Principal, userID uuid.UUID, now time.Time, reason string) error {
	if had, err := deleteSessionsIn(ctx, tx, actor.OrgID, userID); err != nil || !had {
		return err
	}
	return recordRevocation(ctx, tx, actor, userID, now, reason)
}

func recordRevocation(ctx context.Context, tx store.Tx, actor Principal, userID uuid.UUID, now time.Time, reason string) error {
	return audit.Record(ctx, tx, audit.Event{
		OrgID: actor.OrgID, At: now, Action: audit.SessionsRevoked, ActorID: actor.UserID,
		TargetType: audit.TargetUser, TargetID: userID, Details: map[string]string{"reason": reason},
	})
}

// switchOrganization reports false if the user is not an active member of the organisation, or it does not exist.
func (s *Service) switchOrganization(ctx context.Context, p Principal, orgID uuid.UUID) (ok bool, err error) {
	if orgID == uuid.Nil() {
		return false, nil
	}
	err = s.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		if ok, err = lockMembership(ctx, tx, orgID, p.UserID); err != nil || !ok || orgID == p.OrgID {
			return err
		}
		if err := setActiveOrganization(ctx, tx, p.session.id, orgID); err != nil {
			return err
		}
		// The event does not name the previous organisation: that is not this one's business.
		return audit.Record(ctx, tx, audit.Event{
			OrgID: orgID, At: s.clk.Now(), Action: audit.OrganizationSwitched, ActorID: p.UserID,
			TargetType: audit.TargetOrganization, TargetID: orgID,
		})
	})
	return ok, err
}
