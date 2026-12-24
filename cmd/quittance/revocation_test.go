package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/auth"
)

// Until the gate of phase 1 a new role, and disabling a member, ended every session of the person, and the tests
// expected that. The CTO decided (ADR 0004, section 3) that only the sessions which are active in the organisation
// of the admin end: otherwise an admin of one organisation could sign people out of another as often as they like.
// These tests expect the new rule, and show that the sessions which continue gain nothing from it.

const (
	miaEmail    = "mia@example.com"
	miaPassword = "canary-mia-password"
)

// inTwoOrganisations returns the id of Mia, who is analyst of "first" and admin of "evil", next to what
// twoOrganisations returns. Mallory, the admin of "evil", acts against her.
func inTwoOrganisations(t *testing.T) (a *app, operator, mallory *client, first, evil, mia string) {
	t.Helper()
	a, operator, first, mallory = twoOrganisations(t)
	evil = mallory.do("GET", "/api/v1/session", nil).want(200, "").str("activeOrganization.id")
	mia = operator.addMember(miaEmail, auth.Analyst, miaPassword)
	operator.switchTo(evil)
	operator.do("POST", "/api/v1/members", map[string]any{"email": miaEmail, "role": "admin"}).want(201, "")
	operator.switchTo(first)
	return a, operator, mallory, first, evil, mia
}

// activeIn checks the organisation and the role that the server gives a session.
func (c *client) activeIn(orgID string, role auth.Role) {
	c.a.t.Helper()
	r := c.do("GET", "/api/v1/session", nil).want(200, "")
	if r.str("activeOrganization.id") != orgID || r.str("activeOrganization.role") != string(role) {
		c.a.t.Errorf("session = %s, want the role %s in %s", r.raw, role, orgID)
	}
}

func TestMembershipChangeEndsOnlySessionsOfThatOrganisation(t *testing.T) {
	a, operator, mallory, first, evil, mia := inTwoOrganisations(t)
	path := "/api/v1/members/" + mia
	enter := map[string]any{"organizationId": evil}
	revocations := func() string {
		return a.db.QueryAdmin(t, `
			select coalesce(string_agg(o.slug || ' ' || (e.details->>'reason'), ', ' order by e.occurred_at, e.id), '')
			from audit_events e join organizations o on o.id = e.org_id
			where e.action = 'session.revoked' and e.target_id = $1 and e.details->>'reason' <> 'password_changed'`, mia)
	}

	here := a.signIn(miaEmail, miaPassword)
	there, alsoThere := a.signIn(miaEmail, miaPassword).switchTo(evil), a.signIn(miaEmail, miaPassword).switchTo(evil)
	there.do("GET", "/api/v1/members", nil).want(200, "") // As admin of "evil".

	mallory.do("PATCH", path, map[string]any{"role": "viewer"}).want(200, "")
	there.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	alsoThere.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	here.activeIn(first, auth.Analyst)
	if got := revocations(); got != "evil role_changed" {
		t.Errorf("revocations = %q", got)
	}
	// The session that continues has only the new role in "evil", although it began before the change.
	here.switchTo(evil).activeIn(evil, auth.Viewer)
	here.do("GET", "/api/v1/members", nil).want(403, "forbidden")
	here.switchTo(first)

	// The same session outlives disabling, but there is no way into "evil" any more.
	mallory.do("PATCH", path, map[string]any{"disabled": true}).want(200, "")
	here.activeIn(first, auth.Analyst)
	here.do("PUT", "/api/v1/session/organization", enter).want(404, "organization_unavailable")
	here.activeIn(first, auth.Analyst)
	if got := len(here.do("GET", "/api/v1/session", nil).at("organizations").([]any)); got != 1 {
		t.Errorf("the session names %d organisations, want 1", got)
	}
	// Nothing ended, so there is no event, from which "evil" would learn that she is signed in elsewhere.
	if got := revocations(); got != "evil role_changed" {
		t.Errorf("revocations = %q", got)
	}

	// The admin of "first" can end this one.
	operator.do("PATCH", path, map[string]any{"disabled": true}).want(200, "")
	here.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
	if got := revocations(); got != "evil role_changed, first member_disabled" {
		t.Errorf("revocations = %q", got)
	}
}

// What concerns the person and not a membership still ends every session, wherever it is active.
func TestPasswordAndLockEndSessionsInEveryOrganisation(t *testing.T) {
	a, _, _, _, evil, mia := inTwoOrganisations(t)
	sessions := func(password string) []*client {
		return []*client{a.signIn(miaEmail, password), a.signIn(miaEmail, password).switchTo(evil)}
	}
	allEnded := func(what string, clients []*client) {
		t.Helper()
		for i, c := range clients {
			if r := c.do("GET", "/api/v1/session", nil); r.status != 401 {
				t.Errorf("%s: session %d = %d, want 401", what, i, r.status)
			}
		}
	}

	before := sessions(miaPassword)
	const next = "canary-mia-next-password"
	a.signIn(miaEmail, miaPassword).do("PUT", "/api/v1/account/password", map[string]any{
		"currentPassword": miaPassword, "newPassword": next,
	}).want(200, "")
	allEnded("password change", before)

	before = sessions(next)
	a.db.ExecAdmin(t, `update users set disabled_at = now() where id = '`+mia+`'`)
	allEnded("lock", before)
}

// inOrder runs two requests that write to sessions and both lock one membership, so that first gets that lock and
// second waits for it. Holding the row of a session that first writes to stops it after it has locked the membership.
func inOrder(t *testing.T, a *app, held *client, first, second func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	lock, err := a.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	defer func() {
		if err := lock.Rollback(context.WithoutCancel(ctx)); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Errorf("release the session: %v", err)
		}
		wg.Wait()
	}()
	if tag, err := lock.Exec(ctx, `
		select from sessions where token_hash = sha256(convert_to($1, 'UTF8')) for no key update`,
		held.cookie.Value); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("hold the session: %v, %v", tag, err)
	}
	for i, request := range []func(){first, second} {
		wg.Go(request)
		const blocked = `select count(*)::text from pg_stat_activity where datname = current_database() and wait_event_type = 'Lock'`
		for a.db.QueryAdmin(t, blocked) != fmt.Sprint(i+1) {
			if ctx.Err() != nil {
				t.Errorf("waited too long for %d blocked transactions", i+1)
				return // The checks of the caller show what comes of it.
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// An admin changes the membership while a session of the person, active elsewhere, switches into the organisation.
// Both orders are certain to be tested.
func TestSwitchDuringMembershipChange(t *testing.T) {
	disable, demote := map[string]any{"disabled": true}, map[string]any{"role": "viewer"}
	for _, tt := range []struct {
		name        string
		change      map[string]any
		switchFirst bool
	}{
		{"disabled, then switched", disable, false},
		{"demoted, then switched", demote, false},
		{"switched, then disabled", disable, true},
		{"switched, then demoted", demote, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, _, mallory, first, evil, mia := inTwoOrganisations(t)
			here, there := a.signIn(miaEmail, miaPassword), a.signIn(miaEmail, miaPassword).switchTo(evil)

			var switched, changed *response
			doSwitch := func() {
				switched = here.do("PUT", "/api/v1/session/organization", map[string]any{"organizationId": evil})
			}
			doChange := func() { changed = mallory.do("PATCH", "/api/v1/members/"+mia, tt.change) }
			// The switch writes to the session "here"; the change deletes the session "there".
			if tt.switchFirst {
				inOrder(t, a, here, doSwitch, doChange)
			} else {
				inOrder(t, a, there, doChange, doSwitch)
			}

			changed.want(200, "")
			there.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
			switch {
			case tt.switchFirst:
				// It was active in the organisation when the change came, so it ended.
				here.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
			case tt.change["disabled"] == true:
				switched.want(404, "organization_unavailable")
				here.activeIn(first, auth.Analyst)
			default:
				switched.want(200, "")
				here.activeIn(evil, auth.Viewer)
				here.do("GET", "/api/v1/members", nil).want(403, "forbidden")
			}
		})
	}
}

// A password change ends all sessions and begins a new one in the same organisation, which an admin who changes the
// membership at that moment must not overlook: it would work again as soon as the member is enabled.
func TestPasswordChangeDuringMembershipChange(t *testing.T) {
	const next = "canary-mia-next-password"
	disable, demote := map[string]any{"disabled": true}, map[string]any{"role": "viewer"}
	for _, tt := range []struct {
		name          string
		change        map[string]any
		passwordFirst bool
	}{
		{"disabled, then password", disable, false},
		{"demoted, then password", demote, false},
		{"password, then disabled", disable, true},
		{"password, then demoted", demote, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, _, mallory, first, evil, mia := inTwoOrganisations(t)
			here, there := a.signIn(miaEmail, miaPassword), a.signIn(miaEmail, miaPassword).switchTo(evil)
			path := "/api/v1/members/" + mia

			var replaced, changed *response
			doPassword := func() {
				replaced = there.do("PUT", "/api/v1/account/password", map[string]any{
					"currentPassword": miaPassword, "newPassword": next,
				})
			}
			doChange := func() { changed = mallory.do("PATCH", path, tt.change) }
			// The password change deletes both sessions; the change of the membership only "there".
			if tt.passwordFirst {
				inOrder(t, a, here, doPassword, doChange)
			} else {
				inOrder(t, a, there, doChange, doPassword)
			}

			changed.want(200, "")
			if !tt.passwordFirst && tt.change["disabled"] == true {
				// The request came with a session that had ended, so nothing has happened.
				replaced.want(401, "unauthenticated")
				here.activeIn(first, auth.Analyst)
				a.signIn(miaEmail, miaPassword)
				return
			}
			here.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
			if !tt.passwordFirst {
				replaced.want(200, "")
				there.adopt(replaced)
				there.activeIn(evil, auth.Viewer)
				return
			}
			// The answer describes the new session, unless that has ended before the answer was written.
			if replaced.status == 200 {
				there.adopt(replaced)
			} else {
				replaced.want(401, "unauthenticated")
			}
			if n := a.db.QueryAdmin(t, `select count(*)::text from sessions where user_id = $1`, mia); n != "0" {
				t.Errorf("%s sessions remain, want none", n)
			}
			mallory.do("PATCH", path, map[string]any{"disabled": false}).want(200, "")
			there.do("GET", "/api/v1/session", nil).want(401, "unauthenticated")
			a.signIn(miaEmail, next)
		})
	}
}
