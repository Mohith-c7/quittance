package main

import (
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
)

// Added by the phase 1 security audit. Both tests fail while the finding they describe exists.
//
// Accounts are global and are identified by an email address that nobody has to prove they own. Any admin of
// any organisation can create the account for an address and choose its password, and any admin of any
// organisation can add an existing account to their organisation without the person agreeing.

const (
	auditMalloryEmail    = "mallory@evil.example"
	auditMalloryPassword = "canary-mallory-password"
)

// twoOrganisations returns the operator, who is admin of "first", the id of "first", and Mallory, who is
// admin of "evil" only and not an operator.
func twoOrganisations(t *testing.T) (a *app, operator *client, first string, mallory *client) {
	t.Helper()
	a, operator = newOrgApp(t)
	first = operator.do("GET", "/api/v1/session", nil).want(200, "").str("activeOrganization.id")
	operator.switchTo(operator.addOrganization("evil"))
	operator.addMember(auditMalloryEmail, auth.Admin, auditMalloryPassword)
	operator.switchTo(first)
	return a, operator, first, a.signIn(auditMalloryEmail, auditMalloryPassword)
}

// The admin of one organisation creates the account for the address of a person who is about to join another
// organisation. When that organisation's admin adds the address, the answer says that it has an account and
// tells the admin to add the existing one. The person behind the account is then the first admin.
func TestAuditAccountMadeInOneOrganisationDoesNotOpenAnother(t *testing.T) {
	a, operator, first, mallory := twoOrganisations(t)
	operator.addMember("lead@first.example", auth.Admin, "canary-lead-password")
	lead := a.signIn("lead@first.example", "canary-lead-password") // An admin of "first" who is not an operator.

	// Mallory creates the account and replaces the temporary password, so that nothing marks it as unused.
	const controlled = "canary-password-mallory-knows"
	mallory.addMember("alice@first.example", auth.Viewer, controlled)

	// What the admin of "first" does when Alice joins, following the server's own advice.
	lead.do("POST", "/api/v1/members", map[string]any{
		"email": "alice@first.example", "role": "admin", "displayName": "Alice", "temporaryPassword": "canary-temporary-password",
	}).want(409, "user_exists")
	added := lead.do("POST", "/api/v1/members", map[string]any{"email": "alice@first.example", "role": "admin"})
	t.Logf("adding the existing account to first: %d %s", added.status, added.raw)

	a.clk.Advance(5 * time.Minute)
	asAlice := a.signIn("alice@first.example", controlled) // Mallory, not Alice.
	switched := asAlice.do("PUT", "/api/v1/session/organization", map[string]any{"organizationId": first})
	members := asAlice.do("GET", "/api/v1/members", nil)
	if switched.status == 200 && members.status == 200 {
		t.Errorf("the admin of another organisation chose the password of an account that is now admin of first, and reads its members: %s", members.raw)
	}
}

// The admin of one organisation adds a member of another organisation without that person's agreement and
// changes their role. That ends the person's session in the organisation they work in, as often as the admin
// likes, and that organisation's audit log does not say why.
func TestAuditAdminCannotEndSessionsInAnotherOrganisation(t *testing.T) {
	a, operator, _, mallory := twoOrganisations(t)
	operator.addMember("victim@first.example", auth.Analyst, "canary-victim-password")
	victim := a.signIn("victim@first.example", "canary-victim-password")
	victim.do("GET", "/api/v1/session", nil).want(200, "")

	added := mallory.do("POST", "/api/v1/members", map[string]any{"email": "victim@first.example", "role": "viewer"})
	t.Logf("adding a member of first to evil without their agreement: %d %s", added.status, added.raw)
	if added.status == 201 {
		changed := mallory.do("PATCH", "/api/v1/members/"+added.str("userId"), map[string]any{"role": "analyst"})
		t.Logf("changing their role in evil: %d", changed.status)
	}

	if r := victim.do("GET", "/api/v1/session", nil); r.status != 200 {
		t.Errorf("the victim's session in first after the admin of evil acted = %d %s, want 200", r.status, r.raw)
		t.Logf("organisations whose audit log records this revocation: %s", a.db.QueryAdmin(t, `
			select coalesce(string_agg(o.slug, ','), 'none') from audit_events e join organizations o on o.id = e.org_id
			where e.action = 'session.revoked' and e.details->>'reason' = 'role_changed'`))
	}
}
