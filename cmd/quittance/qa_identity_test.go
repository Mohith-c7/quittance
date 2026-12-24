package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
)

// Added by QA in phase 1: failure paths, boundary values and requests that arrive at the same time.

// together runs n requests at the same time and returns their statuses in ascending order.
func together(n int, request func(i int) *response) []int {
	statuses := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { statuses[i] = request(i).status })
	}
	wg.Wait()
	slices.Sort(statuses)
	return statuses
}

func count(statuses []int, status int) (n int) {
	for _, s := range statuses {
		if s == status {
			n++
		}
	}
	return n
}

func TestSimultaneousChangesHaveOneWinner(t *testing.T) {
	const n = 8
	a, admin := newOrgApp(t)
	oneWinner := func(what string, statuses []int, won, lost int) {
		t.Helper()
		if count(statuses, won) != 1 || count(statuses, lost) != n-1 {
			t.Errorf("%s: statuses = %v, want one %d and otherwise %d", what, statuses, won, lost)
		}
	}

	oneWinner("same new address", together(n, func(i int) *response {
		email := "twin@example.com"
		if i%2 == 0 {
			email = "TWIN@example.com"
		}
		return admin.do("POST", "/api/v1/members", map[string]any{
			"email": email, "role": "viewer", "displayName": "Twin", "temporaryPassword": "canary-temporary-password",
		})
	}), 201, 409)
	if got := a.db.QueryAdmin(t, `
		select (select count(*) from users where lower(email) = 'twin@example.com') || ' ' ||
		       (select count(*) from audit_events where action = 'member.created')`); got != "1 1" {
		t.Errorf("users and events = %s, want 1 1", got)
	}

	oneWinner("same slug", together(n, func(int) *response {
		return admin.do("POST", "/api/v1/organizations", map[string]any{"name": "Same", "slug": "same"})
	}), 201, 409)
	if got := a.db.QueryAdmin(t, `select count(*)::text from memberships m left join organizations o on o.id = m.org_id where o.slug = 'same'`); got != "1" {
		t.Errorf("memberships of the organisation = %s, want 1", got)
	}

	id, _ := admin.addKey("key", auth.Viewer)
	if statuses := together(n, func(int) *response { return admin.do("DELETE", "/api/v1/api-keys/"+id, nil) }); count(statuses, 204) != n {
		t.Errorf("revoking a key: statuses = %v", statuses)
	}
	if got := admin.events("?action=api_key.revoked"); len(got) != 1 {
		t.Errorf("one revocation gives %d events", len(got))
	}
}

func TestSimultaneousPasswordChangesHaveOneWinner(t *testing.T) {
	a, _ := newOrgApp(t)
	const n = 5
	clients := make([]*client, n)
	for i := range clients {
		clients[i] = a.signIn(adminEmail, adminPassword)
	}
	statuses := together(n, func(i int) *response {
		return clients[i].do("PUT", "/api/v1/account/password", map[string]any{
			"currentPassword": adminPassword, "newPassword": fmt.Sprintf("canary-new-password-%d", i),
		})
	})
	// The others find that the password is no longer the current one (403) or that their session is gone (401).
	if count(statuses, 200) != 1 || count(statuses, 401)+count(statuses, 403) != n-1 {
		t.Errorf("statuses = %v, want one 200 and otherwise 401 or 403", statuses)
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from sessions`); got != "1" {
		t.Errorf("%s sessions remain, want only that of the winner", got)
	}
	a.clk.Advance(5 * time.Minute)
	accepted := together(n, func(i int) *response {
		return a.anonymous().do("POST", "/api/v1/session", map[string]any{
			"email": adminEmail, "password": fmt.Sprintf("canary-new-password-%d", i),
		})
	})
	if count(accepted, 200) != 1 {
		t.Errorf("signing in with the %d candidates = %v, want one 200", n, accepted)
	}
}

// Whoever signs in with the old password while it is being changed must not keep a session.
func TestNoSessionSurvivesAPasswordChange(t *testing.T) {
	a, _ := newOrgApp(t)
	password := adminPassword
	for round := range 8 {
		a.clk.Advance(10 * time.Minute) // Refills the budgets.
		owner := a.signIn(adminEmail, password)
		next := fmt.Sprintf("canary-password-of-round-%d", round)
		thieves := make([]*client, 6)
		for i := range thieves {
			thieves[i] = a.anonymous()
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			owner.do("PUT", "/api/v1/account/password", map[string]any{"currentPassword": password, "newPassword": next}).want(200, "")
		})
		for _, c := range thieves {
			wg.Go(func() {
				if r := c.do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": password}); r.status == 200 {
					c.adopt(r)
				}
			})
		}
		wg.Wait()
		if got := a.db.QueryAdmin(t, `select count(*)::text from sessions`); got != "1" {
			t.Fatalf("round %d: %s sessions remain, want only the new one of the owner", round, got)
		}
		for _, c := range thieves {
			if c.cookie != nil {
				c.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
			}
		}
		password = next
	}
}

// A sign-in that is in progress while an admin disables the member must fail, as every later one does.
func TestMemberDisabledDuringSignInGetsNoSession(t *testing.T) {
	a, admin := newOrgApp(t)
	const email, password = "leaver@example.com", "canary-leaver-password"
	id := admin.addMember(email, auth.Viewer, password)
	admin.do("GET", "/api/v1/session", nil).want(200, "")

	// Holding the row of the user stops the sign-in after it has read the memberships and checked the
	// password, until the member has been disabled. In production the hash makes this window tens of
	// milliseconds long.
	waitFor := func(what, condition string) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); a.db.QueryAdmin(t, `
			select exists (select from pg_stat_activity where datname = current_database() and `+condition+`)::text`) != "true"; {
			if time.Now().After(deadline) {
				t.Fatalf("waited too long for %s", what)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	released := make(chan struct{})
	go func() {
		defer close(released)
		a.db.ExecAdmin(t, `do $$ begin
			perform from users where id = '`+id+`' for no key update;
			for i in 1..2000 loop
				exit when exists (select from memberships where user_id = '`+id+`' and disabled_at is not null);
				perform pg_sleep(0.01);
			end loop;
		end $$`)
	}()
	waitFor("the lock", `wait_event = 'PgSleep'`)
	signedIn := make(chan *response, 1)
	c := a.anonymous()
	go func() {
		signedIn <- c.do("POST", "/api/v1/session", map[string]any{"email": email, "password": password})
	}()
	waitFor("the sign-in to reach the lock", `wait_event_type = 'Lock'`)
	admin.do("PATCH", "/api/v1/members/"+id, map[string]any{"disabled": true}).want(200, "")
	<-released

	if r := <-signedIn; r.status != 401 {
		t.Errorf("sign-in of a member who has been disabled = %d, want 401", r.status)
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from sessions where user_id = $1`, id); got != "0" {
		t.Errorf("a disabled member has %s sessions", got)
	}
	if got := admin.events(""); got[0] == "session.signed_in" {
		t.Errorf("the audit log says that the member signed in after being disabled: %q", got[:2])
	}
}

// Many guesses at once must not get past the budget of the account.
func TestSimultaneousGuessesShareOneBudget(t *testing.T) {
	a := newApp(t)
	a.anonymous().do("POST", "/api/v1/setup", setupBody()).want(201, "")
	const n = 30
	clients := make([]*client, n)
	for i := range clients {
		clients[i] = a.anonymous()
	}
	statuses := together(n, func(i int) *response {
		return clients[i].do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": fmt.Sprintf("guess-%d", i)})
	})
	if count(statuses, 401) != 10 || count(statuses, 429) != n-10 {
		t.Errorf("statuses = %v, want 10 times 401 and otherwise 429", statuses)
	}
}

// Every state-changing route for signed-in people is found in the real route table, so a new one is covered.
func TestEveryStateChangeNeedsTheCSRFToken(t *testing.T) {
	a, admin := newOrgApp(t)
	n := 0
	for _, route := range a.routes.List() {
		method, path, _ := strings.Cut(route.Pattern, " ")
		if method == http.MethodGet || route.Access == auth.Public() {
			continue
		}
		if route.Access == auth.VantagePoint() { // A session is nothing there, so nobody can make a browser use it.
			admin.do(method, path, map[string]any{}).want(401, "unauthenticated")
			continue
		}
		n++
		path = strings.NewReplacer("{userId}", testID, "{keyId}", testID, "{checkpointId}", testID).Replace(path)
		admin.with("X-CSRF-Token", "").do(method, path, map[string]any{}).want(403, "csrf_token_invalid")
		admin.with("X-CSRF-Token", admin.cookie.Value).do(method, path, map[string]any{}).want(403, "csrf_token_invalid")
		admin.with("Sec-Fetch-Site", "cross-site").do(method, path, map[string]any{}).want(403, "cross_origin_request")
	}
	if n < 8 {
		t.Errorf("only %d state-changing routes found", n)
	}
	admin.do("GET", "/api/v1/session", nil).want(200, "") // None of it signed the admin out.
}

// The router answers HEAD with the handler of GET, so the guard must hold there too.
func TestHEADIsGuardedLikeGET(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addMember("viewer@example.com", auth.Viewer, "canary-viewer-password")
	viewer := a.signIn("viewer@example.com", "canary-viewer-password")
	for _, path := range []string{"/api/v1/members", "/api/v1/api-keys", "/api/v1/audit-events", "/api/v1/organizations"} {
		for who, want := range map[*client]int{a.anonymous(): 401, viewer: 403, admin: 200} {
			if r := who.do("HEAD", path, nil); r.status != want {
				t.Errorf("HEAD %s = %d, want %d", path, r.status, want)
			}
		}
	}
}

func TestCredentialsAreNotInterchangeable(t *testing.T) {
	a, admin := newOrgApp(t)
	_, secret := admin.addKey("key", auth.Admin)
	cookie := func(values ...string) *client {
		c := a.anonymous()
		var pairs []string
		for _, v := range values {
			pairs = append(pairs, admin.cookie.Name+"="+v)
		}
		return c.with("Cookie", strings.Join(pairs, "; "))
	}
	cookie(admin.cookie.Value).do("GET", "/api/v1/session", nil).want(200, "") // The helper works.
	for name, c := range map[string]*client{
		"session token as a key":  a.withKey(admin.cookie.Value),
		"its form as a key":       a.withKey("qtn_" + admin.cookie.Value),
		"CSRF token as a session": cookie(admin.csrf),
		"key as a session":        cookie(secret),
		"two session cookies":     cookie(admin.cookie.Value, auth.NewToken()),
		"empty cookie":            cookie(""),
		"hash of a session": cookie(a.db.QueryAdmin(t, `
			select translate(rtrim(encode(token_hash, 'base64'), '='), '+/', '-_') from sessions`)),
		"development cookie": a.anonymous().with("Cookie", "quittance_session="+admin.cookie.Value),
	} {
		if r := c.do("GET", "/api/v1/members", nil); r.status != 401 {
			t.Errorf("%s = %d, want 401", name, r.status)
		}
	}
	// Even an invalid Authorization header next to the cookie is a conflict, not a fallback.
	admin.with("Authorization", "Basic eDp5").do("GET", "/api/v1/members", nil).want(400, "conflicting_credentials")
}

func TestLengthsAreCheckedAtTheirLimits(t *testing.T) {
	a, admin := newOrgApp(t)
	// Characters are counted, not bytes: each "ü" has two.
	name := func(n int) string { return strings.Repeat("ü", n) }
	email := func(n int) string { return strings.Repeat("a", n-len("@example.com")) + "@example.com" }
	member := func(email, name, password string) map[string]any {
		return map[string]any{"email": email, "role": "viewer", "displayName": name, "temporaryPassword": password}
	}
	const okPassword = "canary-temporary-password"

	for _, tt := range []struct {
		path    string
		body    map[string]any
		invalid string // The field at fault, or empty if the request is valid.
	}{
		{"/api/v1/members", member("a1@example.com", name(200), okPassword), ""},
		{"/api/v1/members", member("a2@example.com", name(201), okPassword), "displayName"},
		{"/api/v1/members", member("a3@example.com", "", okPassword), "displayName"},
		{"/api/v1/members", member("a4@example.com", "X", name(12)), ""},
		{"/api/v1/members", member("a5@example.com", "X", name(11)), "temporaryPassword"},
		{"/api/v1/members", member("a6@example.com", "X", name(256)), ""},
		{"/api/v1/members", member("a7@example.com", "X", name(257)), "temporaryPassword"},
		{"/api/v1/members", member(email(254), "X", okPassword), ""},
		{"/api/v1/members", member(email(255), "X", okPassword), "email"},
		{"/api/v1/api-keys", map[string]any{"name": name(100), "role": "viewer"}, ""},
		{"/api/v1/api-keys", map[string]any{"name": name(101), "role": "viewer"}, "name"},
		{"/api/v1/organizations", map[string]any{"name": name(200), "slug": strings.Repeat("a", 63)}, ""},
		{"/api/v1/organizations", map[string]any{"name": name(201), "slug": "b"}, "name"},
		{"/api/v1/organizations", map[string]any{"name": "X", "slug": strings.Repeat("a", 64)}, "slug"},
		{"/api/v1/organizations", map[string]any{"name": "X", "slug": "a\n"}, "slug"},
		{"/api/v1/organizations", map[string]any{"name": "X", "slug": "7"}, ""},
	} {
		r := admin.do("POST", tt.path, tt.body)
		if tt.invalid == "" {
			r.want(201, "")
		} else if got := r.want(422, "validation_failed").fields(); !slices.Equal(got, []string{tt.invalid}) {
			t.Errorf("%s: errors for %q, want %s", tt.path, got, tt.invalid)
		}
	}

	// The longest password works from beginning to end; one that differs only in its last character does not.
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": "a6@example.com", "password": name(255) + "u"}).want(401, "invalid_credentials")
	a.signIn("a6@example.com", name(256))
	a.signIn(email(254), okPassword)
}

// The contract gives none of these members the type null. Accepting it would, for example, silently turn the
// request for a new user into one for an existing user.
func TestNullIsNotAcceptedForMembersThatCannotBeNull(t *testing.T) {
	_, admin := newOrgApp(t)
	id := admin.addMember("mia@example.com", auth.Viewer, "canary-mia-password")
	for _, tt := range []struct{ method, path, body string }{
		{"PATCH", "/api/v1/members/" + id, `{"role":null,"disabled":true}`},
		{"PATCH", "/api/v1/members/" + id, `{"role":"analyst","disabled":null}`},
		{"PATCH", "/api/v1/members/" + id, `{"role":null}`},
		{"POST", "/api/v1/members", `null`},
		{"POST", "/api/v1/api-keys", `{"name":null,"role":"viewer"}`},
		{"POST", "/api/v1/api-keys", `[]`},
	} {
		if r := admin.do(tt.method, tt.path, tt.body); r.status < 400 {
			t.Errorf("%s %s with %s = %d, want a refusal", tt.method, tt.path, tt.body, r.status)
		}
	}
}

// A list must never ignore a filter that it cannot read: the reader would take the answer for filtered.
func TestUnreadableFilterDoesNotGiveAnUnfilteredList(t *testing.T) {
	_, admin := newOrgApp(t)
	admin.addKey("key", auth.Viewer)
	for _, query := range []string{
		"action=" + url.QueryEscape("api_key.created\x00"),
		"ACTION=api_key.created",
		"action=",
		"actorUserId=",
		"from=2026-12-24",
		"action=api_key.created%",
		"action=api_key.created;limit=1",
	} {
		if r := admin.do("GET", "/api/v1/audit-events?"+query, nil); r.status < 400 {
			t.Errorf("?%s = %d with %d events, want a refusal", query, r.status, len(r.items()))
		}
	}
}

// An action and its audit event exist together or not at all.
func TestNothingHappensWithoutItsAuditEvent(t *testing.T) {
	a := newApp(t)
	const forbid, permit = `revoke insert on audit_events from quittance_runtime`, `grant insert on audit_events to quittance_runtime`
	state := func() string {
		return a.db.QueryAdmin(t, `
			select concat_ws(' ', (select count(*) from organizations), (select count(*) from users), (select count(*) from sessions),
				(select count(*) from api_keys where revoked_at is null), (select count(*) from memberships where disabled_at is null and role = 'admin'),
				(select string_agg(md5(password_hash), ',' order by id) from users),
				(select count(*) from ledger_entries), (select count(*) from signing_keys where retired_at_seq is null),
				(select count(*) from ledger_checkpoints), (select string_agg(max_hostnames::text, ',') from policies),
				(select count(*) from packs))`)
	}

	before := state()
	a.db.ExecAdmin(t, forbid)
	a.anonymous().do("POST", "/api/v1/setup", setupBody()).want(500, "internal_error")
	if got := state(); got != before {
		t.Errorf("a failed setup leaves %s", got)
	}
	a.db.ExecAdmin(t, permit)
	a.anonymous().do("POST", "/api/v1/setup", setupBody()).want(201, "") // The token still works.

	admin := a.signIn(adminEmail, adminPassword)
	second := admin.addMember("second@example.com", auth.Admin, "canary-second-password")
	a.signIn("second@example.com", "canary-second-password")
	keyID, _ := admin.addKey("key", auth.Viewer)
	fingerprint := admin.do("GET", "/api/v1/ledger/keys", nil).want(200, "").items()[0]["fingerprint"]
	period := map[string]any{"from": "2026-01-01T00:00:00Z", "to": "2027-01-01T00:00:00Z"}
	pack := admin.do("POST", "/api/v1/packs", period).want(201, "").str("id")
	// While the checkpoint of this pack is good, the next one gets as far as being stored; after that, no further than
	// issuing another.
	before = state()
	a.db.ExecAdmin(t, forbid)
	admin.do("POST", "/api/v1/packs", period).want(500, "internal_error")
	if got := state(); got != before {
		t.Fatalf("a pack without its event changes\n%s to\n%s", before, got)
	}
	a.clk.Advance(time.Minute)
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/v1/members", map[string]any{"email": "x@example.com", "role": "viewer", "displayName": "X", "temporaryPassword": "canary-temporary-password"}},
		{"PATCH", "/api/v1/members/" + second, map[string]any{"role": "viewer"}},
		{"PATCH", "/api/v1/members/" + second, map[string]any{"disabled": true}},
		{"POST", "/api/v1/api-keys", map[string]any{"name": "k", "role": "viewer"}},
		{"DELETE", "/api/v1/api-keys/" + keyID, nil},
		{"POST", "/api/v1/organizations", map[string]any{"name": "X", "slug": "x"}},
		{"POST", "/api/v1/ledger/keys", map[string]any{"currentFingerprint": fingerprint}},
		{"POST", "/api/v1/ledger/checkpoints", nil},
		{"PUT", "/api/v1/policy", changedPolicy(admin.policy(), "quotas.maxHostnames", 7)},
		{"POST", "/api/v1/packs", period},
		{"GET", "/api/v1/packs/" + pack + "/download", nil},
		{"PUT", "/api/v1/account/password", map[string]any{"currentPassword": adminPassword, "newPassword": "canary-other-password"}},
		{"DELETE", "/api/v1/session", nil},
	} {
		if res := admin.do(r.method, r.path, r.body).want(500, "internal_error"); len(res.header.Values("Set-Cookie")) != 0 {
			t.Errorf("%s %s fails but sets a cookie", r.method, r.path)
		}
		if got := state(); got != before {
			t.Fatalf("%s %s without its event changes\n%s to\n%s", r.method, r.path, before, got)
		}
	}
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(500, "internal_error")
	if got := state(); got != before {
		t.Errorf("a sign-in without its event changes %s to %s", before, got)
	}
}

// Guessing the current password with a stolen session is a failed authentication like a failed sign-in, so it must
// leave a trace that an admin can see.
func TestWrongCurrentPasswordIsInTheAuditLog(t *testing.T) {
	_, admin := newOrgApp(t)
	before := len(admin.events(""))
	admin.do("PUT", "/api/v1/account/password", map[string]any{
		"currentPassword": "canary-wrong-password", "newPassword": "canary-next-password",
	}).want(403, "current_password_incorrect")
	if got := len(admin.events("")); got != before+1 {
		t.Errorf("a wrong current password adds %d audit events, want 1", got-before)
	}
}
