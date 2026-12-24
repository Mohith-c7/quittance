package main

import (
	"bytes"
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/config"
)

func TestAddingAnExistingAccount(t *testing.T) {
	a, operator, first, mallory := twoOrganisations(t)
	add := func(c *client, email string, more ...string) *response {
		body := map[string]any{"email": email, "role": "analyst"}
		for _, name := range more {
			body[name] = true
		}
		return c.do("POST", "/api/v1/members", body)
	}
	const email = "alice@first.example"
	mallory.do("POST", "/api/v1/members", map[string]any{
		"email": email, "role": "viewer", "displayName": "Not Alice", "temporaryPassword": "canary-temporary-password",
	}).want(201, "")

	// An admin who is not an operator learns nothing, whether or not there is an account.
	operator.addMember("lead@first.example", auth.Admin, "canary-lead-password")
	lead := a.signIn("lead@first.example", "canary-lead-password")
	for _, address := range []string{email, "nobody@first.example"} {
		if r := add(lead, address, "confirmAccount").want(403, "forbidden"); strings.Contains(string(r.raw), "evil") {
			t.Errorf("the refusal says where the account comes from: %s", r.raw)
		}
	}

	// Whoever created the account still knows its password, so not even an operator can add it.
	add(operator, email, "confirmAccount").want(409, "account_unused")
	a.signIn(email, "canary-temporary-password").do("PUT", "/api/v1/account/password", map[string]any{
		"currentPassword": "canary-temporary-password", "newPassword": "canary-alice-password",
	}).want(200, "")

	// The operator did not make it, so must be told who did, and decide.
	r := add(operator, email).want(409, "account_unconfirmed")
	for _, want := range []string{auditMalloryEmail, "Org evil", "2026-12-24"} {
		if !strings.Contains(r.str("detail"), want) {
			t.Errorf("detail = %q, does not name %s", r.str("detail"), want)
		}
	}
	if got := a.db.QueryAdmin(t, `
		select count(*)::text from memberships m join users u on u.id = m.user_id where u.email = $1 and m.org_id = $2`, email, first); got != "0" {
		t.Errorf("a refused request leaves %s memberships", got)
	}
	add(operator, email, "confirmAccount").want(201, "")
	add(operator, email).want(409, "member_exists")
	event := operator.do("GET", "/api/v1/audit-events?action=member.created&limit=1", nil).want(200, "").items()[0]
	if details := event["details"].(map[string]any); details["account"] != "existing" || details["confirmed"] != "yes" {
		t.Errorf("details = %v", details)
	}

	if got := operator.do("POST", "/api/v1/members", map[string]any{
		"email": "new@first.example", "role": "viewer", "displayName": "N", "temporaryPassword": "canary-temporary-password", "confirmAccount": true,
	}).want(422, "validation_failed").fields(); !slices.Equal(got, []string{"confirmAccount"}) {
		t.Errorf("errors for %q", got)
	}
}

// The SQL of docs/deployment/database.md for an address that somebody else's account has.
func TestAddressCanBeFreed(t *testing.T) {
	a, operator, _, mallory := twoOrganisations(t)
	const email = "alice@first.example"
	mallory.addMember(email, auth.Viewer, "canary-password-mallory-knows")
	squatter := a.signIn(email, "canary-password-mallory-knows")
	a.db.ExecAdmin(t, `
		update users set email = 'freed-' || id || '@invalid', disabled_at = now() where lower(email) = lower('alice@first.example');
		delete from sessions where user_id in (select id from users where disabled_at is not null)`)
	squatter.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	operator.addMember(email, auth.Viewer, "canary-alice-password")
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": email, "password": "canary-password-mallory-knows"}).want(401, "invalid_credentials")
}

func TestKeysOfPeopleWhoLeave(t *testing.T) {
	a, operator := newOrgApp(t)
	id := operator.addMember("leaver@example.com", auth.Admin, "canary-leaver-password")
	leaver := a.signIn("leaver@example.com", "canary-leaver-password")
	_, secret := leaver.addKey("import", auth.Admin)
	revoked, _ := leaver.addKey("old", auth.Viewer)
	operator.addKey("other", auth.Viewer)
	leaver.do("DELETE", "/api/v1/api-keys/"+revoked, nil).want(204, "")

	// The admin who takes away the role or the access sees that a key remains.
	for _, change := range []map[string]any{{"role": "viewer"}, {"disabled": true}} {
		if r := operator.do("PATCH", "/api/v1/members/"+id, change).want(200, ""); r.json["activeApiKeys"] != 1.0 {
			t.Errorf("%v: member = %s, want 1 active key", change, r.raw)
		}
	}
	for _, m := range operator.do("GET", "/api/v1/members", nil).want(200, "").items() {
		if m["activeApiKeys"] != 1.0 {
			t.Errorf("listed member = %v, want 1 active key", m)
		}
	}
	a.withKey(secret).do("GET", "/api/v1/audit-events", nil).want(200, "")

	// Locking someone out of the installation, as docs/deployment/database.md describes, stops their keys too.
	a.db.ExecAdmin(t, `update users set disabled_at = now() where email = 'leaver@example.com'`)
	a.withKey(secret).do("GET", "/api/v1/audit-events", nil).want(401, "unauthenticated")
}

func TestRefusedAttemptsAreInTheAuditLog(t *testing.T) {
	reasons := func(a *app, where string) string {
		return a.db.QueryAdmin(t, `
			select coalesce(string_agg(n || ' ' || reason, ', ' order by reason), '')
			from (select details->>'reason' as reason, count(*)::text as n from audit_events where `+where+` group by 1) x`)
	}
	attempt := func(c *client, email string) int {
		return c.do("POST", "/api/v1/session", map[string]any{"email": email, "password": "canary-wrong-password"}).status
	}

	t.Run("setup", func(t *testing.T) {
		a := newApp(t)
		body := setupBody()
		body["setupToken"] = "canary-guess"
		a.anonymous().do("POST", "/api/v1/setup", body).want(403, "setup_token_invalid")
		if got := reasons(a, `action = 'setup.refused' and org_id is null and client_ip is not null`); got != "1 wrong_token" {
			t.Errorf("events = %q", got)
		}
	})
	t.Run("sign-in, per account", func(t *testing.T) {
		a, admin := newOrgApp(t) // Signs in once.
		for range 9 + 5 {
			attempt(a.anonymous(), adminEmail)
		}
		const ofAdmin = `action = 'session.sign_in_failed' and org_id is not null and target_id is not null`
		if got := reasons(a, ofAdmin); got != "1 rate_limited, 9 wrong_password" {
			t.Errorf("events = %q", got)
		}
		a.clk.Advance(30 * time.Second) // Admits one more.
		for range 3 {
			attempt(a.anonymous(), adminEmail)
		}
		if got := reasons(a, ofAdmin); got != "2 rate_limited, 10 wrong_password" {
			t.Errorf("events = %q", got)
		}
		if got := admin.events("?action=session.sign_in_failed"); len(got) != 12 {
			t.Errorf("the organisation sees %d events", len(got))
		}
	})
	t.Run("sign-in, per address", func(t *testing.T) {
		a, _ := newOrgApp(t)
		c := a.anonymous()
		for i := range 20 + 5 {
			attempt(c, strings.Repeat("x", 1+i)+"@example.com")
		}
		if got := reasons(a, `action = 'session.sign_in_failed' and org_id is null and target_id is null`); got != "1 rate_limited, 20 unknown_account" {
			t.Errorf("events = %q", got)
		}
	})
	t.Run("password change", func(t *testing.T) {
		a, admin := newOrgApp(t)
		for range 10 + 5 {
			admin.do("PUT", "/api/v1/account/password", map[string]any{
				"currentPassword": "canary-wrong-password", "newPassword": "canary-next-password",
			})
		}
		if got := reasons(a, `action = 'user.password_change_failed' and actor_user_id = target_id`); got != "1 rate_limited, 10 wrong_password" {
			t.Errorf("events = %q", got)
		}
	})
}

func TestUnreadableQueryIsRefusedByEveryList(t *testing.T) {
	_, admin := newOrgApp(t)
	for _, path := range []string{"/api/v1/members", "/api/v1/api-keys", "/api/v1/organizations", "/api/v1/audit-events", "/api/v1/ledger/entries", "/api/v1/ledger/keys"} {
		for _, query := range []string{"limit=1%", "limit=1;cursor=x"} {
			if got := admin.do("GET", path+"?"+query, nil).want(422, "validation_failed").fields(); !slices.Contains(got, "query") {
				t.Errorf("%s?%s: errors for %q", path, query, got)
			}
		}
	}
}

func TestResetPasswordCommand(t *testing.T) {
	a, admin := newOrgApp(t)
	reset := func(email string) (code int, stdout, stderr string) {
		var out, errs bytes.Buffer
		env := map[string]string{config.DatabaseURLVar: a.db.RuntimeURL}
		code = run(context.Background(), []string{"reset-password", email}, func(name string) string { return env[name] }, &out, &errs)
		return code, out.String(), errs.String()
	}

	if code, out, errs := reset("nobody@example.com"); code != exitFailure || out != "" || !strings.Contains(errs, "no account has this address") {
		t.Errorf("unknown address: %d %q %q", code, out, errs)
	}

	// The only admin has lost the password, and nobody else could let them in.
	code, out, errs := reset(strings.ToUpper(adminEmail))
	found := regexp.MustCompile(`^Temporary password: (\S{26})\n`).FindStringSubmatch(out)
	if code != 0 || found == nil {
		t.Fatalf("reset = %d %q %q", code, out, errs)
	}
	password := found[1]
	if strings.Contains(errs, password) {
		t.Error("the log contains the password")
	}
	admin.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	a.anonymous().do("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}).want(401, "invalid_credentials")
	c := a.signIn(adminEmail, password)
	c.do("GET", "/api/v1/members", nil).want(403, "password_change_required")
	c.adopt(c.do("PUT", "/api/v1/account/password", map[string]any{"currentPassword": password, "newPassword": "canary-next-password"}).want(200, ""))
	if got := c.events("?action=user.password_reset"); len(got) != 1 {
		t.Errorf("events = %q", got)
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from audit_events where action = 'session.revoked' and details->>'reason' = 'password_reset'`); got != "1" {
		t.Errorf("%s revocations are recorded", got)
	}
	if got := a.db.QueryAdmin(t, `select count(*)::text from audit_events where audit_events::text like '%'||$1||'%'`, password); got != "0" {
		t.Error("the audit log contains the password")
	}

	// A person without an organisation can be helped as well.
	a.db.ExecAdmin(t, `update memberships set disabled_at = now()`)
	if code, out, errs := reset(adminEmail); code != 0 {
		t.Errorf("reset without an organisation = %d %q %q", code, out, errs)
	}
}
