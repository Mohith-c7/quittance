package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/cases"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

func (l *loop) runsOfCases() int {
	l.t.Helper()
	n, err := strconv.Atoi(l.db.QueryAdmin(l.t, `select count(*)::text from runs where case_id is not null`))
	if err != nil {
		l.t.Fatal(err)
	}
	return n
}

// wanting returns a case in the state that needs a check at once, or in five minutes if it is new.
func (l *loop) wanting(state string) string {
	l.t.Helper()
	l.admin.setPolicy(map[string]any{"policy.closureMinIntervalSeconds": 0, "policy.closureK": 1})
	if state == "new" {
		id := l.admin.addFinding(portFinding("db.example.com", 5432)).str("case.id")
		l.check(checks.StartDelay, recipes.ReasonResolverFailure)
		return id
	}
	id := l.confirmed(5432)
	l.admin.act(id, "fix-claims").want(200, "")
	if state == "closed_verified" {
		l.check(time.Minute, recipes.ReasonConnectionRefused)
		l.admin.addFinding(portFinding("db.example.com", 5432))
	}
	l.wantState(id, state)
	return id
}

// ADR 0015, section 1: when a case is looked at follows from the policy, so it is worked out again when that changes.
func TestAPolicyChangeReschedulesWaitingCases(t *testing.T) {
	for _, state := range []string{"new", "verifying", "closed_verified"} {
		for path, values := range map[string][2]int{"quotas.minCheckSpacingSeconds": {86400, 10}, "quotas.maxRunsPerHour": {1, 600}} {
			t.Run(state+" "+path, func(t *testing.T) {
				l := newLoop(t)
				id := l.wanting(state)
				before := l.runsOfCases()
				l.admin.setPolicy(map[string]any{path: values[0]})
				l.clk.Advance(10 * time.Minute)
				l.round()
				if got := l.runsOfCases(); got != before {
					t.Fatalf("%d runs in spite of the limit, %d before", got, before)
				}
				l.admin.setPolicy(map[string]any{path: values[1]})
				l.round()
				if got := l.runsOfCases(); got != before+1 {
					t.Errorf("%d runs after the limit was relaxed, want %d", got, before+1)
				}
				l.wantState(id, state)
				l.verify()
			})
		}
	}
}

// A case that is due because the policy has changed, and cannot be stored, waits like any other that fails.
func TestABrokenCaseWaitsAfterAPolicyChange(t *testing.T) {
	l := newLoop(t)
	id := l.wanting("closed_verified")
	l.admin.setPolicy(map[string]any{"quotas.minCheckSpacingSeconds": 86400})
	l.round()
	l.db.ExecAdmin(t, `create function refuse() returns trigger language plpgsql as $$ begin raise exception 'canary failure'; end $$`)
	l.db.ExecAdmin(t, `create trigger refuse before insert on runs for each row when (new.case_id = '`+id+`') execute function refuse()`)
	l.clk.Advance(time.Minute)
	l.admin.setPolicy(map[string]any{"quotas.minCheckSpacingSeconds": 10})
	for i, wait := range []time.Duration{0, 5 * time.Second, 5 * time.Second, time.Minute} {
		l.clk.Advance(wait)
		l.report()
		if err := l.work.scheduler.Round(l.fake.Context()); err != nil {
			t.Fatal(err)
		}
		if got, want := strings.Count(l.logs.String(), "canary failure"), 1+i/3; got != want {
			t.Errorf("round %d: %d failures in the log, want %d", i, got, want)
		}
	}
}

// A file reopens cases under the same quota as a finding by hand.
func TestReopenedCasesOfAFileCountForTheQuota(t *testing.T) {
	l := newLoop(t)
	line := nucleiLine("redis-detect", "tcp", "db.example.com:6379")
	l.admin.upload(line).want(200, "")
	l.check(checks.StartDelay, recipes.ReasonConnectionRefused)
	l.admin.setPolicy(map[string]any{"quotas.maxOpenCases": 1})
	l.admin.addFinding(portFinding("db.example.com", 5432)).want(201, "")
	l.admin.upload(line).want(409, "open_case_quota_exceeded")
	l.admin.setPolicy(map[string]any{"quotas.maxOpenCases": 2})
	if r := l.admin.upload(line, line).want(200, ""); r.at("joined") != 2.0 {
		t.Errorf("upload = %s", r.raw)
	}
	if open := l.admin.do("GET", "/api/v1/cases/counts", nil).want(200, "").at("views.open"); open != 2.0 {
		t.Errorf("%v open cases", open)
	}
	l.verify()
}

// ADR 0016, section 7. After a thousand entries for findings within a day, those that tell nothing new share an entry. None is
// lost, whatever is new is still recorded, and the ledger agrees with the cases.
func TestRepeatedFindingsDoNotFillTheLedger(t *testing.T) {
	l := newLoop(t)
	line := nucleiLine("redis-detect", "tcp", "db.example.com:6379")
	count := func(want string) {
		t.Helper()
		if got := l.db.QueryAdmin(t, `select concat_ws(' ', count(*), count(distinct entry_seq), count(*) filter (where repeated), max(number)) from findings`); got != want {
			t.Errorf("findings, entries, repeated, last number = %s, want %s", got, want)
		}
	}
	if r := l.admin.upload(slices.Repeat([]string{line}, 1300)...).want(200, ""); r.at("accepted") != 1300.0 || r.at("openedCases") != 1.0 {
		t.Errorf("upload = %s", r.raw)
	}
	count("1300 1000 300 1300")
	id := l.db.QueryAdmin(t, `select id::text from cases`)
	seen, cursor := map[any]bool{}, ""
	for {
		page := l.admin.do("GET", "/api/v1/cases/"+id+"/findings?limit=200"+cursor, nil).want(200, "")
		for _, f := range page.items() {
			seen[f["id"]] = true
		}
		if page.at("nextCursor") == nil {
			break
		}
		cursor = "&cursor=" + page.str("nextCursor")
	}
	if len(seen) != 1300 {
		t.Errorf("the pages have %d findings", len(seen))
	}
	// What is new has an entry: a higher severity, another source and another case.
	l.admin.upload(strings.Replace(line, "medium", "critical", 1), line).want(200, "")
	count("1302 1001 301 1302")
	l.admin.addFinding(map[string]any{"target": "db.example.com", "title": "x", "severity": "low", "check": check("port", "port", 6379)}).want(200, "")
	count("1303 1002 301 1303")
	l.admin.addFinding(portFinding("db.example.com", 5432)).want(201, "")
	count("1304 1003 301 1303")
	if d := l.admin.getCase(id); d.at("case.severity") != "critical" || d.at("case.findings") != 1303.0 {
		t.Errorf("case = %s", d.raw)
	}
	l.verify()
	// One on a case that was not reproduced asks for another look.
	l.check(checks.StartDelay, recipes.ReasonConnectionRefused)
	l.check(time.Minute, recipes.ReasonConnectionRefused)
	l.wantState(id, "not_reproduced")
	l.admin.upload(line, line).want(200, "")
	l.wantState(id, "new")
	count("1306 1004 302 1305")
	l.verify()
	l.clk.Advance(25 * time.Hour)
	l.again().upload(line).want(200, "")
	count("1307 1005 302 1306")
}

// There is a limit for all findings of a day together, and one for the requests of each caller.
func TestFindingsAreLimited(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	line := nucleiLine("redis-detect", "tcp", "db.example.com:6379")
	const limit = 30_000
	admin.upload(line).want(200, "")
	a.clk.Advance(time.Minute)
	full := slices.Repeat([]string{line}, cases.MaxUploadLines)
	admin.upload(full...).want(200, "")
	a.clk.Advance(time.Minute)
	rest := full[:limit-cases.MaxUploadLines]
	if r := admin.upload(rest...).want(429, "rate_limited"); r.header.Get("Retry-After") != fmt.Sprint(24*3600-120) {
		t.Errorf("Retry-After = %s", r.header.Get("Retry-After"))
	}
	admin.upload(rest[1:]...).want(200, "")
	admin.do("POST", "/api/v1/findings", portFinding("db.example.com", 1)).want(429, "rate_limited")
	if got := a.db.QueryAdmin(t, `select count(*)::text from findings`); got != fmt.Sprint(limit) {
		t.Errorf("%s findings", got)
	}
	a.clk.Advance(24 * time.Hour)
	admin = a.signIn(adminEmail, adminPassword)
	admin.addFinding(portFinding("db.example.com", 1)).want(201, "")

	_, secret := admin.addKey("scanner", auth.Analyst)
	key := a.withKey(secret)
	refused := 0
	for range 201 {
		if r := key.do("POST", "/api/v1/findings", portFinding("db.example.com", 1)); r.status == 429 {
			refused++
			if r.want(429, "rate_limited").header.Get("Retry-After") != "2" {
				t.Errorf("Retry-After = %s", r.header.Get("Retry-After"))
			}
		}
	}
	if refused != 1 {
		t.Errorf("%d of 201 requests were refused", refused)
	}
	admin.do("POST", "/api/v1/findings", portFinding("db.example.com", 1)).want(200, "")
}

// A file with a new case on each line is what holds the lock of the ledger for the longest: every line needs a signature. Those who
// wait for it meanwhile do not keep other organisations from the database.
func TestAnUploadOfNewCasesDoesNotStopOtherOrganisations(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	_, busy := admin.addKey("scanner", auth.Analyst)
	var senders []string // Each has a limit of its own for actions on cases, which nobody reaches here.
	for i := range 60 {  // More than wait for their turn at a time.
		_, secret := admin.addKey(fmt.Sprintf("sender %d", i), auth.Analyst)
		senders = append(senders, secret)
	}
	admin.switchTo(admin.addOrganization("second"))
	_, other := admin.addKey("reader", auth.Viewer)
	var file strings.Builder
	const lines = 9000
	for port := range lines {
		file.WriteString(nucleiLine("redis-detect", "tcp", fmt.Sprintf("db.example.com:%d", 1+port)) + "\n")
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() {
		defer close(done)
		status, took := auditRequest("POST", a.url+"/api/v1/findings/nuclei", busy, "application/x-ndjson", file.String())
		if t.Logf("the upload took %s", took); status != 200 {
			t.Errorf("the upload = %d", status)
		}
	})
	for a.db.QueryAdmin(t, `select count(*)::text from pg_locks where locktype = 'advisory' and granted and classid = 1903455852`) == "0" {
		select {
		case <-done:
			t.Fatal("the upload ended before it was seen")
		case <-time.After(5 * time.Millisecond):
		}
	}
	var refused, sent atomic.Int64
	for _, sender := range senders {
		wg.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				// An action needs the lock, whether the case exists or not.
				status, _ := auditRequest("POST", a.url+"/api/v1/cases/00000000-0000-0000-0000-000000000001/work", sender, "application/json", `{"version":1}`)
				if sent.Add(1); status == 503 {
					refused.Add(1)
				} else if status != 404 {
					t.Errorf("an action = %d", status)
				}
				// An answer 503 comes at once. Without a pause a sender would reach its own limit, and wait for the lock no more.
				select {
				case <-done:
					return
				case <-time.After(500 * time.Millisecond):
				}
			}
		})
	}
	var worst time.Duration
	for running := true; running; {
		select {
		case <-done:
			running = false
		case <-time.After(50 * time.Millisecond):
			status, took := auditRequest("GET", a.url+"/api/v1/cases", other, "", "")
			if worst = max(worst, took); status != 200 {
				t.Errorf("the other organisation got %d", status)
			}
		}
	}
	t.Logf("longest wait of the other organisation: %s; %d of %d requests were refused", worst, refused.Load(), sent.Load())
	if worst > 2*time.Second {
		t.Errorf("one organisation kept another one waiting for %s", worst)
	}
	if refused.Load() == 0 {
		t.Error("nobody was refused, although more wait than there is room for")
	}
}

// The host names that come back with their domain are in the audit log, and no filter takes a wrong id for none.
func TestRestoredHostnamesAndTheZeroID(t *testing.T) {
	_, admin := newOrgApp(t)
	domain := admin.addDomain("example.com")
	admin.addFinding(portFinding("a.example.com", 1))
	admin.addFinding(portFinding("b.example.com", 1))
	admin.do("DELETE", "/api/v1/domains/"+domain, nil).want(204, "")
	admin.addDomain("example.com")
	events := admin.do("GET", "/api/v1/audit-events?action=domain.added", nil).want(200, "").items()
	if len(events) != 2 || events[0]["details"].(map[string]any)["restoredHostnames"] != "2" || events[1]["details"].(map[string]any)["restoredHostnames"] != nil {
		t.Errorf("events = %v", events)
	}
	for _, path := range []string{"/api/v1/cases", "/api/v1/cases/counts"} {
		admin.do("GET", path+"?domainId=00000000-0000-0000-0000-000000000000", nil).want(422, "validation_failed")
	}
}

// Everything that is done to a case has an entry for ever, so there is a limit for each caller and one for the organisation.
func TestActionsOnCasesAreLimited(t *testing.T) {
	l := newLoop(t)
	id := l.confirmed(6379)
	version := l.admin.getCase(id).at("case.version")
	steps := []string{"/work", "/work-withdrawals"}
	act := func(c *client, i int) *response {
		t.Helper()
		r := c.do("POST", "/api/v1/cases/"+id+steps[i%2], map[string]any{"version": version})
		if r.status == 200 {
			version = r.at("case.version")
		}
		return r
	}
	_, secret := l.admin.addKey("robot", auth.Analyst)
	key := l.withKey(secret)
	entries := func() string {
		return l.db.QueryAdmin(t, `select concat_ws(' ', count(*), count(acted_at)) from case_entries where case_id = '`+id+`'`)
	}
	before := entries()
	for i := range 200 {
		act(key, i).want(200, "")
	}
	if r := act(key, 0).want(429, "rate_limited"); r.header.Get("Retry-After") != "10" {
		t.Errorf("Retry-After = %s", r.header.Get("Retry-After"))
	}
	var all, acted int
	if _, err := fmt.Sscan(before, &all, &acted); err != nil || acted != 0 {
		t.Fatalf("entries before = %q: findings and verdicts are no actions", before)
	}
	if got := entries(); got != fmt.Sprintf("%d 200", all+200) {
		t.Errorf("entries = %s, before %s", got, before)
	}
	act(l.admin, 0).want(200, "") // Others are not held up by the key.

	// The limit of the organisation. The entries of other cases stand in for actions, because 10,000 requests take minutes.
	const limit = 10_000
	var lines []string
	for port := range limit - 201 - 1 {
		lines = append(lines, nucleiLine("redis-detect", "tcp", fmt.Sprintf("db.example.com:%d", 10_000+port)))
	}
	l.admin.setPolicy(map[string]any{"quotas.maxOpenCases": 20_000})
	l.admin.upload(lines...).want(200, "")
	l.db.ExecAdmin(t, `update case_entries set acted_at = '`+l.clk.Now().Format(time.RFC3339Nano)+`' where case_id <> '`+id+`'`)
	if got := l.db.QueryAdmin(t, `select count(acted_at)::text from case_entries`); got != fmt.Sprint(limit-1) {
		t.Fatalf("%s actions", got)
	}
	act(l.admin, 1).want(200, "")
	head := l.db.QueryAdmin(t, `select max(seq)::text from ledger_entries`)
	l.clk.Advance(20 * time.Minute)
	if r := act(l.admin, 0).want(429, "rate_limited"); r.header.Get("Retry-After") != fmt.Sprint(24*3600-20*60) {
		t.Errorf("Retry-After = %s", r.header.Get("Retry-After"))
	}
	if got := l.db.QueryAdmin(t, `select max(seq)::text from ledger_entries`); got != head {
		t.Errorf("a refused action added entries: %s, before %s", got, head)
	}
	l.clk.Advance(24*time.Hour - 20*time.Minute)
	act(l.again(), 0).want(200, "")
}
