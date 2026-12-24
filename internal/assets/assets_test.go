package assets_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/assets"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

func TestMain(m *testing.M) { testutil.Main(m) }

const (
	published = recipes.ReasonValuePublished
	absent    = recipes.ReasonValueAbsent
	unclear   = recipes.ReasonResolverFailure
)

type env struct {
	*fakevantage.Installation
	t        *testing.T
	assets   *assets.Service
	api      *assets.API
	org      uuid.UUID
	user     uuid.UUID
	vantages []*fakevantage.Vantage
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{Installation: fakevantage.New(t), t: t}
	e.assets = e.newAssets(e.Checks)
	e.api = assets.NewAPI(e.assets, func(context.Context) ledger.Caller {
		return ledger.Caller{OrgID: e.org, UserID: e.user, Actor: evidence.Actor{Type: evidence.ActorUser, ID: e.user.String(), AuthMethod: evidence.AuthSession}}
	})
	e.org, e.user = e.NewOrg(nil), uuid.NewV7()
	if _, err := e.DB.Pool.Exec(e.Context(), `
		insert into users (id, email, display_name, password_hash, created_at) values ($1, 'ada@example.com', 'Ada', '$argon2id$x', now())`, e.user); err != nil {
		t.Fatal(err)
	}
	e.vantages = e.EnrolThree()
	return e
}

// newAssets connects a service as the server does.
func (e *env) newAssets(c *checks.Service) *assets.Service {
	a := assets.New(assets.Options{Store: e.DB.Store, Clock: e.Clock, Ledger: e.Ledger, Checks: c, Logger: e.Logger()})
	c.SetAuthority(a)
	c.Handle(evidence.PurposeOwnership, a)
	c.Handle(evidence.PurposeReproduce, noCases{})
	return a
}

// noCases takes the verdicts of runs that stand for those of cases.
type noCases struct{}

func (noCases) ConcludeRun(context.Context, store.Tx, *ledger.Writer, *checks.Conclusion) (checks.Effect, error) {
	return checks.Effect{Applied: true}, nil
}

func (e *env) sweep() {
	e.t.Helper()
	if err := errors.Join(e.Checks.Sweep(e.Context(), e.org), e.assets.Sweep(e.Context(), e.org)); err != nil {
		e.t.Fatal(err)
	}
}

type answer struct {
	t      *testing.T
	status int
	header http.Header
	json   map[string]any
}

// call sends a request to a handler. ids are the values of the parameters domainId and hostnameId.
func (e *env) call(h http.HandlerFunc, query, body string, ids ...string) answer {
	e.t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/"+query, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for i, id := range ids {
		r.SetPathValue([]string{"domainId", "hostnameId"}[i], id)
	}
	w := httptest.NewRecorder()
	h(w, r)
	a := answer{t: e.t, status: w.Code, header: w.Header()}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &a.json); err != nil {
			e.t.Fatal(err)
		}
	}
	return a
}

func (a answer) want(status int, code string) answer {
	a.t.Helper()
	if got, _ := a.json["code"].(string); a.status != status || got != code {
		a.t.Fatalf("answer = %d %v, want %d %s", a.status, a.json, status, code)
	}
	return a
}

func (a answer) at(path string) any {
	var v any = a.json
	for name := range strings.SplitSeq(path, ".") {
		v, _ = v.(map[string]any)[name]
	}
	return v
}

func (a answer) names() (names []string) {
	for _, item := range a.json["items"].([]any) {
		names = append(names, item.(map[string]any)["name"].(string))
	}
	return names
}

func (e *env) add(name string) string {
	e.t.Helper()
	return e.call(e.api.AddDomain, "", fmt.Sprintf(`{"name":%q}`, name)).want(201, "").at("domain.id").(string)
}

func (e *env) detail(id string) answer {
	e.t.Helper()
	return e.call(e.api.GetDomain, "", "", id).want(200, "")
}

// proof describes the proof of a domain: its state, whether checks are allowed, and the misses.
func (e *env) proof(id string) string {
	e.t.Helper()
	d := e.detail(id)
	s := fmt.Sprint(d.at("domain.proof.state"), " ", d.at("domain.proof.checksAllowed"))
	if m, ok := d.at("domain.proof.misses").(map[string]any); ok {
		s += fmt.Sprintf(" %v/%v", m["count"], m["limit"])
	}
	return s
}

// observe lets every vantage point do the check that is waiting, with this result.
func (e *env) observe(reasons ...recipes.Reason) {
	e.t.Helper()
	for i, v := range e.vantages {
		v.Work(reasons[i%len(reasons)])
	}
}

// check asks for a check now and lets the vantage points do it.
func (e *env) check(id string, reasons ...recipes.Reason) {
	e.t.Helper()
	e.Clock.Advance(time.Minute)
	e.call(e.api.CheckDomain, "", "", id).want(202, "")
	e.observe(reasons...)
}

// events returns the ownership entries of the ledger.
func (e *env) events(org uuid.UUID) (events []*evidence.OwnershipProof) {
	for _, entry := range e.Entries(org) {
		if p, ok := entry.Predicate.(*evidence.OwnershipProof); ok {
			events = append(events, p)
		}
	}
	return events
}

func (e *env) wantEvents(want ...evidence.OwnershipEventType) {
	e.t.Helper()
	var got []evidence.OwnershipEventType
	for _, p := range e.events(e.org) {
		got = append(got, p.Event)
	}
	if !reflect.DeepEqual(got, want) {
		e.t.Errorf("events = %q, want %q", got, want)
	}
}

func TestAddingADomain(t *testing.T) {
	e := newEnv(t)
	d := e.call(e.api.AddDomain, "", `{"name":"B\u00dcCHER.Example."}`).want(201, "")
	if d.at("domain.name") != "xn--bcher-kva.example" || d.at("record.name") != "_quittance-challenge.xn--bcher-kva.example" || d.at("record.type") != "TXT" ||
		d.at("domain.proof.state") != "not_proven" || d.at("domain.proof.checksAllowed") != false || d.at("addedBy.name") != "Ada" ||
		d.at("nextCheckAt") != "2026-12-24T09:15:00Z" {
		t.Errorf("domain = %v", d.json)
	}
	value := d.at("record.value").(string)
	events := e.events(e.org)
	if len(events) != 1 || events[0].Event != evidence.OwnershipIssued || events[0].ChallengeDigest != evidence.DigestOf([]byte(value)) ||
		events[0].Actor.ID != e.user.String() || float64(events[0].Ledger.Seq) != d.at("issuedEntry") {
		t.Errorf("events = %+v", events)
	}
	e.call(e.api.AddDomain, "", `{"name":"xn--bcher-kva.example"}`).want(409, "domain_exists")
	for name, part := range map[string]string{
		"": "domain name", "com": "suffix", "co.uk": "suffix", "github.io": "suffix", "localhost": "suffix", "192.0.2.1": "IP address", "2001:db8::1": "IP address",
		"*.example.com": "domain name", "https://example.com": "domain name", "exa mple.com": "domain name",
		strings.Repeat("a.", 118) + "example": "too long",
	} {
		a := e.call(e.api.AddDomain, "", fmt.Sprintf(`{"name":%q}`, name)).want(422, "validation_failed")
		if message := a.json["errors"].([]any)[0].(map[string]any); message["field"] != "name" || !strings.Contains(message["message"].(string), part) {
			t.Errorf("%q: %v", name, message)
		}
	}
	if got := len(e.events(e.org)); got != 1 {
		t.Errorf("%d events", got)
	}
}

func TestLifeOfAProof(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	e.call(e.api.AddHostname, "", `{"name":"www.example.com"}`, id).want(201, "")
	// Nobody can prove it with less than the quorum.
	e.check(id, published, absent, absent)
	e.check(id, published, unclear, unclear)
	e.check(id, absent)
	if got := e.proof(id); got != "not_proven false" {
		t.Errorf("proof = %s", got)
	}
	e.wantEvents(evidence.OwnershipIssued)
	last := e.detail(id)
	if last.at("lastCheck.entry") != nil || last.at("lastCheck.summary.verdict") != "not_exposed" || len(last.at("lastCheck.results").([]any)) != 3 {
		t.Errorf("last check = %v", last.at("lastCheck"))
	}

	e.check(id, published, published, unclear)
	if got := e.proof(id); got != "proven true" {
		t.Errorf("proof = %s", got)
	}
	proven := e.Clock.Now()
	d := e.detail(id)
	if want := proven.Add(30 * 24 * time.Hour).Format(time.RFC3339); d.at("domain.proof.validUntil") != want || d.at("nextCheckAt") != proven.Add(23*time.Hour).Format(time.RFC3339) {
		t.Errorf("domain = %v", d.json)
	}
	if d.at("domain.proof.entry") != d.at("lastCheck.entry") || d.at("lastCheck.entry") == nil {
		t.Errorf("entries: %v and %v", d.at("domain.proof.entry"), d.at("lastCheck.entry"))
	}
	e.check(id, published)
	e.wantEvents(evidence.OwnershipIssued, evidence.OwnershipVerified, evidence.OwnershipRenewed)

	// It fails with the third miss in a row and not before. A check that cannot tell neither counts nor resets.
	renewed := e.detail(id).at("domain.proof.validUntil")
	e.check(id, absent)
	e.check(id, absent, absent, unclear)
	if got := e.proof(id); got != "failing true 2/3" {
		t.Errorf("proof = %s", got)
	}
	e.check(id, unclear)
	e.check(id, absent, published, absent)
	if got := e.proof(id); got != "failing true 2/3" {
		t.Errorf("proof after checks that could not tell = %s", got)
	}
	e.check(id, published)
	if got := e.proof(id); got != "proven true" {
		t.Errorf("proof = %s", got)
	}
	for range assets.MissLimit {
		e.check(id, absent)
	}
	if got := e.proof(id); got != "failing false 3/3" {
		t.Errorf("proof = %s", got)
	}
	e.check(id, absent) // No further entry.
	if got := e.proof(id); got != "failing false 3/3" {
		t.Errorf("proof = %s", got)
	}
	e.wantEvents(evidence.OwnershipIssued, evidence.OwnershipVerified, evidence.OwnershipRenewed, evidence.OwnershipRenewed, evidence.OwnershipFailed)
	if got := e.detail(id).at("domain.proof.validUntil"); got == renewed || got != nil {
		t.Errorf("a proof that has failed is valid until %v", got)
	}
	e.check(id, published)
	if got := e.proof(id); got != "proven true" {
		t.Errorf("proof = %s", got)
	}
	e.wantEvents(evidence.OwnershipIssued, evidence.OwnershipVerified, evidence.OwnershipRenewed, evidence.OwnershipRenewed, evidence.OwnershipFailed, evidence.OwnershipVerified)

	// The recipient of the ledger comes to the same conclusions.
	if r := e.Verify(e.org); r.Observations != 5*3 {
		t.Errorf("%d observations support the entries", r.Observations)
	}
}

func TestValidityFollowsThePolicy(t *testing.T) {
	e := newEnv(t)
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Policy.ProofValiditySeconds = evidence.MaxProofValiditySeconds })
	id := e.add("example.com")
	e.check(id, published)
	if want := e.Clock.Now().Add(90 * 24 * time.Hour).Format(time.RFC3339); e.detail(id).at("domain.proof.validUntil") != want {
		t.Errorf("valid until %v, want %s", e.detail(id).at("domain.proof.validUntil"), want)
	}
	// A proof keeps its end until it is renewed.
	before := e.detail(id).at("domain.proof.validUntil")
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Policy.ProofValiditySeconds = 2 * 24 * 60 * 60 })
	if e.detail(id).at("domain.proof.validUntil") != before {
		t.Error("a change of the policy has moved the end")
	}
	e.check(id, published)
	if want := e.Clock.Now().Add(48 * time.Hour).Format(time.RFC3339); e.detail(id).at("domain.proof.validUntil") != want {
		t.Errorf("valid until %v, want %s", e.detail(id).at("domain.proof.validUntil"), want)
	}
	e.Verify(e.org)
}

func TestExpiry(t *testing.T) {
	e := newEnv(t)
	// The shortest validity ends together with the time for which hosts may be checked without another look at the record.
	const validity = 48 * time.Hour
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Policy.ProofValiditySeconds = int64(validity / time.Second) })
	id := e.add("example.com")
	e.check(id, published)
	// Nobody looks until the proof ends, at its time.
	ends := e.Clock.Now().Add(validity)
	e.Clock.Set(ends.Add(-time.Microsecond))
	if got := e.proof(id); got != "proven true" {
		t.Errorf("proof = %s", got)
	}
	e.Clock.Set(ends)
	if got := e.proof(id); got != "expired false" { // Before any entry says so.
		t.Errorf("proof = %s", got)
	}
	if got := e.call(e.api.ListDomains, "?proofState=expired", "").names(); len(got) != 1 {
		t.Errorf("expired = %q", got)
	}
	e.wantEvents(evidence.OwnershipIssued, evidence.OwnershipVerified)
	e.sweep()
	e.sweep()
	e.wantEvents(evidence.OwnershipIssued, evidence.OwnershipVerified, evidence.OwnershipExpired)
	if got := e.proof(id); got != "expired false" {
		t.Errorf("proof = %s", got)
	}
	e.observe(published) // The sweep has started a check.
	if got := e.proof(id); got != "proven true" {
		t.Errorf("proof = %s", got)
	}
	e.wantEvents(evidence.OwnershipIssued, evidence.OwnershipVerified, evidence.OwnershipExpired, evidence.OwnershipVerified)

	// A run that is concluded after the end, before a sweep, records the end first.
	ends = e.Clock.Now().Add(validity)
	e.Clock.Set(ends.Add(-time.Minute))
	e.call(e.api.CheckDomain, "", "", id).want(202, "")
	e.Clock.Set(ends)
	e.observe(published)
	e.wantEvents(evidence.OwnershipIssued, evidence.OwnershipVerified, evidence.OwnershipExpired, evidence.OwnershipVerified, evidence.OwnershipExpired, evidence.OwnershipVerified)
	e.Verify(e.org)
}

// The scheduler alone keeps a proof valid, with a check at least every day.
func TestDailyRenewal(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	checked := []time.Time{e.Clock.Now()}
	for e.Clock.Now().Sub(checked[0]) < 4*24*time.Hour {
		e.Clock.Advance(20 * time.Minute)
		e.sweep()
		if job := e.vantages[0].Lease(); job != nil {
			if err := e.vantages[0].Answer(*job, e.vantages[0].Result(published)); err != nil {
				t.Fatal(err)
			}
			e.vantages[1].Work(published)
			e.vantages[2].Work(published)
			if gap := e.Clock.Now().Sub(checked[len(checked)-1]); gap > 24*time.Hour {
				t.Errorf("%s between two checks", gap)
			}
			checked = append(checked, e.Clock.Now())
		}
	}
	if len(checked) < 5 || e.proof(id) != "proven true" {
		t.Errorf("%d checks, proof %s", len(checked)-1, e.proof(id))
	}
	e.Verify(e.org)
}

// try asks for a run of a case that checks a port of the target.
func (e *env) try(target string) error {
	return e.Write(e.org, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		_, err := e.Checks.Create(ctx, tx, w, checks.Request{
			Subject: checks.Subject{Purpose: evidence.PurposeReproduce, Target: target, Params: []byte(`{"port":22}`), CaseID: uuid.NewV7()},
			Recipe:  evidence.Recipe{ID: "tcp.port_open", Version: 1}, Attempt: 1, AnswersState: "new", AnswersSeq: w.Head().Seq,
		})
		return err
	})
}

// Hosts are checked only for two days after the record was last seen, however long the proof is valid, and whatever the reason is
// that nobody could tell since then.
func TestHostsAreCheckedOnlyWhileTheRecordIsSeen(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	e.call(e.api.AddHostname, "", `{"name":"www.example.com"}`, id).want(201, "")
	e.check(id, published)
	validUntil := e.detail(id).at("domain.proof.validUntil")
	seen := e.Clock.Now()
	e.Clock.Set(seen.Add(47 * time.Hour))
	e.check(id, unclear) // It does not count as seen.
	e.Clock.Set(seen.Add(48*time.Hour - checks.StartDelay))
	if err := e.try("www.example.com"); err != nil {
		t.Errorf("just before the end: %v", err)
	}
	if got := e.proof(id); got != "proven true" {
		t.Errorf("proof = %s", got)
	}
	e.Clock.Set(seen.Add(48 * time.Hour))
	if got := e.proof(id); got != "proven false" || e.detail(id).at("domain.proof.validUntil") != validUntil {
		t.Errorf("proof = %s", got)
	}
	if job := e.vantages[0].Lease(); job != nil {
		t.Errorf("a job that was made before is leased: %+v", job)
	}
	if err := e.try("www.example.com"); !errors.Is(err, checks.ErrNotAuthorised) {
		t.Errorf("a new run: %v", err)
	}
	// The proof has not ended, so it is renewed as soon as the record is seen again.
	e.check(id, published)
	if got := e.proof(id); got != "proven true" {
		t.Errorf("proof = %s", got)
	}
	if err := e.try("www.example.com"); err != nil {
		t.Errorf("after the renewal: %v", err)
	}
	e.wantEvents(evidence.OwnershipIssued, evidence.OwnershipVerified, evidence.OwnershipRenewed)
	e.Verify(e.org)
}

// The checks of valid proofs do not wait for a quota that the organisation sets and other domains use up. The other domains get
// their turn one after the other, and the log does not repeat itself in every round.
func TestDueChecksUnderAQuota(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	e.check(id, published)
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Quotas.MaxRunsPerHour, s.Quotas.MaxPendingRuns = 1, 1 })
	e.Clock.Advance(20 * time.Hour)
	for i := range 3 {
		e.add(fmt.Sprintf("waiting-%d.example", i))
	}
	logged := func() int { return strings.Count(e.Logs.String(), "used up its quota of runs") }
	for range 6 * 12 { // An hour in steps of 50 seconds, before the valid proof is due.
		e.Clock.Advance(50 * time.Second)
		e.sweep()
	}
	if got := logged(); got < 1 || got > 60/5 {
		t.Errorf("%d warnings in an hour", got)
	}
	for range 4 * 60 / 5 { // Four more hours. The valid proof is due in the second of them.
		e.Clock.Advance(5 * time.Minute)
		e.sweep()
	}
	if got := e.DB.QueryAdmin(t, `
		select string_agg(target || ' ' || n, ', ' order by target) from (select target, count(*) as n from runs where target like 'waiting-%' group by target) x`); !strings.HasPrefix(got, "waiting-0.example ") ||
		!strings.Contains(got, "waiting-1.example ") || !strings.Contains(got, "waiting-2.example ") {
		t.Errorf("runs = %s", got)
	}
	if got := e.DB.QueryAdmin(t, `
		select (min(created_at) filter (where n = 2) - min(concluded_at) filter (where n = 1))::text
		from (select *, row_number() over (order by created_at) as n from runs where target = 'example.com') x`); got != "23:00:00" && !strings.HasPrefix(got, "23:0") {
		t.Errorf("the valid proof was checked again after %s", got)
	}
}

// A domain that was never proven is not checked for ever, unless somebody asks.
func TestDomainThatIsNeverProven(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	e.Clock.Advance(30*24*time.Hour - 2*time.Minute)
	e.check(id, absent)
	if e.detail(id).at("nextCheckAt") == nil {
		t.Error("no check is planned on the last day")
	}
	e.check(id, absent)
	runs := func() string { return e.DB.QueryAdmin(t, `select count(*)::text from runs`) }
	if got := e.detail(id); got.at("nextCheckAt") != nil || runs() != "2" {
		t.Errorf("domain = %v, %s runs", got.json, runs())
	}
	e.Clock.Advance(60 * 24 * time.Hour)
	e.sweep()
	if got := runs(); got != "2" {
		t.Errorf("%s runs", got)
	}
	e.check(id, published)
	if got := e.detail(id); got.at("domain.proof.state") != "proven" || got.at("nextCheckAt") == nil {
		t.Errorf("domain = %v", got.json)
	}
}

func TestNumberOfDomainsIsLimited(t *testing.T) {
	e := newEnv(t)
	e.DB.ExecAdmin(t, fmt.Sprintf(`
		insert into domains (id, org_id, name, added_by_type, added_by_id, added_at)
		select gen_random_uuid(), '%s', 'd' || n || '.example', 'user', '%s', now() from generate_series(2, %d) n`, e.org, e.user, assets.MaxDomains))
	id := e.add("last.example")
	entries := len(e.Entries(e.org))
	e.call(e.api.AddDomain, "", `{"name":"more.example"}`).want(409, "domain_quota_exceeded")
	e.call(e.api.AddDomain, "", `{"name":"last.example"}`).want(409, "domain_exists")
	if got := len(e.Entries(e.org)); got != entries {
		t.Errorf("%d entries, want %d", got, entries)
	}
	e.call(e.api.RemoveDomain, "", "", id).want(204, "")
	e.add("more.example")
	e.org = e.NewOrg(nil) // Another organisation has its own.
	e.add("more.example")
}

// How often a domain is checked that is not as it should be.
func TestRepeatedChecks(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	next := func() time.Duration {
		t.Helper()
		at, err := time.Parse(time.RFC3339, e.detail(id).at("nextCheckAt").(string))
		if err != nil {
			t.Fatal(err)
		}
		return at.Sub(e.Clock.Now())
	}
	start := e.Clock.Now()
	want := func(after, wait time.Duration, reason recipes.Reason) {
		t.Helper()
		e.Clock.Set(start.Add(after - time.Minute))
		e.check(id, reason)
		if got := next(); got != wait {
			t.Errorf("after %s: next check in %s, want %s", after, got, wait)
		}
	}
	want(time.Hour, 15*time.Minute, absent)
	want(25*time.Hour, time.Hour, unclear)
	want(8*24*time.Hour, 23*time.Hour, absent)
	want(9*24*time.Hour, 23*time.Hour, published)
	want(10*24*time.Hour, time.Hour, unclear)
	want(11*24*time.Hour, time.Hour, absent)
}

func TestCheckingNow(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	d := e.call(e.api.CheckDomain, "", "", id).want(202, "")
	if d.at("runningCheck.startedAt") != e.Clock.Now().Format(time.RFC3339) || d.at("nextCheckAt") != nil {
		t.Errorf("domain = %v", d.json)
	}
	e.call(e.api.CheckDomain, "", "", id).want(409, "check_running")
	e.Clock.Advance(checks.StartDelay)
	e.observe(absent)
	if a := e.call(e.api.CheckDomain, "", "", id).want(429, "check_spacing"); a.header.Get("Retry-After") != "55" {
		t.Errorf("Retry-After = %s", a.header.Get("Retry-After"))
	}
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Quotas.MaxRunsPerHour = 1 })
	other := e.add("example.org")
	if a := e.call(e.api.CheckDomain, "", "", other).want(429, "run_quota_exceeded"); a.header.Get("Retry-After") != "3595" {
		t.Errorf("Retry-After = %s", a.header.Get("Retry-After"))
	}
	// The scheduler meets the same quota, says so once and goes on when there is room.
	e.Clock.Advance(20 * time.Minute)
	e.sweep()
	if !strings.Contains(e.Logs.String(), "used up its quota of runs") {
		t.Error("the quota is not in the log")
	}
	e.Clock.Advance(40 * time.Minute)
	e.sweep()
	if got := e.DB.QueryAdmin(t, `select count(*)::text from runs`); got != "2" {
		t.Errorf("%s runs", got)
	}
}

func TestRemovingADomain(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	e.check(id, published)
	e.call(e.api.AddHostname, "", `{"name":"www.example.com"}`, id).want(201, "")
	old := e.detail(id).at("record.value")
	e.Clock.Advance(time.Minute)
	e.call(e.api.CheckDomain, "", "", id).want(202, "")
	answered := e.vantages[0].MustLease()
	e.call(e.api.RemoveDomain, "", "", id).want(204, "")
	e.call(e.api.RemoveDomain, "", "", id).want(404, "not_found")
	e.call(e.api.GetDomain, "", "", id).want(404, "not_found")
	e.wantEvents(evidence.OwnershipIssued, evidence.OwnershipVerified, evidence.OwnershipSuspended)

	// The run that was under way ends without an effect. Those who have not started yet do not get their job.
	if err := e.vantages[0].Answer(answered, e.vantages[0].Result(published)); err != nil {
		t.Error(err)
	}
	for _, v := range e.vantages[1:] {
		if job := v.Lease(); job != nil {
			t.Errorf("%s gets a job for a removed domain", v.Name)
		}
	}
	if got := e.DB.QueryAdmin(t, `
		select string_agg(concat_ws(' ', verdict, applied, coalesce(entry_seq, 0) > 0, domain_id is null), ', ' order by created_at) from runs`); got != "exposed t t t, inconclusive f f t" {
		t.Errorf("runs = %s", got)
	}
	if got := e.DB.QueryAdmin(t, `select concat_ws(' ', (select count(*) from hostnames), (select count(*) from ownership_proofs))`); got != "0 0" {
		t.Errorf("host names, proofs = %s", got)
	}

	// Added again, it needs a new proof with a new value.
	again := e.add("example.com")
	if d := e.detail(again); again == id || d.at("record.value") == old || d.at("domain.proof.state") != "not_proven" || d.at("lastCheck") != nil {
		t.Errorf("domain = %v", d.json)
	}
	e.check(again, published)
	if got := e.proof(again); got != "proven true" {
		t.Errorf("proof = %s", got)
	}
	e.Verify(e.org)
}

// Two organisations claim one domain. Each has its own value and its own proof, and neither sees the other.
func TestTwoOrganisationsClaimOneDomain(t *testing.T) {
	e := newEnv(t)
	first := e.org
	id := e.add("example.com")
	second := e.NewOrg(nil)
	for _, v := range e.vantages { // The new organisation learns of them.
		v.Revoke()
	}
	e.vantages = []*fakevantage.Vantage{e.Enrol("a", evidence.Operator), e.Enrol("b", evidence.Operator), e.Enrol("c", evidence.Operator)}
	value := e.detail(id).at("record.value")
	e.org = second
	theirs := e.add("example.com")
	if e.detail(theirs).at("record.value") == value {
		t.Error("two organisations have the same challenge")
	}
	e.call(e.api.GetDomain, "", "", id).want(404, "not_found")
	e.check(theirs, published)
	if got := e.proof(theirs); got != "proven true" {
		t.Errorf("proof of the second = %s", got)
	}
	e.org = first
	if got := e.proof(id); got != "not_proven false" {
		t.Errorf("proof of the first = %s", got)
	}
	e.wantEvents(evidence.OwnershipIssued)
}

func TestHostnames(t *testing.T) {
	e := newEnv(t)
	id, sub, org := e.add("example.com"), e.add("shop.example.com"), e.add("example.org")
	add := func(domain, name string) answer {
		return e.call(e.api.AddHostname, "", fmt.Sprintf(`{"name":%q}`, name), domain)
	}
	h := add(id, "WWW.Example.com.").want(201, "")
	if h.at("name") != "www.example.com" || h.at("origin") != "manual" || h.at("addedBy.name") != "Ada" || h.at("openCases") != 0.0 {
		t.Errorf("host name = %v", h.json)
	}
	add(id, "example.com").want(201, "")
	add(id, "a.b.example.com").want(201, "")
	add(sub, "eu.shop.example.com").want(201, "")
	add(id, "www.example.com").want(409, "hostname_exists")
	for _, name := range []string{
		"example.org", "notexample.com", "example.com.org", "com", "", "192.0.2.1", "a b.example.com",
		"shop.example.com", "us.shop.example.com", // These belong to the longer domain.
	} {
		add(id, name).want(422, "validation_failed")
	}
	unknown := uuid.NewV7().String()
	add(unknown, "www.example.com").want(404, "not_found")
	add("x", "www.example.com").want(404, "not_found")
	e.call(e.api.ListHostnames, "", "", unknown).want(404, "not_found")

	list := e.call(e.api.ListHostnames, "?limit=2", "", id).want(200, "")
	if got := list.names(); !reflect.DeepEqual(got, []string{"a.b.example.com", "example.com"}) {
		t.Errorf("first page = %q", got)
	}
	if got := e.call(e.api.ListHostnames, "?limit=2&cursor="+list.at("nextCursor").(string), "", id); !reflect.DeepEqual(got.names(), []string{"www.example.com"}) || got.at("nextCursor") != nil {
		t.Errorf("second page = %v", got.json)
	}
	if got := e.call(e.api.ListHostnames, "?q=WWW", "", id).names(); !reflect.DeepEqual(got, []string{"www.example.com"}) {
		t.Errorf("search = %q", got)
	}
	hostnameID := h.at("id").(string)
	e.call(e.api.RemoveHostname, "", "", org, hostnameID).want(404, "not_found") // Of another domain.
	e.call(e.api.RemoveHostname, "", "", id, hostnameID).want(204, "")
	e.call(e.api.RemoveHostname, "", "", id, hostnameID).want(404, "not_found")

	// The quota is for all domains together and holds for requests at the same time.
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Quotas.MaxHostnames = 5 })
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(fmt.Sprintf(`{"name":"h%d.example.org"}`, i)))
			r.Header.Set("Content-Type", "application/json")
			r.SetPathValue("domainId", org)
			e.api.AddHostname(w, r)
			if w.Code != 201 && !strings.Contains(w.Body.String(), "hostname_quota_exceeded") {
				t.Errorf("answer = %d %s", w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	if got := e.DB.QueryAdmin(t, `select count(*)::text from hostnames`); got != "5" {
		t.Errorf("%s host names", got)
	}
}

func TestListOfDomains(t *testing.T) {
	e := newEnv(t)
	ids := map[string]string{}
	for _, name := range []string{"b.example", "a.example", "d.example", "c.example", "f.example", "e.example"} {
		ids[name] = e.add(name)
	}
	for _, name := range []string{"a.example", "d.example", "e.example"} {
		e.check(ids[name], published)
	}
	e.check(ids["e.example"], absent)
	want := []string{"e.example", "b.example", "c.example", "f.example", "a.example", "d.example"}
	var got []string
	for query := "?limit=2"; query != ""; {
		page := e.call(e.api.ListDomains, query, "").want(200, "")
		got = append(got, page.names()...)
		query = ""
		if next, more := page.at("nextCursor").(string); more {
			query = "?limit=2&cursor=" + next
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("domains = %q, want %q", got, want)
	}
	for query, want := range map[string][]string{
		"?proofState=proven": {"a.example", "d.example"}, "?proofState=failing": {"e.example"}, "?q=C.EX": {"c.example"},
		"?q=a&proofState=proven": {"a.example", "d.example"}, "?q=%25": nil, "?proofState=expired": nil,
	} {
		if got := e.call(e.api.ListDomains, query, "").want(200, "").names(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q, want %q", query, got, want)
		}
	}
	for _, query := range []string{"?proofState=valid", "?proofState=", "?q=", "?cursor=", "?cursor=*", "?limit=0", "?x=1", "?q=" + strings.Repeat("a", 201)} {
		e.call(e.api.ListDomains, query, "").want(422, "validation_failed")
	}
}

// Only host names under a domain with a valid proof are checked. It is looked at when a run is created, and again when a
// job is leased.
func TestOnlyProvenHostsAreChecked(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	e.call(e.api.AddHostname, "", `{"name":"www.example.com"}`, id).want(201, "")
	denied := func(target string) {
		t.Helper()
		if err := e.try(target); !errors.Is(err, checks.ErrNotAuthorised) {
			t.Errorf("%s: %v", target, err)
		}
	}
	denied("www.example.com") // Not proven yet.
	e.check(id, published)
	denied("mail.example.com") // Not a host name of the organisation.
	denied("example.com")
	for range assets.MissLimit - 1 {
		e.check(id, absent)
	}
	if err := e.try("www.example.com"); err != nil {
		t.Errorf("a proof that has not failed yet: %v", err)
	}
	if hosts := e.call(e.api.ListHostnames, "", "", id); hosts.at("items").([]any)[0].(map[string]any)["lastCheckedAt"] != nil {
		t.Errorf("host names = %v", hosts.json)
	}
	// The proof fails while the job waits.
	e.Clock.Advance(checks.StartDelay)
	e.Clock.Advance(time.Minute)
	e.call(e.api.CheckDomain, "", "", id).want(202, "")
	waiting := 0
	for _, v := range e.vantages {
		// The check of the host was first, so it is the one that is leased now, and it is still allowed.
		if job := v.MustLease(); job.Target == "www.example.com" {
			waiting++
		}
		own := v.MustLease()
		if own.Target != "example.com" {
			t.Fatalf("job = %+v", own)
		}
		if err := v.Answer(own, v.Result(absent)); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.proof(id); got != "failing false 3/3" || waiting != 3 {
		t.Fatalf("proof = %s, %d jobs", got, waiting)
	}
	denied("www.example.com")
	// The leases run out, and nobody gets the jobs again.
	e.Clock.Advance(checks.LeaseTime)
	for _, v := range e.vantages {
		if job := v.Lease(); job != nil {
			t.Errorf("%s gets a job for %s", v.Name, job.Target)
		}
	}
	if got := e.DB.QueryAdmin(t, `select concat_ws(' ', verdict, reason) from runs where purpose = 'reproduce'`); got != "inconclusive insufficient_results" {
		t.Errorf("run = %s", got)
	}
	if hosts := e.call(e.api.ListHostnames, "", "", id); hosts.at("items").([]any)[0].(map[string]any)["lastCheckedAt"] == nil {
		t.Errorf("host names = %v", hosts.json)
	}
	e.Verify(e.org)
}

// Two servers sweep at the same time: one check for each domain, and one entry for each end.
func TestConcurrentSweeps(t *testing.T) {
	e := newEnv(t)
	second := e.newAssets(e.NewChecks(e.Clock))
	for i := range 5 {
		e.check(e.add(fmt.Sprintf("d%d.example", i)), published)
	}
	e.Clock.Advance(31 * 24 * time.Hour)
	var wg sync.WaitGroup
	for range 3 {
		for _, a := range []*assets.Service{e.assets, second} {
			wg.Go(func() {
				if err := a.Sweep(e.Context(), e.org); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	if got := e.DB.QueryAdmin(t, `select concat_ws(' ', count(*), count(distinct domain_id)) from runs where concluded_at is null`); got != "5 5" {
		t.Errorf("runs, domains = %s", got)
	}
	expired := map[string]int{}
	for _, p := range e.events(e.org) {
		if p.Event == evidence.OwnershipExpired {
			expired[p.Domain]++
		}
	}
	if len(expired) != 5 {
		t.Errorf("ends = %v", expired)
	}
	for domain, n := range expired {
		if n != 1 {
			t.Errorf("%s has ended %d times", domain, n)
		}
	}
	e.Verify(e.org)
}
