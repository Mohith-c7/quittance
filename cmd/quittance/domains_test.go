package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

func (c *client) addDomain(name string) string {
	c.a.t.Helper()
	return c.do("POST", "/api/v1/domains", map[string]any{"name": name}).want(201, "").str("domain.id")
}

func (c *client) domain(id string) *response {
	c.a.t.Helper()
	return c.do("GET", "/api/v1/domains/"+id, nil).want(200, "")
}

// The whole way: a domain is added, its record is published in the DNS, three vantage points look for it with the real recipe
// and sign what they see, the quorum decides, and whoever gets the ledger can check it.
func TestADomainIsProven(t *testing.T) {
	a, admin := newOrgApp(t)
	vantages := a.fake.EnrolThree()
	n := fakenet.New(t)
	var servers []*fakenet.DNSServer
	var ns []string
	for host := byte(2); host <= 3; host++ {
		s := n.NameServer(host)
		name := fmt.Sprintf("ns%d.example.net", host)
		n.Resolver().SetHost(name, s.Addr().Addr().String())
		servers, ns = append(servers, s), append(ns, "NS "+name+".")
	}
	n.Resolver().Set("example.com", dns.TypeNS, fakenet.Records(ns...))
	env := n.Env(fakenet.EnvOptions{Clock: a.clk})
	round := func() {
		t.Helper()
		if err := a.work.scheduler.Round(a.fake.Context()); err != nil {
			t.Fatal(err)
		}
	}
	observe := func() {
		t.Helper()
		for _, v := range vantages {
			job := v.MustLease()
			if err := v.Answer(job, v.Observe(env, job)); err != nil {
				t.Fatal(err)
			}
		}
	}

	added := admin.do("POST", "/api/v1/domains", map[string]any{"name": "Example.com."}).want(201, "")
	id, path := added.str("domain.id"), "/api/v1/domains/"+added.str("domain.id")
	admin.do("POST", path+"/hostnames", map[string]any{"name": "www.example.com"}).want(201, "")
	a.clk.Advance(15 * time.Minute)
	round() // The first check is due. The record is not there yet.
	if d := admin.domain(id); d.at("runningCheck") == nil || d.at("nextCheckAt") != nil {
		t.Errorf("domain = %s", d.raw)
	}
	observe()
	d := admin.domain(id)
	if d.at("domain.proof.state") != "not_proven" || d.at("lastCheck.summary.verdict") != "not_exposed" || d.at("lastCheck.entry") != nil {
		t.Errorf("domain = %s", d.raw)
	}

	// Published on one name server of two, nobody can tell.
	record := fakenet.Records(`TXT "` + added.str("record.value") + `"`)
	servers[0].Set(added.str("record.name"), dns.TypeTXT, record)
	a.clk.Advance(time.Minute)
	admin.do("POST", path+"/checks", nil).want(202, "")
	observe()
	d = admin.domain(id)
	answers := d.at("lastCheck.results").([]any)[0].(map[string]any)
	if d.at("lastCheck.summary.reason") != "insufficient_results" || answers["outcomeReason"] != "authoritative_disagreement" || len(answers["nameServers"].([]any)) != 2 {
		t.Errorf("domain = %s", d.raw)
	}

	servers[1].Set(added.str("record.name"), dns.TypeTXT, record)
	a.clk.Advance(time.Minute)
	running := admin.do("POST", path+"/checks", nil).want(202, "").str("runningCheck.runId")
	if r := admin.do("GET", "/api/v1/runs/"+running, nil).want(200, ""); r.at("run.state") != "running" || len(r.at("run.results").([]any)) != 3 {
		t.Errorf("run = %s", r.raw)
	}
	observe()
	d = admin.domain(id)
	if d.at("domain.proof.state") != "proven" || d.at("domain.proof.checksAllowed") != true || d.str("lastCheck.summary.runId") != running ||
		d.str("domain.proof.validUntil") != a.clk.Now().Add(30*24*time.Hour).Format(time.RFC3339) {
		t.Errorf("domain = %s", d.raw)
	}

	// The run has the signed observations. Each can be downloaded byte for byte.
	run := admin.do("GET", "/api/v1/runs/"+running, nil).want(200, "")
	if run.at("run.verdict") != "exposed" || run.at("run.eligibleVantages") != 3.0 || run.at("run.entry") != d.at("domain.proof.entry") ||
		run.at("domainId") != id || run.at("check.params.expected") != added.str("record.value") {
		t.Errorf("run = %s", run.raw)
	}
	names := []string{}
	for _, item := range run.at("run.results").([]any) {
		result := item.(map[string]any)
		names = append(names, result["vantage"].(map[string]any)["name"].(string))
		o := result["observation"].(map[string]any)
		envelope := admin.do("GET", "/api/v1/observations/"+o["id"].(string)+"/envelope", nil).want(200, "")
		if evidence.DigestOf(envelope.raw).String() != o["envelopeDigest"] || o["signature"] != "valid" ||
			envelope.header.Get("Content-Disposition") != `attachment; filename="quittance-observation-`+o["id"].(string)+`.json"` {
			t.Errorf("observation = %v, %q", o, envelope.header)
		}
	}
	if !slices.Equal(names, []string{"core", "vp-frankfurt", "vp-mumbai"}) {
		t.Errorf("vantage points = %q", names)
	}

	// The scheduler renews it the next day.
	a.clk.Advance(23 * time.Hour)
	round()
	observe()
	admin = a.signIn(adminEmail, adminPassword) // The session has ended meanwhile.
	if renewed := admin.do("GET", "/api/v1/ledger/entries?limit=1", nil).want(200, "").items()[0]; renewed["event"] != "renewed" {
		t.Errorf("last entry = %v", renewed)
	}

	org, err := uuid.Parse(admin.do("GET", "/api/v1/session", nil).str("activeOrganization.id"))
	if err != nil {
		t.Fatal(err)
	}
	_, trusted := a.fake.Pack(org)
	if got := admin.ledgerKey(); got != evidence.FormatFingerprint(trusted) {
		t.Errorf("the pack rests on %s, the API shows %s", evidence.FormatFingerprint(trusted), got)
	}
	if r := a.fake.Verify(org); r.Observations != 6 || len(r.Observers) != 3 || !r.NoIndependentObserver {
		t.Errorf("result = %+v", r)
	}
	for _, addr := range n.Contacted() { // Nobody asked anything but the name servers.
		if !slices.ContainsFunc(servers, func(s *fakenet.DNSServer) bool { return s.Addr() == addr }) && addr != (netip.AddrPort{}) && addr != n.Resolver().Addr() {
			t.Errorf("%s was contacted", addr)
		}
	}
}

func TestDomainsInTheAuditLog(t *testing.T) {
	a, admin := newOrgApp(t)
	keyID, secret := admin.addKey("inventory", auth.Analyst)
	key := a.withKey(secret)
	added := key.do("POST", "/api/v1/domains", map[string]any{"name": "example.com"}).want(201, "")
	if !reflect.DeepEqual(added.at("addedBy"), map[string]any{"type": "api_key", "id": keyID, "name": "inventory"}) {
		t.Errorf("addedBy = %v", added.at("addedBy"))
	}
	id := added.str("domain.id")
	hostname := key.do("POST", "/api/v1/domains/"+id+"/hostnames", map[string]any{"name": "www.example.com"}).want(201, "").str("id")
	key.do("DELETE", "/api/v1/domains/"+id+"/hostnames/"+hostname, nil).want(204, "")
	key.do("DELETE", "/api/v1/domains/"+id, nil).want(403, "session_required")
	admin.do("DELETE", "/api/v1/domains/"+id, nil).want(204, "")
	events := admin.do("GET", "/api/v1/audit-events?limit=4", nil).want(200, "").items()
	want := map[audit.Action]map[string]any{
		audit.DomainAdded:     {"domain": "example.com", "seq": "3", "apiKeyId": keyID},
		audit.HostnameAdded:   {"hostname": "www.example.com", "apiKeyId": keyID},
		audit.HostnameRemoved: {"hostname": "www.example.com", "apiKeyId": keyID},
		audit.DomainRemoved:   {"domain": "example.com", "seq": "4"},
	}
	for _, e := range events { // They have the same time, so their order says nothing.
		action := audit.Action(e["action"].(string))
		if !reflect.DeepEqual(e["details"], want[action]) || !reflect.DeepEqual(e["target"], map[string]any{"type": "domain", "id": id}) {
			t.Errorf("event = %v", e)
		}
		delete(want, action)
	}
	if len(want) != 0 {
		t.Errorf("no events for %v", slices.Collect(maps.Keys(want)))
	}
}

// Whoever can write to the database can change a stored observation. The answer shows it.
func TestAChangedObservationIsShown(t *testing.T) {
	a, admin := newOrgApp(t)
	vantages := a.fake.EnrolThree()
	id := admin.addDomain("example.com")
	run := admin.do("POST", "/api/v1/domains/"+id+"/checks", nil).want(202, "").str("runningCheck.runId")
	a.clk.Advance(checks.StartDelay)
	changed := vantages[0].Work(recipes.ReasonValuePublished).ID
	for _, v := range vantages[1:] {
		v.Work(recipes.ReasonValuePublished)
	}
	raw, err := hex.DecodeString(a.db.QueryAdmin(t, `select encode(envelope, 'hex') from observations where job_id = $1`, changed))
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(raw, []byte(`"sig":"`)) + len(`"sig":"`)
	// Another letter of base64, so that the signature is wrong and still readable.
	if raw[at] == 'A' {
		raw[at] = 'B'
	} else {
		raw[at] = 'A'
	}
	a.db.ExecAdmin(t, `alter table observations disable trigger reject_update_delete`)
	a.db.ExecAdmin(t, fmt.Sprintf(`update observations set envelope = '\x%x', envelope_digest = sha256('\x%x') where job_id = '%s'`, raw, raw, changed))
	signatures := map[string]string{}
	for _, item := range admin.do("GET", "/api/v1/runs/"+run, nil).want(200, "").at("run.results").([]any) {
		result := item.(map[string]any)
		signatures[result["vantage"].(map[string]any)["name"].(string)] = result["observation"].(map[string]any)["signature"].(string)
	}
	if want := map[string]string{"core": "invalid", "vp-frankfurt": "valid", "vp-mumbai": "valid"}; !reflect.DeepEqual(signatures, want) {
		t.Errorf("signatures = %v", signatures)
	}
}

// One domain in every state that it can be in, so that the contract is checked against each.
func TestAnswersInEveryState(t *testing.T) {
	a, admin := newOrgApp(t)
	vantages := a.fake.EnrolThree()
	id := admin.addDomain("example.com")
	check := func(work func(i int, v *fakevantage.Vantage)) string {
		t.Helper()
		a.clk.Advance(time.Minute)
		run := admin.do("POST", "/api/v1/domains/"+id+"/checks", nil).want(202, "").str("runningCheck.runId")
		a.clk.Advance(checks.StartDelay)
		for i, v := range vantages {
			work(i, v)
			admin.do("GET", "/api/v1/runs/"+run, nil).want(200, "")
			admin.domain(id)
		}
		if err := a.work.scheduler.Round(a.fake.Context()); err != nil {
			t.Fatal(err)
		}
		admin.do("GET", "/api/v1/domains", nil).want(200, "")
		admin.do("GET", "/api/v1/runs/"+run, nil).want(200, "")
		return run
	}
	all := func(reason recipes.Reason) func(int, *fakevantage.Vantage) {
		return func(_ int, v *fakevantage.Vantage) { v.Work(reason) }
	}
	state := func(want string) {
		t.Helper()
		if got := admin.domain(id).at("domain.proof.state"); got != want {
			t.Errorf("state = %v, want %s", got, want)
		}
	}
	check(all(recipes.ReasonValueAbsent))
	state("not_proven")
	check(all(recipes.ReasonValuePublished))
	state("proven")
	check(all(recipes.ReasonValueAbsent))
	state("failing")

	// One answers, one vanishes, one is revoked.
	run := check(func(i int, v *fakevantage.Vantage) {
		switch i {
		case 0:
			v.Work(recipes.ReasonValuePublished)
		case 1:
			v.MustLease()
		case 2:
			v.Revoke()
			a.clk.Advance(checks.LeaseTime)
		}
	})
	r := admin.do("GET", "/api/v1/runs/"+run, nil)
	var states []any
	for _, item := range r.at("run.results").([]any) {
		states = append(states, item.(map[string]any)["state"])
	}
	if !reflect.DeepEqual(states, []any{"observed", "no_answer", "revoked"}) || r.at("run.eligibleVantages") != 2.0 {
		t.Errorf("run = %s", r.raw)
	}
	a.clk.Advance(40 * 24 * time.Hour)
	admin = a.signIn(adminEmail, adminPassword)
	state("expired")
	for _, path := range []string{"/api/v1/domains/", "/api/v1/runs/", "/api/v1/observations/"} {
		for _, unknown := range []string{testID, "x"} {
			if path == "/api/v1/observations/" {
				unknown += "/envelope"
			}
			admin.do("GET", path+unknown, nil).want(404, "not_found")
		}
	}
	admin.do("DELETE", "/api/v1/domains/"+id, nil).want(204, "")
	if r := admin.do("GET", "/api/v1/runs/"+run, nil).want(200, ""); r.at("domainId") != nil {
		t.Errorf("run = %s", r.raw)
	}
}

// The real server does the scheduled work. It has only the vantage point inside it, so all that it can find is that this is not
// enough for the default quorum.
func TestServerRunsTheScheduler(t *testing.T) {
	db := testutil.NewDB(t)
	s := startServerWith(t, map[string]string{
		"QUITTANCE_DATABASE_URL": db.RuntimeURL, "QUITTANCE_MASTER_KEY": testutil.MasterKey('m'), "QUITTANCE_SETUP_TOKEN": setupToken, "QUITTANCE_ENV": "development",
	})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, Timeout: time.Minute}
	csrf := ""
	send := func(method, path string, body any) map[string]any {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(method, s.url+path, bytes.NewReader(encoded))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		res, err := browser.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode > 299 {
			t.Fatalf("%s %s = %d %v %v", method, path, res.StatusCode, out, err)
		}
		return out
	}
	send("POST", "/api/v1/setup", setupBody())
	csrf = send("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword})["csrfToken"].(string)
	send("POST", "/api/v1/domains", map[string]any{"name": "example.com"})
	db.ExecAdmin(t, `update ownership_proofs set next_check_at = now()`)
	const query = `select coalesce(max(concat_ws(' ', verdict, reason, eligible_vantages)), '') from runs`
	for deadline := time.Now().Add(time.Minute); db.QueryAdmin(t, query) == ""; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no run after a minute")
		}
	}
	for deadline := time.Now().Add(time.Minute); !strings.HasPrefix(db.QueryAdmin(t, query), "inconclusive"); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("run = %q", db.QueryAdmin(t, query))
		}
	}
	if got := db.QueryAdmin(t, query); got != "inconclusive insufficient_vantages 1" {
		t.Errorf("run = %s", got)
	}
	if err := s.stop(); err != nil {
		t.Errorf("stop: %v", err)
	}
	if strings.Contains(s.logs.String(), `"level":"ERROR"`) {
		t.Errorf("log = %s", s.logs)
	}
}
