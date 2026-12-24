package main

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/getkin/kin-openapi/openapi3filter"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

func init() {
	openapi3filter.RegisterBodyDecoder("application/x-ndjson", openapi3filter.PlainBodyDecoder)
}

// loop is an organisation with a proven domain, three vantage points and the scheduler, in which a test moves the clock.
type loop struct {
	*app
	t        *testing.T
	admin    *client
	org      uuid.UUID
	domain   string
	vantages []*fakevantage.Vantage
}

// newLoop proves example.com.
func newLoop(t *testing.T) *loop {
	t.Helper()
	a, admin := newOrgApp(t)
	l := &loop{app: a, t: t, admin: admin, vantages: a.fake.EnrolThree()}
	var err error
	if l.org, err = uuid.Parse(admin.do("GET", "/api/v1/session", nil).str("activeOrganization.id")); err != nil {
		t.Fatal(err)
	}
	l.domain = admin.addDomain("example.com")
	l.prove(l.domain)
	return l
}

func (l *loop) prove(domain string) {
	l.t.Helper()
	l.clk.Advance(2 * time.Minute)
	l.report()
	l.admin.do("POST", "/api/v1/domains/"+domain+"/checks", nil).want(202, "")
	l.clk.Advance(checks.StartDelay)
	l.answer(recipes.ReasonValuePublished, recipes.ReasonValuePublished, recipes.ReasonValuePublished)
	if got := l.admin.domain(domain).at("domain.proof.checksAllowed"); got != true {
		l.t.Fatalf("checksAllowed = %v", got)
	}
}

// report lets the vantage points say that they are there, without taking a job.
func (l *loop) report() {
	l.t.Helper()
	for _, v := range l.vantages {
		r := v.Report()
		r.Busy = true
		if _, err := l.work.checks.Lease(l.fake.Context(), v.ID, r); err != nil {
			l.t.Fatal(err)
		}
	}
}

// round lets the scheduler do what is due.
func (l *loop) round() {
	l.t.Helper()
	l.report()
	if err := l.work.scheduler.Round(l.fake.Context()); err != nil {
		l.t.Fatal(err)
	}
	if strings.Contains(l.logs.String(), "scheduled work failed") {
		l.t.Fatalf("log: %s", l.logs)
	}
}

// answer lets each vantage point do all of its jobs. Checks of domains find the record; those of cases end with the reason of
// the vantage point. An empty reason gives no answer.
func (l *loop) answer(reasons ...recipes.Reason) {
	l.t.Helper()
	for i, v := range l.vantages {
		for job := v.Lease(); job != nil; job = v.Lease() {
			reason := reasons[i]
			if job.Recipe.ID == evidence.OwnershipRecipe {
				reason = recipes.ReasonValuePublished
			}
			if reason == "" {
				continue
			}
			if err := v.Answer(*job, v.Result(reason)); err != nil {
				l.t.Fatal(err)
			}
		}
	}
}

// check waits, lets the scheduler start the run that is then due, and answers it.
func (l *loop) check(wait time.Duration, reason recipes.Reason) {
	l.t.Helper()
	l.clk.Advance(wait)
	l.round()
	l.clk.Advance(checks.StartDelay)
	l.answer(reason, reason, reason)
}

// again signs in again: sessions end while a test moves the clock.
func (l *loop) again() *client {
	l.admin = l.signIn(adminEmail, adminPassword)
	return l.admin
}

func portFinding(target string, port int) map[string]any {
	return map[string]any{"target": target, "title": "Database reachable", "severity": "high", "check": map[string]any{"kind": "port", "port": port}}
}

func (c *client) addFinding(body any) *response {
	c.a.t.Helper()
	r := c.do("POST", "/api/v1/findings", body)
	if r.status != 200 && r.status != 201 {
		c.a.t.Fatalf("%s = %d %s", r.what, r.status, r.raw)
	}
	return r
}

func (c *client) getCase(id string) *response {
	c.a.t.Helper()
	return c.do("GET", "/api/v1/cases/"+id, nil).want(200, "")
}

func (c *client) act(id, action string) *response {
	c.a.t.Helper()
	return c.do("POST", "/api/v1/cases/"+id+"/"+action, map[string]any{"version": c.getCase(id).at("case.version")})
}

func (l *loop) wantState(id, want string) *response {
	l.t.Helper()
	d := l.admin.getCase(id)
	if got := d.at("case.state"); got != want {
		l.t.Fatalf("the case is %v, want %s: %s", got, want, d.raw)
	}
	return d
}

// opened returns a case that has been reproduced.
func (l *loop) confirmed(port int) string {
	l.t.Helper()
	id := l.admin.addFinding(portFinding("db.example.com", port)).want(201, "").str("case.id")
	l.check(checks.StartDelay, recipes.ReasonConnectionAccepted)
	l.wantState(id, "confirmed")
	return id
}

// verify checks the ledger as the recipient of a pack does, and that it finds the cases in the states that the API shows.
func (l *loop) verify() *verifier.Result {
	l.t.Helper()
	result := l.fake.Verify(l.org)
	shown := map[string]string{}
	for _, c := range l.admin.do("GET", "/api/v1/cases?view=all&limit=200", nil).want(200, "").items() {
		shown[c["id"].(string)] = fmt.Sprint(c["state"], " ", c["severity"], " ", c["version"])
	}
	for _, c := range result.Cases {
		if want := fmt.Sprint(c.State, " ", c.Severity, " ", float64(c.LastSeq)); shown[c.ID.String()] != want {
			l.t.Errorf("case %s is %s, but the ledger says %s", c.ID, shown[c.ID.String()], want)
		}
	}
	if len(result.Cases) != len(shown) {
		l.t.Errorf("the ledger has %d cases, the API %d", len(result.Cases), len(shown))
	}
	return result
}

// The whole loop: a claim is reproduced, somebody works on it, claims a fix that does not hold and then one that does, the case
// is closed after enough clean runs, watched, found exposed again and closed again. Everything is on a ledger that the offline
// verifier accepts.
func TestTheClosureLoop(t *testing.T) {
	l := newLoop(t)
	created := l.admin.addFinding(portFinding("https://db.example.com:5432/", 5432)).want(201, "")
	id := created.str("case.id")
	if created.at("case.state") != "new" || created.at("case.reproduceStatus") != "retrying" || created.at("case.nextStep.actor") != "check" ||
		created.at("finding.matchedAt.port") != 5432.0 || created.at("case.nextStep.running") != false {
		t.Errorf("created = %s", created.raw)
	}
	l.clk.Advance(checks.StartDelay)
	l.round()
	d := l.wantState(id, "new")
	if d.at("case.nextStep.running") != true || len(d.at("runGroups").([]any)) != 1 {
		t.Errorf("case = %s", d.raw)
	}
	l.clk.Advance(checks.StartDelay)
	l.answer(recipes.ReasonConnectionAccepted, recipes.ReasonConnectionAccepted, recipes.ReasonFiltered)
	d = l.wantState(id, "confirmed")
	if d.at("case.stateChange.event") != "reproduction_verdict" || d.at("case.stateChange.runId") != d.at("case.lastRun.id") || d.at("case.lastRun.applied") != true ||
		d.at("case.dueAt") != l.clk.Now().Add(14*24*time.Hour).Format(time.RFC3339) || d.at("case.nextStep.move") != "claim_fix" {
		t.Errorf("case = %s", d.raw)
	}

	// Work is started, withdrawn and started again.
	if r := l.admin.act(id, "work").want(200, ""); r.at("case.state") != "remediating" || r.at("case.stateChange.reason") != "work_started" {
		t.Errorf("case = %s", r.raw)
	}
	l.admin.act(id, "work-withdrawals").want(200, "")
	l.admin.act(id, "work").want(200, "")

	// The first fix does not hold.
	r := l.admin.act(id, "fix-claims").want(200, "")
	if r.at("case.state") != "verifying" || r.at("case.verification.attempt") != 1.0 || r.at("case.verification.nextRunAt") == nil {
		t.Errorf("case = %s", r.raw)
	}
	groups := r.at("runGroups").([]any)
	if last := groups[len(groups)-1].(map[string]any); last["claim"] == nil || len(last["runs"].([]any)) != 0 {
		t.Errorf("groups = %v", groups)
	}
	l.check(time.Minute, recipes.ReasonConnectionAccepted)
	d = l.wantState(id, "confirmed")
	if d.at("case.stateChange.reason") != "still_exposed" || d.at("case.stateChange.runId") != d.at("case.lastRun.id") || d.at("case.lastRun.cleanStreak") != 0.0 {
		t.Errorf("case = %s", d.raw)
	}

	// The second does: three clean runs over an hour.
	l.admin.act(id, "fix-claims").want(200, "")
	l.check(time.Minute, recipes.ReasonConnectionRefused)
	l.wantState(id, "verifying")
	l.check(31*time.Minute, recipes.ReasonConnectionRefused)
	d = l.again().getCase(id)
	if d.at("case.verification.cleanRuns") != 2.0 || d.at("case.verification.closesIfNextIsClean") != true {
		t.Errorf("case = %s", d.raw)
	}
	l.check(31*time.Minute, recipes.ReasonConnectionRefused)
	l.again()
	d = l.wantState(id, "closed_verified")
	if len(d.at("closure.runEntries").([]any)) != 3 || d.at("closure.rule.windowSeconds") != 604800.0 || d.at("case.fixAttempts") != 2.0 ||
		d.at("closure.entry") != d.at("case.stateChange.entry") || d.at("case.dueAt") != nil {
		t.Errorf("case = %s", d.raw)
	}
	l.verify()

	// The watch: clean the next day, exposed the day after.
	l.check(24*time.Hour, recipes.ReasonConnectionRefused)
	l.again()
	l.wantState(id, "closed_verified")
	l.check(24*time.Hour, recipes.ReasonConnectionAccepted)
	l.again()
	d = l.wantState(id, "confirmed")
	if d.at("case.stateChange.event") != "regression" {
		t.Errorf("case = %s", d.raw)
	}
	var events []string
	for _, e := range d.at("timeline.items").([]any) {
		events = append(events, e.(map[string]any)["event"].(string))
	}
	slices.Reverse(events)
	if want := []string{
		"created", "reproduction_verdict", "state_changed", "state_changed", "state_changed", "fix_claimed", "verification_run", "state_changed",
		"fix_claimed", "verification_run", "verification_run", "verification_run", "closed_verified", "recheck_clean", "regression",
	}; !slices.Equal(events, want) {
		t.Errorf("events = %q", events)
	}
	type group struct {
		purpose any
		attempt any
		runs    int
		end     any
	}
	var got []group
	for _, item := range d.at("runGroups").([]any) {
		g := item.(map[string]any)
		end, _ := g["end"].(map[string]any)
		got = append(got, group{g["purpose"], g["attempt"], len(g["runs"].([]any)), end["event"]})
	}
	if want := []group{
		{"reproduce", 1.0, 1, "reproduction_verdict"}, {"verify_fix", 1.0, 1, "state_changed"}, {"verify_fix", 2.0, 3, "closed_verified"}, {"regression", 1.0, 2, "regression"},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("groups = %v", got)
	}

	// A pack of everything has the observations of the server and is accepted.
	pack := l.admin.createPack(wholeYear)
	if pack.at("observations") != 30.0 { // Seven runs of the case and three of the domain.
		t.Errorf("pack = %s", pack.raw)
	}
	l.admin.downloadPack(pack)
	if result := l.verify(); len(result.Cases) != 1 || result.Cases[0].State != evidence.StateConfirmed {
		t.Errorf("result = %+v", result)
	}
}

// A finding under a domain that is not proven waits, and is checked once the proof succeeds. When the proof is lost, the ledger
// says so for a case that is being verified, and the checks go on when it is back.
func TestCasesFollowTheProof(t *testing.T) {
	l := newLoop(t)
	other := l.admin.addDomain("example.org")
	waiting := l.admin.addFinding(portFinding("db.example.org", 5432)).want(201, "").str("case.id")
	id := l.confirmed(5432)
	d := l.wantState(waiting, "new")
	if d.at("case.reproduceStatus") != "blocked_no_ownership_proof" || d.at("case.block.since") != d.at("case.createdAt") || len(d.at("runGroups").([]any)) != 0 {
		t.Errorf("case = %s", d.raw)
	}
	if got := l.admin.domain(other).at("domain.blockedCases"); got != 1.0 {
		t.Errorf("blockedCases = %v", got)
	}
	for query, want := range map[string]int{"blocked=true": 1, "blocked=false": 1, "domainId=" + other: 1, "blocked=true&domainId=" + l.domain: 0} {
		if got := l.admin.do("GET", "/api/v1/cases?"+query, nil).want(200, "").items(); len(got) != want {
			t.Errorf("%s: %d cases", query, len(got))
		}
	}
	l.prove(other)
	if l.wantState(waiting, "new").at("case.block") != nil {
		t.Error("the case is still blocked")
	}
	l.check(0, recipes.ReasonConnectionAccepted)
	l.wantState(waiting, "confirmed")

	// The record disappears while a fix is being verified. Three checks find that, and then nothing is checked any more.
	l.admin.act(id, "fix-claims").want(200, "")
	l.check(time.Minute, recipes.ReasonConnectionRefused)
	for range 3 {
		l.clk.Advance(2 * time.Minute)
		l.report()
		l.admin.do("POST", "/api/v1/domains/"+l.domain+"/checks", nil).want(202, "")
		l.clk.Advance(checks.StartDelay)
		for _, v := range l.vantages {
			for job := v.Lease(); job != nil; job = v.Lease() {
				reason := recipes.ReasonConnectionRefused
				if job.Recipe.ID == evidence.OwnershipRecipe {
					reason = recipes.ReasonValueAbsent
				}
				if err := v.Answer(*job, v.Result(reason)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	lost := l.clk.Now()
	l.round()
	d = l.wantState(id, "verifying")
	if d.at("case.block.since") != lost.Format(time.RFC3339) || d.at("case.block.ownership.state") != "failing" || d.at("case.nextStep.move") != "prove_domain" ||
		d.at("timeline.items").([]any)[0].(map[string]any)["event"] != "watch_suspended" || d.at("case.verification.nextRunAt") != nil {
		t.Errorf("case = %s", d.raw)
	}
	runs := l.db.QueryAdmin(t, `select count(*)::text from runs where purpose = 'verify_fix'`)
	l.clk.Advance(time.Hour)
	l.round()
	if got := l.db.QueryAdmin(t, `select count(*)::text from runs where purpose = 'verify_fix'`); got != runs {
		t.Errorf("%s runs, %s before the proof was lost", got, runs)
	}
	// The record is back, and the check of the domain that is due after an hour finds it.
	l.clk.Advance(checks.StartDelay)
	l.answer("", "", "")
	l.again()
	l.round()
	d = l.wantState(id, "verifying")
	if d.at("timeline.items").([]any)[0].(map[string]any)["event"] != "watch_resumed" || d.at("case.nextStep.running") != true {
		t.Errorf("case = %s", d.raw)
	}
	l.verify()
}

// A domain is removed under a closed case and added again. The case keeps its evidence, says that the domain is gone, and is
// watched again once the domain is proven.
func TestCasesOutliveTheirDomain(t *testing.T) {
	l := newLoop(t)
	id := l.confirmed(5432)
	hostnames := "/api/v1/domains/" + l.domain + "/hostnames"
	host := l.admin.do("GET", hostnames, nil).want(200, "").items()[0]
	if host["openCases"] != 1.0 {
		t.Errorf("host name = %v", host)
	}
	l.admin.do("DELETE", hostnames+"/"+host["id"].(string), nil).want(409, "hostname_in_use")
	l.admin.act(id, "fix-claims").want(200, "")
	for range 3 {
		l.check(31*time.Minute, recipes.ReasonConnectionRefused)
		l.again()
	}
	l.wantState(id, "closed_verified")

	l.admin.do("DELETE", "/api/v1/domains/"+l.domain, nil).want(204, "")
	removed := l.clk.Now()
	l.round()
	d := l.wantState(id, "closed_verified")
	if d.at("ownership.state") != "removed" || d.at("ownership.domain") != "example.com" || d.at("ownership.domainId") != nil || d.at("case.domainId") != nil ||
		d.at("case.block.since") != removed.Format(time.RFC3339) || d.at("ownership.entry") == nil ||
		d.at("timeline.items").([]any)[0].(map[string]any)["event"] != "watch_suspended" {
		t.Errorf("case = %s", d.raw)
	}
	if got := l.admin.do("GET", "/api/v1/cases?view=on_watch&blocked=true&q=EXAMPLE.com", nil).want(200, "").items(); len(got) != 1 {
		t.Errorf("cases = %v", got)
	}
	l.clk.Advance(48 * time.Hour)
	l.round()
	l.again()
	l.domain = l.admin.addDomain("example.com")
	d = l.wantState(id, "closed_verified")
	if d.at("ownership.state") != "not_proven" || d.at("case.domainId") != l.domain || d.at("case.block.since") != removed.Format(time.RFC3339) {
		t.Errorf("case = %s", d.raw)
	}
	if names := l.admin.do("GET", "/api/v1/domains/"+l.domain+"/hostnames", nil).want(200, "").items(); len(names) != 1 || names[0]["name"] != "db.example.com" {
		t.Errorf("host names = %v", names)
	}
	l.prove(l.domain)
	l.check(0, recipes.ReasonConnectionRefused)
	d = l.wantState(id, "closed_verified")
	if d.at("timeline.items").([]any)[0].(map[string]any)["event"] != "recheck_clean" {
		t.Errorf("case = %s", d.raw)
	}
	l.verify()
}

// A case that nobody can decide is checked four times by itself. Then a person can ask for one more run at a time, unless one is
// under way, the host name was checked just now, the quota is used up or the proof is gone.
func TestCheckAgain(t *testing.T) {
	l := newLoop(t)
	id := l.admin.addFinding(portFinding("db.example.com", 5432)).want(201, "").str("case.id")
	l.admin.act(id, "reproductions").want(409, "automatic_retries_left")
	for i, wait := range []time.Duration{checks.StartDelay, 5 * time.Minute, 30 * time.Minute, 4 * time.Hour} {
		l.check(wait, recipes.ReasonResolverFailure)
		l.again()
		if got := l.wantState(id, "new").at("earlierRuns"); got != 0.0 {
			t.Errorf("earlierRuns = %v", got)
		}
		if got := l.db.QueryAdmin(t, `select count(*)::text from runs where case_id is not null and concluded_at is not null`); got != fmt.Sprint(i+1) {
			t.Fatalf("%s runs after %s", got, wait)
		}
	}
	d := l.wantState(id, "new")
	if d.at("case.reproduceStatus") != "exhausted" || d.at("case.nextStep.move") != "check_again" || d.at("case.nextStep.actor") != "you" {
		t.Errorf("case = %s", d.raw)
	}
	l.clk.Advance(48 * time.Hour)
	l.round()
	l.answer(recipes.ReasonResolverFailure, recipes.ReasonResolverFailure, recipes.ReasonResolverFailure)
	l.again()
	if got := l.db.QueryAdmin(t, `select count(*)::text from runs where case_id is not null`); got != "4" {
		t.Errorf("%s runs: one was started without anybody asking", got)
	}
	version := d.at("case.version")
	r := l.admin.act(id, "reproductions").want(202, "")
	if r.at("case.version") != version || r.at("case.nextStep.running") != true || r.at("case.reproduceStatus") != "retrying" {
		t.Errorf("case = %s", r.raw)
	}
	l.admin.act(id, "reproductions").want(409, "check_running")
	l.clk.Advance(checks.StartDelay)
	l.answer(recipes.ReasonConnectionAccepted, recipes.ReasonResolverFailure, recipes.ReasonResolverFailure)
	d = l.wantState(id, "new")
	action := d.at("case.actions").([]any)[3].(map[string]any)
	if d.at("case.reproduceStatus") != "partially_observed" || action["reason"] != "check_spacing" || action["retryAt"] != l.clk.Now().Add(55*time.Second).Format(time.RFC3339) {
		t.Errorf("case = %s", d.raw)
	}
	if r := l.admin.act(id, "reproductions").want(429, "check_spacing"); r.header.Get("Retry-After") != "55" {
		t.Errorf("Retry-After = %q", r.header.Get("Retry-After"))
	}
	l.clk.Advance(time.Minute)
	l.admin.setPolicy(map[string]any{"quotas.maxRunsPerHour": 1})
	if r := l.admin.act(id, "reproductions").want(429, "run_quota_exceeded"); r.header.Get("Retry-After") != "3535" {
		t.Errorf("Retry-After = %q", r.header.Get("Retry-After"))
	}
	l.admin.setPolicy(map[string]any{"quotas.maxRunsPerHour": 600})
	l.admin.do("DELETE", "/api/v1/domains/"+l.domain, nil).want(204, "")
	l.admin.act(id, "reproductions").want(409, "no_ownership_proof")
	l.verify()
}

// What a person asks for is refused if they have seen an old version or the state does not allow it, and then nothing changes.
func TestActionsThatAreRefused(t *testing.T) {
	l := newLoop(t)
	id := l.confirmed(5432)
	nobody := l.admin.addFinding(map[string]any{"target": "x.example.com", "title": "x", "severity": "info", "check": check("none")}).str("case.id")
	entries := l.db.QueryAdmin(t, `select count(*)::text from ledger_entries`)
	version := l.admin.getCase(id).at("case.version").(float64)
	for _, action := range []string{"work", "work-withdrawals", "fix-claims", "reproductions"} {
		path := "/api/v1/cases/" + id + "/" + action
		l.admin.do("POST", path, map[string]any{"version": version - 1}).want(409, "case_changed")
		l.admin.do("POST", path, map[string]any{"version": version + 1}).want(409, "case_changed")
		l.admin.do("POST", path, map[string]any{}).want(422, "validation_failed")
		l.admin.do("POST", path, map[string]any{"version": version, "note": "x"}).want(400, "invalid_json")
		l.admin.do("POST", "/api/v1/cases/"+testID+"/"+action, map[string]any{"version": 1}).want(404, "not_found")
		l.admin.act(nobody, action).want(409, "illegal_transition")
	}
	l.admin.act(id, "work-withdrawals").want(409, "illegal_transition")
	l.admin.act(id, "reproductions").want(409, "illegal_transition")
	if got := l.db.QueryAdmin(t, `select count(*)::text from ledger_entries`); got != entries {
		t.Errorf("%s entries, %s before", got, entries)
	}
	// Two people claim the fix of the same version at the same moment. One claim is recorded.
	var wg sync.WaitGroup
	results := make([]int, 6)
	for i := range results {
		req, err := http.NewRequest("POST", l.url+"/api/v1/cases/"+id+"/fix-claims", strings.NewReader(fmt.Sprintf(`{"version":%d}`, int(version))))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", l.url)
		req.Header.Set("X-CSRF-Token", l.admin.csrf)
		req.AddCookie(&http.Cookie{Name: l.admin.cookie.Name, Value: l.admin.cookie.Value})
		wg.Go(func() {
			if res, err := http.DefaultClient.Do(req); err == nil {
				results[i] = res.StatusCode
				res.Body.Close()
			}
		})
	}
	wg.Wait()
	slices.Sort(results)
	if !slices.Equal(results, []int{200, 409, 409, 409, 409, 409}) {
		t.Errorf("results = %v", results)
	}
	l.admin.act(id, "work").want(409, "illegal_transition")
	l.admin.act(id, "fix-claims").want(409, "illegal_transition")
	l.verify()
}

// Whose move it is depends on who asks: the person who works on a case, others who could, and those who may only read.
func TestNextStepsOfDifferentPeople(t *testing.T) {
	l := newLoop(t)
	id := l.confirmed(5432)
	const password = "canary-member-password"
	analyst := l.admin.addMember("analyst@example.com", auth.Analyst, password)
	l.admin.addMember("viewer@example.com", auth.Viewer, password)
	working, viewer := l.signIn("analyst@example.com", password), l.signIn("viewer@example.com", password)
	step := func(c *client) string {
		t.Helper()
		s := c.do("GET", "/api/v1/cases", nil).want(200, "").items()[0]["nextStep"].(map[string]any)
		if n := c.do("GET", "/api/v1/cases/counts", nil).want(200, ""); n.at("nextActors."+s["actor"].(string)) != 1.0 {
			t.Errorf("counts = %s", n.raw)
		}
		person, _ := s["person"].(map[string]any)
		return fmt.Sprint(s["actor"], " ", s["move"], " ", s["who"], " ", s["roles"], " ", person["id"] == analyst, " ", person["name"])
	}
	if got := step(working); got != "you claim_fix <nil> <nil> false <nil>" {
		t.Errorf("analyst: %s", got)
	}
	if got := step(viewer); got != "other claim_fix role [admin approver analyst] false <nil>" {
		t.Errorf("viewer: %s", got)
	}
	working.act(id, "work").want(200, "")
	if got := step(working); got != "you claim_fix <nil> <nil> false <nil>" {
		t.Errorf("analyst who works: %s", got)
	}
	for name, c := range map[string]*client{"admin": l.admin, "viewer": viewer} {
		if got := step(c); got != "other claim_fix person <nil> true User analyst@example.com" {
			t.Errorf("%s: %s", name, got)
		}
	}
	for _, action := range viewer.getCase(id).at("case.actions").([]any) {
		if action.(map[string]any)["reason"] != "forbidden" {
			t.Errorf("viewer: %v", action)
		}
	}
	if got := viewer.do("GET", "/api/v1/cases?view=yours", nil).want(200, "").items(); len(got) != 0 {
		t.Errorf("cases of the viewer = %v", got)
	}
	l.admin.act(id, "work-withdrawals").want(200, "") // Anybody with the permission may.
	// Too few vantage points report.
	l.clk.Advance(checks.SilentAfter)
	if got := step(l.admin); got != "you add_vantage_point <nil> <nil> false <nil>" {
		t.Errorf("operator: %s", got)
	}
	if got := step(working); got != "other add_vantage_point operator <nil> false <nil>" {
		t.Errorf("analyst: %s", got)
	}
}

// Without enough vantage points nothing is started, which would use up the attempts of a case. It starts when they are back.
func TestRunsWaitForVantagePointsAndQuotas(t *testing.T) {
	l := newLoop(t)
	id := l.admin.addFinding(portFinding("db.example.com", 5432)).str("case.id")
	round := func(wait time.Duration) string {
		t.Helper()
		l.clk.Advance(wait)
		if err := l.work.scheduler.Round(l.fake.Context()); err != nil {
			t.Fatal(err)
		}
		return l.db.QueryAdmin(t, `select count(*)::text from runs where case_id is not null`)
	}
	for range 5 {
		if got := round(2 * time.Minute); got != "0" {
			t.Fatalf("%s runs without a vantage point", got)
		}
	}
	if got := l.admin.getCase(id).at("case.nextStep.move"); got != "add_vantage_point" {
		t.Errorf("move = %v", got)
	}
	l.admin.setPolicy(map[string]any{"quotas.maxPendingRuns": 1})
	second := l.admin.addFinding(portFinding("other.example.com", 5432)).str("case.id")
	l.clk.Advance(time.Minute)
	l.report()
	if got := round(0); got != "1" {
		t.Errorf("%s runs with a quota of one", got)
	}
	l.clk.Advance(checks.StartDelay)
	l.answer(recipes.ReasonConnectionAccepted, recipes.ReasonConnectionAccepted, recipes.ReasonConnectionAccepted)
	l.check(time.Minute, recipes.ReasonConnectionAccepted)
	l.wantState(id, "confirmed")
	l.wantState(second, "confirmed")
	l.verify()
}

// A case that cannot be stored, here because the database refuses its runs, must not hold up the others, although it is the
// first that is due. It is tried again later.
func TestABrokenCaseHoldsUpNobody(t *testing.T) {
	l := newLoop(t)
	broken := l.admin.addFinding(portFinding("broken.example.com", 5432)).str("case.id")
	l.db.ExecAdmin(t, `create function refuse() returns trigger language plpgsql as $$ begin raise exception 'canary failure'; end $$`)
	l.db.ExecAdmin(t, `create trigger refuse before insert on runs for each row when (new.case_id = '`+broken+`') execute function refuse()`)
	l.clk.Advance(time.Second)
	healthy := l.admin.addFinding(portFinding("healthy.example.com", 5432)).str("case.id")
	round := func(wait time.Duration) {
		t.Helper()
		l.clk.Advance(wait)
		l.report()
		if err := l.work.scheduler.Round(l.fake.Context()); err != nil {
			t.Fatal(err)
		}
	}
	round(checks.StartDelay)
	if got := l.db.QueryAdmin(t, `select string_agg(case_id::text, ' ') from runs where case_id is not null`); got != healthy {
		t.Errorf("runs of %s, want %s", got, healthy)
	}
	failures := func() int { return strings.Count(l.logs.String(), "canary failure") }
	if got := failures(); got != 1 {
		t.Errorf("%d failures in the log", got)
	}
	round(time.Second) // It is not due now.
	if got := failures(); got != 1 {
		t.Errorf("%d failures in the log after another round", got)
	}
	l.db.ExecAdmin(t, `drop trigger refuse on runs`)
	round(2 * time.Minute)
	l.clk.Advance(checks.StartDelay)
	l.answer(recipes.ReasonConnectionAccepted, recipes.ReasonConnectionAccepted, recipes.ReasonConnectionAccepted)
	l.wantState(broken, "confirmed")
	l.verify()
}

// An attempt whose window is over ends without a closure, and the next one starts to count again.
func TestAnAttemptStalls(t *testing.T) {
	l := newLoop(t)
	l.admin.setPolicy(map[string]any{"policy.verificationWindowSeconds": 2 * 3600})
	id := l.confirmed(5432)
	claimed := l.admin.act(id, "fix-claims").want(200, "")
	// A change of the policy does not touch it.
	l.admin.setPolicy(map[string]any{"policy.verificationWindowSeconds": 7 * 24 * 3600})
	for range 5 {
		l.check(30*time.Minute, recipes.ReasonResolverFailure)
	}
	l.again()
	d := l.wantState(id, "confirmed")
	if d.at("case.stateChange.reason") != "verification_stalled" || d.at("case.stateChange.runId") != nil || claimed.at("case.verification.rule.windowSeconds") != 7200.0 {
		t.Errorf("case = %s", d.raw)
	}
	l.admin.act(id, "fix-claims").want(200, "")
	if got := l.admin.getCase(id); got.at("case.verification.attempt") != 2.0 || got.at("case.verification.cleanRuns") != 0.0 {
		t.Errorf("case = %s", got.raw)
	}
	l.verify()
}

// A new finding asks for a new look: at a case that was not reproduced, and at a closed one, which it does not reopen by itself.
func TestNewFindingsOnDecidedCases(t *testing.T) {
	l := newLoop(t)
	finding := portFinding("db.example.com", 5432)
	id := l.admin.addFinding(finding).str("case.id")
	l.check(checks.StartDelay, recipes.ReasonConnectionRefused)
	if d := l.wantState(id, "not_reproduced"); d.at("case.nextStep.reason") != "not_reproduced" {
		t.Errorf("case = %s", d.raw)
	}
	if r := l.admin.addFinding(finding).want(200, ""); r.at("case.state") != "new" || r.at("case.stateChange.reason") != "new_finding" {
		t.Errorf("case = %s", r.raw)
	}
	l.check(time.Minute, recipes.ReasonConnectionAccepted)
	d := l.wantState(id, "confirmed")
	if groups := d.at("runGroups").([]any); len(groups) != 2 || groups[1].(map[string]any)["attempt"] != 2.0 {
		t.Errorf("groups = %v", groups)
	}
	l.admin.act(id, "fix-claims").want(200, "")
	for range 3 {
		l.check(31*time.Minute, recipes.ReasonConnectionRefused)
		l.again()
	}
	l.wantState(id, "closed_verified")
	finding["severity"] = "critical"
	if r := l.admin.addFinding(finding).want(200, ""); r.at("case.state") != "closed_verified" || r.at("case.severity") != "critical" {
		t.Errorf("case = %s", r.raw)
	}
	l.check(time.Minute, recipes.ReasonConnectionAccepted) // Long before the next re-check is due.
	if d := l.wantState(id, "confirmed"); d.at("case.stateChange.event") != "regression" || d.at("case.dueAt") != l.clk.Now().Add(7*24*time.Hour).Format(time.RFC3339) {
		t.Errorf("case = %s", d.raw)
	}
	l.verify()
}

// The case has left the state that a run was made for. Its verdict is kept and changes nothing. Nothing in this phase leads
// there, so the test changes the case itself.
func TestALateVerdictIsIgnored(t *testing.T) {
	l := newLoop(t)
	id := l.confirmed(5432)
	l.admin.act(id, "fix-claims").want(200, "")
	l.clk.Advance(time.Minute)
	l.round()
	l.db.ExecAdmin(t, `update cases set state = 'confirmed', running_run_id = null, claim_seq = null, claimed_at = null, claim_m = null, claim_n = null,
		claim_k = null, claim_min_interval_seconds = null, claim_window_seconds = null, clean_runs = null, next_at = null`)
	before := l.db.QueryAdmin(t, `select count(*)::text from ledger_entries`)
	l.clk.Advance(checks.StartDelay)
	l.answer(recipes.ReasonConnectionRefused, recipes.ReasonConnectionRefused, recipes.ReasonConnectionRefused)
	d := l.wantState(id, "confirmed")
	if d.at("case.lastRun.applied") != false || d.at("case.lastRun.verdict") != "not_exposed" || d.at("case.lastRun.entry") != nil {
		t.Errorf("case = %s", d.raw)
	}
	if got := l.db.QueryAdmin(t, `select count(*)::text from ledger_entries`); got != before {
		t.Errorf("%s entries, %s before", got, before)
	}
	if strings.Contains(l.logs.String(), `"level":"ERROR"`) {
		t.Errorf("log = %s", l.logs)
	}
}

// If any part of a change cannot be stored, there is no entry either.
func TestCasesAndEntriesAreWrittenTogether(t *testing.T) {
	l := newLoop(t)
	id := l.confirmed(5432)
	before := l.db.QueryAdmin(t, `select count(*)::text || ' ' || (select version from cases) from ledger_entries`)
	l.db.Exec(t, `revoke insert on case_entries from quittance_runtime`)
	l.admin.act(id, "work").want(500, "internal_error")
	l.admin.do("POST", "/api/v1/findings", portFinding("new.example.com", 1)).want(500, "internal_error")
	l.admin.upload(nucleiLine("redis-detect", "tcp", "new.example.com:6379")).want(500, "internal_error")
	if got := l.db.QueryAdmin(t, `select count(*)::text || ' ' || (select version from cases) from ledger_entries`); got != before {
		t.Errorf("entries and version = %s, %s before", got, before)
	}
	if got := l.db.QueryAdmin(t, `select concat_ws(' ', (select count(*) from cases), (select count(*) from findings), (select count(*) from hostnames))`); got != "1 1 1" {
		t.Errorf("cases, findings, host names = %s", got)
	}
	l.db.Exec(t, `grant insert on case_entries to quittance_runtime`)
	l.admin.act(id, "work").want(200, "")
	l.verify()
}

// The parameters of the list and the counts, and cursors that belong to another list.
func TestCaseListParameters(t *testing.T) {
	_, admin := newOrgApp(t)
	admin.addDomain("example.com")
	for i, severity := range []string{"low", "critical", "high"} {
		f := portFinding(fmt.Sprintf("h%d.example.com", i), 5432)
		f["severity"], f["title"] = severity, fmt.Sprintf("Claim %d", i)
		admin.addFinding(f)
	}
	var got []any
	path := "/api/v1/cases?limit=1&sort=-severity&severity=low&severity=critical&severity=high"
	for next := path; ; {
		page := admin.do("GET", next, nil).want(200, "")
		got = append(got, page.items()[0]["severity"])
		if page.at("nextCursor") == nil {
			break
		}
		next = path + "&cursor=" + page.str("nextCursor")
		admin.do("GET", "/api/v1/cases?limit=1&sort=severity&cursor="+page.str("nextCursor"), nil).want(422, "validation_failed")
	}
	if !slices.Equal(got, []any{"critical", "high", "low"}) {
		t.Errorf("severities = %v", got)
	}
	if n := admin.do("GET", "/api/v1/cases/counts?severity=low&q=claim", nil).want(200, ""); n.at("matching") != 1.0 || n.at("views.open") != 3.0 || n.at("severities.high") != 1.0 {
		t.Errorf("counts = %s", n.raw)
	}
	for _, query := range []string{
		"view=mine", "state=fixed", "state=new&state=new", "severity=urgent", "nextActor=me", "domainId=x", "blocked=yes", "q=", "sort=age", "limit=0", "limit=201",
		"unknown=1", "view=all&view=open", "cursor=x",
	} {
		admin.do("GET", "/api/v1/cases?"+query, nil).want(422, "validation_failed")
		if !strings.HasPrefix(query, "sort") {
			admin.do("GET", "/api/v1/cases/counts?"+query, nil).want(422, "validation_failed")
		}
	}
	admin.do("GET", "/api/v1/cases/counts?sort=next", nil).want(422, "validation_failed")
	id := admin.do("GET", "/api/v1/cases", nil).items()[0]["id"].(string)
	for _, list := range []string{"", "/findings", "/runs", "/timeline"} {
		admin.do("GET", "/api/v1/cases/"+testID+list, nil).want(404, "not_found")
		admin.do("GET", "/api/v1/cases/x"+list, nil).want(404, "not_found")
		admin.do("GET", "/api/v1/cases/"+id+list, nil).want(200, "")
		if list != "" {
			admin.do("GET", "/api/v1/cases/"+id+list+"?sort=1", nil).want(422, "validation_failed")
			admin.do("GET", "/api/v1/cases/"+id+list+"?cursor=x", nil).want(422, "validation_failed")
		}
	}
	// Another organisation has nothing of it.
	other := admin.switchTo(admin.addOrganization("other"))
	if n := other.do("GET", "/api/v1/cases/counts?view=all", nil).want(200, ""); n.at("matching") != 0.0 {
		t.Errorf("counts = %s", n.raw)
	}
	other.do("GET", "/api/v1/cases/"+id, nil).want(404, "not_found")
}

// A shorter interval between re-checks holds for a closed case whose last re-check could not tell.
func TestAShorterIntervalBringsRechecksForward(t *testing.T) {
	l := newLoop(t)
	l.admin.setPolicy(map[string]any{"policy.recheckIntervalSeconds": 30 * 24 * 3600, "policy.proofValiditySeconds": 90 * 24 * 3600})
	l.prove(l.domain) // For 90 days.
	id := l.confirmed(5432)
	l.admin.act(id, "fix-claims").want(200, "")
	for range 3 {
		l.check(31*time.Minute, recipes.ReasonConnectionRefused)
		l.again()
	}
	// Hosts are checked only within 48 hours after the record of the domain was seen, so that comes first after a jump of 30 days.
	l.check(30*24*time.Hour, recipes.ReasonResolverFailure)
	for _, wait := range []time.Duration{0, 5 * time.Minute, 30 * time.Minute, 4 * time.Hour} {
		l.check(wait, recipes.ReasonResolverFailure)
	}
	rechecks := func() string {
		return l.db.QueryAdmin(t, `select count(*)::text from runs where purpose = 'regression'`)
	}
	if got := rechecks(); got != "4" {
		t.Fatalf("%s re-checks: %s", got, l.db.QueryAdmin(t, `select string_agg(concat_ws(' ', purpose, created_at, concluded_at, verdict), E'\n' order by created_at) from runs`))
	}
	l.check(2*time.Hour, recipes.ReasonResolverFailure)
	if got := rechecks(); got != "4" {
		t.Fatalf("%s re-checks after two hours", got)
	}
	l.again().setPolicy(map[string]any{"policy.recheckIntervalSeconds": 3600})
	l.check(0, recipes.ReasonConnectionRefused)
	if got := rechecks(); got != "5" {
		t.Errorf("%s re-checks after the interval was made shorter", got)
	}
	if d := l.wantState(id, "closed_verified"); d.at("timeline.items").([]any)[0].(map[string]any)["event"] != "recheck_clean" {
		t.Errorf("case = %s", d.raw)
	}
}

// A domain that is added again gets back only as many host names as the quota allows. The case that is left out says that its
// domain is gone, and gets it back with the next finding for which there is room.
func TestLostHostnamesComeBackWithinTheQuota(t *testing.T) {
	l := newLoop(t)
	first := l.admin.addFinding(portFinding("a.example.com", 1)).str("case.id")
	second := l.admin.addFinding(portFinding("b.example.com", 1)).str("case.id")
	l.admin.do("DELETE", "/api/v1/domains/"+l.domain, nil).want(204, "")
	l.admin.setPolicy(map[string]any{"quotas.maxHostnames": 1})
	l.domain = l.admin.addDomain("example.com")
	state := func(id string) any { t.Helper(); return l.admin.getCase(id).at("ownership.state") }
	if state(first) != "not_proven" || state(second) != "removed" {
		t.Errorf("ownership = %v, %v", state(first), state(second))
	}
	l.admin.do("POST", "/api/v1/findings", portFinding("b.example.com", 1)).want(409, "hostname_quota_exceeded")
	l.admin.setPolicy(map[string]any{"quotas.maxHostnames": 2})
	if r := l.admin.addFinding(portFinding("b.example.com", 1)); r.at("case.id") != second || r.at("case.domainId") != l.domain {
		t.Errorf("case = %s", r.raw)
	}
	l.verify()
}
