package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

func TestSetup(t *testing.T) {
	a := newApp(t)
	visitor := a.anonymous()
	if visitor.do("GET", "/api/v1/setup/status", nil).want(200, "").at("setupNeeded") != true {
		t.Error("a new installation does not need setup")
	}

	change := func(name string, value any) map[string]any {
		body := setupBody()
		body[name] = value
		return body
	}
	visitor.do("POST", "/api/v1/setup", change("setupToken", "wrong")).want(403, "setup_token_invalid")
	visitor.do("POST", "/api/v1/setup", change("setupToken", "")).want(403, "setup_token_invalid")
	for field, value := range map[string]string{
		"organizationName": "nul\x00", "organizationSlug": "Not A Slug", "email": "nobody", "displayName": " ", "password": "elevenchars",
	} {
		r := a.anonymous().do("POST", "/api/v1/setup", change(field, value)).want(422, "validation_failed")
		if got := r.fields(); !slices.Equal(got, []string{field}) {
			t.Errorf("%s=%q: errors for %q", field, value, got)
		}
	}
	visitor.with("Sec-Fetch-Site", "cross-site").do("POST", "/api/v1/setup", setupBody()).want(403, "cross_origin_request")

	visitor.do("POST", "/api/v1/setup", setupBody()).want(201, "")
	if visitor.do("GET", "/api/v1/setup/status", nil).want(200, "").at("setupNeeded") != false {
		t.Error("setup is still needed")
	}
	visitor.do("POST", "/api/v1/setup", setupBody()).want(409, "setup_already_completed")

	admin := a.signIn(adminEmail, adminPassword)
	r := admin.do("GET", "/api/v1/session", nil).want(200, "")
	if r.str("activeOrganization.slug") != "first" || r.str("activeOrganization.role") != "admin" || r.at("user.isOperator") != true {
		t.Errorf("session after setup = %s", r.raw)
	}
	if got := admin.events("?action=setup.completed"); len(got) != 1 {
		t.Errorf("setup events = %q", got)
	}
}

func TestConcurrentSetupCreatesOneOrganization(t *testing.T) {
	a := newApp(t)
	const n = 8
	statuses := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		c, body := a.anonymous(), setupBody()
		body["organizationSlug"], body["email"] = fmt.Sprintf("org-%d", i), fmt.Sprintf("admin%d@example.com", i)
		wg.Go(func() { statuses[i] = c.do("POST", "/api/v1/setup", body).status })
	}
	wg.Wait()
	slices.Sort(statuses)
	if statuses[0] != 201 || statuses[1] != 409 || statuses[n-1] != 409 {
		t.Errorf("statuses = %v, want one 201 and otherwise 409", statuses)
	}
	if got := a.db.QueryAdmin(t, `select (select count(*) from organizations) || ' ' || (select count(*) from users) || ' ' || (select count(*) from memberships)`); got != "1 1 1" {
		t.Errorf("organisations, users, memberships = %s", got)
	}
}

// The real server with its real configuration: the token is in the log once, works, and is gone afterwards.
func TestServerPrintsTheSetupTokenOnlyUntilSetup(t *testing.T) {
	db := testutil.NewDB(t)
	loggedTokens := func(s *runningServer) (tokens []string) {
		for line := range strings.Lines(s.logs.String()) {
			var rec struct {
				Token string `json:"setup_token"`
			}
			if json.Unmarshal([]byte(line), &rec) == nil && rec.Token != "" {
				tokens = append(tokens, rec.Token)
			}
		}
		return tokens
	}
	post := func(s *runningServer, token string) int {
		body := setupBody()
		body["setupToken"] = token
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.Post(s.url+"/api/v1/setup", "application/json", strings.NewReader(string(encoded)))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}

	first := startServer(t, db.RuntimeURL)
	tokens := loggedTokens(first)
	if len(tokens) != 1 || len(tokens[0]) != 43 {
		t.Fatalf("setup tokens in the log: %q", tokens)
	}
	if got := post(first, setupToken); got != 403 {
		t.Errorf("setup with another token = %d", got)
	}
	if got := post(first, tokens[0]); got != 201 {
		t.Errorf("setup with the logged token = %d", got)
	}
	if hash := db.QueryAdmin(t, `select password_hash from users`); !strings.HasPrefix(hash, "$argon2id$v=19$m=47104,t=2,p=1$") {
		t.Errorf("the server hashes with %.32s", hash)
	}
	if err := first.stop(); err != nil {
		t.Fatal(err)
	}
	second := startServer(t, db.RuntimeURL)
	if tokens := loggedTokens(second); len(tokens) != 0 {
		t.Error("a server that has been set up logs a setup token")
	}
	if got := post(second, tokens[0]); got != 409 {
		t.Errorf("setup with the old token = %d", got)
	}
}

func TestChosenSetupTokenIsUsedAndNotLogged(t *testing.T) {
	db := testutil.NewDB(t)
	s := startServerWith(t, map[string]string{
		config.DatabaseURLVar: db.RuntimeURL, config.SetupTokenVar: setupToken, config.MasterKeyVar: testutil.MasterKey('m'),
	})
	body, err := json.Marshal(setupBody())
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(s.url+"/api/v1/setup", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 201 {
		t.Errorf("setup = %d", res.StatusCode)
	}
	if logs := s.logs.String(); strings.Contains(logs, setupToken) || !strings.Contains(logs, config.SetupTokenVar) {
		t.Errorf("logs = %s", logs)
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	for environment, want := range map[config.Environment]string{
		config.Production:  "__Host-quittance_session=TOKEN; Path=/; HttpOnly; Secure; SameSite=Lax",
		config.Development: "quittance_session=TOKEN; Path=/; HttpOnly; SameSite=Lax",
	} {
		a := newAppIn(t, environment)
		a.anonymous().do("POST", "/api/v1/setup", setupBody()).want(201, "")
		c := a.anonymous()
		r := c.do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(200, "")
		c.adopt(r)
		if got := strings.Replace(r.header.Get("Set-Cookie"), c.cookie.Value, "TOKEN", 1); got != want {
			t.Errorf("%s: Set-Cookie = %s, want %s", environment, got, want)
		}
		if r := c.do("DELETE", "/api/v1/session", nil).want(204, ""); !strings.Contains(r.header.Get("Set-Cookie"), "Max-Age=0") {
			t.Errorf("%s: sign-out sets %q", environment, r.header.Get("Set-Cookie"))
		}
	}
}

func TestSignInFailuresLookAlike(t *testing.T) {
	a, admin := newOrgApp(t)
	disabled := admin.addMember("disabled@example.com", auth.Viewer, "canary-password-1")
	admin.do("PATCH", "/api/v1/members/"+disabled, map[string]any{"disabled": true}).want(200, "")
	admin.addMember("locked@example.com", auth.Viewer, "canary-password-2")
	a.db.ExecAdmin(t, `update users set disabled_at = now() where email = 'locked@example.com'`)

	var bodies []string
	for _, in := range [][2]string{
		{"nobody@example.com", adminPassword},
		{adminEmail, "canary-wrong-password"},
		{"disabled@example.com", "canary-password-1"},
		{"locked@example.com", "canary-password-2"},
	} {
		r := a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": in[0], "password": in[1]}).want(401, "invalid_credentials")
		if len(r.header.Values("Set-Cookie")) != 0 {
			t.Errorf("%s: a failed sign-in sets a cookie", in[0])
		}
		delete(r.json, "requestId")
		bodies = append(bodies, fmt.Sprint(r.json))
	}
	if len(slices.Compact(bodies)) != 1 {
		t.Errorf("the answers differ: %q", bodies)
	}

	// An admin sees failures that concern an active member, here two. Those without an organisation are stored, but no
	// organisation sees them.
	if got := admin.events("?action=session.sign_in_failed"); len(got) != 2 {
		t.Errorf("failed sign-ins in the organisation's log = %q", got)
	}
	if got := a.db.QueryAdmin(t, `select string_agg(details->>'reason', ',' order by occurred_at, id) from audit_events where action = 'session.sign_in_failed'`); got != "unknown_account,wrong_password,account_disabled,account_disabled" {
		t.Errorf("reasons = %s", got)
	}

	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": strings.ToUpper(adminEmail), "password": adminPassword}).want(200, "")
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": "", "password": ""}).want(422, "validation_failed")
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": "\u212a@example.com", "password": "x"}).want(422, "validation_failed")
}

func TestSignInReplacesTheSession(t *testing.T) {
	a, admin := newOrgApp(t)
	old := *admin
	admin.adopt(admin.do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(200, ""))
	if admin.cookie.Value == old.cookie.Value || admin.csrf == old.csrf {
		t.Error("the token or the CSRF secret was reused")
	}
	old.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	admin.do("GET", "/api/v1/session", nil).want(200, "")

	// A token that the client chose is never adopted.
	chosen := a.anonymous()
	chosen.cookie = &http.Cookie{Name: admin.cookie.Name, Value: auth.NewToken()}
	chosen.adopt(chosen.do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(200, ""))
	if got := a.db.QueryAdmin(t, `select count(*)::text from sessions where encode(token_hash, 'escape') like '%'||$1||'%'`, chosen.cookie.Value); got != "0" {
		t.Error("the token is stored in clear")
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from sessions where token_hash = sha256(convert_to($1, 'UTF8'))`, chosen.cookie.Value); got != "1" {
		t.Error("the SHA-256 of the token is not stored")
	}
}

func TestSessionExpiry(t *testing.T) {
	a, idle := newOrgApp(t)
	busy := a.signIn(adminEmail, adminPassword)
	lastSeen := func() string {
		return a.db.QueryAdmin(t, `select last_seen_at::text from sessions where token_hash = sha256(convert_to($1, 'UTF8'))`, busy.cookie.Value)
	}

	before := lastSeen()
	a.clk.Advance(59 * time.Second)
	busy.do("GET", "/api/v1/session", nil).want(200, "")
	if lastSeen() != before {
		t.Error("a session is written to more than once a minute")
	}
	a.clk.Advance(time.Second)
	busy.do("GET", "/api/v1/session", nil).want(200, "")
	if lastSeen() == before {
		t.Error("the use of a session is not recorded")
	}

	a.clk.Advance(29 * time.Minute)
	busy.do("GET", "/api/v1/session", nil).want(200, "")
	idle.do("GET", "/api/v1/session", nil).want(401, "unauthenticated") // Unused for 30 minutes.

	// Constant use does not extend a session beyond 12 hours.
	for elapsed := 30 * time.Minute; elapsed < 12*time.Hour-20*time.Minute; elapsed += 20 * time.Minute {
		a.clk.Advance(20 * time.Minute)
		busy.do("GET", "/api/v1/session", nil).want(200, "")
	}
	a.clk.Advance(20 * time.Minute)
	busy.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")

	a.signIn(adminEmail, adminPassword)
	if got := a.db.QueryAdmin(t, `select count(*)::text from sessions`); got != "1" {
		t.Errorf("%s sessions remain; expired ones are not removed", got)
	}
}

func TestCrossSiteRequestsAreRejected(t *testing.T) {
	a, admin := newOrgApp(t)
	other := a.signIn(adminEmail, adminPassword)
	body := map[string]any{"name": "key", "role": "viewer"}
	const path = "/api/v1/api-keys"

	for name, tt := range map[string]struct {
		c    *client
		code string
	}{
		"no token":                         {admin.with("X-CSRF-Token", ""), "csrf_token_invalid"},
		"wrong token":                      {admin.with("X-CSRF-Token", auth.NewToken()), "csrf_token_invalid"},
		"token of another session":         {admin.with("X-CSRF-Token", other.csrf), "csrf_token_invalid"},
		"cross-site":                       {admin.with("Sec-Fetch-Site", "cross-site"), "cross_origin_request"},
		"same site, other origin":          {admin.with("Sec-Fetch-Site", "same-site"), "cross_origin_request"},
		"foreign origin in an old browser": {admin.with("Sec-Fetch-Site", "").with("Origin", "https://evil.example"), "cross_origin_request"},
		"opaque origin in an old browser":  {admin.with("Sec-Fetch-Site", "").with("Origin", "null"), "cross_origin_request"},
	} {
		t.Run(name, func(t *testing.T) {
			tt.c.do("POST", path, body).want(403, tt.code)
			tt.c.do("DELETE", "/api/v1/session", nil).want(403, tt.code)
		})
	}
	admin.with("Sec-Fetch-Site", "").do("POST", path, body).want(201, "") // Origin alone.
	admin.do("POST", path, body).want(201, "")
	if got := len(admin.do("GET", path, nil).items()); got != 2 {
		t.Errorf("%d keys exist, want 2", got)
	}
	// Reading needs no token.
	admin.with("X-CSRF-Token", "").with("Sec-Fetch-Site", "cross-site").do("GET", path, nil).want(200, "")

	// Signing a victim in to the attacker's account.
	a.anonymous().with("Origin", "https://evil.example").
		do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(403, "cross_origin_request")
	// What an HTML form can send.
	a.anonymous().with("Content-Type", "text/plain").
		do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(415, "unsupported_media_type")
}

func TestChangePassword(t *testing.T) {
	a, admin := newOrgApp(t)
	otherDevice := a.signIn(adminEmail, adminPassword)
	const next = "canary-next-password"
	const path = "/api/v1/account/password"
	body := func(current, next string) map[string]any {
		return map[string]any{"currentPassword": current, "newPassword": next}
	}

	admin.do("PUT", path, body("canary-wrong-password", next)).want(403, "current_password_incorrect")
	admin.do("PUT", path, body(adminPassword, "elevenchars")).want(422, "validation_failed")
	admin.do("PUT", path, body(adminPassword, strings.Repeat("x", 257))).want(422, "validation_failed")
	admin.do("PUT", path, body(adminPassword, adminPassword)).want(422, "validation_failed")

	old := *admin
	admin.adopt(admin.do("PUT", path, body(adminPassword, next)).want(200, ""))
	old.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	otherDevice.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	admin.do("GET", "/api/v1/session", nil).want(200, "")
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(401, "invalid_credentials")
	a.signIn(adminEmail, next)

	events := admin.events("")
	for _, want := range []string{"user.password_changed", "session.revoked"} {
		if !slices.Contains(events, want) {
			t.Errorf("no %s in %q", want, events)
		}
	}

	// Somebody who has taken over a session must not be able to guess the password without limit.
	limited := 0
	for range 12 {
		if admin.do("PUT", path, body("canary-wrong-password", next+"!")).status == 429 {
			limited++
		}
	}
	if limited == 0 {
		t.Error("guessing the current password is not limited")
	}
}

func TestTemporaryPasswordMustBeReplaced(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.do("POST", "/api/v1/members", map[string]any{
		"email": "new@example.com", "role": "admin", "displayName": "New", "temporaryPassword": "canary-temporary-password",
	}).want(201, "")
	c := a.signIn("new@example.com", "canary-temporary-password")
	r := c.do("GET", "/api/v1/session", nil).want(200, "")
	if r.at("user.mustChangePassword") != true || len(r.at("permissions").([]any)) != 0 {
		t.Errorf("session = %s", r.raw)
	}
	for _, route := range a.routes.List() {
		method, path, _ := strings.Cut(route.Pattern, " ")
		if route.Access == auth.Public() || route.Access == auth.SignedInWithAnyPassword() {
			continue
		}
		if route.Access == auth.VantagePoint() { // A session is nothing there.
			c.do(method, path, nil).want(401, "unauthenticated")
			continue
		}
		c.do(method, strings.NewReplacer("{userId}", testID, "{keyId}", testID).Replace(path), nil).want(403, "password_change_required")
	}
	c.adopt(c.do("PUT", "/api/v1/account/password", map[string]any{
		"currentPassword": "canary-temporary-password", "newPassword": "canary-permanent-password",
	}).want(200, ""))
	if r := c.do("GET", "/api/v1/session", nil).want(200, ""); r.at("user.mustChangePassword") != false {
		t.Errorf("session = %s", r.raw)
	}
	c.do("GET", "/api/v1/members", nil).want(200, "")
}

const testID = "01234567-89ab-7def-8123-456789abcdef"

func TestMembers(t *testing.T) {
	a, admin := newOrgApp(t)
	id := admin.addMember("Mia@example.com", auth.Analyst, "canary-mia-password")
	path := "/api/v1/members/" + id

	post := func(c *client, body map[string]any) *response { return c.do("POST", "/api/v1/members", body) }
	newUser := func(email string) map[string]any {
		return map[string]any{"email": email, "role": "viewer", "displayName": "X", "temporaryPassword": "canary-temporary-password"}
	}
	post(admin, newUser("mia@EXAMPLE.com")).want(409, "user_exists")
	post(admin, map[string]any{"email": "mia@example.com", "role": "viewer"}).want(409, "member_exists")
	post(admin, map[string]any{"email": "nobody@example.com", "role": "viewer"}).want(404, "user_not_found")
	post(admin, map[string]any{"email": "nobody@example.com", "role": "owner"}).want(422, "validation_failed")
	if got := post(admin, map[string]any{"email": "nobody@example.com", "role": "viewer", "displayName": "X"}).want(422, "validation_failed").fields(); !slices.Equal(got, []string{"temporaryPassword"}) {
		t.Errorf("errors for %q", got)
	}
	post(admin, map[string]any{"email": "x@example.com", "role": "viewer", "isOperator": true}).want(400, "invalid_json")

	// A role change applies at once and ends the sessions in this organisation, which are all that Mia has. What
	// happens to sessions in another one is in TestMembershipChangeEndsOnlySessionsOfThatOrganisation.
	mia := a.signIn("mia@example.com", "canary-mia-password")
	mia.do("GET", "/api/v1/members", nil).want(403, "forbidden")
	if r := admin.do("PATCH", path, map[string]any{"role": "admin"}).want(200, ""); r.str("role") != "admin" {
		t.Errorf("member = %s", r.raw)
	}
	mia.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	mia = a.signIn("mia@example.com", "canary-mia-password")
	mia.do("GET", "/api/v1/members", nil).want(200, "")

	// A change to the present value is none, and ends nothing.
	admin.do("PATCH", path, map[string]any{"role": "admin", "disabled": false}).want(200, "")
	mia.do("GET", "/api/v1/session", nil).want(200, "")
	admin.do("PATCH", path, map[string]any{}).want(422, "validation_failed")
	admin.do("PATCH", "/api/v1/members/"+testID, map[string]any{"role": "admin"}).want(404, "not_found")
	admin.do("PATCH", "/api/v1/members/not-a-uuid", map[string]any{"role": "admin"}).want(404, "not_found")

	if r := admin.do("PATCH", path, map[string]any{"disabled": true}).want(200, ""); r.json["disabledAt"] == nil {
		t.Errorf("member = %s", r.raw)
	}
	mia.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": "mia@example.com", "password": "canary-mia-password"}).want(401, "invalid_credentials")
	post(admin, map[string]any{"email": "mia@example.com", "role": "viewer"}).want(409, "member_exists")
	if r := admin.do("PATCH", path, map[string]any{"disabled": false}).want(200, ""); r.json["disabledAt"] != nil {
		t.Errorf("member = %s", r.raw)
	}
	a.signIn("mia@example.com", "canary-mia-password")

	want := []string{"member.enabled", "session.revoked", "member.disabled", "session.revoked", "member.role_changed", "member.created"}
	got := slices.DeleteFunc(admin.events(""), func(s string) bool { return !slices.Contains(want, s) })
	if !slices.Equal(got, append(want[:5:5], "session.revoked", "member.created")) {
		t.Errorf("events = %q", got)
	}
}

func TestLastAdminCannotBeRemoved(t *testing.T) {
	a, admin := newOrgApp(t)
	self := "/api/v1/members/" + admin.do("GET", "/api/v1/session", nil).str("user.id")
	admin.addMember("viewer@example.com", auth.Viewer, "canary-viewer-password")
	for _, body := range []map[string]any{{"role": "viewer"}, {"disabled": true}, {"role": "approver", "disabled": true}} {
		admin.do("PATCH", self, body).want(409, "last_admin")
	}

	second := admin.addMember("second@example.com", auth.Admin, "canary-second-password")
	// A disabled admin, or one locked out of the installation, does not count.
	admin.do("PATCH", "/api/v1/members/"+second, map[string]any{"disabled": true}).want(200, "")
	admin.do("PATCH", self, map[string]any{"role": "viewer"}).want(409, "last_admin")
	admin.do("PATCH", "/api/v1/members/"+second, map[string]any{"disabled": false}).want(200, "")
	a.db.ExecAdmin(t, `update users set disabled_at = now() where email = 'second@example.com'`)
	admin.do("PATCH", self, map[string]any{"role": "viewer"}).want(409, "last_admin")
	a.db.ExecAdmin(t, `update users set disabled_at = null`)
	admin.do("PATCH", self, map[string]any{"role": "viewer"}).want(200, "")
}

// Each of two admins demotes the other. Whatever the order, one must remain.
func TestAdminsCannotRemoveEachOtherAtTheSameTime(t *testing.T) {
	a, first := newOrgApp(t)
	firstID := first.do("GET", "/api/v1/session", nil).str("user.id")
	secondID := first.addMember("second@example.com", auth.Admin, "canary-second-password")
	for round := range 10 {
		a.clk.Advance(5 * time.Minute) // Refills the sign-in budget.
		one, two := a.signIn(adminEmail, adminPassword), a.signIn("second@example.com", "canary-second-password")
		var wg sync.WaitGroup
		wg.Go(func() { one.do("PATCH", "/api/v1/members/"+secondID, map[string]any{"role": "viewer"}) })
		wg.Go(func() { two.do("PATCH", "/api/v1/members/"+firstID, map[string]any{"role": "viewer"}) })
		wg.Wait()
		if got := a.db.QueryAdmin(t, `select count(*)::text from memberships where role = 'admin'`); got != "1" {
			t.Fatalf("round %d: %s admins remain, want 1", round, got)
		}
		a.db.ExecAdmin(t, `update memberships set role = 'admin'`)
	}
}

func TestAPIKeys(t *testing.T) {
	a, admin := newOrgApp(t)
	id, secret := admin.addKey("scanner", auth.Admin)
	key := a.withKey(secret)

	if got := a.db.QueryAdmin(t, `select count(*)::text from api_keys where secret_hash = sha256(convert_to($1, 'UTF8')) and api_keys::text not like '%'||$1||'%'`, secret); got != "1" {
		t.Error("the database does not hold exactly the hash of the secret")
	}
	listed := admin.do("GET", "/api/v1/api-keys", nil).want(200, "")
	if strings.Contains(string(listed.raw), secret) || listed.items()[0]["prefix"] != secret[:12] || listed.items()[0]["lastUsedAt"] != nil {
		t.Errorf("list = %s", listed.raw)
	}

	lastUsed := func() any { return admin.do("GET", "/api/v1/api-keys", nil).items()[0]["lastUsedAt"] }
	key.do("GET", "/api/v1/members", nil).want(200, "")
	first := lastUsed()
	a.clk.Advance(59 * time.Second)
	key.do("GET", "/api/v1/members", nil).want(200, "")
	if first == nil || lastUsed() != first {
		t.Errorf("lastUsedAt = %v, then %v within a minute", first, lastUsed())
	}
	a.clk.Advance(time.Second)
	key.do("GET", "/api/v1/members", nil).want(200, "")
	if lastUsed() == first {
		t.Error("lastUsedAt was not updated after a minute")
	}

	both := *admin
	both.bearer = secret
	both.do("GET", "/api/v1/members", nil).want(400, "conflicting_credentials")
	for _, header := range []string{secret, "Basic " + secret, "Bearer", "Bearer " + secret + "x", "Bearer  " + secret, "Bearer " + secret[4:]} {
		a.anonymous().with("Authorization", header).do("GET", "/api/v1/members", nil).want(401, "unauthenticated")
	}

	admin.do("POST", "/api/v1/api-keys", map[string]any{"name": "", "role": "root"}).want(422, "validation_failed")
	admin.do("DELETE", "/api/v1/api-keys/"+testID, nil).want(404, "not_found")
	admin.do("DELETE", "/api/v1/api-keys/"+id, nil).want(204, "")
	key.do("GET", "/api/v1/members", nil).want(401, "unauthenticated")
	admin.do("DELETE", "/api/v1/api-keys/"+id, nil).want(204, "")
	if got := admin.events("?action=api_key.revoked"); len(got) != 1 {
		t.Errorf("revocation events = %q", got)
	}
}

func TestOrganizations(t *testing.T) {
	a, operator := newOrgApp(t)
	second := operator.addOrganization("second")
	operator.do("POST", "/api/v1/organizations", map[string]any{"name": "X", "slug": "second"}).want(409, "slug_taken")
	operator.do("POST", "/api/v1/organizations", map[string]any{"name": "X", "slug": "-x"}).want(422, "validation_failed")
	if got := operator.do("GET", "/api/v1/organizations", nil).want(200, "").items(); len(got) != 2 || got[1]["id"] != second {
		t.Errorf("organisations = %v", got)
	}

	// A person in two organisations, with a different role in each.
	operator.addMember("mia@example.com", auth.Viewer, "canary-mia-password")
	operator.switchTo(second)
	added := operator.do("POST", "/api/v1/members", map[string]any{"email": "mia@example.com", "role": "admin"}).want(201, "")
	mia := a.signIn("mia@example.com", "canary-mia-password")
	mia.do("GET", "/api/v1/members", nil).want(403, "forbidden")
	r := mia.do("PUT", "/api/v1/session/organization", map[string]any{"organizationId": second}).want(200, "")
	if r.str("activeOrganization.role") != "admin" || r.str("activeOrganization.slug") != "second" || len(r.at("organizations").([]any)) != 2 {
		t.Errorf("session = %s", r.raw)
	}
	if got := len(mia.do("GET", "/api/v1/members", nil).want(200, "").items()); got != 2 {
		t.Errorf("second has %d members, want 2", got)
	}
	third := operator.addOrganization("third")
	for _, id := range []string{third, testID, "00000000-0000-0000-0000-000000000000"} {
		mia.do("PUT", "/api/v1/session/organization", map[string]any{"organizationId": id}).want(404, "organization_unavailable")
	}
	mia.do("PUT", "/api/v1/session/organization", map[string]any{"organizationId": "x"}).want(422, "validation_failed")

	// Disabling someone in one organisation does not lock them out of the other.
	operator.do("PATCH", "/api/v1/members/"+added.str("userId"), map[string]any{"disabled": true}).want(200, "")
	mia = a.signIn("mia@example.com", "canary-mia-password")
	if r := mia.do("GET", "/api/v1/session", nil); r.str("activeOrganization.slug") != "first" || len(r.at("organizations").([]any)) != 1 {
		t.Errorf("session = %s", r.raw)
	}
	if got := operator.events("?action=organization.created"); len(got) != 1 {
		t.Errorf("second's log has %q", got)
	}
	if got := operator.events("?action=session.organization_switched"); len(got) != 2 {
		t.Errorf("switches in second's log = %q", got)
	}
}

func TestOperatorWithoutOrganization(t *testing.T) {
	a, operator := newOrgApp(t)
	operator.addMember("second@example.com", auth.Admin, "canary-second-password")
	second := a.signIn("second@example.com", "canary-second-password")
	id := operator.do("GET", "/api/v1/session", nil).str("user.id")
	second.do("PATCH", "/api/v1/members/"+id, map[string]any{"disabled": true}).want(200, "")

	operator = a.signIn(adminEmail, adminPassword)
	if r := operator.do("GET", "/api/v1/session", nil).want(200, ""); r.json["activeOrganization"] != nil {
		t.Errorf("session = %s", r.raw)
	}
	operator.do("GET", "/api/v1/members", nil).want(403, "forbidden")
	operator.do("GET", "/api/v1/audit-events", nil).want(403, "forbidden")
	operator.switchTo(operator.addOrganization("rescue")).do("GET", "/api/v1/members", nil).want(200, "")
	operator.do("DELETE", "/api/v1/session", nil).want(204, "")
}

func TestAuditEventListing(t *testing.T) {
	a, admin := newOrgApp(t)
	for i := range 5 {
		if i%2 == 0 { // Some events share a time, so the id must break ties.
			a.clk.Advance(time.Minute)
		}
		admin.addKey(fmt.Sprintf("key %d", i), auth.Viewer)
	}
	all := admin.do("GET", "/api/v1/audit-events", nil).want(200, "").items()
	var paged []map[string]any
	query := "?limit=2"
	for {
		r := admin.do("GET", "/api/v1/audit-events"+query, nil).want(200, "")
		paged = append(paged, r.items()...)
		next, more := r.json["nextCursor"].(string)
		if !more {
			break
		}
		query = "?limit=2&cursor=" + next
	}
	if fmt.Sprint(paged) != fmt.Sprint(all) || len(all) != 7 {
		t.Errorf("pages of two give\n%v\nwant\n%v", paged, all)
	}
	if e := all[0]; e["actor"].(map[string]any)["email"] != adminEmail || e["details"].(map[string]any)["name"] != "key 4" ||
		e["clientIp"] != admin.ip || e["requestId"] == nil {
		t.Errorf("event = %v", e)
	}

	since := a.clk.Now().Format(time.RFC3339)
	for query, want := range map[string]int{
		"?action=api_key.created":                                             5,
		"?action=api_key.created&from=" + since:                               1,
		"?action=api_key.created&to=" + since:                                 4,
		"?actorUserId=" + testID:                                              0,
		"?actorUserId=" + all[0]["actor"].(map[string]any)["userId"].(string): 7,
	} {
		if got := len(admin.events(query)); got != want {
			t.Errorf("%s gives %d events, want %d", query, got, want)
		}
	}
	for query, field := range map[string]string{
		"?limit=0": "limit", "?limit=201": "limit", "?limit=x": "limit", "?cursor=x": "cursor", "?cursor=": "cursor", "?action=x": "action",
		"?from=yesterday": "from", "?actorUserId=x": "actorUserId", "?aktion=x": "aktion", "?limit=1&limit=2": "limit",
	} {
		if got := admin.do("GET", "/api/v1/audit-events"+query, nil).want(422, "validation_failed").fields(); !slices.Equal(got, []string{field}) {
			t.Errorf("%s: errors for %q", query, got)
		}
	}
}

func TestListsArePaginated(t *testing.T) {
	a, admin := newOrgApp(t)
	for i := range 2 {
		admin.addMember(fmt.Sprintf("m%d@example.com", i), auth.Viewer, "canary-member-password")
		admin.addKey(fmt.Sprint("k", i), auth.Viewer)
		admin.addOrganization(fmt.Sprint("o", i))
		a.clk.Advance(time.Minute)
	}
	for path, want := range map[string]int{"/api/v1/members": 3, "/api/v1/api-keys": 2, "/api/v1/organizations": 3, "/api/v1/ledger/entries": 2, "/api/v1/ledger/keys": 1} {
		all := admin.do("GET", path, nil).want(200, "").items()
		var paged []map[string]any
		for cursor, more := "", true; more; {
			r := admin.do("GET", path+"?limit=1"+cursor, nil).want(200, "")
			paged = append(paged, r.items()...)
			var next string
			next, more = r.json["nextCursor"].(string)
			cursor = "&cursor=" + next
		}
		if len(all) != want || fmt.Sprint(paged) != fmt.Sprint(all) {
			t.Errorf("%s: pages give\n%v\nwant %d items\n%v", path, paged, want, all)
		}
		admin.do("GET", path+"?limit=1000", nil).want(422, "validation_failed")
	}
}

func TestSignInIsRateLimited(t *testing.T) {
	attempt := func(c *client, email string) *response {
		return c.do("POST", "/api/v1/session", map[string]any{"email": email, "password": "canary-wrong-password"})
	}
	t.Run("per address", func(t *testing.T) {
		a, _ := newOrgApp(t)
		c := a.anonymous()
		for i := range 20 {
			attempt(c, fmt.Sprintf("user%d@example.com", i)).want(401, "invalid_credentials")
		}
		r := attempt(c, "one-more@example.com").want(429, "rate_limited")
		if r.header.Get("Retry-After") != "6" {
			t.Errorf("Retry-After = %q, want 6", r.header.Get("Retry-After"))
		}
		// What the client itself writes into X-Forwarded-For does not make it someone else.
		forged := *c
		forged.ip = "203.0.113.99, " + c.ip
		attempt(&forged, "one-more@example.com").want(429, "rate_limited")
		a.signIn(adminEmail, adminPassword) // From elsewhere.
		a.clk.Advance(6 * time.Second)
		attempt(c, "one-more@example.com").want(401, "invalid_credentials")
	})
	t.Run("per account", func(t *testing.T) {
		a, _ := newOrgApp(t) // Signs in once.
		for range 9 {
			attempt(a.anonymous(), strings.ToUpper(adminEmail)).want(401, "invalid_credentials")
		}
		attempt(a.anonymous(), adminEmail).want(429, "rate_limited")
		// The right password does not help, and an unknown account is limited in the same way.
		a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(429, "rate_limited")
		for range 10 {
			attempt(a.anonymous(), "nobody@example.com").want(401, "invalid_credentials")
		}
		attempt(a.anonymous(), "nobody@example.com").want(429, "rate_limited")
		a.clk.Advance(30 * time.Second)
		a.signIn(adminEmail, adminPassword)
	})
	t.Run("setup", func(t *testing.T) {
		a := newApp(t)
		c := a.anonymous()
		for range 10 {
			c.do("POST", "/api/v1/setup", map[string]any{"setupToken": "guess"}).want(403, "setup_token_invalid")
		}
		c.do("POST", "/api/v1/setup", setupBody()).want(429, "rate_limited")
	})
}

// Every secret in these tests that a person chooses begins with "canary". None may appear in the audit log
// or the server log, and neither may the generated ones.
func TestNoSecretsInAuditEventsOrLogs(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addMember("mia@example.com", auth.Admin, "canary-mia-password")
	_, secret := admin.addKey("key", auth.Admin)
	a.withKey(secret).do("GET", "/api/v1/members", nil).want(200, "")
	// A password typed into the field for the address.
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": "canary@typed.example", "password": "canary-typed"}).want(401, "invalid_credentials")
	a.anonymous().do("POST", "/api/v1/session", `{"email":"x@example.com","password":"canary-unterminated`).want(400, "invalid_json")
	old := *admin
	admin.adopt(admin.do("PUT", "/api/v1/account/password", map[string]any{"currentPassword": adminPassword, "newPassword": "canary-next-password"}).want(200, ""))
	admin.do("DELETE", "/api/v1/session", nil).want(204, "")
	// An internal error is logged with its cause.
	a.db.ExecAdmin(t, `alter table users rename to users_gone`)
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(500, "internal_error")

	audit := a.db.QueryAdmin(t, `select string_agg(audit_events::text, E'\n') from audit_events`)
	logs := a.logs.String()
	if !strings.Contains(audit, "user.password_changed") || !strings.Contains(logs, "users") {
		t.Fatal("the test looked at nothing")
	}
	for name, text := range map[string]string{"audit log": audit, "server log": logs} {
		for _, s := range []string{"canary", secret, secret[12:], old.cookie.Value, old.csrf, admin.cookie.Value, admin.csrf, "argon2id"} {
			if strings.Contains(text, s) {
				t.Errorf("the %s contains %q", name, s)
			}
		}
	}
}
