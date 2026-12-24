package vantage

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"regexp"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/store"
)

var namePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// API has the handlers of this package: those for people under /api/v1 and those for vantage points under /vantage/v1.
type API struct {
	s *Service
	// perAddress bounds the attempts to enrol. Nobody guesses a token of 256 bits, but each attempt costs work.
	perAddress *auth.Limiter
}

// NewAPI returns the handlers.
func NewAPI(s *Service, clk clock.Clock) *API {
	return &API{s: s, perAddress: auth.NewLimiter(clk, 10, 6*time.Second)}
}

// Register adds the routes of this package.
func (a *API) Register(rt *auth.Routes) {
	rt.Handle("GET /api/v1/vantages", auth.Require(auth.VantageRead), http.HandlerFunc(a.list))
	rt.Handle("POST /api/v1/vantage-enrolment-tokens", auth.Require(auth.VantageManage), http.HandlerFunc(a.createToken))
	rt.Handle("DELETE /api/v1/vantages/{vantageId}", auth.Require(auth.VantageManage), http.HandlerFunc(a.revoke))

	rt.Handle("POST "+pathChallenges, auth.Public(), http.HandlerFunc(a.challenge))
	rt.Handle("POST "+pathEnrolments, auth.Public(), http.HandlerFunc(a.enrol))
	rt.Handle("POST "+pathLeases, auth.VantagePoint(), http.HandlerFunc(a.lease))
	rt.Handle("POST "+pathLeaseReturns, auth.VantagePoint(), http.HandlerFunc(a.returnLease))
	rt.Handle("POST "+pathObservations, auth.VantagePoint(), http.HandlerFunc(a.accept))
}

type item struct {
	ID              uuid.UUID              `json:"id"`
	Name            string                 `json:"name"`
	Class           evidence.OperatorClass `json:"class"`
	State           string                 `json:"state"`
	EnrolledAt      time.Time              `json:"enrolledAt"`
	LastReportAt    *time.Time             `json:"lastReportAt,omitempty"`
	RevokedAt       *time.Time             `json:"revokedAt,omitempty"`
	KeyFingerprint  string                 `json:"keyFingerprint"`
	AgentVersion    *string                `json:"agentVersion,omitempty"`
	Checks24h       checks24h              `json:"checks24h"`
	AddressFamilies []string               `json:"addressFamilies"`
	Clock           clockState             `json:"clock"`
}

type checks24h struct {
	Total     int `json:"total"`
	Undecided int `json:"undecided"`
}

type clockState struct {
	State  string `json:"state"`
	Offset *int64 `json:"offsetMilliseconds,omitempty"`
}

type quorum struct {
	M         int `json:"m"`
	N         int `json:"n"`
	Available int `json:"available"`
}

func newItem(l listed, now time.Time) item {
	i := item{
		ID: l.ID, Name: l.Name, Class: l.Class, State: "not_reporting", EnrolledAt: l.EnrolledAt.UTC(),
		LastReportAt: inUTC(l.LastSeenAt), RevokedAt: inUTC(l.RevokedAt),
		KeyFingerprint: evidence.FormatFingerprint(evidence.Fingerprint(l.PublicKey)), AgentVersion: l.AgentVersion,
		Checks24h: checks24h{l.Total, l.Undecided}, AddressFamilies: l.Families, Clock: clockState{State: "unknown"},
	}
	switch {
	case l.RevokedAt != nil:
		i.State = "revoked"
	case l.Reporting(now):
		i.State = "reporting"
	}
	if l.ClockOffset != nil {
		i.Clock = clockState{State: "out_of_bounds", Offset: new(l.ClockOffset.Milliseconds())}
		if l.ClockInBounds() {
			i.Clock.State = "in_bounds"
		}
	}
	return i
}

func inUTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	return new(t.UTC())
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	var v httpx.Validator
	page := httpx.ParseKeyPage(&v, httpx.ParseQuery(&v, r))
	if page.After != "" {
		_, _, _, ok := parsePosition(page.After)
		v.Check(ok, "cursor", "Must be a value of nextCursor from an earlier response.")
	}
	if !v.Valid(w, r) {
		return
	}
	orgID, now := auth.OrgFrom(r.Context()), a.s.now()
	var rows []listed
	var q quorum
	if err := a.s.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
		current, err := policy.Get(ctx, tx, orgID)
		if err != nil {
			return err
		}
		q.M, q.N = current.Policy.QuorumM, current.Policy.QuorumN
		if q.Available, err = available(ctx, tx, now); err != nil {
			return err
		}
		rows, err = list(ctx, tx, orgID, page, now.Add(-24*time.Hour))
		return err
	}); err != nil {
		httpx.ServerError(w, r, a.s.logger, err)
		return
	}
	found := httpx.NewKeyList(rows, page.Limit, listed.position)
	out := struct {
		Items      []item `json:"items"`
		Quorum     quorum `json:"quorum"`
		NextCursor string `json:"nextCursor,omitempty"`
	}{Items: []item{}, Quorum: q, NextCursor: found.NextCursor}
	for _, l := range found.Items {
		out.Items = append(out.Items, newItem(l, now))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *API) createToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	v.Check(namePattern.MatchString(in.Name), "name", "Must have 1 to 63 lowercase letters, digits or hyphens, and not begin or end with a hyphen.")
	if !v.Valid(w, r) {
		return
	}
	token, expires, err := a.s.createToken(r.Context(), auth.PrincipalFrom(r.Context()), in.Name)
	switch {
	case errors.Is(err, errNameTaken):
		writeNameTaken(w, r)
	case err != nil:
		httpx.ServerError(w, r, a.s.logger, err)
	default:
		httpx.WriteJSON(w, http.StatusCreated, struct {
			Name      string    `json:"name"`
			Token     string    `json:"token"`
			ExpiresAt time.Time `json:"expiresAt"`
		}{in.Name, token, expires})
	}
}

func writeNameTaken(w http.ResponseWriter, r *http.Request) {
	httpx.WriteProblem(w, r, http.StatusConflict, codeNameTaken, "A vantage point or an unused token has this name already.")
}

func (a *API) revoke(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "vantageId")
	if !ok {
		return
	}
	err := a.s.revoke(r.Context(), auth.PrincipalFrom(r.Context()), id)
	switch {
	case errors.Is(err, errNotFound):
		httpx.WriteNotFound(w, r)
	case errors.Is(err, errBuiltIn):
		httpx.WriteProblem(w, r, http.StatusConflict, codeBuiltIn, "The vantage point inside the server cannot be revoked.")
	case err != nil:
		httpx.ServerError(w, r, a.s.logger, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// admit applies the limit of attempts to enrol.
func (a *API) admit(w http.ResponseWriter, r *http.Request) bool {
	wait, ok := a.perAddress.Allow(auth.AddressKey(httpx.ClientIP(r.Context())))
	if !ok {
		auth.WriteRateLimited(w, r, wait)
	}
	return ok
}

func (a *API) challenge(w http.ResponseWriter, r *http.Request) {
	if !a.admit(w, r) {
		return
	}
	var in challengeRequest
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	nonce, expires, err := a.s.challenge(r.Context(), in.Token)
	if err != nil {
		a.refuseEnrolment(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, challengeResponse{Challenge: nonce, ExpiresAt: expires})
}

func (a *API) enrol(w http.ResponseWriter, r *http.Request) {
	if !a.admit(w, r) {
		return
	}
	var in enrolmentRequest
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	v.Check(len(in.PublicKey) == ed25519.PublicKeySize, "publicKey", "Must be the 32 bytes of an Ed25519 public key.")
	v.Check(len(in.Signature) == ed25519.SignatureSize, "signature", "Must be the 64 bytes of an Ed25519 signature.")
	if !v.Valid(w, r) {
		return
	}
	e, err := a.s.enrol(r.Context(), in.Token, ed25519.PublicKey(in.PublicKey), in.Signature)
	if err != nil {
		a.refuseEnrolment(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, enrolmentResponse{VantageID: e.ID, Name: e.Name, Credential: e.Credential})
}

// refuseEnrolment does not say whether a token is unknown, used or expired, or its operator locked out. The log has the address of whoever tried.
func (a *API) refuseEnrolment(w http.ResponseWriter, r *http.Request, err error) {
	status, code, detail := http.StatusForbidden, codeTokenInvalid, "The enrolment token is unknown, used or expired. An operator can make a new one."
	switch {
	case errors.Is(err, errToken):
	case errors.Is(err, errProof):
		code, detail = codeProofInvalid, "The signature is not that of the key over the last challenge for this token, or the challenge has expired."
	case errors.Is(err, errKeyUsed):
		status, code, detail = http.StatusConflict, codeKeyUsed, "The key belongs or belonged to another vantage point. Every vantage point needs a new one."
	case errors.Is(err, errNameTaken):
		status, code, detail = http.StatusConflict, codeNameTaken, "Another vantage point has the name of this token."
	default:
		httpx.ServerError(w, r, a.s.logger, err)
		return
	}
	a.s.logger.WarnContext(r.Context(), "an enrolment was refused",
		"request_id", httpx.RequestID(r.Context()), "client_ip", httpx.ClientIP(r.Context()).String(), "code", code)
	httpx.WriteProblem(w, r, status, code, detail)
}

func (a *API) lease(w http.ResponseWriter, r *http.Request) {
	var in leaseRequest
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	report := checks.Report{Clock: in.Clock, AgentVersion: in.AgentVersion, Families: in.AddressFamilies, Busy: in.Busy}
	v.Check(!in.Clock.IsZero(), "clock", "Must be the time of the clock of the vantage point.")
	v.Text(in.AgentVersion, "agentVersion", 200)
	v.Check(report.Validate() == nil, "addressFamilies", "Must be ipv4 and ipv6, at most once each, with a version of at most 200 bytes.")
	if !v.Valid(w, r) {
		return
	}
	job, err := a.s.checks.Lease(r.Context(), auth.VantageFrom(r.Context()), report)
	switch {
	case errors.Is(err, checks.ErrUnknownVantage): // Revoked since the request was admitted.
		auth.WriteUnauthenticated(w, r)
	case errors.Is(err, checks.ErrClock):
		httpx.WriteProblem(w, r, http.StatusConflict, codeClock,
			"The clock differs from that of the server by more than "+checks.ClockBound.String()+". There is no work until it is right.")
	case err != nil:
		httpx.ServerError(w, r, a.s.logger, err)
	default:
		httpx.WriteJSON(w, http.StatusOK, newLeaseResponse(job))
	}
}

func newLeaseResponse(j *checks.Job) leaseResponse {
	if j == nil {
		return leaseResponse{}
	}
	return leaseResponse{Job: &leasedJob{
		ID: j.ID, RunID: j.RunID, OrganizationID: j.OrgID, VantageID: j.VantageID, Recipe: j.Recipe, Params: j.Params,
		Target: j.Target, Attempt: j.Attempt, LeaseExpiresAt: j.LeaseExpiresAt,
	}}
}

func (a *API) returnLease(w http.ResponseWriter, r *http.Request) {
	var in leaseReturn
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	v.Check(in.OrganizationID != uuid.Nil(), "organizationId", "Must be the organisation of the job.")
	v.Check(in.JobID != uuid.Nil(), "jobId", "Must be the id of the job.")
	v.Check(in.Attempt >= 1 && in.Attempt <= checks.MaxAttempts, "attempt", "Must be the attempt of the leased job.")
	if !v.Valid(w, r) {
		return
	}
	if err := a.s.checks.Return(r.Context(), auth.VantageFrom(r.Context()), in.OrganizationID, in.JobID, in.Attempt); err != nil {
		httpx.ServerError(w, r, a.s.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// refusals say with which status and words a result is refused. The words of the refusal itself can quote what was sent.
var refusals = map[checks.RefusalCode]struct {
	status int
	detail string
}{
	checks.RefusedMalformed:  {http.StatusUnprocessableEntity, "The body is not one signed observation with nothing but what recipes record."},
	checks.RefusedSignature:  {http.StatusUnprocessableEntity, "The key of the vantage point has not signed the observation."},
	checks.RefusedUnknownJob: {http.StatusNotFound, "The vantage point has no such job."},
	checks.RefusedMismatch:   {http.StatusUnprocessableEntity, "Recipe, version, parameters or target are not those of the job."},
	checks.RefusedNoLease:    {http.StatusConflict, "The lease has run out, or the run is over."},
	checks.RefusedAnswered:   {http.StatusConflict, "The job has another result already."},
	checks.RefusedTooOld:     {http.StatusUnprocessableEntity, "The observation is older than what it is to answer."},
	checks.RefusedAhead:      {http.StatusConflict, "The observation finished later than now. Send the same bytes again in a moment."},
}

func (a *API) accept(w http.ResponseWriter, r *http.Request) {
	raw, ok := httpx.ReadJSON(w, r)
	if !ok {
		return
	}
	id := auth.VantageFrom(r.Context())
	err := a.s.checks.Accept(r.Context(), id, raw)
	refusal, refused := errors.AsType[*checks.Refusal](err)
	switch {
	case refused:
		answer, known := refusals[refusal.Code]
		if !known {
			httpx.ServerError(w, r, a.s.logger, err)
			return
		}
		if refusal.Code != checks.RefusedAhead {
			a.s.logger.WarnContext(r.Context(), "an observation was refused",
				"request_id", httpx.RequestID(r.Context()), "vantage_id", id.String(), "code", string(refusal.Code))
		}
		httpx.WriteProblem(w, r, answer.status, string(refusal.Code), answer.detail)
	case errors.Is(err, checks.ErrUnknownVantage):
		auth.WriteUnauthenticated(w, r)
	case err != nil:
		httpx.ServerError(w, r, a.s.logger, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
