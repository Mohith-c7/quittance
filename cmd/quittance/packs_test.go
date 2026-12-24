package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
	"github.com/Mohith-c7/quittance/internal/testutil/ledgertest"
)

func period(from, to string) map[string]any { return map[string]any{"from": from, "to": to} }

var wholeYear = period("2026-01-01T00:00:00Z", "2027-01-01T00:00:00Z")

func (c *client) createPack(body any) *response {
	c.a.t.Helper()
	return c.do("POST", "/api/v1/packs", body).want(201, "")
}

func (c *client) downloadPack(created *response) *response {
	c.a.t.Helper()
	return c.do("GET", "/api/v1/packs/"+created.str("id")+"/download", nil).want(200, "")
}

// addLedger stores a ledger that a test has built as an organisation of which the first admin is an admin too, with
// its observations.
func (a *app) addLedger(slug string, l *evidencetest.Ledger) (orgID string) {
	a.t.Helper()
	org := ledgertest.Store(a.t, a.db.Store, a.master, slug, l)
	a.observations[org] = l
	a.db.ExecAdmin(a.t, `insert into memberships (org_id, user_id, role, created_at)
		select '`+org.String()+`', id, 'admin', now() from users where email = '`+adminEmail+`'`)
	return org.String()
}

// openPack returns the text of a pack with everything that is encoded in it: the envelopes and the statements in them.
func openPack(t *testing.T, content []byte) string {
	t.Helper()
	pack, err := evidence.ParsePack(content)
	if err != nil {
		t.Fatal(err)
	}
	texts := []string{string(content)}
	envelopes := append(slices.Clone(pack.Observations), pack.Checkpoint)
	for _, e := range pack.Entries {
		envelopes = append(envelopes, e.Envelope)
	}
	for _, raw := range envelopes {
		env, err := evidence.ParseEnvelope(raw)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(raw), string(env.Payload()))
	}
	return strings.Join(texts, "\n")
}

func TestPacks(t *testing.T) {
	a, admin := newOrgApp(t)
	user := admin.do("GET", "/api/v1/session", nil).str("user.id")
	if got := admin.do("GET", "/api/v1/packs", nil).want(200, "").items(); len(got) != 0 {
		t.Errorf("packs = %v", got)
	}
	a.clk.Advance(20 * time.Minute)
	admin.changePolicy("policy.closureK", 4).want(200, "")

	first := admin.createPack(period("2026-12-24T14:30:00+05:30", "2026-12-24T09:10:00Z"))
	for path, want := range map[string]any{
		"from": "2026-12-24T09:00:00Z", "to": "2026-12-24T09:10:00Z", "fromEntry": 1.0, "toEntry": 2.0, "headEntry": 3.0, "observations": 0.0,
		"singleVantagePoint": false, "ledgerKey": admin.ledgerKey(), "createdAt": "2026-12-24T09:20:00Z",
		"createdBy.type": "user", "createdBy.id": user, "createdBy.name": "Ada Admin",
	} {
		if got := first.at(path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	file := admin.downloadPack(first)
	digest := sha256.Sum256(file.raw)
	if first.at("sha256") != hex.EncodeToString(digest[:]) || first.at("sizeBytes") != float64(len(file.raw)) {
		t.Errorf("the file has %d bytes and the digest %x, the pack says %s", len(file.raw), digest, first.raw)
	}
	org := admin.do("GET", "/api/v1/session", nil).str("activeOrganization.id")
	for name, want := range map[string]string{
		"Content-Disposition": `attachment; filename="quittance-pack-` + org + `-1-2.json"`, "X-Content-Type-Options": "nosniff",
		"Content-Type": "application/json", "Cache-Control": "no-store",
	} {
		if got := file.header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if got, _ := file.at("info.generator").(string); !strings.HasPrefix(got, "quittance ") {
		t.Errorf("generator = %q", got)
	}

	// An API key makes one in its own name. The checkpoint of the first pack is still good, so there is no other.
	keyID, secret := admin.addKey("nightly export", auth.Approver)
	program := a.withKey(secret)
	a.clk.Advance(30 * time.Second)
	second := program.createPack(wholeYear)
	if second.at("createdBy.type") != "api_key" || second.at("createdBy.id") != keyID || second.at("createdBy.name") != "nightly export" {
		t.Errorf("created by %v", second.at("createdBy"))
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from ledger_checkpoints`); got != "1" {
		t.Errorf("%s checkpoints", got)
	}
	program.downloadPack(second)
	list := admin.do("GET", "/api/v1/packs", nil).want(200, "").items()
	if len(list) != 2 || list[0]["id"] != second.at("id") || fmt.Sprint(list[1]) != fmt.Sprint(first.json) {
		t.Errorf("list = %v", list)
	}
	page := admin.do("GET", "/api/v1/packs?limit=1", nil).want(200, "")
	next := admin.do("GET", "/api/v1/packs?limit=1&cursor="+page.str("nextCursor"), nil).want(200, "")
	if page.items()[0]["id"] != second.at("id") || next.items()[0]["id"] != first.at("id") || next.at("nextCursor") != nil {
		t.Errorf("pages = %s and %s", page.raw, next.raw)
	}

	// The audit log says who made and who downloaded what.
	events := admin.do("GET", "/api/v1/audit-events", nil).want(200, "").items()
	var got []string
	for _, e := range events {
		if target := e["target"].(map[string]any); target["type"] == "pack" {
			details := e["details"].(map[string]any)
			got = append(got, fmt.Sprint(e["action"], " ", target["id"] == second.at("id"), " ", e["actor"] != nil, " ", details["apiKeyId"], " ",
				details["sha256"] == second.at("sha256"), " ", details["fromEntry"], " ", details["toEntry"], " ", details["headEntry"]))
		}
	}
	if want := []string{
		"pack.downloaded true false " + keyID + " true <nil> <nil> <nil>", "pack.created true false " + keyID + " true 1 3 3",
		"pack.downloaded false true <nil> false <nil> <nil> <nil>", "pack.created false true <nil> false 1 2 3",
	}; !slices.Equal(got, want) {
		t.Errorf("events:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, action := range []string{"pack.created", "pack.downloaded"} {
		if got := len(admin.events("?action=" + action)); got != 2 {
			t.Errorf("%d events %s", got, action)
		}
	}
}

func TestPacksThatCannotBeMade(t *testing.T) {
	a, admin := newOrgApp(t)
	const from, to = "2026-01-01T00:00:00Z", "2027-01-01T00:00:00Z"
	for _, tt := range []struct {
		body   any
		status int
		code   string
		fields []string
	}{
		{period("2025-01-01T00:00:00Z", "2025-02-01T00:00:00Z"), 409, "empty_period", nil},
		{period("2026-12-24T09:00:00.000001Z", to), 409, "empty_period", nil},
		{period(from, "2026-12-24T09:00:00Z"), 409, "empty_period", nil},
		{period(to, "9999-12-31T23:59:59Z"), 409, "empty_period", nil},
		{period(from, from), 422, "validation_failed", []string{"to"}},
		{period(to, from), 422, "validation_failed", []string{"to"}},
		{period("2026-12-24", to), 422, "validation_failed", []string{"from"}},
		{period(from, ""), 422, "validation_failed", []string{"to"}},
		{period("0000-01-01T00:00:00+14:00", "9999-12-31T23:59:59-14:00"), 422, "validation_failed", []string{"from", "to"}},
		{map[string]any{"to": to}, 422, "validation_failed", []string{"from"}},
		{map[string]any{}, 422, "validation_failed", []string{"from", "to"}},
		{map[string]any{"from": from, "to": nil}, 400, "invalid_json", nil},
		{map[string]any{"from": 1, "to": to}, 400, "invalid_json", nil},
		{map[string]any{"from": from, "to": to, "case": "x"}, 400, "invalid_json", nil},
	} {
		if got := admin.do("POST", "/api/v1/packs", tt.body).want(tt.status, tt.code).fields(); !slices.Equal(got, tt.fields) {
			t.Errorf("%v: errors for %q, want %q", tt.body, got, tt.fields)
		}
	}
	for _, id := range []string{testID, "x"} {
		admin.do("GET", "/api/v1/packs/"+id+"/download", nil).want(404, "not_found")
	}
	for _, query := range []string{"?limit=0", "?cursor=x", "?from=" + from} {
		admin.do("GET", "/api/v1/packs"+query, nil).want(422, "validation_failed")
	}

	// An entry that refers to an observation which the server does not have: the answer is an error and not half a pack.
	l, _ := evidencetest.FullScenario(t)
	org := a.addLedger("acme", l)
	clear(a.observations)
	admin.switchTo(org).do("POST", "/api/v1/packs", wholeYear).want(500, "internal_error")
	if got := a.db.QueryAdmin(t, `select (select count(*) from packs) || ' ' || (select count(*) from audit_events where action like 'pack.%')`); got != "0 0" {
		t.Errorf("packs and events = %s", got)
	}
}

func TestPacksAreSeparate(t *testing.T) {
	a, operator, first, mallory := twoOrganisations(t)
	mine := operator.createPack(wholeYear)
	mallory.do("GET", "/api/v1/packs/"+mine.str("id")+"/download", nil).want(404, "not_found")
	if got := mallory.do("GET", "/api/v1/packs", nil).want(200, "").items(); len(got) != 0 {
		t.Errorf("the other organisation sees %v", got)
	}
	theirs := mallory.downloadPack(mallory.createPack(wholeYear))
	if theirs.at("orgId") == first || strings.Contains(openPack(t, theirs.raw), first) {
		t.Error("the pack of the other organisation has something of this one")
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from audit_events where action = 'pack.downloaded'`); got != "1" {
		t.Errorf("%s downloads are recorded, want only the one that succeeded", got)
	}
}

// The way of a pack from the API to the program of its recipient: before and after the ledger key is replaced, for two
// organisations, and while entries are appended.
func TestPacksVerifyOffline(t *testing.T) {
	quittance, file := buildCommand(t)
	a, admin := newOrgApp(t)
	first := admin.do("GET", "/api/v1/session", nil).str("activeOrganization.id")
	verify := func(slug string, created *response, trusted string, more ...string) string {
		t.Helper()
		// The recipient has the fingerprint from the operator, not from the pack or its description.
		code, out := quittance([]string{config.DatabaseURLVar + "=" + a.db.RuntimeURL}, "key", slug)
		if code != 0 || !strings.Contains(out, trusted) || !strings.Contains(out, created.str("ledgerKey")) {
			t.Fatalf("quittance key %s = %d\n%s\nwant %s and %s", slug, code, out, trusted, created.str("ledgerKey"))
		}
		pack := file(admin.downloadPack(created).raw)
		code, out = quittance(nil, append([]string{"verify", pack, "--trusted-key", trusted}, more...)...)
		if code != 0 || !strings.HasPrefix(out, "VERIFIED\n") {
			t.Fatalf("%s: quittance verify = %d\n%s", slug, code, out)
		}
		return out
	}

	// The organisation of the setup has only what the server itself writes today.
	key := admin.ledgerKey()
	early := file(admin.checkpoint())
	before := admin.createPack(wholeYear)
	verify("first", before, key, "--checkpoint", early)
	a.clk.Advance(20 * time.Minute)
	admin.rotateLedgerKey()
	after := admin.createPack(wholeYear) // The rotation is the head.
	if after.str("ledgerKey") == key {
		t.Error("the checkpoint after the rotation is signed by the old key")
	}
	verify("first", after, key, "--checkpoint", early)
	verify("first", after, after.str("ledgerKey"), "--checkpoint", early)
	verify("first", before, key)
	verify("first", admin.createPack(period("2026-12-24T09:10:00Z", "2026-12-24T11:00:00Z")), key) // Only the rotation.

	// A second one has cases, runs, observations and a rotation of its own.
	l, marks := evidencetest.FullScenario(t)
	admin.switchTo(a.addLedger("acme", l))
	statement, err := l.Entries[marks.FirstClosure-1].Statement()
	if err != nil {
		t.Fatal(err)
	}
	closed := statement.(*evidence.CaseEvent).RecordedAt.Time()
	whole := admin.createPack(wholeYear)
	if got := whole.at("observations"); got != float64(len(l.Observations)) || whole.at("toEntry") != float64(len(l.Entries)) {
		t.Errorf("pack = %s, want %d observations and %d entries", whole.raw, len(l.Observations), len(l.Entries))
	}
	acme := admin.ledgerKey()
	verify("acme", whole, acme)
	genesis := evidence.FormatFingerprint(evidence.Fingerprint(evidencetest.Public(evidencetest.Key("acme ledger 1"))))
	out := verify("acme", admin.createPack(period(closed.Format(time.RFC3339), closed.Add(time.Second).Format(time.RFC3339))), genesis)
	if !strings.Contains(out, "db.example.com") {
		t.Errorf("the pack of the closure does not show it:\n%s", out)
	}
	if code, out := quittance(nil, "verify", file(admin.downloadPack(whole).raw), "--trusted-key", key); code != 1 {
		t.Errorf("with the key of another organisation = %d\n%s", code, out)
	}

	// Entries are appended all the time.
	var done atomic.Bool
	appended := make(chan int)
	writer := a.signIn(adminEmail, adminPassword).switchTo(l.OrgID.String())
	go func() {
		n := 0
		for i := 0; !done.Load(); i++ {
			current := writer.do("GET", "/api/v1/policy", nil).json
			if current["policy"] == nil {
				break
			}
			if writer.do("PUT", "/api/v1/policy", changedPolicy(current, "policy.closureK", 3+i%2+1)).status == 200 {
				n++
			}
		}
		appended <- n
	}()
	var made []*response
	heads := map[any]bool{}
	for range 6 {
		p := admin.createPack(wholeYear)
		made = append(made, p)
		heads[p.at("headEntry")] = true
	}
	done.Store(true)
	if n := <-appended; n < 6 || len(heads) < 3 {
		t.Errorf("%d entries were appended and the packs have %d different heads: nothing happened at the same time", n, len(heads))
	}
	for _, p := range made {
		if p.at("toEntry") != p.at("headEntry") {
			t.Errorf("a pack of everything ends at entry %v of %v", p.at("toEntry"), p.at("headEntry"))
		}
		verify("acme", p, acme)
	}
	// The packs of the first organisation are still good.
	verify("first", admin.switchTo(first).createPack(wholeYear), key)
}

// A target that serves a secret: it is not in the observation, and so not in the ledger, the pack, an answer, the log or
// the database. The observation is what a recipe really made of the answer of a server.
func TestCanaryDoesNotReachThePack(t *testing.T) {
	const canary, host = "CANARY-51d0c7", "www.example.com"
	n := fakenet.New(t)
	n.Resolver().SetHost(host, "127.0.0.2")
	body := "[core]\npassword = " + canary + "\n"
	server := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: body, Header: http.Header{
		"Set-Cookie": {"session=" + canary}, "X-Api-Key": {canary}, "Www-Authenticate": {`Bearer realm="` + canary + `"`},
	}})
	registry, err := recipes.NewRegistry(recipes.All()...)
	if err != nil {
		t.Fatal(err)
	}
	recipe, ok := registry.Lookup("http.path_exposed", 1)
	if !ok {
		t.Fatal("no recipe http.path_exposed")
	}
	params, err := recipe.CanonicalParams(fmt.Appendf(nil, `{"scheme":"http","port":%d,"path":"/.git/config","expectStatus":[200],
		"matcher":{"id":"git-config","kind":"contains","pattern":"[core]"},"controlPorts":[]}`, server.Addr().Port()))
	if err != nil {
		t.Fatal(err)
	}
	seen, err := recipe.Run(t.Context(), n.Env(fakenet.EnvOptions{}), host, params)
	if err != nil || seen.Outcome != recipes.Exposed {
		t.Fatalf("the recipe says %+v, %v", seen, err)
	}
	facts, err := json.Marshal(seen.Facts)
	if err != nil {
		t.Fatal(err)
	}

	l := evidencetest.NewReady(t, "acme")
	l.OnObservation = func(o *evidence.Observation, key ed25519.PrivateKey) ed25519.PrivateKey {
		o.Outcome, o.OutcomeReason, o.Facts = evidence.Outcome(seen.Outcome), string(seen.OutcomeReason), jsontext.Value(facts)
		o.Control = evidence.Control{Resolver: seen.Control.Resolver, Resolved: seen.Control.Resolved}
		return key
	}
	l.NewCase(rules.Check{Recipe: evidence.Recipe{ID: recipe.ID(), Version: recipe.Version()}, Params: params, Target: host}).
		Reproduce(evidence.Exposed, evidence.Exposed, evidence.Exposed)

	a, admin := newOrgApp(t)
	admin.switchTo(a.addLedger("acme", l))
	created := admin.createPack(wholeYear)
	pack := openPack(t, admin.downloadPack(created).raw)
	admin.do("GET", "/api/v1/ledger/entries/7", nil).want(200, "")
	sum := sha256.Sum256([]byte(body))
	for _, marker := range []string{"content_matched", hex.EncodeToString(sum[:]), "reproduction_verdict"} {
		if !strings.Contains(pack, marker) {
			t.Errorf("the pack lacks %s, so this test looked at nothing", marker)
		}
	}
	stored := a.db.QueryAdmin(t, `
		select concat_ws(E'\n', (select string_agg(ledger_entries::text || convert_from(envelope, 'UTF8') ||
				convert_from(decode(convert_from(envelope, 'UTF8')::jsonb->>'payload', 'base64'), 'UTF8'), E'\n') from ledger_entries),
			(select string_agg(audit_events::text, E'\n') from audit_events), (select string_agg(convert_from(content, 'UTF8'), '') from packs))`)
	for where, text := range map[string]string{"pack": pack, "answers": a.answers.String(), "log": a.logs.String(), "database": stored} {
		if text == "" {
			t.Errorf("the test looked at nothing in the %s", where)
		}
		forms := []string{canary, strings.ToLower(canary), hex.EncodeToString([]byte(canary))}
		for shift := range 3 { // Base64 depends on the position.
			forms = append(forms, base64.RawStdEncoding.EncodeToString([]byte(canary)[shift:shift+9]))
		}
		for _, form := range forms {
			if strings.Contains(text, form) {
				t.Errorf("the %s contains the secret as %s", where, form)
			}
		}
	}
}
