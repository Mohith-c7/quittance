package tenancy

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Stable problem codes of this package.
const (
	CodeSetupCompleted     = "setup_already_completed"
	CodeSetupTokenInvalid  = "setup_token_invalid"
	CodeUserNotFound       = "user_not_found"
	CodeUserExists         = "user_exists"
	CodeMemberExists       = "member_exists"
	CodeAccountUnused      = "account_unused"
	CodeAccountUnconfirmed = "account_unconfirmed"
	CodeLastAdmin          = "last_admin"
	CodeSlugTaken          = "slug_taken"
)

// Register adds the routes of this package.
func (s *Service) Register(rt *auth.Routes) {
	rt.Handle("GET /api/v1/setup/status", auth.Public(), http.HandlerFunc(s.handleSetupStatus))
	rt.Handle("POST /api/v1/setup", auth.Public(), http.HandlerFunc(s.handleSetup))
	rt.Handle("GET /api/v1/members", auth.Require(auth.MemberRead), http.HandlerFunc(s.handleListMembers))
	rt.Handle("POST /api/v1/members", auth.Require(auth.MemberManage), http.HandlerFunc(s.handleCreateMember))
	rt.Handle("PATCH /api/v1/members/{userId}", auth.Require(auth.MemberManage), http.HandlerFunc(s.handleUpdateMember))
	rt.Handle("GET /api/v1/organizations", auth.Require(auth.OrganizationList), http.HandlerFunc(s.handleListOrganizations))
	rt.Handle("POST /api/v1/organizations", auth.Require(auth.OrganizationCreate), http.HandlerFunc(s.handleCreateOrganization))
}

func (s *Service) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	needed, err := setupNeeded(r.Context(), s.st)
	if err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		SetupNeeded bool `json:"setupNeeded"`
	}{needed})
}

func (s *Service) handleSetup(w http.ResponseWriter, r *http.Request) {
	if wait, ok := s.setupLimit.Allow(auth.AddressKey(httpx.ClientIP(r.Context()))); !ok {
		auth.WriteRateLimited(w, r, wait)
		return
	}
	var in struct {
		SetupToken       string `json:"setupToken"`
		OrganizationName string `json:"organizationName"`
		OrganizationSlug string `json:"organizationSlug"`
		Email            string `json:"email"`
		DisplayName      string `json:"displayName"`
		Password         string `json:"password"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	needed, err := setupNeeded(r.Context(), s.st)
	if err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	if !needed {
		writeSetupCompleted(w, r)
		return
	}
	if s.setupToken == "" || !auth.EqualSecrets(in.SetupToken, s.setupToken) {
		if err := s.recordSetupRefusal(r.Context()); err != nil {
			httpx.ServerError(w, r, s.logger, err)
			return
		}
		httpx.WriteProblem(w, r, http.StatusForbidden, CodeSetupTokenInvalid, "The setup token is wrong. The server writes it to its log when it starts.")
		return
	}
	var v httpx.Validator
	checkOrganization(&v, "organizationName", in.OrganizationName, "organizationSlug", in.OrganizationSlug)
	v.Check(auth.ValidEmail(in.Email), "email", "Must be an email address.")
	v.Text(in.DisplayName, "displayName", maxName)
	auth.CheckPassword(&v, "password", in.Password)
	if !v.Valid(w, r) {
		return
	}
	hash, err := s.hasher.Hash(r.Context(), in.Password)
	if err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}

	org, err := s.setUp(r.Context(), in.OrganizationName, in.OrganizationSlug, auth.NewUser{
		Email: in.Email, DisplayName: in.DisplayName, PasswordHash: hash, Operator: true,
	})
	if errors.Is(err, errSetupCompleted) {
		writeSetupCompleted(w, r)
		return
	}
	if err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, org)
}

func writeSetupCompleted(w http.ResponseWriter, r *http.Request) {
	httpx.WriteProblem(w, r, http.StatusConflict, CodeSetupCompleted, "This installation has already been set up.")
}

type organization struct {
	ID        uuid.UUID `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

func (o organization) position() httpx.Position { return httpx.Position{Time: o.CreatedAt, ID: o.ID} }

// handleCreateOrganization makes the operator the first admin: without a member nobody could add others.
func (s *Service) handleCreateOrganization(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	checkOrganization(&v, "name", in.Name, "slug", in.Slug)
	if !v.Valid(w, r) {
		return
	}
	org, err := s.createOrganization(r.Context(), auth.PrincipalFrom(r.Context()), in.Name, in.Slug)
	if errors.Is(err, errSlugTaken) {
		httpx.WriteProblem(w, r, http.StatusConflict, CodeSlugTaken, "Another organisation has this slug.")
		return
	}
	if err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, org)
}

func (s *Service) handleListOrganizations(w http.ResponseWriter, r *http.Request) {
	var v httpx.Validator
	page := httpx.ParsePage(&v, httpx.ParseQuery(&v, r))
	if !v.Valid(w, r) {
		return
	}
	var orgs []organization
	if err := s.st.SystemTx(r.Context(), func(ctx context.Context, tx store.Tx) (err error) {
		orgs, err = listOrganizations(ctx, tx, page)
		return err
	}); err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.NewList(orgs, page.Limit, organization.position))
}

type member struct {
	UserID      uuid.UUID  `json:"userId"`
	Email       string     `json:"email"`
	DisplayName string     `json:"displayName"`
	Role        auth.Role  `json:"role"`
	CreatedAt   time.Time  `json:"createdAt"`
	DisabledAt  *time.Time `json:"disabledAt,omitempty"`
	// ActiveAPIKeys counts the keys of the organisation that the member created. They outlive the membership, so
	// whoever ends it must learn of them.
	ActiveAPIKeys int `json:"activeApiKeys"`
}

func (m member) position() httpx.Position { return httpx.Position{Time: m.CreatedAt, ID: m.UserID} }

func (s *Service) handleListMembers(w http.ResponseWriter, r *http.Request) {
	var v httpx.Validator
	page := httpx.ParsePage(&v, httpx.ParseQuery(&v, r))
	if !v.Valid(w, r) {
		return
	}
	var members []member
	orgID := auth.OrgFrom(r.Context())
	if err := s.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
		members, err = listMembers(ctx, tx, orgID, page)
		return err
	}); err != nil {
		httpx.ServerError(w, r, s.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.NewList(members, page.Limit, member.position))
}

// handleCreateMember has two forms. With a temporary password it creates a new user; without one it adds a
// person who has an account already, which only an operator may do. The admin must say which, so that a temporary
// password is never silently ignored. The first form reveals that an account exists, which cannot be avoided, and
// nothing else about it.
func (s *Service) handleCreateMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email             string    `json:"email"`
		Role              auth.Role `json:"role"`
		DisplayName       *string   `json:"displayName"`
		TemporaryPassword *string   `json:"temporaryPassword"`
		ConfirmAccount    bool      `json:"confirmAccount"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	v.Check(auth.ValidEmail(in.Email), "email", "Must be an email address.")
	v.Check(auth.ValidRole(in.Role), "role", "Must be admin, approver, analyst or viewer.")
	isNew := in.DisplayName != nil || in.TemporaryPassword != nil
	if isNew {
		v.Check(!in.ConfirmAccount, "confirmAccount", "Is only for a person who has an account already.")
		v.Check(in.DisplayName != nil, "displayName", "Is required for a new user.")
		v.Check(in.TemporaryPassword != nil, "temporaryPassword", "Is required for a new user.")
		if in.DisplayName != nil {
			v.Text(*in.DisplayName, "displayName", maxName)
		}
		if in.TemporaryPassword != nil {
			auth.CheckPassword(&v, "temporaryPassword", *in.TemporaryPassword)
		}
	}
	if !v.Valid(w, r) {
		return
	}
	p := auth.PrincipalFrom(r.Context())
	hash := ""
	if isNew {
		var err error
		if hash, err = s.hasher.Hash(r.Context(), *in.TemporaryPassword); err != nil {
			httpx.ServerError(w, r, s.logger, err)
			return
		}
	} else if !p.Can(auth.MemberAddExisting) {
		// Before the look-up, so that the answer says nothing about the address.
		httpx.WriteProblem(w, r, http.StatusForbidden, auth.CodeForbidden,
			"Only an operator of this installation can add a person who has an account already.")
		return
	}

	n := newMember{email: in.Email, role: in.Role, confirmed: in.ConfirmAccount}
	if isNew {
		n.account = &auth.NewUser{
			Email: in.Email, DisplayName: *in.DisplayName, PasswordHash: hash, MustChangePassword: true,
			CreatedBy: p.UserID, CreatedInOrg: p.OrgID,
		}
	}
	created, err := s.addMember(r.Context(), p, n)
	var unconfirmed unconfirmedAccountError
	switch {
	case errors.Is(err, errUserExists):
		httpx.WriteProblem(w, r, http.StatusConflict, CodeUserExists,
			"This address already has an account. An operator of this installation can add it, once they have checked whose it is.")
	case errors.Is(err, errUserNotFound):
		httpx.WriteProblem(w, r, http.StatusNotFound, CodeUserNotFound,
			"This address has no account. To create one, give a display name and a temporary password.")
	case errors.Is(err, errMemberExists):
		httpx.WriteProblem(w, r, http.StatusConflict, CodeMemberExists, "This person is already a member. A disabled member can be enabled again.")
	case errors.Is(err, errAccountUnused):
		httpx.WriteProblem(w, r, http.StatusConflict, CodeAccountUnused,
			"This account still has a temporary password, which somebody else knows. It can be added once the person has signed in and replaced it.")
	case errors.As(err, &unconfirmed):
		httpx.WriteProblem(w, r, http.StatusConflict, CodeAccountUnconfirmed, unconfirmed.describe())
	case err != nil:
		httpx.ServerError(w, r, s.logger, err)
	default:
		httpx.WriteJSON(w, http.StatusCreated, created)
	}
}

// describe tells an operator what they must judge. Only operators get to see it.
func (e unconfirmedAccountError) describe() string {
	origin := "This account was made when the installation was set up."
	if e.account.CreatedBy != uuid.Nil() {
		origin = fmt.Sprintf("This account was created on %s by %s in the organisation “%s”.",
			e.account.CreatedAt.UTC().Format(time.DateOnly), e.account.CreatorEmail, e.account.CreatorsOrg)
	}
	return origin + " Nobody has proved that it belongs to the person with this address, and whoever made it may be able to use it." +
		" Ask the person in another way whether they sign in with it, and add it only if they do."
}

func (s *Service) handleUpdateMember(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.PathID(w, r, "userId")
	if !ok {
		return
	}
	var in struct {
		Role     *auth.Role `json:"role"`
		Disabled *bool      `json:"disabled"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	v.Check(in.Role != nil || in.Disabled != nil, "role", "Give a role, disabled, or both.")
	v.Check(in.Role == nil || auth.ValidRole(*in.Role), "role", "Must be admin, approver, analyst or viewer.")
	if !v.Valid(w, r) {
		return
	}
	var updated member
	p := auth.PrincipalFrom(r.Context())
	err := s.st.TenantTx(r.Context(), p.OrgID, func(ctx context.Context, tx store.Tx) (err error) {
		updated, err = s.updateMember(ctx, tx, p, userID, in.Role, in.Disabled)
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.WriteNotFound(w, r)
	case errors.Is(err, errLastAdmin):
		httpx.WriteProblem(w, r, http.StatusConflict, CodeLastAdmin, "The organisation must keep at least one active admin.")
	case err != nil:
		httpx.ServerError(w, r, s.logger, err)
	default:
		httpx.WriteJSON(w, http.StatusOK, updated)
	}
}
