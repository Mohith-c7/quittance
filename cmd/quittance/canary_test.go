package main

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

// everythingStored returns the text of every row of every table, and of what is encoded in the envelopes and packs.
func (a *app) everythingStored() string {
	a.t.Helper()
	tables := strings.Fields(a.db.QueryAdmin(a.t, `select string_agg(tablename, ' ') from pg_tables where schemaname = 'public'`))
	var all strings.Builder
	for _, table := range tables {
		all.WriteString(a.db.QueryAdmin(a.t, `select coalesce(string_agg(t::text, E'\n'), '') from `+table+` t`))
	}
	for _, table := range []string{"ledger_entries", "observations", "ledger_checkpoints"} {
		all.WriteString(a.db.QueryAdmin(a.t, `select coalesce(string_agg(convert_from(envelope, 'UTF8') ||
			convert_from(decode(convert_from(envelope, 'UTF8')::jsonb->>'payload', 'base64'), 'UTF8'), E'\n'), '') from `+table))
	}
	all.WriteString(a.db.QueryAdmin(a.t, `select coalesce(string_agg(convert_from(content, 'UTF8'), ''), '') from packs`))
	return all.String()
}

// A file of nuclei has a secret in every member that is not kept, and the target serves another one, which the real recipe
// reads in every run from the claim to the closure and back. Neither is anywhere afterwards: not in the database, in
// observations, on the ledger, in a pack, in an answer or in the log.
func TestCanaryThroughTheClosureLoop(t *testing.T) {
	const uploaded, served, host = "CANARY-9e1f77", "CANARY-2b64d0", "www.example.com"
	l := newLoop(t)
	n := fakenet.New(t)
	n.Resolver().SetHost(host, "127.0.0.2")
	body := "[core]\n\tpassword = " + served + "\n"
	header := http.Header{"Set-Cookie": {"session=" + served}, "X-Api-Key": {served}, "Www-Authenticate": {`Bearer realm="` + served + `"`}, "Location": {"/" + served}}
	exposed := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: body, Header: header})
	env := n.Env(fakenet.EnvOptions{Clock: l.clk})
	port := exposed.Addr().Port()

	line := fmt.Sprintf(`{"template-id":"git-config","info":{"name":"Git Config File","severity":"high","description":%[1]q,"reference":[%[1]q],"tags":[%[1]q]},
		"type":"http","host":"http://%[2]s:%[3]d","matched-at":"http://user:%[1]s@%[2]s:%[3]d/.git/config#%[1]s","request":%[1]q,"response":%[1]q,"curl-command":%[1]q,
		"extracted-results":[%[1]q],"meta":{"x":%[1]q},"interaction":{"raw":%[1]q},"ip":"192.0.2.1","matcher-name":%[1]q,"unknown":%[1]q}`, uploaded, host, port)
	line = strings.ReplaceAll(line, "\n", " ")
	withQuery := strings.Replace(line, "/.git/config#", "/.git/config;s="+uploaded+"?token="+uploaded+"#", 1)
	r := l.admin.upload(line, withQuery, strings.Replace(line, `"template-id"`, `"template-id":`+uploaded+`,"x"`, 1),
		strings.Replace(line, host, uploaded+".example.edu", 2), strings.Replace(line, host, uploaded+"\\", 2)).want(200, "")
	if r.at("openedCases") != 2.0 || r.at("rejected") != 3.0 {
		t.Fatalf("upload = %s", r.raw)
	}
	id := ""
	for _, c := range l.admin.do("GET", "/api/v1/cases", nil).want(200, "").items() {
		if c["state"] == "new" {
			id = c["id"].(string)
		}
	}
	observe := func(want string) {
		t.Helper()
		l.clk.Advance(checks.StartDelay)
		l.round()
		l.clk.Advance(checks.StartDelay)
		for _, v := range l.vantages {
			job := v.MustLease()
			if err := v.Answer(job, v.Observe(env, job)); err != nil {
				t.Fatal(err)
			}
		}
		run := l.wantState(id, want).str("case.lastRun.id")
		l.admin.do("GET", "/api/v1/runs/"+run, nil).want(200, "")
	}
	observe("confirmed")
	l.admin.act(id, "fix-claims").want(200, "")
	l.clk.Advance(checks.ReportInterval * 2)
	observe("confirmed") // It is still there.
	// The server refuses to work with a target that echoes the secret in its host name.
	l.admin.do("POST", "/api/v1/findings", portFinding(host+"/"+uploaded+"@evil", 1))
	l.admin.do("GET", "/api/v1/cases/"+id+"/findings", nil).want(200, "")
	l.admin.do("GET", "/api/v1/cases/"+id+"/timeline", nil).want(200, "")
	l.admin.do("GET", "/api/v1/cases/"+id+"/runs", nil).want(200, "")
	l.admin.do("GET", "/api/v1/ledger/entries", nil).want(200, "")
	l.admin.do("GET", "/api/v1/audit-events", nil).want(200, "")
	pack := openPack(t, l.admin.downloadPack(l.admin.createPack(wholeYear)).raw)
	l.verify()

	stored := l.everythingStored()
	for where, text := range map[string]string{"pack": pack, "database": stored} {
		if !strings.Contains(text, "content_matched") || !strings.Contains(text, "git-config") {
			t.Errorf("the %s lacks what this test is about", where)
		}
	}
	for where, text := range map[string]string{"pack": pack, "answers": l.answers.String(), "log": l.logs.String(), "log of the vantage points": "-" + l.fake.Logs.String(), "database": stored} {
		if text == "" {
			t.Errorf("the test looked at nothing in the %s", where)
		}
		lower := strings.ToLower(text)
		for _, canary := range []string{uploaded, served} {
			forms := []string{strings.ToLower(canary), hex.EncodeToString([]byte(canary))}
			for _, form := range forms {
				if strings.Contains(lower, form) {
					t.Errorf("the %s contains %s", where, form)
				}
			}
			for shift := range 3 { // Base64 depends on the position.
				if form := base64.RawStdEncoding.EncodeToString([]byte(canary)[shift : shift+9]); strings.Contains(text, form) {
					t.Errorf("the %s contains %s in base64", where, canary)
				}
			}
		}
	}
}
