package main

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/cases"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/packs"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

// auditRequest sends a request with an API key. It can run in any goroutine, and returns 0 if there was no answer.
func auditRequest(method, url, secret, contentType, body string) (status int, took time.Duration) {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		return 0, 0
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	if body != "" {
		req.Header.Set("Content-Type", contentType)
	}
	began := time.Now()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, time.Since(began)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, time.Since(began)
}

func auditFullFile() string {
	return strings.Repeat(nucleiLine("redis-detect", "tcp", "db.example.com:6379")+"\n", cases.MaxUploadLines)
}

// Threat A8, boundary 6. While a full file is stored, the ledger of its organisation is locked for seconds. Whoever waits for that
// lock keeps a connection of the pool that all organisations share, so a few requests of one analyst's key stop everybody else.
func TestAuditAnUploadDoesNotStopOtherOrganisations(t *testing.T) {
	alone := auditWaitDuringUpload(t, 0)
	worst := auditWaitDuringUpload(t, 40)
	t.Logf("longest wait of the other organisation: %s during an upload alone, %s with 40 more requests that wait for it", alone, worst)
	if worst > 2*time.Second {
		t.Errorf("one organisation kept another one waiting for %s", worst)
	}
}

// auditWaitDuringUpload returns how long a list of one organisation took at most while another one uploaded a full file, and
// so many further requests of that one waited for its ledger.
func auditWaitDuringUpload(t *testing.T, waiting int) (worst time.Duration) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	_, attacker := admin.addKey("scanner", auth.Analyst)
	admin.switchTo(admin.addOrganization("second"))
	_, victim := admin.addKey("reader", auth.Viewer)
	list := a.url + "/api/v1/cases"
	if status, _ := auditRequest("GET", list, victim, "", ""); status != 200 {
		t.Fatalf("the list of the other organisation = %d", status)
	}

	var wg sync.WaitGroup
	defer wg.Wait()
	file, done := auditFullFile(), make(chan struct{})
	wg.Go(func() {
		defer close(done)
		status, took := auditRequest("POST", a.url+"/api/v1/findings/nuclei", attacker, "application/x-ndjson", file)
		t.Logf("the upload: %d after %s", status, took)
	})
	for range waiting {
		wg.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
					auditRequest("POST", a.url+"/api/v1/findings", attacker, "application/json",
						`{"target":"db.example.com","title":"x","severity":"low","check":{"kind":"port","port":6379}}`)
				}
			}
		})
	}
	for running := true; running; {
		select {
		case <-done:
			running = false
		case <-time.After(50 * time.Millisecond):
			_, took := auditRequest("GET", list, victim, "", "")
			worst = max(worst, took)
		}
	}
	return worst
}

// Threat A13, requirement E8. A pack has the digest of every entry since the first one, so a ledger with too many entries has no pack any
// more, whatever the period is, and nobody can remove entries. A file that was uploaded before must not use up that room again.
func TestAuditRepeatedUploadsDoNotUseUpTheLedger(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addDomain("example.com")
	_, secret := admin.addKey("scanner", auth.Analyst)
	entries := func() string { return a.db.QueryAdmin(t, `select max(seq) from ledger_entries`) }
	file := auditFullFile()
	for i := range 3 {
		before := entries()
		status, took := auditRequest("POST", a.url+"/api/v1/findings/nuclei", secret, "application/x-ndjson", file)
		t.Logf("upload %d: %d after %s, entries %s -> %s", i+1, status, took, before, entries())
	}
	const digest = 67 // packs.digestBytes
	limit := packs.MaxBytes / digest
	got := a.db.QueryAdmin(t, `select (select count(*) from cases) || ' ' || (select count(*) from findings)`)
	t.Logf("cases and findings: %s; there is no pack after %d entries, which are %d such files", got, limit, limit/cases.MaxUploadLines+1)
	if got != "1 20000" {
		t.Errorf("the same file, uploaded again, grew the ledger again: cases and findings = %s", got)
	}
}

// Architecture, section 6 (budgets). A finding that returns a case to new opens it again, so it needs room like any other.
func TestAuditReopenedCasesCountForTheQuota(t *testing.T) {
	l := newLoop(t)
	first := portFinding("db.example.com", 5432)
	id := l.admin.addFinding(first).str("case.id")
	l.check(checks.StartDelay, recipes.ReasonConnectionRefused)
	l.wantState(id, "not_reproduced")
	l.admin.setPolicy(map[string]any{"quotas.maxOpenCases": 1})
	l.admin.addFinding(portFinding("db.example.com", 6379)).want(201, "")
	l.admin.do("POST", "/api/v1/findings", portFinding("db.example.com", 3306)).want(409, "open_case_quota_exceeded")
	r := l.admin.do("POST", "/api/v1/findings", first)
	if open := l.admin.do("GET", "/api/v1/cases/counts", nil).want(200, "").at("views.open"); open != 1.0 {
		t.Errorf("the finding got %d, and %v cases are open, but the policy allows 1", r.status, open)
	}
}
