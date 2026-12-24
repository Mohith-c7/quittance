package main

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

// qaVerify makes a pack of a period and lets the program of the recipient check it.
func (l *loop) qaVerify(quittance func([]string, ...string) (int, string), file func([]byte) string, key string, body any) string {
	l.t.Helper()
	code, out := quittance(nil, "verify", file(l.admin.downloadPack(l.admin.createPack(body)).raw), "--trusted-key", key)
	if code != 0 || !strings.HasPrefix(out, "VERIFIED\n") {
		l.t.Errorf("pack of %v: quittance verify = %d\n%s", body, code, out)
	}
	return out
}

// E7.1, E8.1. While a fix is verified, a vantage point is revoked after it has answered and before the run ends, another takes
// its place, and the ledger key is replaced. The closure must rest only on what still counts, and every pack must verify: the
// whole ledger, and the period of each single entry.
func TestQAKeysChangeDuringVerification(t *testing.T) {
	quittance, file := buildCommand(t)
	l := newLoop(t)
	key := l.admin.ledgerKey()
	id := l.confirmed(5432)
	l.admin.act(id, "fix-claims").want(200, "")
	l.check(time.Minute, recipes.ReasonConnectionRefused)
	l.wantState(id, "verifying")

	// The second run: the first vantage point has answered when it is revoked.
	l.clk.Advance(31 * time.Minute)
	l.round()
	l.clk.Advance(checks.StartDelay)
	gone := l.vantages[0]
	gone.Work(recipes.ReasonConnectionRefused)
	gone.Revoke()
	l.vantages = []*fakevantage.Vantage{l.vantages[1], l.vantages[2], l.fake.Enrol("vp-qa", evidence.Operator)}
	l.answer(recipes.ReasonConnectionRefused, recipes.ReasonConnectionRefused, recipes.ReasonConnectionRefused)
	l.round()
	l.again()
	d := l.wantState(id, "verifying")
	if d.at("case.verification.cleanRuns") != 2.0 {
		t.Fatalf("two of the three that can still count saw nothing, so this is a clean run: %s", d.raw)
	}
	l.admin.rotateLedgerKey()

	l.check(31*time.Minute, recipes.ReasonConnectionRefused)
	l.again()
	d = l.wantState(id, "closed_verified")
	if n := len(d.at("closure.runEntries").([]any)); n != 3 {
		t.Errorf("the closure rests on %d runs: %s", n, d.raw)
	}
	l.verify()

	// A regression after all that.
	l.check(24*time.Hour, recipes.ReasonConnectionAccepted)
	l.again()
	l.wantState(id, "confirmed")
	l.verify()

	out := l.qaVerify(quittance, file, key, wholeYear)
	if !strings.Contains(out, "db.example.com") {
		t.Errorf("the pack does not show the case:\n%s", out)
	}
	times := strings.Fields(l.db.QueryAdmin(t, `select string_agg(distinct to_char(recorded_at at time zone 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), ' ') from ledger_entries`))
	if len(times) < 6 { // The proof, the confirmation, the claim, three clean runs and the regression, some at the same time.
		t.Fatalf("times = %q", times)
	}
	for _, at := range times {
		from, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		l.qaVerify(quittance, file, key, period(at, from.Add(time.Second).Format(time.RFC3339)))
	}
}

// E3.3, E7. A domain is removed while a check of a case under it is under way. The run was made while the proof held, so it still
// counts (ADR 0015, section 2, "one thing at a time"). No other starts until the domain is back and proven, and the ledger verifies.
func TestQADomainRemovedDuringARun(t *testing.T) {
	for name, tt := range map[string]struct {
		late  recipes.Reason
		state string
	}{
		"late answers are clean":   {recipes.ReasonConnectionRefused, "closed_verified"},
		"late answers are exposed": {recipes.ReasonConnectionAccepted, "confirmed"},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLoop(t)
			l.admin.setPolicy(map[string]any{"policy.closureK": 1, "policy.closureMinIntervalSeconds": 0})
			id := l.confirmed(5432)
			l.admin.act(id, "fix-claims").want(200, "")
			l.clk.Advance(time.Minute)
			l.round()
			l.clk.Advance(checks.StartDelay)
			var jobs []checks.Job
			for _, v := range l.vantages {
				jobs = append(jobs, v.MustLease())
			}
			l.admin.do("DELETE", "/api/v1/domains/"+l.domain, nil).want(204, "")
			for i, v := range l.vantages {
				if err := v.Answer(jobs[i], v.Result(tt.late)); err != nil {
					t.Fatal(err)
				}
			}
			for range 4 {
				l.clk.Advance(5 * time.Minute)
				l.round()
			}
			l.again()
			l.wantState(id, tt.state)
			l.verify()
			if got := l.db.QueryAdmin(t, `select count(*)::text from runs where concluded_at is null`); got != "0" {
				t.Errorf("%s runs never end", got)
			}
			runs := l.db.QueryAdmin(t, `select count(*)::text from runs where case_id is not null`)
			l.clk.Advance(48 * time.Hour)
			l.round()
			if got := l.db.QueryAdmin(t, `select count(*)::text from runs where case_id is not null`); got != runs {
				t.Errorf("%s runs under a domain that was removed, %s before", got, runs)
			}
			l.again()
			l.domain = l.admin.addDomain("example.com")
			l.prove(l.domain)
			for range 3 {
				l.check(time.Minute, recipes.ReasonConnectionAccepted)
			}
			l.again()
			l.wantState(id, "confirmed")
			l.verify()
		})
	}
}

// qaSecondServer is another process of the same installation: it shares only the database, the clock and the master key.
func qaSecondServer(t *testing.T, a *app) (work, string) {
	t.Helper()
	w, err := newWork(a.db.Store, a.clk, a.fake.Ledger, a.master, a.fake.Logger())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Server{Common: config.Common{Environment: config.Production}, Access: config.Access{
		SessionIdleTimeout: 30 * time.Minute, SessionAbsoluteTimeout: 12 * time.Hour, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	}}
	routes := newRoutes(services{
		store: a.db.Store, clock: a.clk, logger: a.fake.Logger(), cfg: cfg, hasher: auth.NewHasher(auth.HashParams{MemoryKiB: 64, Iterations: 1, Parallelism: 1}),
		ledger: a.fake.Ledger, work: w, observations: w.checks,
	})
	srv := httptest.NewServer(newHandler(cfg, a.fake.Logger(), a.clk, routes.Router()))
	t.Cleanup(srv.Close)
	return w, srv.URL
}

// E5.2. The same file reaches two servers at the same moment. Each server allows an organisation one upload, but does not know of the
// other's. There is one case for each claim, no finding is lost, and one run for each case follows.
func TestQATwoServersTakeTheSameFile(t *testing.T) {
	l := newLoop(t)
	otherWork, otherURL := qaSecondServer(t, l.app)
	_, secret := l.admin.addKey("scanner", auth.Analyst)
	const cases, rounds = 60, 3
	var lines []string
	for i := range cases {
		lines = append(lines, nucleiLine("redis-detect", "tcp", fmt.Sprintf("h%d.example.com:6379", i)))
	}
	file := strings.Join(lines, "\n")
	for round := range rounds {
		var wg sync.WaitGroup
		statuses := make([]int, 2)
		for i, base := range []string{l.url, otherURL} {
			wg.Go(func() {
				req, err := http.NewRequest("POST", base+"/api/v1/findings/nuclei", strings.NewReader(file))
				if err != nil {
					return
				}
				req.Header.Set("Content-Type", "application/x-ndjson")
				req.Header.Set("Authorization", "Bearer "+secret)
				if res, err := http.DefaultClient.Do(req); err == nil {
					statuses[i] = res.StatusCode
					res.Body.Close()
				}
			})
		}
		wg.Wait()
		if statuses[0] != 200 || statuses[1] != 200 {
			t.Errorf("round %d: statuses = %v", round, statuses)
		}
	}
	if got, want := l.db.QueryAdmin(t, `select concat_ws(' ', (select count(*) from cases), (select sum(findings) from cases), (select count(*) from findings),
		(select count(*) from hostnames), (select count(*) from case_entries))`), fmt.Sprint(cases, " ", cases*rounds*2, " ", cases*rounds*2, " ", cases, " ", cases*rounds*2); got != want {
		t.Errorf("cases, their findings, findings, host names, entries = %s, want %s", got, want)
	}
	l.clk.Advance(checks.StartDelay)
	l.report()
	var wg sync.WaitGroup
	for _, w := range []work{l.work, otherWork, l.work, otherWork} {
		wg.Go(func() {
			if err := w.scheduler.Round(l.fake.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got, want := l.db.QueryAdmin(t, `select concat_ws(' ', count(*), count(distinct case_id)) from runs where case_id is not null`), fmt.Sprint(cases, " ", cases); got != want {
		t.Errorf("runs and their cases = %s, want %s", got, want)
	}
	l.clk.Advance(checks.StartDelay)
	l.answer(recipes.ReasonConnectionAccepted, recipes.ReasonConnectionAccepted, recipes.ReasonConnectionAccepted)
	for _, c := range l.verify().Cases {
		if c.State != evidence.StateConfirmed {
			t.Errorf("case %s is %s", c.ID, c.State)
		}
	}
}

// E5.1, E5.2. Values at and beyond every limit, as a tool or somebody hostile can write them. Whatever is accepted can be read again:
// a claim must not make the page of its case fail for good.
func TestQABoundaryValuesOfAFile(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	label := strings.Repeat("a", 61)
	longest := strings.Repeat(label+".", 3) + strings.Repeat("b", 253-3*62-len(".example.com")) + ".example.com"
	if len(longest) != 253 {
		t.Fatalf("%d", len(longest))
	}
	line := func(template, name, at, timestamp string) string {
		return fmt.Sprintf(`{"template-id":%q,"info":{"name":%q,"severity":" CRITICAL "},"type":"http","matched-at":%q,"timestamp":%q}`, template, name, at, timestamp)
	}
	const ok = "2026-12-24T08:00:00Z"
	for name, text := range map[string]string{
		"longest host name":              line("x", "longest", "https://"+longest+":65535/", ok),
		"path beyond the limit":          line("git-config", "path", "https://www.example.com/"+strings.Repeat("é", 3000), ok),
		"texts beyond the limit":         line(strings.Repeat("\U0001F600", 300), strings.Repeat("\U0001F600", 300), "https://www.example.com/", ok),
		"NUL everywhere":                 `{"template-id":"a\u0000b","info":{"name":"\u0000","severity":"\u0000"},"type":"\u0000","matched-at":"https://www.example.com/\u0000","timestamp":"\u0000"}`,
		"empty members":                  `{"template-id":"","info":{},"type":"","matched-at":"www.example.com"}`,
		"line feeds of Windows":          line("x", "crlf", "https://www.example.com/", ok) + "\r",
		"first moment":                   line("x", "first moment", "https://www.example.com/", "0001-01-01T00:00:00Z"),
		"moment before the first year":   line("x", "before year 1", "https://www.example.com/", "0001-01-01T00:00:00+14:00"),
		"last second":                    line("x", "last second", "https://www.example.com/", "9999-12-31T23:59:59Z"),
		"last microsecond":               line("x", "last microsecond", "https://www.example.com/", "9999-12-31T23:59:59.999999Z"),
		"last nanosecond":                line("x", "last nanosecond", "https://www.example.com/", "9999-12-31T23:59:59.999999999Z"),
		"moment after the last year":     line("x", "after year 9999", "https://www.example.com/", "9999-12-31T23:59:59-14:00"),
		"first nanoseconds of the years": line("x", "first nanoseconds", "https://www.example.com/", "0001-01-01T00:00:00.0000001Z"),
	} {
		t.Run(name, func(t *testing.T) {
			outer := a.t
			a.t = t
			defer func() { a.t = outer }()
			before := a.db.QueryAdmin(t, `select count(*)::text from findings`)
			a.clk.Advance(20 * time.Second) // For another upload.
			admin.upload(text).want(200, "")
			if a.db.QueryAdmin(t, `select count(*)::text from findings`) == before {
				t.Fatal("the line was rejected")
			}
			id := a.db.QueryAdmin(t, `select case_id::text from findings order by entry_seq desc limit 1`)
			for _, page := range []string{"", "/findings", "/timeline", "/runs"} {
				if r := admin.do("GET", "/api/v1/cases/"+id+page, nil); r.status != 200 {
					t.Errorf("the case cannot be read any more: %s = %d %s", r.what, r.status, r.raw)
				}
			}
		})
	}
	if r := admin.do("GET", "/api/v1/cases?view=all&limit=200", nil); r.status != 200 {
		t.Errorf("list = %d %s", r.status, r.raw)
	}
	for entry := range strings.Lines(a.logs.String()) {
		if strings.Contains(entry, `"level":"ERROR"`) {
			t.Errorf("the server logged %s", entry)
		}
	}
}

// The largest values that a person can enter fit in every table, however they are encoded.
func TestQALargestFindingByHand(t *testing.T) {
	_, admin := newOrgApp(t)
	admin.addDomain("example.com")
	admin.addFinding(map[string]any{
		"target": "www.example.com", "title": strings.Repeat("\U0001F600", 200), "severity": "critical",
		"check": check("path_with_text", "scheme", "https", "port", 65535, "path", "/"+strings.Repeat("&", 511), "contains", strings.Repeat("<", 256)),
	}).want(201, "")
	for name, body := range map[string]map[string]any{
		"text":   check("path_with_text", "scheme", "https", "path", "/", "contains", strings.Repeat("<", 257)),
		"path":   check("path_with_text", "scheme", "https", "path", "/"+strings.Repeat("a", 512), "contains", "x"),
		"port":   check("port", "port", -1),
		"port 0": check("port", "port", 0),
	} {
		t.Run(name, func(t *testing.T) {
			admin.do("POST", "/api/v1/findings", map[string]any{"target": "www.example.com", "title": "x", "severity": "low", "check": body}).want(422, "validation_failed")
		})
	}
}

// A cursor that somebody has changed is refused or gives a page. It is never an error of the server.
func TestQAChangedCursors(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	for i := range 4 {
		admin.addFinding(portFinding(fmt.Sprintf("h%d.example.com", i), 5432))
	}
	const least, most = "-9223372036854775808", "9223372036854775807"
	for _, order := range []string{"next", "title", "-title", "due", "-severity"} {
		page := admin.do("GET", "/api/v1/cases?limit=1&sort="+order, nil).want(200, "")
		raw, err := base64.RawURLEncoding.DecodeString(page.str("nextCursor"))
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.SplitN(string(raw), " ", 6)
		if len(parts) != 6 {
			t.Fatalf("cursor = %q", raw)
		}
		for name, changed := range map[string][]string{
			"least":      {parts[0], parts[1], least, least, least, ""},
			"most":       {parts[0], parts[1], most, most, most, "\U0010FFFF"},
			"too large":  {parts[0], parts[1], most + "0", "0", "0", ""},
			"no id":      {parts[0], "x", "0", "0", "0", ""},
			"short":      {parts[0], parts[1]},
			"long title": {parts[0], parts[1], "0", "0", "0", strings.Repeat("'", 3000)},
			"NUL":        {parts[0], parts[1], "0", "0", "0", "\x00"},
			"not UTF-8":  {parts[0], parts[1], "0", "0", "0", "\xff"},
		} {
			cursor := base64.RawURLEncoding.EncodeToString([]byte(strings.Join(changed, " ")))
			if r := admin.do("GET", "/api/v1/cases?limit=1&sort="+order+"&cursor="+url.QueryEscape(cursor), nil); r.status != 200 && r.status != 422 {
				t.Errorf("%s, %s: %d %s", order, name, r.status, r.raw)
			}
		}
	}
	id := a.db.QueryAdmin(t, `select id::text from cases limit 1`)
	for _, list := range []string{"findings", "timeline"} {
		for _, n := range []string{"0", "-1", most, most + "0", "1e3", "\x00"} {
			cursor := base64.RawURLEncoding.EncodeToString([]byte(n))
			if r := admin.do("GET", "/api/v1/cases/"+id+"/"+list+"?cursor="+cursor, nil); r.status != 200 && r.status != 422 {
				t.Errorf("%s, %q: %d %s", list, n, r.status, r.raw)
			}
		}
	}
	for _, search := range []string{"%", "_", `\`, "'", "%25%00", "\n"} {
		if r := admin.do("GET", "/api/v1/cases?q="+url.QueryEscape(search), nil); r.status == 200 && len(r.items()) != 0 {
			t.Errorf("the search for %q finds %d cases", search, len(r.items()))
		} else if r.status != 200 && r.status != 422 {
			t.Errorf("the search for %q = %d %s", search, r.status, r.raw)
		}
	}
}

// A person who gives up in the middle of a file has added nothing, and the next file is taken.
func TestQAAbandonedUpload(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	_, secret := admin.addKey("scanner", auth.Analyst)
	line := nucleiLine("redis-detect", "tcp", "db.example.com:6379") + "\n"
	for _, chunked := range []bool{false, true} {
		conn, err := net.Dial("tcp", strings.TrimPrefix(a.url, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		head := "POST /api/v1/findings/nuclei HTTP/1.1\r\nHost: x\r\nContent-Type: application/x-ndjson\r\nAuthorization: Bearer " + secret + "\r\n"
		if chunked {
			fmt.Fprintf(conn, "%sTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n", head, len(line), line)
		} else {
			fmt.Fprintf(conn, "%sContent-Length: %d\r\n\r\n%s", head, 100*len(line), line)
		}
		if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
			t.Fatal(err)
		}
		if err := conn.SetReadDeadline(time.Now().Add(20 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if res, err := http.ReadResponse(bufio.NewReader(conn), nil); err == nil {
			if res.StatusCode != 400 {
				t.Errorf("chunked %v: half a file = %d", chunked, res.StatusCode)
			}
			res.Body.Close()
		}
		conn.Close()
		if got := a.db.QueryAdmin(t, `select concat_ws(' ', (select count(*) from cases), (select count(*) from findings), (select count(*) from hostnames))`); got != "0 0 0" {
			t.Fatalf("chunked %v: half a file left cases, findings, host names = %s", chunked, got)
		}
	}
	var last *response
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if last = admin.upload(strings.TrimSpace(line)); last.status != 429 {
			break
		}
	}
	last.want(200, "")
}

// E1.5. Two organisations have the same domain and get the same claim. Each has a case of its own, and what one does to its case, or
// asks for with an id of the other, neither shows nor changes anything of the other's.
func TestQATheSameClaimInTwoOrganisations(t *testing.T) {
	l := newLoop(t)
	id := l.confirmed(5432)
	mine := l.admin.getCase(id)
	domain := l.domain
	l.admin.addOrganization("second")
	second := l.signIn(adminEmail, adminPassword)
	second.switchTo(l.db.QueryAdmin(t, `select id::text from organizations where slug = 'second'`))
	second.addDomain("example.com")
	theirs := second.addFinding(portFinding("db.example.com", 5432)).want(201, "").str("case.id")
	if theirs == id {
		t.Fatal("two organisations share a case")
	}
	if got := l.db.QueryAdmin(t, `select count(distinct fingerprint)::text from cases`); got != "2" {
		t.Errorf("%s fingerprints: the same claim can be recognised across organisations", got)
	}
	if got := second.do("GET", "/api/v1/cases?view=all&domainId="+domain, nil).want(200, "").items(); len(got) != 0 {
		t.Errorf("by the domain of the other organisation: %v", got)
	}
	for _, page := range []string{"", "/findings", "/timeline", "/runs"} {
		second.do("GET", "/api/v1/cases/"+id+page, nil).want(404, "not_found")
	}
	for _, action := range []string{"work", "work-withdrawals", "fix-claims", "reproductions"} {
		second.do("POST", "/api/v1/cases/"+id+"/"+action, map[string]any{"version": mine.at("case.version")}).want(404, "not_found")
	}
	// Here nothing is proven, so nothing may be checked, whatever the other organisation has proven for the same name.
	l.check(10*time.Minute, recipes.ReasonConnectionAccepted)
	if got := l.db.QueryAdmin(t, `select count(*)::text from runs where case_id = $1`, theirs); got != "0" {
		t.Errorf("%s runs without a proof of their own", got)
	}
	if after := l.admin.getCase(id); after.at("case.version") != mine.at("case.version") {
		t.Errorf("the case has changed: %s", after.raw)
	}
}
