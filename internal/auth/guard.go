package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/httpx"
)

// Stable problem codes of this package.
const (
	CodeUnauthenticated         = "unauthenticated"
	CodeConflictingCredentials  = "conflicting_credentials"
	CodeCrossOrigin             = "cross_origin_request"
	CodeCSRFTokenInvalid        = "csrf_token_invalid"
	CodePasswordChangeRequired  = "password_change_required"
	CodeSessionRequired         = "session_required"
	CodeForbidden               = "forbidden"
	CodeRateLimited             = "rate_limited"
	CodeInvalidCredentials      = "invalid_credentials"
	CodeCurrentPasswordWrong    = "current_password_incorrect"
	CodeOrganizationUnavailable = "organization_unavailable"
)

const csrfHeader = "X-CSRF-Token"

// errUnauthenticated means that credentials are missing, unknown, expired or revoked. The caller is not
// told which.
var errUnauthenticated = errors.New("not authenticated")

// protect enforces the declared access before h runs.
func (s *Service) protect(access Access, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if access.kind == accessPublic {
			// Signing somebody in to an account of the attacker is a cross-site attack as well.
			if s.refuseCrossOrigin(w, r) {
				return
			}
			h.ServeHTTP(w, r)
			return
		}
		if access.kind == accessVantage {
			s.protectForVantage(w, r, h)
			return
		}

		cookies := r.CookiesNamed(s.cookieName())
		authorization := r.Header.Values("Authorization")
		if len(cookies) > 0 && len(authorization) > 0 {
			httpx.WriteProblem(w, r, http.StatusBadRequest, CodeConflictingCredentials,
				"Send either the session cookie or an Authorization header, not both.")
			return
		}
		var p Principal
		var err error
		switch {
		case len(authorization) == 1:
			p, err = s.authenticateAPIKey(r.Context(), authorization[0])
		case len(cookies) == 1:
			p, err = s.authenticateSession(r.Context(), cookies[0].Value)
		default:
			err = errUnauthenticated
		}
		if errors.Is(err, errUnauthenticated) {
			WriteUnauthenticated(w, r)
			return
		}
		if err != nil {
			httpx.ServerError(w, r, s.logger, err)
			return
		}

		if !p.isAPIKey() && s.refuseForgery(w, r, p) {
			return
		}
		if refusePrincipal(w, r, access, p) {
			return
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	})
}

// protectForVantage ignores cookies: they say nothing about a vantage point.
func (s *Service) protectForVantage(w http.ResponseWriter, r *http.Request, h http.Handler) {
	var id uuid.UUID
	err := errUnauthenticated
	if authorization := r.Header.Values("Authorization"); len(authorization) == 1 {
		if scheme, credential, _ := strings.Cut(authorization[0], " "); strings.EqualFold(scheme, "Bearer") && credential != "" {
			var known bool
			if id, known, err = s.vantageOf(r.Context(), credential); err == nil && !known {
				err = errUnauthenticated
			}
		}
	}
	switch {
	case errors.Is(err, errUnauthenticated):
		WriteUnauthenticated(w, r)
	case err != nil:
		httpx.ServerError(w, r, s.logger, err)
	default:
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), vantageKey{}, id)))
	}
}

type vantageKey struct{}

// VantageFrom returns the vantage point that sent a request to a VantagePoint route.
func VantageFrom(ctx context.Context) uuid.UUID {
	id, _ := ctx.Value(vantageKey{}).(uuid.UUID)
	return id
}

// refuseForgery rejects a state-changing request that another site may have made the browser send. A
// browser never adds an Authorization header by itself, so API keys do not need this.
func (s *Service) refuseForgery(w http.ResponseWriter, r *http.Request, p Principal) bool {
	if isSafeMethod(r.Method) {
		return false
	}
	if s.refuseCrossOrigin(w, r) {
		return true
	}
	if !EqualSecrets(r.Header.Get(csrfHeader), encodeToken(p.session.csrfSecret)) {
		httpx.WriteProblem(w, r, http.StatusForbidden, CodeCSRFTokenInvalid,
			"The X-CSRF-Token header must contain the csrfToken of the current session.")
		return true
	}
	return false
}

// refuseCrossOrigin applies the standard library's check of Sec-Fetch-Site and Origin.
func (s *Service) refuseCrossOrigin(w http.ResponseWriter, r *http.Request) bool {
	if isSafeMethod(r.Method) || s.crossOrigin.Check(r) == nil {
		return false
	}
	httpx.WriteProblem(w, r, http.StatusForbidden, CodeCrossOrigin, "The request comes from another origin.")
	return true
}

func isSafeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func refusePrincipal(w http.ResponseWriter, r *http.Request, access Access, p Principal) bool {
	forbid := func(code, detail string) bool {
		httpx.WriteProblem(w, r, http.StatusForbidden, code, detail)
		return true
	}
	if p.MustChangePassword && access.kind != accessPasswordChange {
		return forbid(CodePasswordChangeRequired, "Change your password first.")
	}
	if access.kind != accessPermission {
		if p.isAPIKey() {
			return forbid(CodeSessionRequired, "This needs a signed-in person; an API key cannot do it.")
		}
		return false
	}
	if p.Can(access.permission) {
		return false
	}
	if g, _ := grantFor(access.permission); g.SessionOnly && p.isAPIKey() {
		return forbid(CodeSessionRequired, "This needs a signed-in person; an API key cannot do it.")
	}
	return forbid(CodeForbidden, "You do not have the permission "+string(access.permission)+" in this organisation.")
}

// WriteUnauthenticated writes the response to a request without valid credentials.
func WriteUnauthenticated(w http.ResponseWriter, r *http.Request) {
	writeUnauthorized(w, r, CodeUnauthenticated, "Valid credentials are required.")
}

func writeUnauthorized(w http.ResponseWriter, r *http.Request, code, detail string) {
	// RFC 9110 requires a challenge. Browsers show no dialog for this scheme.
	w.Header().Set("WWW-Authenticate", `Bearer realm="quittance"`)
	httpx.WriteProblem(w, r, http.StatusUnauthorized, code, detail)
}

func (s *Service) authenticateAPIKey(ctx context.Context, authorization string) (Principal, error) {
	scheme, secret, _ := strings.Cut(authorization, " ")
	if !strings.EqualFold(scheme, "Bearer") || !isAPIKeySecret(secret) {
		return Principal{}, errUnauthenticated
	}
	key, err := s.findAPIKey(ctx, hashToken(secret))
	if err != nil {
		return Principal{}, err
	}
	return Principal{APIKeyID: key.id, OrgID: key.orgID, Role: key.role}, nil
}

func (s *Service) authenticateSession(ctx context.Context, token string) (Principal, error) {
	if !isToken(token) {
		return Principal{}, errUnauthenticated
	}
	sess, err := s.findSession(ctx, hashToken(token))
	if err != nil {
		return Principal{}, err
	}
	p := Principal{
		UserID: sess.userID, Operator: sess.operator, MustChangePassword: sess.mustChangePassword, session: sess,
	}
	if sess.role != "" { // Otherwise the membership has ended since.
		p.OrgID, p.Role = sess.orgID, sess.role
	}
	return p, nil
}

func (s *Service) cookieName() string {
	if s.insecureCookies {
		return "quittance_session"
	}
	return "__Host-quittance_session"
}

func (s *Service) setCookie(w http.ResponseWriter, token string) {
	c := &http.Cookie{
		Name: s.cookieName(), Value: token, Path: "/",
		HttpOnly: true, Secure: !s.insecureCookies, SameSite: http.SameSiteLaxMode,
	}
	if token == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// orNull turns Nil into SQL null.
func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil() {
		return nil
	}
	return &id
}
