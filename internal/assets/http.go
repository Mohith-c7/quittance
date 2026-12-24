package assets

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/store"
)

// The codes of problems. Those of a LimitError are in internal/checks.
const (
	codeDomainExists   = "domain_exists"
	codeDomainQuota    = "domain_quota_exceeded"
	codeHostnameExists = "hostname_exists"
	codeHostnameQuota  = "hostname_quota_exceeded"
	codeHostnameInUse  = "hostname_in_use"
	codeCheckRunning   = "check_running"
)

// API has the handlers of this package.
type API struct {
	*Service
	caller func(context.Context) ledger.Caller
}

// NewAPI returns the handlers.
func NewAPI(s *Service, caller func(context.Context) ledger.Caller) *API {
	return &API{Service: s, caller: caller}
}

type missesBody struct {
	Count int `json:"count"`
	Limit int `json:"limit"`
}

type proofBody struct {
	State         proofState  `json:"state"`
	ChecksAllowed bool        `json:"checksAllowed"`
	ValidUntil    *time.Time  `json:"validUntil,omitempty"`
	Misses        *missesBody `json:"misses,omitempty"`
	Entry         *uint64     `json:"entry,omitempty"`
}

type domainBody struct {
	ID           uuid.UUID       `json:"id"`
	Name         string          `json:"name"`
	Proof        proofBody       `json:"proof"`
	LastCheck    *checks.Summary `json:"lastCheck,omitempty"`
	Hostnames    int             `json:"hostnames"`
	BlockedCases int             `json:"blockedCases"`
	AddedAt      time.Time       `json:"addedAt"`
}

func newDomainBody(d domainRow, now time.Time, last *checks.Summary, blocked int) domainBody {
	b := domainBody{
		ID: d.DomainID, Name: d.Domain, LastCheck: last, Hostnames: d.Hostnames, BlockedCases: blocked, AddedAt: d.AddedAt.UTC(),
		Proof: proofBody{State: d.Shown, ChecksAllowed: d.checksAllowed(now), Entry: d.DecidedSeq},
	}
	if d.ExpiresAt != nil && d.State != failed { // One that has failed did not last that long. Its entry has the time.
		b.Proof.ValidUntil = new(d.ExpiresAt.UTC())
	}
	if d.Shown == failing {
		b.Proof.Misses = &missesBody{Count: d.Misses, Limit: MissLimit}
	}
	return b
}

type recordBody struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

type domainCheckResult struct {
	Vantage       checks.VantageReference   `json:"vantage"`
	State         checks.ResultState        `json:"state"`
	Outcome       evidence.Outcome          `json:"outcome,omitempty"`
	OutcomeReason string                    `json:"outcomeReason,omitempty"`
	NameServers   *[]recipes.NameServerFact `json:"nameServers,omitempty"`
}

type domainCheck struct {
	Summary checks.Summary      `json:"summary"`
	Entry   uint64              `json:"entry,omitempty"`
	Results []domainCheckResult `json:"results"`
}

type domainDetail struct {
	Domain       domainBody         `json:"domain"`
	Record       recordBody         `json:"record"`
	IssuedEntry  uint64             `json:"issuedEntry"`
	AddedBy      actor              `json:"addedBy"`
	LastCheck    *domainCheck       `json:"lastCheck,omitempty"`
	RunningCheck *checks.RunningRun `json:"runningCheck,omitempty"`
	NextCheckAt  *time.Time         `json:"nextCheckAt,omitempty"`
}

// detail returns pgx.ErrNoRows, wrapped, if the organisation does not have the domain.
func (a *API) detail(ctx context.Context, orgID, id uuid.UUID) (d domainDetail, err error) {
	now := a.clk.Now()
	err = a.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		row, err := getDomain(ctx, tx, orgID, now, id)
		if err != nil {
			return err
		}
		all, err := checks.OwnershipRuns(ctx, tx, orgID, []uuid.UUID{id})
		if err != nil {
			return err
		}
		blocked, err := a.cases.BlockedCases(ctx, tx, orgID, now, []uuid.UUID{id})
		if err != nil {
			return err
		}
		runs := all[id]
		d = domainDetail{
			Domain:      newDomainBody(row, now, runs.Last, blocked[id]),
			Record:      recordBody{"TXT", challengeLabel + row.Domain, row.Challenge},
			IssuedEntry: row.IssuedSeq, AddedBy: row.AddedBy, RunningCheck: runs.Running,
		}
		if runs.Running == nil && row.NextCheckAt != nil {
			d.NextCheckAt = new(row.NextCheckAt.UTC())
		}
		if runs.Last == nil {
			return nil
		}
		results, err := checks.Results(ctx, tx, orgID, runs.Last.RunID)
		if err != nil {
			return err
		}
		d.LastCheck = &domainCheck{Summary: *runs.Last, Entry: runs.Last.Entry, Results: []domainCheckResult{}}
		for _, r := range results {
			b := domainCheckResult{Vantage: r.Vantage, State: r.State}
			if o := r.Observation; o != nil {
				facts, err := checks.ParseFacts(o.Facts)
				if err != nil {
					return err
				}
				if facts.NameServers == nil {
					facts.NameServers = []recipes.NameServerFact{} // Not null.
				}
				b.Outcome, b.OutcomeReason, b.NameServers = o.Outcome, o.OutcomeReason, &facts.NameServers
			}
			d.LastCheck.Results = append(d.LastCheck.Results, b)
		}
		return nil
	})
	return d, err
}

// writeDetail answers a request that has changed something, or only reads, with the domain.
func (a *API) writeDetail(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) {
	d, err := a.detail(r.Context(), a.caller(r.Context()).OrgID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, d)
}

// fail writes the problem that an error stands for.
func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	limit, limited := errors.AsType[*checks.LimitError](err)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.WriteNotFound(w, r)
	case errors.Is(err, errDomainExists):
		httpx.WriteProblem(w, r, http.StatusConflict, codeDomainExists, "The organisation has this domain already.")
	case errors.Is(err, errDomainQuota):
		httpx.WriteProblem(w, r, http.StatusConflict, codeDomainQuota, "The organisation has "+strconv.Itoa(MaxDomains)+" domains, and cannot have more.")
	case errors.Is(err, errHostnameExists):
		httpx.WriteProblem(w, r, http.StatusConflict, codeHostnameExists, "The organisation has this host name already.")
	case errors.Is(err, errHostnameQuota):
		httpx.WriteProblem(w, r, http.StatusConflict, codeHostnameQuota, "The organisation has as many host names as its policy allows.")
	case errors.Is(err, errHostnameInUse):
		httpx.WriteProblem(w, r, http.StatusConflict, codeHostnameInUse, "There is a case about this host name.")
	case errors.Is(err, checks.ErrRunning):
		httpx.WriteProblem(w, r, http.StatusConflict, codeCheckRunning, "A check of this domain is under way.")
	case limited:
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(limit.RetryAfter.Seconds()))))
		detail := "The organisation has started as many runs as its policy allows."
		if limit.Limit == checks.LimitSpacing {
			detail = "This domain was checked a short time ago."
		}
		httpx.WriteProblem(w, r, http.StatusTooManyRequests, string(limit.Limit), detail)
	default:
		httpx.ServerError(w, r, a.logger, err)
	}
}

// parseList reads the parameters that both lists have.
func parseList(r *http.Request, filters ...string) (v httpx.Validator, page httpx.KeyPage, search, state string) {
	q := httpx.ParseQuery(&v, r)
	page = httpx.ParseKeyPage(&v, q, append(filters, "q")...)
	if q.Has("q") {
		search = q.Get("q")
		v.Text(search, "q", 200)
	}
	if q.Has("proofState") {
		state = q.Get("proofState")
		_, known := stateRank[proofState(state)]
		v.Check(known, "proofState", "Must be not_proven, proven, failing or expired.")
	}
	return v, page, search, state
}

// ListDomains serves the domains, first those whose proof needs attention.
func (a *API) ListDomains(w http.ResponseWriter, r *http.Request) {
	v, page, search, state := parseList(r, "proofState")
	if !v.Valid(w, r) {
		return
	}
	orgID, now := a.caller(r.Context()).OrgID, a.clk.Now()
	var domains []domainRow
	var runs map[uuid.UUID]checks.DomainRuns
	var blocked map[uuid.UUID]int
	if err := a.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
		if domains, err = listDomains(ctx, tx, orgID, now, proofState(state), search, page); err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(domains))
		for _, d := range domains {
			ids = append(ids, d.DomainID)
		}
		if runs, err = checks.OwnershipRuns(ctx, tx, orgID, ids); err != nil {
			return err
		}
		blocked, err = a.cases.BlockedCases(ctx, tx, orgID, now, ids)
		return err
	}); err != nil {
		httpx.ServerError(w, r, a.logger, err)
		return
	}
	list := httpx.NewKeyList(domains, page.Limit, domainRow.listKey)
	body := httpx.List[domainBody]{Items: []domainBody{}, NextCursor: list.NextCursor}
	for _, d := range list.Items {
		body.Items = append(body.Items, newDomainBody(d, now, runs[d.DomainID].Last, blocked[d.DomainID]))
	}
	httpx.WriteJSON(w, http.StatusOK, body)
}

// AddDomain adds a domain with a new challenge.
func (a *API) AddDomain(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	name, problem := normaliseDomain(in.Name)
	var v httpx.Validator
	v.Check(problem == "", "name", problem)
	if !v.Valid(w, r) {
		return
	}
	id, err := a.addDomain(r.Context(), a.caller(r.Context()), name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeDetail(w, r, http.StatusCreated, id)
}

// GetDomain serves one domain with the record to publish and the last check.
func (a *API) GetDomain(w http.ResponseWriter, r *http.Request) {
	if id, ok := httpx.PathID(w, r, "domainId"); ok {
		a.writeDetail(w, r, http.StatusOK, id)
	}
}

// RemoveDomain ends the proof of a domain and removes it.
func (a *API) RemoveDomain(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "domainId")
	if !ok {
		return
	}
	if err := a.removeDomain(r.Context(), a.caller(r.Context()), id); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CheckDomain starts an ownership run.
func (a *API) CheckDomain(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "domainId")
	if !ok {
		return
	}
	if err := a.checkNow(r.Context(), a.caller(r.Context()).OrgID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeDetail(w, r, http.StatusAccepted, id)
}

type hostnameBody struct {
	ID            uuid.UUID  `json:"id"`
	Name          string     `json:"name"`
	Origin        string     `json:"origin"`
	AddedBy       actor      `json:"addedBy"`
	AddedAt       time.Time  `json:"addedAt"`
	OpenCases     int        `json:"openCases"`
	LastCheckedAt *time.Time `json:"lastCheckedAt,omitempty"`
}

func newHostnameBody(h hostnameRow, last map[string]time.Time, open map[string]int) hostnameBody {
	b := hostnameBody{ID: h.ID, Name: h.Name, Origin: h.Origin, AddedBy: h.AddedBy, AddedAt: h.AddedAt.UTC(), OpenCases: open[h.Name]}
	if at, ok := last[h.Name]; ok {
		b.LastCheckedAt = &at
	}
	return b
}

// ListHostnames serves the host names of a domain by name.
func (a *API) ListHostnames(w http.ResponseWriter, r *http.Request) {
	domainID, ok := httpx.PathID(w, r, "domainId")
	if !ok {
		return
	}
	v, page, search, _ := parseList(r)
	if !v.Valid(w, r) {
		return
	}
	orgID := a.caller(r.Context()).OrgID
	var hostnames []hostnameRow
	var last map[string]time.Time
	var open map[string]int
	if err := a.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) error {
		if _, err := getProof(ctx, tx, orgID, domainID); err != nil {
			return err
		}
		var err error
		if hostnames, err = listHostnames(ctx, tx, orgID, domainID, search, page); err != nil {
			return err
		}
		names := make([]string, 0, len(hostnames))
		for _, h := range hostnames {
			names = append(names, h.Name)
		}
		if last, err = checks.LastChecked(ctx, tx, orgID, names); err != nil {
			return err
		}
		open, err = a.cases.OpenCases(ctx, tx, orgID, names)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	list := httpx.NewKeyList(hostnames, page.Limit, func(h hostnameRow) string { return h.Name })
	body := httpx.List[hostnameBody]{Items: []hostnameBody{}, NextCursor: list.NextCursor}
	for _, h := range list.Items {
		body.Items = append(body.Items, newHostnameBody(h, last, open))
	}
	httpx.WriteJSON(w, http.StatusOK, body)
}

// AddHostname adds a host name under a domain.
func (a *API) AddHostname(w http.ResponseWriter, r *http.Request) {
	domainID, ok := httpx.PathID(w, r, "domainId")
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	name, err := netguard.NormaliseHostname(in.Name)
	switch {
	case errors.Is(err, netguard.ErrIPAddress):
		v.Check(false, "name", "Must be a host name, not an IP address.")
	case err != nil:
		v.Check(false, "name", "Must be a host name such as www.example.com.")
	}
	if !v.Valid(w, r) {
		return
	}
	c := a.caller(r.Context())
	id, err := a.addHostname(r.Context(), c, domainID, name)
	if errors.Is(err, errOtherDomain) {
		v.Check(false, "name", "Must be this domain or a name under it, and not belong to a longer domain of the organisation.")
		v.Valid(w, r)
		return
	}
	var row hostnameRow
	var last map[string]time.Time
	var open map[string]int
	if err == nil {
		err = a.st.TenantTx(r.Context(), c.OrgID, func(ctx context.Context, tx store.Tx) (err error) {
			if row, err = getHostname(ctx, tx, c.OrgID, domainID, id); err != nil {
				return err
			}
			if last, err = checks.LastChecked(ctx, tx, c.OrgID, []string{name}); err != nil {
				return err
			}
			open, err = a.cases.OpenCases(ctx, tx, c.OrgID, []string{name})
			return err
		})
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, newHostnameBody(row, last, open))
}

// RemoveHostname removes a host name.
func (a *API) RemoveHostname(w http.ResponseWriter, r *http.Request) {
	domainID, ok := httpx.PathID(w, r, "domainId")
	if !ok {
		return
	}
	id, ok := httpx.PathID(w, r, "hostnameId")
	if !ok {
		return
	}
	if err := a.removeHostname(r.Context(), a.caller(r.Context()), domainID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
