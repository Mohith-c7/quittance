package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/cases"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

func check(kind string, members ...any) map[string]any {
	c := map[string]any{"kind": kind}
	for i := 0; i < len(members); i += 2 {
		c[members[i].(string)] = members[i+1]
	}
	return c
}

func (c *client) setPolicy(changes map[string]any) {
	c.a.t.Helper()
	for path, v := range changes {
		c.changePolicy(path, v).want(200, "")
	}
}

func (c *client) upload(lines ...string) *response {
	c.a.t.Helper()
	return c.with("Content-Type", "application/x-ndjson").do("POST", "/api/v1/findings/nuclei", strings.Join(lines, "\n"))
}

func nucleiLine(template, protocol, matchedAt string) string {
	return fmt.Sprintf(`{"template-id":%q,"info":{"name":"Claim of %s","severity":"medium"},"type":%q,"matched-at":%q,"timestamp":"2026-12-24T08:00:00Z"}`,
		template, template, protocol, matchedAt)
}

// A target or a check that is not acceptable opens no case, and the preview says so before.
func TestFindingsThatAreRefused(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	text := strings.Repeat("x", 201)
	for name, tt := range map[string]struct {
		change map[string]any
		fields []string
		// preview is the reason that the preview gives instead of an error.
		preview string
	}{
		"address":                {map[string]any{"target": "203.0.113.9:25"}, []string{"target"}, "ip_target_not_supported"},
		"outside":                {map[string]any{"target": "www.example.edu"}, []string{"target"}, "outside_organisation_domains"},
		"not a host name":        {map[string]any{"target": "ftp://www.example.com"}, []string{"target"}, "invalid_hostname"},
		"spaces":                 {map[string]any{"target": "   "}, []string{"target"}, ""},
		"no target":              {map[string]any{"target": ""}, []string{"target"}, ""},
		"long title":             {map[string]any{"title": text}, []string{"title"}, ""},
		"invisible title":        {map[string]any{"title": "\u200b"}, []string{"title"}, ""},
		"severity":               {map[string]any{"severity": "urgent"}, []string{"severity"}, ""},
		"unknown kind":           {map[string]any{"check": check("guess")}, []string{"check.kind"}, ""},
		"port that is missing":   {map[string]any{"check": check("port")}, []string{"check.port"}, ""},
		"port 0":                 {map[string]any{"check": check("path_with_text", "scheme", "http", "path", "/x", "contains", "x", "port", 0)}, []string{"check.port"}, ""},
		"port 65536":             {map[string]any{"check": check("port", "port", 65536)}, []string{"check.port"}, ""},
		"member of another kind": {map[string]any{"check": check("alias", "port", 1)}, []string{"check.port"}, ""},
		"path with a query":      {map[string]any{"check": check("path_with_text", "scheme", "https", "path", "/x?y=1", "contains", "x")}, []string{"check.path"}, ""},
		"scheme":                 {map[string]any{"check": check("path_with_text", "scheme", "gopher", "path", "/x", "contains", "x")}, []string{"check.scheme"}, ""},
		"empty text":             {map[string]any{"check": check("path_with_text", "scheme", "https", "path", "/x", "contains", "")}, []string{"check.contains"}, ""},
		"matcher":                {map[string]any{"check": check("path_with_matcher", "scheme", "https", "path", "/x", "matcher", "passwords")}, []string{"check.matcher"}, ""},
		"no defects":             {map[string]any{"check": check("certificate", "port", 443, "defects", []string{})}, []string{"check.defects"}, ""},
		"unknown defect":         {map[string]any{"check": check("certificate", "port", 443, "defects", []string{"ugly"})}, []string{"check.defects"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			body := portFinding("www.example.com", 5432)
			for k, v := range tt.change {
				body[k] = v
			}
			if r := admin.do("POST", "/api/v1/findings", body).want(422, "validation_failed"); !slices.Equal(r.fields(), tt.fields) {
				t.Errorf("fields = %q: %s", r.fields(), r.raw)
			}
			if tt.preview == "" {
				admin.do("POST", "/api/v1/findings/preview", body).want(422, "validation_failed")
			} else if r := admin.do("POST", "/api/v1/findings/preview", body).want(200, ""); r.at("reason") != tt.preview || r.at("acceptable") != false {
				t.Errorf("preview = %s", r.raw)
			}
		})
	}
	admin.do("POST", "/api/v1/findings", `{"target":"www.example.com","title":"x","severity":"low","check":{"kind":"none","note":"x"}}`).want(400, "invalid_json")
	if got := a.db.QueryAdmin(t, `select concat_ws(' ', (select count(*) from cases), (select count(*) from findings), (select count(*) from hostnames))`); got != "0 0 0" {
		t.Errorf("cases, findings, host names = %s", got)
	}
}

// Every kind of check leads to its recipe, and the preview tells what the entry then does.
func TestFindingsByHand(t *testing.T) {
	_, admin := newOrgApp(t)
	domain := admin.addDomain("example.com")
	for i, tt := range []struct {
		check          map[string]any
		recipe, params string
	}{
		{check("port", "port", 5432), "tcp.port_open", `{"controlPorts":[80,443],"port":5432}`},
		{check("path_with_matcher", "scheme", "https", "path", "/.git/config", "matcher", "git-config"), "http.path_exposed", ""},
		{check("path_with_text", "scheme", "http", "port", 8080, "path", "/x", "contains", "secret <b>"), "http.path_exposed", ""},
		{check("certificate", "port", 443, "defects", []string{"expired", "name_mismatch"}), "tls.certificate", ""},
		{check("alias"), "dns.dangling_cname", `{}`},
	} {
		host := fmt.Sprintf("h%d.example.com", i)
		body := map[string]any{"target": "HTTPS://user:pw@" + strings.ToUpper(host) + "./a;b=1?c=2#d", "title": "Claim", "severity": "critical", "check": tt.check}
		p := admin.do("POST", "/api/v1/findings/preview", body).want(200, "")
		if p.at("hostname") != host || p.at("newHostname") != true || p.at("ownership.state") != "not_proven" || p.at("existingCase") != nil || p.at("mapping.check.recipe") != tt.recipe {
			t.Errorf("preview = %s", p.raw)
		}
		r := admin.do("POST", "/api/v1/findings", body).want(201, "")
		if fmt.Sprint(r.at("case.mapping")) != fmt.Sprint(p.at("mapping")) || r.at("case.reproduceStatus") != "blocked_no_ownership_proof" ||
			r.at("case.block.ownership.domainId") != domain || r.at("case.nextStep.move") != "prove_domain" || r.at("case.nextStep.actor") != "you" {
			t.Errorf("created = %s", r.raw)
		}
		if params, _ := json.Marshal(r.at("case.mapping.check.params")); tt.params != "" && string(params) != tt.params {
			t.Errorf("params = %s", params)
		}
		if at := r.at("finding.matchedAt").(map[string]any); at["path"] != "/a" || at["queryRemoved"] != true || at["parametersRemoved"] != true || at["port"] != 443.0 {
			t.Errorf("matchedAt = %v", at)
		}
		if strings.Contains(string(r.raw), "pw@") || strings.Contains(string(r.raw), "c=2") {
			t.Errorf("created = %s", r.raw)
		}
		if p := admin.do("POST", "/api/v1/findings/preview", body).want(200, ""); p.at("existingCase.id") != r.at("case.id") || p.at("newHostname") != false {
			t.Errorf("preview = %s", p.raw)
		}
	}
	// Nobody can check this one. The same claim about another port is another case.
	none := map[string]any{"target": "h0.example.com", "title": "Weak  Password policy", "severity": "low", "check": check("none")}
	first := admin.do("POST", "/api/v1/findings", none).want(201, "")
	if first.at("case.state") != "unverifiable" || first.at("case.mapping.cause") != "declared_unverifiable" || first.at("case.nextStep.reason") != "no_recipe" ||
		first.at("case.block") != nil || first.at("finding.matchedAt") != nil {
		t.Errorf("created = %s", first.raw)
	}
	none["title"], none["severity"] = "weak password policy", "high"
	joined := admin.do("POST", "/api/v1/findings", none).want(200, "")
	if joined.at("case.id") != first.at("case.id") || joined.at("case.findings") != 2.0 || joined.at("case.severity") != "high" || joined.at("case.title") != "Weak  Password policy" {
		t.Errorf("joined = %s", joined.raw)
	}
	none["target"] = "h0.example.com:8443"
	admin.do("POST", "/api/v1/findings", none).want(201, "")
	id := first.str("case.id")
	page := admin.do("GET", "/api/v1/cases/"+id+"/findings?limit=1", nil).want(200, "")
	next := admin.do("GET", "/api/v1/cases/"+id+"/findings?limit=1&cursor="+page.str("nextCursor"), nil).want(200, "")
	if page.items()[0]["severity"] != "high" || next.items()[0]["severity"] != "low" || next.at("nextCursor") != nil {
		t.Errorf("pages = %s and %s", page.raw, next.raw)
	}
	if events := admin.events("?action=hostname.added"); len(events) != 5 {
		t.Errorf("%d host names in the audit log", len(events))
	}
	names := admin.do("GET", "/api/v1/domains/"+domain+"/hostnames", nil).want(200, "").items()
	if len(names) != 5 || names[0]["origin"] != "finding" || names[0]["openCases"] != 3.0 {
		t.Errorf("host names = %v", names)
	}
}

// The quotas of host names and open cases hold for both ways in.
func TestQuotasOfFindings(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	admin.setPolicy(map[string]any{"quotas.maxHostnames": 2, "quotas.maxOpenCases": 3})
	admin.addFinding(portFinding("a.example.com", 1))
	admin.addFinding(portFinding("b.example.com", 1))
	admin.do("POST", "/api/v1/findings", portFinding("c.example.com", 1)).want(409, "hostname_quota_exceeded")
	if r := admin.do("POST", "/api/v1/findings/preview", portFinding("c.example.com", 1)).want(200, ""); r.at("reason") != "hostname_quota_exceeded" {
		t.Errorf("preview = %s", r.raw)
	}
	// Two new cases do not fit, so nothing of the file is stored. A file with one does.
	redis := nucleiLine("redis-detect", "tcp", "a.example.com:6379")
	admin.upload(redis, nucleiLine("mysql-detect", "tcp", "a.example.com:3306")).want(409, "open_case_quota_exceeded")
	if got := a.db.QueryAdmin(t, `select count(*)::text from findings`); got != "2" {
		t.Errorf("%s findings", got)
	}
	r := admin.upload(redis, redis, nucleiLine("redis-detect", "tcp", "d.example.com:6379")).want(200, "")
	if r.at("openedCases") != 1.0 || r.at("joined") != 1.0 || r.at("accepted") != 2.0 || fmt.Sprint(r.at("rejections")) != "[map[line:3 reason:hostname_quota_exceeded]]" {
		t.Errorf("upload = %s", r.raw)
	}
	admin.do("POST", "/api/v1/findings", portFinding("a.example.com", 2)).want(409, "open_case_quota_exceeded")
	admin.do("POST", "/api/v1/findings", portFinding("a.example.com", 1)).want(200, "") // It joins one that is open.
}

// A file of nuclei: each line on its own, with its reason if it is rejected, and nothing of it but the members of the allow-list.
func TestUploads(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	keyID, secret := admin.addKey("scanner", auth.Analyst)
	r := a.withKey(secret).upload(
		nucleiLine("git-config", "http", "https://www.example.com/.git/config"),
		nucleiLine("exposed-redis", "tcp", "db.example.com:6379"),
		"",
		nucleiLine("git-config", "http", "https://www.example.edu/.git/config"),
		nucleiLine("git-config", "http", "https://192.0.2.1/.git/config"),
		`{"template-id":`,
		nucleiLine("git-config", "http", "https://WWW.example.com:443/.git/config"),
		strings.Repeat("x", cases.MaxUploadLineBytes+1),
		`{"template-id":"x","matcher-status":false}`,
		`{"template-id":"x"}`,
	).want(200, "")
	if r.at("accepted") != 3.0 || r.at("openedCases") != 2.0 || r.at("joined") != 1.0 || r.at("rejected") != 6.0 {
		t.Errorf("upload = %s", r.raw)
	}
	var reasons []string
	for _, item := range r.at("rejections").([]any) {
		line := item.(map[string]any)
		reasons = append(reasons, fmt.Sprint(line["line"], " ", line["reason"]))
	}
	if want := []string{
		"4 outside_organisation_domains", "5 ip_target_not_supported", "6 invalid_json", "8 line_too_long", "9 not_a_match", "10 missing_target",
	}; !slices.Equal(reasons, want) {
		t.Errorf("rejections = %q", reasons)
	}
	listed := admin.do("GET", "/api/v1/cases?sort=title", nil).want(200, "").items()
	if len(listed) != 2 || listed[0]["title"] != "Claim of exposed-redis" || listed[0]["mapping"].(map[string]any)["cause"] != "no_mapping" || listed[1]["findings"] != 2.0 {
		t.Errorf("cases = %v", listed)
	}
	f := admin.do("GET", "/api/v1/cases/"+listed[1]["id"].(string)+"/findings", nil).want(200, "").items()[0]
	if f["fileSha256"] != r.at("sha256") || f["sourceRuleId"] != "git-config" || f["type"] != "http" || f["observedAt"] != "2026-12-24T08:00:00Z" ||
		fmt.Sprint(f["receivedBy"]) != fmt.Sprint(map[string]any{"type": "api_key", "id": keyID, "name": "scanner"}) {
		t.Errorf("finding = %v", f)
	}
	event := admin.do("GET", "/api/v1/audit-events?action=finding.file_uploaded", nil).want(200, "").items()[0]
	if fmt.Sprint(event["details"]) != fmt.Sprint(map[string]any{
		"accepted": "3", "rejected": "6", "openedCases": "2", "newHostnames": "2", "sha256": r.at("sha256"), "apiKeyId": keyID,
	}) {
		t.Errorf("event = %v", event)
	}

	if r := admin.upload(nucleiLine("x", "http", "https://www.example.edu/")).want(200, ""); r.at("accepted") != 0.0 || r.at("rejected") != 1.0 {
		t.Errorf("upload = %s", r.raw)
	}
	admin.upload("\n").want(200, "") // nuclei has found nothing.
	admin.do("POST", "/api/v1/findings/nuclei", map[string]any{}).want(415, "unsupported_media_type")
	admin.upload(slices.Repeat([]string{"{}"}, cases.MaxUploadLines+1)...).want(413, "too_many_lines")
	admin.upload(strings.Repeat(" ", cases.MaxUploadBytes+1)).want(413, "body_too_large")
	// Larger than other bodies may be, and accepted.
	big := make([]string, 0, 40)
	for i := range 40 {
		big = append(big, strings.Replace(nucleiLine("x", "http", "https://www.example.com/"), `"type"`, fmt.Sprintf(`"n":%d,"response":%q,"type"`, i, strings.Repeat("r", 60_000)), 1))
	}
	if r := admin.upload(big...).want(200, ""); r.at("accepted") != 40.0 || r.at("openedCases") != 1.0 {
		t.Errorf("upload = %s", r.raw)
	}
	admin.do("POST", "/api/v1/findings", strings.Repeat(" ", 1<<20+1)).want(413, "body_too_large")
}

// One file of an organisation at a time, and not too many one after the other.
func TestUploadsAreLimited(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	_, secret := admin.addKey("scanner", auth.Analyst)
	reader, writer := io.Pipe()
	req, err := http.NewRequest("POST", a.url+"/api/v1/findings/nuclei", reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-ndjson")
	req.Header.Set("Authorization", "Bearer "+secret)
	done := make(chan int)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- 0
			return
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		done <- res.StatusCode
	}()
	if _, err := io.WriteString(writer, nucleiLine("git-config", "http", "https://www.example.com/.git/config")+"\n"); err != nil {
		t.Fatal(err)
	}
	line := nucleiLine("redis-detect", "tcp", "db.example.com:6379")
	var refused *response
	for deadline := time.Now().Add(20 * time.Second); refused == nil; {
		if r := admin.upload(line); r.status == 429 {
			refused = r.want(429, "rate_limited")
		} else if time.Now().After(deadline) {
			t.Fatal("two files are read at the same time")
		}
	}
	if refused.header.Get("Retry-After") != "10" {
		t.Errorf("Retry-After = %q", refused.header.Get("Retry-After"))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if status := <-done; status != 200 {
		t.Errorf("the slow upload got %d", status)
	}
	a.clk.Advance(time.Hour) // For all tokens.
	admin = a.signIn(adminEmail, adminPassword)
	for i := range 20 {
		if r := admin.upload(line); r.status != 200 {
			t.Fatalf("upload %d = %d %s", i, r.status, r.raw)
		}
	}
	if r := admin.upload(line).want(429, "rate_limited"); r.header.Get("Retry-After") != "15" {
		t.Errorf("Retry-After = %q", r.header.Get("Retry-After"))
	}
	a.withKey(secret).upload(line).want(200, "") // Somebody else has tokens of their own.
}

// Many find the same thing at the same moment, by hand and by file. There is one case, and every finding is on the ledger.
func TestFindingsAreDeduplicatedUnderConcurrency(t *testing.T) {
	l := newLoop(t)
	_, secret := l.admin.addKey("scanner", auth.Analyst)
	key := l.withKey(secret)
	const n = 12
	statuses := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		encoded, err := json.Marshal(portFinding("db.example.com", 6379))
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			req, err := http.NewRequest("POST", key.a.url+"/api/v1/findings", bytes.NewReader(encoded))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+secret)
			if res, err := http.DefaultClient.Do(req); err == nil {
				statuses[i] = res.StatusCode
				res.Body.Close()
			}
		})
	}
	wg.Wait()
	slices.Sort(statuses)
	if want := append(slices.Repeat([]int{200}, n-1), 201); !slices.Equal(statuses, want) {
		t.Errorf("statuses = %v", statuses)
	}
	if r := l.admin.upload(nucleiLine("redis-detect", "tcp", "db.example.com:6379")).want(200, ""); r.at("joined") != 1.0 {
		t.Errorf("upload = %s", r.raw)
	}
	listed := l.admin.do("GET", "/api/v1/cases", nil).want(200, "").items()
	if len(listed) != 1 || listed[0]["findings"] != float64(n+1) || fmt.Sprint(listed[0]["sources"]) != "[manual nuclei]" {
		t.Errorf("cases = %v", listed)
	}
	// Two servers look for work at the same moment. One run is started.
	l.clk.Advance(checks.StartDelay)
	l.report()
	var errs [4]error
	for i := range errs {
		wg.Go(func() { errs[i] = l.work.cases.Sweep(l.fake.Context(), l.org) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if got := l.db.QueryAdmin(t, `select count(*)::text from runs where case_id is not null`); got != "1" {
		t.Errorf("%s runs", got)
	}
	l.clk.Advance(checks.StartDelay)
	l.answer(recipes.ReasonConnectionAccepted, recipes.ReasonConnectionAccepted, recipes.ReasonConnectionAccepted)
	if r := l.verify(); r.Cases[0].State != evidence.StateConfirmed {
		t.Errorf("result = %+v", r)
	}
}
