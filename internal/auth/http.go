package auth

import (
	"context"
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Register adds the routes of this package.
func (s *Service) Register(rt *Routes) {
	rt.Handle("POST /api/v1/session", Public(), http.HandlerFunc(s.handleSignIn))
	rt.Handle("GET /api/v1/session", SignedInWithAnyPassword(), http.HandlerFunc(s.handleGetSession))
	rt.Handle("DELETE /api/v1/session", SignedInWithAnyPassword(), http.HandlerFunc(s.handleSignOut))
	rt.Handle("PUT /api/v1/session/organization", SignedIn(), http.HandlerFunc(s.handleSwitchOrganization))
	rt.Handle("PUT /api/v1/account/password", SignedInWithAnyPassword(), http.HandlerFunc(s.handleChangePassword))
	rt.Handle("GET /api/v1/api-keys", Require(APIKeyRead), http.HandlerFunc(s.handleListAPIKeys))
	rt.Handle("POST /api/v1/api-keys", Require(APIKeyManage), http.HandlerFunc(s.handleCreateAPIKey))
	rt.Handle("DELETE /api/v1/api-keys/{keyId}", Require(APIKeyManage), http.HandlerFunc(s.handleRevokeAPIKey))
}

type sessionBody struct {
	User               userBody     `json:"user"`
	ActiveOrganization *Membership  `json:"activeOrganization,omitempty"`
	Organizations      []Membership `json:"organizations"`
	Permissions        []Permission `json:"permissions"`
	CSRFToken          string       `json:"csrfToken"`
	ExpiresAt          time.Time    `json:"expiresAt"`
}

type userBody struct {
	ID                 uuid.UUID `json:"id"`
	Email              string    `json:"email"`
	DisplayName        string    `json:"displayName"`
	IsOperator         bool      `json:"isOperator"`
	MustChangePassword bool      `json:"mustChangePassword"`
}

// writeSession describes the session that a request has just been authenticated with.
func (s *Service) writeSession(w http.ResponseWriter, r *http.Request, p Principal) {
	body := sessionBody{
		User: userBody{
			ID: p.UserID, Email: p.session.email, DisplayName: p.session.displayName,
			IsOperator: p.Operator, MustChangePassword: p.MustChangePassword,
		},
		Permissions: p.permissions(),
		CSRFToken:   encodeToken(p.session.csrfSecret),
		ExpiresAt:   p.session.expiresAt.UTC(),
	}
	if err := s.st.SystemTx(r.Context(), func(ctx context.Context, tx store.Tx) (err error) {
		body.Organizations, err = membershipsOf(ctx, tx, p.UserID)
		return err
	}); err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	for _, m := range body.Organizations {
		if m.ID == p.OrgID {
			body.ActiveOrganization = &m
		}
	}
	httpx.WriteJSON(w, http.StatusOK, body)
}

// startSession hands a new token to the browser and describes its session.
func (s *Service) startSession(w http.ResponseWriter, r *http.Request, token string) {
	p, err := s.authenticateSession(r.Context(), token)
	if errors.Is(err, errUnauthenticated) {
		// Revoked in the moment since it was created.
		writeUnauthorized(w, r, CodeUnauthenticated, "Valid credentials are required.")
		return
	}
	if err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	s.setCookie(w, token)
	s.writeSession(w, r, p)
}

func (s *Service) handleSignIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	v.Check(ValidEmail(in.Email), "email", "Must be an email address.")
	// Not the policy for new passwords, but a bound on the work.
	v.Check(in.Password != "" && len(in.Password) <= 4*MaxPasswordLength, "password", "Must not be empty or too long.")
	if !v.Valid(w, r) {
		return
	}
	previous := ""
	if c, err := r.Cookie(s.cookieName()); err == nil {
		previous = c.Value
	}
	token, err := s.signIn(r.Context(), in.Email, in.Password, previous)
	var limited rateLimitError
	switch {
	case errors.As(err, &limited):
		WriteRateLimited(w, r, limited.retryAfter)
	case errors.Is(err, errInvalidCredentials):
		writeUnauthorized(w, r, CodeInvalidCredentials, "The email address or the password is wrong, or the account is disabled.")
	case err != nil:
		httpx.ServerError(w, r, s.logger, err)
	default:
		s.startSession(w, r, token)
	}
}

func (s *Service) handleGetSession(w http.ResponseWriter, r *http.Request) {
	s.writeSession(w, r, PrincipalFrom(r.Context()))
}

func (s *Service) handleSignOut(w http.ResponseWriter, r *http.Request) {
	if err := s.signOut(r.Context(), PrincipalFrom(r.Context())); err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	s.setCookie(w, "")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleSwitchOrganization(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OrganizationID string `json:"organizationId"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	orgID, err := uuid.Parse(in.OrganizationID)
	v.Check(err == nil, "organizationId", "Must be a UUID.")
	if !v.Valid(w, r) {
		return
	}
	p := PrincipalFrom(r.Context())
	ok, err := s.switchOrganization(r.Context(), p, orgID)
	if err == nil && !ok {
		httpx.WriteProblem(w, r, http.StatusNotFound, CodeOrganizationUnavailable, "You are not a member of an organisation with this id.")
		return
	}
	if err == nil {
		p, err = s.authenticateSession(r.Context(), r.CookiesNamed(s.cookieName())[0].Value)
	}
	if errors.Is(err, errUnauthenticated) {
		writeUnauthorized(w, r, CodeUnauthenticated, "Valid credentials are required.")
		return
	}
	if err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	s.writeSession(w, r, p)
}

func (s *Service) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	v.Check(in.CurrentPassword != "" && len(in.CurrentPassword) <= 4*MaxPasswordLength, "currentPassword", "Must not be empty or too long.")
	CheckPassword(&v, "newPassword", in.NewPassword)
	v.Check(in.NewPassword != in.CurrentPassword, "newPassword", "Must differ from the current password.")
	if !v.Valid(w, r) {
		return
	}
	token, err := s.changePassword(r.Context(), PrincipalFrom(r.Context()), in.CurrentPassword, in.NewPassword)
	var limited rateLimitError
	switch {
	case errors.As(err, &limited):
		WriteRateLimited(w, r, limited.retryAfter)
	case errors.Is(err, errWrongPassword):
		httpx.WriteProblem(w, r, http.StatusForbidden, CodeCurrentPasswordWrong, "The current password is wrong.")
	case errors.Is(err, errUnauthenticated):
		writeUnauthorized(w, r, CodeUnauthenticated, "Valid credentials are required.")
	case err != nil:
		httpx.ServerError(w, r, s.logger, err)
	default:
		s.startSession(w, r, token)
	}
}

const maxAPIKeyName = 100

type creator struct {
	UserID uuid.UUID `json:"userId"`
	Email  string    `json:"email"`
}

type apiKeyBody struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Role       Role       `json:"role"`
	CreatedBy  creator    `json:"createdBy"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
}

func (k apiKeyBody) position() httpx.Position { return httpx.Position{Time: k.CreatedAt, ID: k.ID} }

func (s *Service) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	var v httpx.Validator
	page := httpx.ParsePage(&v, httpx.ParseQuery(&v, r))
	if !v.Valid(w, r) {
		return
	}
	var keys []apiKeyBody
	orgID := OrgFrom(r.Context())
	if err := s.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
		keys, err = listAPIKeys(ctx, tx, orgID, page)
		return err
	}); err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.NewList(keys, page.Limit, apiKeyBody.position))
}

func (s *Service) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Role Role   `json:"role"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	v.Text(in.Name, "name", maxAPIKeyName)
	v.Check(ValidRole(in.Role), "role", "Must be admin, approver, analyst or viewer.")
	if !v.Valid(w, r) {
		return
	}
	p := PrincipalFrom(r.Context())
	secret := newAPIKeySecret()
	key := apiKeyBody{
		ID: uuid.NewV7(), Name: in.Name, Prefix: secret[:visiblePrefixLength], Role: in.Role,
		CreatedBy: creator{UserID: p.UserID, Email: p.session.email}, CreatedAt: s.clk.Now().Truncate(time.Microsecond),
	}
	if err := s.st.TenantTx(r.Context(), p.OrgID, func(ctx context.Context, tx store.Tx) error {
		if err := insertAPIKey(ctx, tx, p.OrgID, key, hashToken(secret)); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			OrgID: p.OrgID, At: key.CreatedAt, Action: audit.APIKeyCreated, ActorID: p.UserID,
			TargetType: audit.TargetAPIKey, TargetID: key.ID,
			Details: map[string]string{"name": key.Name, "prefix": key.Prefix, "role": string(key.Role)},
		})
	}); err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, struct {
		APIKey apiKeyBody `json:"apiKey"`
		Secret string     `json:"secret"`
	}{key, secret})
}

func (s *Service) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "keyId")
	if !ok {
		return
	}
	p := PrincipalFrom(r.Context())
	now := s.clk.Now()
	err := s.st.TenantTx(r.Context(), p.OrgID, func(ctx context.Context, tx store.Tx) error {
		name, prefix, revoked, err := revokeAPIKey(ctx, tx, p.OrgID, id, now)
		if err != nil || !revoked {
			return err // Revoking twice changes nothing.
		}
		return audit.Record(ctx, tx, audit.Event{
			OrgID: p.OrgID, At: now, Action: audit.APIKeyRevoked, ActorID: p.UserID,
			TargetType: audit.TargetAPIKey, TargetID: id, Details: map[string]string{"name": name, "prefix": prefix},
		})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteNotFound(w, r)
		return
	}
	if err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
