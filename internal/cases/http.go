package cases

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/assets"
	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Codes of problems, besides those of Why.
const (
	codeHostnameQuota = "hostname_quota_exceeded"
	codeCaseQuota     = "open_case_quota_exceeded"
	codeTooManyLines  = "too_many_lines"
)

// UploadRoute is the route whose body may be larger than others, up to MaxUploadBytes.
const UploadRoute = "POST /api/v1/findings/nuclei"

const (
	// An upload has uploadReadTime for its body, which is 1.4 Mbit/s for the largest file, and uploadWorkTime for everything,
	// before the server gives up. The answer has the rest.
	uploadReadTime   = time.Minute
	uploadWorkTime   = 3 * time.Minute
	uploadAnswerTime = 10 * time.Second
	// uploadRetryAfter is about as long as a large file takes.
	uploadRetryAfter = 10 * time.Second
	// A caller can upload uploadBurst files at once, one after the other, and then one every uploadEvery.
	uploadBurst = 20
	uploadEvery = 15 * time.Second
	// The same for findings by hand. A person never gets there, but the program behind a key can.
	findingBurst = 200
	findingEvery = 2 * time.Second
	// The same for what is done to cases. The burst lets a person act on a page of the longest list. In a day it is less than
	// maxPeriodActions, so that one key alone does not keep the organisation from its cases.
	actionBurst = 200
	actionEvery = 10 * time.Second

	contentTypeJSONLines = "application/x-ndjson"
)

// API has the handlers of this package.
type API struct {
	*Service
	caller  func(context.Context) (ledger.Caller, Caller)
	uploads *auth.Limiter
	manual  *auth.Limiter
	actions *auth.Limiter
	slots   slots
}

// NewAPI returns the handlers. caller says who makes a request, and what they may do.
func NewAPI(s *Service, caller func(context.Context) (ledger.Caller, Caller)) *API {
	return &API{
		Service: s, caller: caller, uploads: auth.NewLimiter(s.Clock, uploadBurst, uploadEvery), manual: auth.NewLimiter(s.Clock, findingBurst, findingEvery),
		actions: auth.NewLimiter(s.Clock, actionBurst, actionEvery),
		slots:   slots{busy: map[uuid.UUID]bool{}},
	}
}

// Register adds the routes of this package.
func (a *API) Register(rt *auth.Routes) {
	rt.Handle("GET /api/v1/cases", auth.Require(auth.CaseRead), http.HandlerFunc(a.ListCases))
	rt.Handle("GET /api/v1/cases/counts", auth.Require(auth.CaseRead), http.HandlerFunc(a.CountCases))
	rt.Handle("GET /api/v1/cases/{caseId}", auth.Require(auth.CaseRead), http.HandlerFunc(a.GetCase))
	rt.Handle("GET /api/v1/cases/{caseId}/findings", auth.Require(auth.CaseRead), http.HandlerFunc(a.ListFindings))
	rt.Handle("GET /api/v1/cases/{caseId}/runs", auth.Require(auth.CaseRead), http.HandlerFunc(a.ListRuns))
	rt.Handle("GET /api/v1/cases/{caseId}/timeline", auth.Require(auth.CaseRead), http.HandlerFunc(a.ListTimeline))
	rt.Handle("POST /api/v1/cases/{caseId}/work", auth.Require(auth.CaseWork), a.action(ActionStartWork, http.StatusOK))
	rt.Handle("POST /api/v1/cases/{caseId}/work-withdrawals", auth.Require(auth.CaseWork), a.action(ActionWithdrawWork, http.StatusOK))
	rt.Handle("POST /api/v1/cases/{caseId}/fix-claims", auth.Require(auth.CaseWork), a.action(ActionClaimFix, http.StatusOK))
	rt.Handle("POST /api/v1/cases/{caseId}/reproductions", auth.Require(auth.CaseWork), a.action(ActionCheckAgain, http.StatusAccepted))
	rt.Handle("POST /api/v1/findings", auth.Require(auth.FindingCreate), http.HandlerFunc(a.CreateFinding))
	rt.Handle("POST /api/v1/findings/preview", auth.Require(auth.FindingCreate), http.HandlerFunc(a.PreviewFinding))
	rt.Handle(UploadRoute, auth.Require(auth.FindingCreate), http.HandlerFunc(a.UploadNuclei))
}

var refusals = map[Why]string{
	WhyForbidden:            "You may not do this.",
	WhyCaseChanged:          "The case has changed since the version that the request names. Read it again.",
	WhyIllegalTransition:    "The state of the case does not allow this.",
	WhyNoOwnershipProof:     "There is no valid proof of the domain, so no check can run.",
	WhyAutomaticRetriesLeft: "The case will be checked again by itself.",
	WhyCheckRunning:         "A check of this case is under way.",
	WhyCheckSpacing:         "This host name was checked a short time ago.",
	WhyRunQuotaExceeded:     "The organisation has started as many runs as its policy allows.",
}

// rejections says what is wrong with a target that somebody entered.
var rejections = map[Reason]string{
	ReasonMissingTarget:        "Must not be empty.",
	ReasonInvalidHostname:      "Must be a host name, host:port, or an address that begins with http:// or https://.",
	ReasonIPTargetNotSupported: "Must be a host name, not an IP address.",
	ReasonOutsideDomains:       "Must be under a domain of the organisation.",
}

func retryLater(w http.ResponseWriter, r *http.Request, code, detail string, after time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(after.Seconds())))))
	httpx.WriteProblem(w, r, http.StatusTooManyRequests, code, detail)
}

// fail writes the problem that an error stands for.
func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	refusal, refused := errors.AsType[Refusal](err)
	limit, limited := errors.AsType[*checks.LimitError](err)
	rejected, isRejected := errors.AsType[rejection](err)
	full, isFull := errors.AsType[findingQuotaError](err)
	busy, isBusy := errors.AsType[actionQuotaError](err)
	switch {
	case isNotFound(err):
		httpx.WriteNotFound(w, r)
	case refused && (refusal.Why == WhyCheckSpacing || refusal.Why == WhyRunQuotaExceeded):
		after := pollEvery // Nobody knows when the runs under way will end.
		if !refusal.RetryAt.IsZero() {
			after = refusal.RetryAt.Sub(a.Clock.Now())
		}
		retryLater(w, r, string(refusal.Why), refusals[refusal.Why], after)
	case refused && refusal.Why == WhyForbidden:
		httpx.WriteProblem(w, r, http.StatusForbidden, string(refusal.Why), refusals[refusal.Why])
	case refused:
		httpx.WriteProblem(w, r, http.StatusConflict, string(refusal.Why), refusals[refusal.Why])
	case limited:
		retryLater(w, r, string(limit.Limit), refusals[Why(limit.Limit)], limit.RetryAfter)
	case errors.Is(err, checks.ErrRunning):
		httpx.WriteProblem(w, r, http.StatusConflict, string(WhyCheckRunning), refusals[WhyCheckRunning])
	case errors.Is(err, checks.ErrNotAuthorised):
		httpx.WriteProblem(w, r, http.StatusConflict, string(WhyNoOwnershipProof), refusals[WhyNoOwnershipProof])
	case errors.Is(err, assets.ErrHostnameQuota):
		httpx.WriteProblem(w, r, http.StatusConflict, codeHostnameQuota, "The organisation has as many host names as its policy allows.")
	case errors.Is(err, errCaseQuota):
		httpx.WriteProblem(w, r, http.StatusConflict, codeCaseQuota, "The organisation would have more open cases than its policy allows.")
	case isFull:
		retryLater(w, r, auth.CodeRateLimited, fmt.Sprintf("The organisation would have more than %d findings within %d hours, which is the limit. Nothing was stored.",
			maxPeriodFindings, findingPeriod/time.Hour), full.until.Sub(a.Clock.Now()))
	case isBusy:
		retryLater(w, r, auth.CodeRateLimited, fmt.Sprintf("The organisation has changed cases %d times within %d hours, which is the limit. Nothing was changed.",
			maxPeriodActions, actionPeriod/time.Hour), busy.until.Sub(a.Clock.Now()))
	case isRejected:
		var v httpx.Validator
		v.Check(false, "target", rejections[rejected.Reason])
		v.Valid(w, r)
	default:
		httpx.ServerError(w, r, a.Logger, err)
	}
}

// answer runs fn in a transaction that only reads, and writes its answer or its error.
func answer[T any](a *API, w http.ResponseWriter, r *http.Request, status int, fn func(ctx context.Context, tx store.Tx, orgID uuid.UUID, who Caller) (T, error)) {
	c, who := a.caller(r.Context())
	var body T
	if err := a.Store.TenantTx(r.Context(), c.OrgID, func(ctx context.Context, tx store.Tx) (err error) {
		body, err = fn(ctx, tx, c.OrgID, who)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, body)
}

// arguments reads the policy and the vantage points, on which the next step of a case depends.
func (a *API) arguments(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, who Caller, f filter) ([]any, error) {
	around, err := around(ctx, tx, orgID, now, nil)
	if err != nil {
		return nil, err
	}
	return arguments(orgID, now, around.policy.Policy.QuorumM, around.available, who, f), nil
}

// ListCases serves a page of cases.
func (a *API) ListCases(w http.ResponseWriter, r *http.Request) {
	var v httpx.Validator
	q := httpx.ParseQuery(&v, r)
	order := defaultSort
	if q.Has("sort") {
		order = sortOrder(q.Get("sort"))
		_, known := sorts[order]
		v.Check(known, "sort", "Must be one of "+strings.Join(names(slices.Sorted(maps.Keys(sorts))), ", ")+".")
	}
	f := parseFilter(&v, q)
	page := httpx.ParseKeyPage(&v, q, append(slices.Clone(filterNames), "sort")...)
	bound := binding(order, f)
	var after *position
	if q.Has("cursor") {
		p, ok := parseCursor(page.After, bound)
		v.Check(ok, "cursor", "Must be a value of nextCursor from an earlier response with the same sort and filters.")
		after = &p
	}
	if !v.Valid(w, r) {
		return
	}
	answer(a, w, r, http.StatusOK, func(ctx context.Context, tx store.Tx, orgID uuid.UUID, who Caller) (list httpx.List[caseBody], err error) {
		now := a.now()
		args, err := a.arguments(ctx, tx, orgID, now, who, f)
		if err != nil {
			return list, err
		}
		places, err := listCases(ctx, tx, args, order, after, page.Limit)
		if err != nil {
			return list, err
		}
		shown := httpx.NewKeyList(places, page.Limit, func(p position) string { return p.cursor(bound) })
		ids := make([]uuid.UUID, len(shown.Items))
		for i, p := range shown.Items {
			ids[i] = p.ID
		}
		cases, err := queryCases(ctx, tx, orgID, `and c.id = any ($2) order by array_position($2, c.id)`, ids)
		if err != nil {
			return list, err
		}
		list.NextCursor = shown.NextCursor
		list.Items, _, err = caseBodies(ctx, tx, orgID, now, who, cases)
		return list, err
	})
}

// now is the time of the clock in the precision of the database.
func (s *Service) now() time.Time { return s.Clock.Now().Round(0).UTC().Truncate(time.Microsecond) }

// CountCases serves the numbers for the tabs, filters and groups of the list.
func (a *API) CountCases(w http.ResponseWriter, r *http.Request) {
	var v httpx.Validator
	q := httpx.ParseQuery(&v, r)
	f := parseFilter(&v, q)
	for name := range q {
		v.Check(slices.Contains(filterNames, name), name, "Unknown parameter.")
	}
	if !v.Valid(w, r) {
		return
	}
	answer(a, w, r, http.StatusOK, func(ctx context.Context, tx store.Tx, orgID uuid.UUID, who Caller) (counts, error) {
		args, err := a.arguments(ctx, tx, orgID, a.now(), who, f)
		if err != nil {
			return counts{}, err
		}
		return countCases(ctx, tx, args)
	})
}

func (a *API) writeDetail(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) {
	answer(a, w, r, status, func(ctx context.Context, tx store.Tx, orgID uuid.UUID, who Caller) (detailBody, error) {
		return detail(ctx, tx, orgID, a.now(), who, id)
	})
}

// GetCase serves everything on the page of a case.
func (a *API) GetCase(w http.ResponseWriter, r *http.Request) {
	if id, ok := httpx.PathID(w, r, "caseId"); ok {
		a.writeDetail(w, r, http.StatusOK, id)
	}
}

// ofCase reads the parameters of a list that belongs to a case.
func ofCase[P any](w http.ResponseWriter, r *http.Request, parse func(*httpx.Validator, map[string][]string, ...string) P) (id uuid.UUID, page P, ok bool) {
	if id, ok = httpx.PathID(w, r, "caseId"); !ok {
		return id, page, false
	}
	var v httpx.Validator
	page = parse(&v, httpx.ParseQuery(&v, r))
	return id, page, v.Valid(w, r)
}

func seqPage(v *httpx.Validator, q map[string][]string, filters ...string) httpx.SeqPage {
	return httpx.ParseSeqPage(v, q, filters...)
}

func timePage(v *httpx.Validator, q map[string][]string, filters ...string) httpx.Page {
	return httpx.ParsePage(v, q, filters...)
}

// ListFindings serves the findings that share a case, the newest first.
func (a *API) ListFindings(w http.ResponseWriter, r *http.Request) {
	id, page, ok := ofCase(w, r, seqPage)
	if !ok {
		return
	}
	answer(a, w, r, http.StatusOK, func(ctx context.Context, tx store.Tx, orgID uuid.UUID, _ Caller) (list httpx.List[findingBody], err error) {
		if _, err := getCase(ctx, tx, orgID, id); err != nil {
			return list, err
		}
		return findingBodies(ctx, tx, orgID, id, page)
	})
}

// ListRuns serves the runs of a case, the newest first.
func (a *API) ListRuns(w http.ResponseWriter, r *http.Request) {
	id, page, ok := ofCase(w, r, timePage)
	if !ok {
		return
	}
	answer(a, w, r, http.StatusOK, func(ctx context.Context, tx store.Tx, orgID uuid.UUID, _ Caller) (list httpx.List[checks.RunBody], err error) {
		if _, err := getCase(ctx, tx, orgID, id); err != nil {
			return list, err
		}
		runs, err := checks.RunsOfCase(ctx, tx, orgID, id, page)
		return httpx.NewList(runs, page.Limit, func(b checks.RunBody) httpx.Position { return httpx.Position{Time: b.CreatedAt, ID: b.ID} }), err
	})
}

// ListTimeline serves the ledger entries of a case, the newest first.
func (a *API) ListTimeline(w http.ResponseWriter, r *http.Request) {
	id, page, ok := ofCase(w, r, seqPage)
	if !ok {
		return
	}
	answer(a, w, r, http.StatusOK, func(ctx context.Context, tx store.Tx, orgID uuid.UUID, _ Caller) (list httpx.List[timelineBody], err error) {
		c, err := getCase(ctx, tx, orgID, id)
		if err != nil {
			return list, err
		}
		moves, err := movesOfCase(ctx, tx, orgID, id, c.Version)
		if err != nil {
			return list, err
		}
		return timeline(ctx, tx, orgID, &c.record, moves, page)
	})
}

// action returns the handler of something that a person or a program does to a case.
func (a *API) action(action Action, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "caseId")
		if !ok {
			return
		}
		var in struct {
			Version uint64 `json:"version"`
		}
		if !httpx.DecodeJSON(w, r, &in) {
			return
		}
		var v httpx.Validator
		v.Check(in.Version >= 1, "version", "Must be the version of the case that you have seen.")
		if !v.Valid(w, r) {
			return
		}
		c, who := a.caller(r.Context())
		if after, ok := a.actions.Allow(c.Actor.ID); !ok {
			retryLater(w, r, auth.CodeRateLimited, "Too many changes to cases. Try again later.", after)
			return
		}
		if err := a.act(r.Context(), c, who, id, action, in.Version); err != nil {
			a.fail(w, r, err)
			return
		}
		a.writeDetail(w, r, status, id)
	}
}

// findingRequest is CreateFindingRequest. The members of every kind of check are in one type; choose refuses those that do
// not belong to the kind.
type findingRequest struct {
	Target   string `json:"target"`
	Title    string `json:"title"`
	Severity string `json:"severity"`
	Check    struct {
		Kind     string    `json:"kind"`
		Port     *int      `json:"port"`
		Scheme   *string   `json:"scheme"`
		Path     *string   `json:"path"`
		Matcher  *string   `json:"matcher"`
		Contains *string   `json:"contains"`
		Defects  *[]string `json:"defects"`
	} `json:"check"`
}

// kinds has the members that each kind of check needs. The port of a path is optional.
var kinds = map[string][]string{
	"port": {"port"}, "path_with_matcher": {"scheme", "path", "matcher"}, "path_with_text": {"scheme", "path", "contains"},
	"certificate": {"port", "defects"}, "alias": {}, "none": {},
}

// parseFinding reads and judges everything about a finding except its target, which needs the domains. If it returns false it
// has written the response.
func (a *API) parseFinding(w http.ResponseWriter, r *http.Request) (in findingRequest, m Mapping, ok bool) {
	if !httpx.DecodeJSON(w, r, &in) {
		return in, m, false
	}
	var v httpx.Validator
	v.Check(in.Target != "" && len(in.Target) <= 4096, "target", "Must have 1 to 4096 bytes.")
	v.Text(in.Title, "title", maxTextLength)
	v.Check(cleanText(in.Title) != "" || in.Title == "", "title", "Must have a visible character.")
	v.Check(slices.Contains(names(evidence.Severities()), in.Severity), "severity", "Must be critical, high, medium, low or info.")
	c := in.Check
	needed, known := kinds[c.Kind]
	v.Check(known, "check.kind", "Must be port, path_with_matcher, path_with_text, certificate, alias or none.")
	if known {
		for _, member := range []struct {
			name  string
			given bool
		}{
			{"port", c.Port != nil}, {"scheme", c.Scheme != nil}, {"path", c.Path != nil}, {"matcher", c.Matcher != nil},
			{"contains", c.Contains != nil}, {"defects", c.Defects != nil},
		} {
			switch need := slices.Contains(needed, member.name); {
			case need:
				v.Check(member.given, "check."+member.name, "Is needed for this kind of check.")
			case member.name != "port" || !strings.HasPrefix(c.Kind, "path"):
				v.Check(!member.given, "check."+member.name, "Does not belong to this kind of check.")
			}
		}
	}
	if !v.Valid(w, r) {
		return in, m, false
	}
	path := HTTPPath{Scheme: value(c.Scheme), Port: value(c.Port), Path: value(c.Path)}
	var err error
	switch c.Kind {
	case "port":
		m, err = a.Mapper.Port(*c.Port)
	case "path_with_matcher":
		m, err = a.Mapper.PathWithMatcher(path, *c.Matcher)
	case "path_with_text":
		m, err = a.Mapper.PathContaining(path, *c.Contains)
	case "certificate":
		var defects []recipes.CertificateDefect
		for _, d := range *c.Defects {
			defects = append(defects, recipes.CertificateDefect(d))
		}
		m, err = a.Mapper.Certificate(*c.Port, defects...)
	case "alias":
		m, err = a.Mapper.DanglingAlias()
	default:
		return in, Unverifiable(), true
	}
	if err != nil {
		httpx.ServerError(w, r, a.Logger, err)
		return in, m, false
	}
	// A check that is not possible must not turn into a case that nobody can check without the person having said so. HTTPPath
	// leaves out port 0, which would then be taken for none.
	v.Check(c.Port == nil || *c.Port != 0, "check.port", "must be between 1 and 65535")
	switch m.Cause {
	case CauseRecipe:
		field, problem, _ := strings.Cut(m.Detail, ": ")
		switch field {
		case "matcher.pattern":
			field = "contains"
		case "port", "scheme", "path", "defects":
		default:
			field, problem = "", m.Detail
		}
		v.Check(false, strings.TrimSuffix("check."+field, "."), problem)
	case CauseMatcher:
		v.Check(false, "check.matcher", "Must be one of "+strings.Join(NamedMatchers(), ", ")+".")
	case CauseNotOffered:
		v.Check(false, "check.kind", "This version does not offer the recipe "+m.Detail+".")
	}
	return in, m, v.Valid(w, r)
}

type createdBody struct {
	Finding findingBody `json:"finding"`
	Case    caseBody    `json:"case"`
}

// CreateFinding adds a finding that somebody entered.
func (a *API) CreateFinding(w http.ResponseWriter, r *http.Request) {
	c, _ := a.caller(r.Context())
	if after, ok := a.manual.Allow(c.Actor.ID); !ok {
		retryLater(w, r, auth.CodeRateLimited, "Too many findings. Try again later.", after)
		return
	}
	in, m, ok := a.parseFinding(w, r)
	if !ok {
		return
	}
	f, opened, err := a.add(r.Context(), c, in.Target, in.Title, evidence.Severity(in.Severity), m)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if opened {
		status = http.StatusCreated
	}
	answer(a, w, r, status, func(ctx context.Context, tx store.Tx, orgID uuid.UUID, who Caller) (b createdBody, err error) {
		cased, err := getCase(ctx, tx, orgID, f.CaseID)
		if err != nil {
			return b, err
		}
		names, err := actorNames(ctx, tx, orgID, []evidence.Actor{f.ReceivedBy})
		if err != nil {
			return b, err
		}
		bodies, _, err := caseBodies(ctx, tx, orgID, a.now(), who, []*stored{cased})
		if err != nil {
			return b, err
		}
		return createdBody{newFindingBody(f, names), bodies[0]}, nil
	})
}

type existingBody struct {
	ID    uuid.UUID      `json:"id"`
	Title string         `json:"title"`
	State evidence.State `json:"state"`
}

type previewBody struct {
	Acceptable   bool           `json:"acceptable"`
	Hostname     string         `json:"hostname,omitempty"`
	NewHostname  *bool          `json:"newHostname,omitempty"`
	Ownership    *ownershipBody `json:"ownership,omitempty"`
	Mapping      *mappingBody   `json:"mapping,omitempty"`
	ExistingCase *existingBody  `json:"existingCase,omitempty"`
	Reason       Reason         `json:"reason,omitempty"`
}

// PreviewFinding says what CreateFinding would do.
func (a *API) PreviewFinding(w http.ResponseWriter, r *http.Request) {
	in, m, ok := a.parseFinding(w, r)
	if !ok {
		return
	}
	c, _ := a.caller(r.Context())
	p, err := a.preview(r.Context(), c.OrgID, in.Target, in.Title, evidence.Severity(in.Severity), m)
	if rejected, ok := errors.AsType[rejection](err); ok && rejected.Reason != ReasonMissingTarget {
		httpx.WriteJSON(w, http.StatusOK, previewBody{Reason: rejected.Reason})
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	b := previewBody{
		Acceptable: true, Hostname: p.hostname, NewHostname: &p.newHostname, Ownership: new(newOwnershipBody(p.ownership)), Mapping: new(newMappingBody(m, p.hostname)),
	}
	if p.existing != nil {
		b.ExistingCase = &existingBody{p.existing.ID, p.existing.Title, p.existing.State}
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

type rejectedLineBody struct {
	Line   int    `json:"line"`
	Reason Reason `json:"reason"`
}

type uploadBody struct {
	SHA256      evidence.Digest    `json:"sha256"`
	Accepted    int                `json:"accepted"`
	OpenedCases int                `json:"openedCases"`
	Joined      int                `json:"joined"`
	Rejected    int                `json:"rejected"`
	Rejections  []rejectedLineBody `json:"rejections"`
}

// UploadNuclei adds the findings in a file of nuclei.
func (a *API) UploadNuclei(w http.ResponseWriter, r *http.Request) {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != contentTypeJSONLines {
		httpx.WriteProblem(w, r, http.StatusUnsupportedMediaType, httpx.CodeUnsupportedMediaType, "The request body must have the content type "+contentTypeJSONLines+".")
		return
	}
	c, _ := a.caller(r.Context())
	leave, ok := a.slots.enter(c.OrgID)
	if !ok {
		retryLater(w, r, auth.CodeRateLimited, "Other files are being read. Try again in a moment.", uploadRetryAfter)
		return
	}
	defer leave()
	if after, ok := a.uploads.Allow(c.Actor.ID); !ok {
		retryLater(w, r, auth.CodeRateLimited, "Too many files. Try again later.", after)
		return
	}
	// The body is read while the slot is taken, so the time for it is limited apart.
	control := http.NewResponseController(w)
	if err := errors.Join(control.SetReadDeadline(time.Now().Add(uploadReadTime)), control.SetWriteDeadline(time.Now().Add(uploadWorkTime+uploadAnswerTime))); err != nil {
		httpx.ServerError(w, r, a.Logger, fmt.Errorf("allow the upload more time: %w", err))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), uploadWorkTime)
	defer cancel()
	body := &trackedReader{r: r}
	out, err := a.upload(ctx, c, body)
	_, tooLarge := errors.AsType[*http.MaxBytesError](err)
	switch {
	case tooLarge, errors.Is(err, ErrUploadTooLarge):
		w.Header().Set("Connection", "close")
		httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, httpx.CodeBodyTooLarge, fmt.Sprintf("The file must not exceed %d bytes.", MaxUploadBytes))
	case errors.Is(err, ErrUploadTooManyLines):
		w.Header().Set("Connection", "close")
		httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, codeTooManyLines, fmt.Sprintf("The file must not have more than %d lines.", MaxUploadLines))
	case body.failed:
		w.Header().Set("Connection", "close")
		httpx.WriteProblem(w, r, http.StatusBadRequest, httpx.CodeInvalidJSON, "The request body could not be read.")
	case err != nil:
		a.fail(w, r, err)
	default:
		b := uploadBody{
			SHA256: out.SHA256, Accepted: out.Opened + out.Joined, OpenedCases: out.Opened, Joined: out.Joined, Rejected: len(out.Rejected),
			Rejections: []rejectedLineBody{},
		}
		for _, line := range out.Rejected {
			b.Rejections = append(b.Rejections, rejectedLineBody(line))
		}
		httpx.WriteJSON(w, http.StatusOK, b)
	}
}

// trackedReader remembers whether reading the body of a request failed, which is not the fault of the server.
type trackedReader struct {
	r      *http.Request
	failed bool
}

func (t *trackedReader) Read(p []byte) (int, error) {
	n, err := t.r.Body.Read(p)
	t.failed = t.failed || err != nil && !errors.Is(err, io.EOF)
	return n, err
}
