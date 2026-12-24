package main

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

// callers are the columns of the matrix. Every caller except the last two belongs to the organisation
// "first". The operator is a viewer there, so that the flag and the role are told apart.
var callers = []string{
	"anonymous", "viewer", "analyst", "approver", "admin", "operator",
	"viewer key", "analyst key", "approver key", "admin key",
	"other admin", "other admin key",
}

// expectation is one row of the matrix.
type expectation struct {
	// body returns a request body that the handler accepts, or that has no lasting effect.
	body func(n int) any
	// want has the status for each caller. The last two act on ids of an organisation that is not theirs.
	want [12]int
}

var oldVersion = map[string]any{"version": 1}

func fixed(v any) func(int) any { return func(int) any { return v } }

// matrix is written by hand, not derived from the permission table, so that it catches mistakes in the
// table too. A route without an entry fails the test.
var matrix = map[string]expectation{
	//                                     anon  view  anal  appr  admin oper  Kview Kanal Kappr Kadm  other Kother
	"GET /healthz":             {nil, [12]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"GET /readyz":              {nil, [12]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"GET /api/v1/meta":         {nil, [12]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"GET /api/v1/setup/status": {nil, [12]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"POST /api/v1/setup":       {fixed(setupBody()), [12]int{409, 409, 409, 409, 409, 409, 409, 409, 409, 409, 409, 409}},
	"POST /api/v1/session":     {fixed(map[string]any{}), [12]int{422, 422, 422, 422, 422, 422, 422, 422, 422, 422, 422, 422}},
	"GET /api/v1/session":      {nil, [12]int{401, 200, 200, 200, 200, 200, 403, 403, 403, 403, 200, 403}},
	"DELETE /api/v1/session":   {nil, [12]int{401, 204, 204, 204, 204, 204, 403, 403, 403, 403, 204, 403}},
	"PUT /api/v1/session/organization": {
		func(int) any { return map[string]any{"organizationId": matrixOrg} },
		[12]int{401, 200, 200, 200, 200, 200, 403, 403, 403, 403, 404, 403},
	},
	"PUT /api/v1/account/password": {fixed(map[string]any{}), [12]int{401, 422, 422, 422, 422, 422, 403, 403, 403, 403, 422, 403}},
	"GET /api/v1/members":          {nil, [12]int{401, 403, 403, 403, 200, 403, 403, 403, 403, 200, 200, 200}},
	"POST /api/v1/members": {func(n int) any {
		return map[string]any{"email": fmt.Sprintf("n%d@example.com", n), "role": "viewer", "displayName": "N", "temporaryPassword": "canary-temporary-password"}
	}, [12]int{401, 403, 403, 403, 201, 403, 403, 403, 403, 403, 201, 403}},
	"PATCH /api/v1/members/{userId}":  {fixed(map[string]any{"role": "viewer"}), [12]int{401, 403, 403, 403, 200, 403, 403, 403, 403, 403, 404, 403}},
	"GET /api/v1/api-keys":            {nil, [12]int{401, 403, 403, 403, 200, 403, 403, 403, 403, 200, 200, 200}},
	"POST /api/v1/api-keys":           {fixed(map[string]any{"name": "k", "role": "viewer"}), [12]int{401, 403, 403, 403, 201, 403, 403, 403, 403, 403, 201, 403}},
	"DELETE /api/v1/api-keys/{keyId}": {nil, [12]int{401, 403, 403, 403, 204, 403, 403, 403, 403, 403, 404, 403}},
	"GET /api/v1/audit-events":        {nil, [12]int{401, 403, 403, 403, 200, 403, 403, 403, 403, 200, 200, 200}},
	"GET /api/v1/ledger/entries":      {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	// Every ledger has an entry 2, but the other organisation gets its own. See TestLedgersAreSeparate.
	"GET /api/v1/ledger/entries/{seq}": {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"GET /api/v1/ledger/keys":          {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	// Not the fingerprint of a current key, so whoever is admitted learns that and changes nothing.
	"POST /api/v1/ledger/keys": {
		fixed(map[string]any{"currentFingerprint": strings.Repeat("0", 64)}),
		[12]int{401, 403, 403, 403, 409, 403, 403, 403, 403, 403, 409, 403},
	},
	// A minute passes between two callers, so each gets a new one.
	"POST /api/v1/ledger/checkpoints":               {nil, [12]int{401, 201, 201, 201, 201, 201, 201, 201, 201, 201, 201, 201}},
	"GET /api/v1/ledger/checkpoints/{checkpointId}": {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 404, 404}},
	"GET /api/v1/policy":                            {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"PUT /api/v1/policy":                            {fixed(map[string]any{}), [12]int{401, 403, 403, 403, 422, 403, 403, 403, 403, 403, 422, 403}},
	"GET /api/v1/packs":                             {nil, [12]int{401, 403, 403, 200, 200, 403, 403, 403, 200, 200, 200, 200}},
	"POST /api/v1/packs": {
		fixed(map[string]any{"from": "2026-01-01T00:00:00Z", "to": "2027-01-01T00:00:00Z"}),
		[12]int{401, 403, 403, 201, 201, 403, 403, 403, 201, 201, 201, 201},
	},
	"GET /api/v1/packs/{packId}/download": {nil, [12]int{401, 403, 403, 200, 200, 403, 403, 403, 200, 200, 404, 404}},
	"GET /api/v1/domains":                 {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"POST /api/v1/domains": {func(n int) any {
		return map[string]any{"name": fmt.Sprintf("n%d.example", n)}
	}, [12]int{401, 403, 201, 201, 201, 403, 403, 201, 201, 201, 201, 201}},
	"GET /api/v1/domains/{domainId}": {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 404, 404}},
	// Of a domain that no other row needs.
	"DELETE /api/v1/domains/{domainId}": {nil, [12]int{401, 403, 403, 403, 204, 403, 403, 403, 403, 403, 404, 403}},
	// The first who may starts a run. The others are told that it is under way.
	"POST /api/v1/domains/{domainId}/checks":   {nil, [12]int{401, 403, 202, 409, 409, 403, 403, 409, 409, 409, 404, 404}},
	"GET /api/v1/domains/{domainId}/hostnames": {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 404, 404}},
	"POST /api/v1/domains/{domainId}/hostnames": {func(n int) any {
		return map[string]any{"name": fmt.Sprintf("n%d.target.example", n)}
	}, [12]int{401, 403, 201, 201, 201, 403, 403, 201, 201, 201, 404, 404}},
	// The first who may removes it.
	"DELETE /api/v1/domains/{domainId}/hostnames/{hostnameId}": {nil, [12]int{401, 403, 204, 404, 404, 403, 403, 404, 404, 404, 404, 404}},
	"GET /api/v1/runs/{runId}":                                 {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 404, 404}},
	"GET /api/v1/observations/{observationId}/envelope":        {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 404, 404}},
	"GET /api/v1/cases":                                        {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"GET /api/v1/cases/counts":                                 {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"GET /api/v1/cases/{caseId}":                               {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 404, 404}},
	"GET /api/v1/cases/{caseId}/findings":                      {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 404, 404}},
	"GET /api/v1/cases/{caseId}/runs":                          {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 404, 404}},
	"GET /api/v1/cases/{caseId}/timeline":                      {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 404, 404}},
	// Whoever may gets as far as the version, which is an old one.
	"POST /api/v1/cases/{caseId}/work":             {fixed(oldVersion), [12]int{401, 403, 409, 409, 409, 403, 403, 409, 409, 409, 404, 404}},
	"POST /api/v1/cases/{caseId}/work-withdrawals": {fixed(oldVersion), [12]int{401, 403, 409, 409, 409, 403, 403, 409, 409, 409, 404, 404}},
	"POST /api/v1/cases/{caseId}/fix-claims":       {fixed(oldVersion), [12]int{401, 403, 409, 409, 409, 403, 403, 409, 409, 409, 404, 404}},
	"POST /api/v1/cases/{caseId}/reproductions":    {fixed(oldVersion), [12]int{401, 403, 409, 409, 409, 403, 403, 409, 409, 409, 404, 404}},
	// The other organisation does not have the domain.
	"POST /api/v1/findings": {func(n int) any { return portFinding("www.target.example", 1000+n) },
		[12]int{401, 403, 201, 201, 201, 403, 403, 201, 201, 201, 422, 422}},
	"POST /api/v1/findings/preview": {fixed(portFinding("www.target.example", 5432)), [12]int{401, 403, 200, 200, 200, 403, 403, 200, 200, 200, 200, 200}},
	// Not the content type of a file.
	"POST /api/v1/findings/nuclei": {fixed(map[string]any{}), [12]int{401, 403, 415, 415, 415, 403, 403, 415, 415, 415, 415, 415}},
	// They belong to the installation, so the other organisation sees the same ones.
	"GET /api/v1/vantages": {nil, [12]int{401, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	"POST /api/v1/vantage-enrolment-tokens": {func(n int) any {
		return map[string]any{"name": fmt.Sprintf("vp-%d", n)}
	}, [12]int{401, 403, 403, 403, 403, 201, 403, 403, 403, 403, 403, 403}},
	"DELETE /api/v1/vantages/{vantageId}": {nil, [12]int{401, 403, 403, 403, 403, 204, 403, 403, 403, 403, 403, 403}},
	// Whoever has no token learns nothing, and whoever has no credential of a vantage point is nobody here.
	"POST /vantage/v1/enrolment-challenges": {fixed(map[string]any{"token": "qtv_x"}), [12]int{403, 403, 403, 403, 403, 403, 403, 403, 403, 403, 403, 403}},
	"POST /vantage/v1/enrolments": {fixed(map[string]any{
		"token": "qtv_x", "publicKey": strings.Repeat("A", 43) + "=", "signature": strings.Repeat("A", 86) + "==",
	}), [12]int{403, 403, 403, 403, 403, 403, 403, 403, 403, 403, 403, 403}},
	"POST /vantage/v1/leases":        {fixed(map[string]any{}), [12]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	"POST /vantage/v1/lease-returns": {fixed(map[string]any{}), [12]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	"POST /vantage/v1/observations":  {fixed(map[string]any{}), [12]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	"GET /api/v1/organizations":      {nil, [12]int{401, 403, 403, 403, 403, 200, 403, 403, 403, 403, 403, 403}},
	"POST /api/v1/organizations": {func(n int) any {
		return map[string]any{"name": "N", "slug": fmt.Sprintf("n%d", n)}
	}, [12]int{401, 403, 403, 403, 403, 201, 403, 403, 403, 403, 403, 403}},
}

// variants are further rows for routes whose body decides what is needed.
var variants = map[string]expectation{
	// Adding an existing account needs an admin who is also an operator. No column is both; see
	// TestAddingAnExistingAccount.
	"POST /api/v1/members": {fixed(map[string]any{"email": "nobody@example.com", "role": "viewer"}), [12]int{401, 403, 403, 403, 403, 403, 403, 403, 403, 403, 403, 403}},
}

// matrixOrg is the organisation "first" of the running matrix test.
var matrixOrg string

func TestAuthorizationMatrix(t *testing.T) {
	a, setupAdmin := newOrgApp(t)
	const password = "canary-member-password"
	matrixOrg = setupAdmin.do("GET", "/api/v1/session", nil).str("activeOrganization.id")
	emails := map[string]string{"admin": "a@first.example", "other admin": "a@other.example"}
	keys := map[string]string{}
	targetUser := setupAdmin.addMember("target@first.example", auth.Viewer, password)
	targetKey, _ := setupAdmin.addKey("target key", auth.Viewer)
	targetCheckpoint := setupAdmin.do("POST", "/api/v1/ledger/checkpoints", nil).want(201, "").str("id")
	targetPack := setupAdmin.do("POST", "/api/v1/packs", map[string]any{"from": "2026-01-01T00:00:00Z", "to": "2027-01-01T00:00:00Z"}).want(201, "").str("id")
	ledgerKey := setupAdmin.do("GET", "/api/v1/ledger/keys", nil).want(200, "").items()[0]["fingerprint"].(string)
	targetDomain := setupAdmin.addDomain("target.example")
	removedDomain := setupAdmin.addDomain("removed.example")
	targetHostname := setupAdmin.do("POST", "/api/v1/domains/"+targetDomain+"/hostnames", map[string]any{"name": "www.target.example"}).want(201, "").str("id")
	targetCase := setupAdmin.addFinding(portFinding("db.target.example", 5432)).str("case.id")
	vantage := a.fake.Enrol("core", evidence.BuiltIn)
	targetRun := setupAdmin.do("POST", "/api/v1/domains/"+targetDomain+"/checks", nil).want(202, "").str("runningCheck.runId")
	targetVantage := a.fake.Enrol("vp-target", evidence.Operator).ID.String()
	a.clk.Advance(checks.StartDelay)
	targetObservation := vantage.Work(recipes.ReasonValuePublished).ID.String()
	for _, role := range auth.Roles() {
		email := string(role) + "@first.example"
		if role != auth.Admin {
			emails[string(role)] = email
		} else {
			email = emails["admin"]
		}
		setupAdmin.addMember(email, role, password)
		_, keys[string(role)+" key"] = setupAdmin.addKey(string(role), role)
	}
	setupAdmin.addMember("o@first.example", auth.Viewer, password)
	emails["operator"] = "o@first.example"
	a.db.ExecAdmin(t, `update users set is_operator = true where email = 'o@first.example'`)
	setupAdmin.switchTo(setupAdmin.addOrganization("other"))
	setupAdmin.addMember(emails["other admin"], auth.Admin, password)
	_, keys["other admin key"] = setupAdmin.addKey("other", auth.Admin)

	call := func(caller string) *client {
		if caller == "anonymous" {
			return a.anonymous()
		}
		if secret, ok := keys[caller]; ok {
			return a.withKey(secret)
		}
		return a.signIn(emails[caller], password)
	}

	covered := map[string]bool{}
	n := 0
	for _, route := range a.routes.List() {
		row, ok := matrix[route.Pattern]
		if !ok {
			t.Errorf("route %s (%s) has no row in the authorisation matrix", route.Pattern, route.Access)
			continue
		}
		covered[route.Pattern] = true
		method, path, _ := strings.Cut(route.Pattern, " ")
		if route.Pattern == "DELETE /api/v1/domains/{domainId}" {
			path = "/api/v1/domains/" + removedDomain
		}
		path = strings.NewReplacer("{domainId}", targetDomain, "{hostnameId}", targetHostname, "{runId}", targetRun, "{observationId}", targetObservation,
			"{userId}", targetUser, "{keyId}", targetKey, "{seq}", "2", "{checkpointId}", targetCheckpoint, "{vantageId}", targetVantage, "{packId}", targetPack, "{caseId}", targetCase).Replace(path)
		if strings.Contains(path, "{") {
			t.Errorf("route %s has a parameter that this test does not fill", route.Pattern)
		}
		check := func(row expectation, i int, caller string) {
			n++
			a.clk.Advance(time.Minute) // Refills the sign-in budget of the account.
			var body any
			if row.body != nil {
				body = row.body(n)
			}
			r := call(caller).do(method, path, body)
			if r.status != row.want[i] {
				t.Errorf("%s as %s = %d, want %d: %s", route.Pattern, caller, r.status, row.want[i], r.raw)
			}
			if strings.HasPrefix(caller, "other") && r.status < 300 {
				for _, foreign := range []string{"first.example", targetUser, targetKey, matrixOrg, targetCheckpoint, targetPack, ledgerKey, targetDomain, targetRun, "target.example", targetCase} {
					if strings.Contains(string(r.raw), foreign) {
						t.Errorf("%s as %s reveals %q of another organisation: %s", route.Pattern, caller, foreign, r.raw)
					}
				}
			}
		}
		for i, caller := range callers {
			check(row, i, caller)
			if variant, ok := variants[route.Pattern]; ok {
				check(variant, i, caller)
			}
		}
	}
	for pattern := range matrix {
		if !covered[pattern] {
			t.Errorf("the matrix has a row for %s, which is not a route", pattern)
		}
	}
	// The foreign admin's attempts have changed nothing.
	if got := a.db.QueryAdmin(t, `select role || ' ' || (disabled_at is null) from memberships where user_id = $1`, targetUser); got != "viewer true" {
		t.Errorf("target member = %s", got)
	}
}

// The router must have no route that the guard does not know of.
func TestEveryRouteDeclaresItsAccess(t *testing.T) {
	routes := routesWithoutDatabase()
	var declared []string
	for _, r := range routes.List() {
		declared = append(declared, r.Pattern)
	}
	if got := routes.Router().Patterns(); !slices.Equal(got, declared) {
		t.Errorf("router has %q, declared are %q", got, declared)
	}
}

var update = flag.Bool("update", false, "rewrite generated documents")

const permissionsDocument = "../../docs/security/permissions.md"

// TestPermissionsDocumentIsCurrent compares docs/security/permissions.md with the code. To rewrite it:
//
//	go test ./cmd/quittance -run TestPermissionsDocumentIsCurrent -update
func TestPermissionsDocumentIsCurrent(t *testing.T) {
	want := renderPermissions()
	if *update {
		if err := os.WriteFile(permissionsDocument, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(permissionsDocument)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s is stale; run this test with -update", permissionsDocument)
	}
}

func renderPermissions() string {
	var b strings.Builder
	b.WriteString(`# Permissions

Generated from ` + "`internal/auth/permissions.go`" + ` and the route table. Do not edit. To rewrite it, run
` + "`go test ./cmd/quittance -run TestPermissionsDocumentIsCurrent -update`" + `.

- A role applies to one organisation. A person can have different roles in different organisations.
- The operator flag belongs to a person, whatever their role, and concerns the installation. It gives no
  access to the data of an organisation.
- A permission marked "session only" needs a signed-in person. An API key never holds it, whatever its role.
- Until a person has replaced a temporary password they hold no permission.

## Who holds what

| Permission | Allows | admin | approver | analyst | viewer | operator | Session only |
|---|---|---|---|---|---|---|---|
`)
	mark := func(yes bool) string {
		if yes {
			return "yes"
		}
		return "-"
	}
	for _, g := range auth.Grants() {
		fmt.Fprintf(&b, "| `%s` | %s |", g.Permission, g.Description)
		for _, role := range auth.Roles() {
			fmt.Fprintf(&b, " %s |", mark(slices.Contains(g.Roles, role)))
		}
		fmt.Fprintf(&b, " %s | %s |\n", mark(g.Operator), mark(g.SessionOnly))
	}
	b.WriteString("\n## What each route needs\n\n| Route | Access |\n|---|---|\n")
	for _, r := range routesWithoutDatabase().List() {
		access := r.Access.String()
		if slices.ContainsFunc(auth.Grants(), func(g auth.Grant) bool { return string(g.Permission) == access }) {
			access = "`" + access + "`"
		}
		fmt.Fprintf(&b, "| `%s` | %s |\n", r.Pattern, access)
	}
	return b.String()
}
