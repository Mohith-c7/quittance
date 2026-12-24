package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

// byName returns the vantage points in the answer, and checks that no name occurs twice.
func byName(r *response) map[string]map[string]any {
	r.t.Helper()
	out := map[string]map[string]any{}
	for _, item := range r.items() {
		name := item["name"].(string)
		if out[name] != nil {
			r.t.Errorf("%s is in the list twice", name)
		}
		out[name] = item
	}
	return out
}

func TestVantagePointsForMembers(t *testing.T) {
	a, admin := newOrgApp(t)
	core, far, wrong := a.fake.Enrol("core", evidence.BuiltIn), a.fake.Enrol("vp-far", evidence.Operator), a.fake.Enrol("vp-clock", evidence.Operator)
	silent := a.fake.Enrol("vp-silent", evidence.Operator)
	admin.addMember("viewer@first.example", auth.Viewer, "canary-viewer-password")
	viewer := a.signIn("viewer@first.example", "canary-viewer-password")
	list := func() *response { t.Helper(); return viewer.do("GET", "/api/v1/vantages", nil).want(200, "") }

	r := list()
	if got := r.at("quorum"); !reflect.DeepEqual(got, map[string]any{"m": 2.0, "n": 3.0, "available": 0.0}) {
		t.Errorf("quorum = %v", got)
	}
	never := byName(r)["vp-far"]
	if never["state"] != "not_reporting" || never["lastReportAt"] != nil || never["agentVersion"] != nil ||
		!reflect.DeepEqual(never["addressFamilies"], []any{}) || !reflect.DeepEqual(never["clock"], map[string]any{"state": "unknown"}) {
		t.Errorf("before the first report: %v", never)
	}

	// A domain of each of two organisations is checked. Members see only the numbers of their own.
	id := admin.addDomain("example.com")
	silent.Lease()
	a.clk.Advance(time.Minute)
	core.Lease() // Those that report get the jobs.
	far.Lease()
	admin.do("POST", "/api/v1/domains/"+id+"/checks", nil).want(202, "")
	other := a.signIn(adminEmail, adminPassword)
	other.switchTo(other.addOrganization("other"))
	otherDomain := other.addDomain("example.net")
	other.do("POST", "/api/v1/domains/"+otherDomain+"/checks", nil).want(202, "")
	a.clk.Advance(checks.StartDelay)
	core.Work(recipes.ReasonValuePublished)
	core.Work(recipes.ReasonResolverFailure)
	far.Work(recipes.ReasonResolverFailure)
	far.Lease()
	wrong.ClockOffset = -3 * time.Second
	if _, err := a.work.checks.Lease(a.fake.Context(), wrong.ID, wrong.Report()); err == nil {
		t.Error("a vantage point with a wrong clock gets work")
	}
	a.clk.Advance(5 * time.Second) // The last report of vp-silent is 70 seconds old now.

	r = list()
	if got := r.at("quorum.available"); got != 2.0 {
		t.Errorf("available = %v", got)
	}
	items := byName(r)
	var names []string
	for _, item := range r.items() {
		names = append(names, item["name"].(string))
	}
	if !slices.Equal(names, []string{"core", "vp-clock", "vp-far", "vp-silent"}) {
		t.Errorf("names = %q", names)
	}
	total := 0.0
	for _, orgList := range []*response{r, other.do("GET", "/api/v1/vantages", nil).want(200, "")} {
		for _, item := range orgList.items() {
			total += item["checks24h"].(map[string]any)["total"].(float64)
		}
	}
	if total != 3 || items["core"]["checks24h"].(map[string]any)["total"] != 1.0 {
		t.Errorf("%v checks in both organisations: %s", total, r.raw)
	}
	for name, want := range map[string][]any{
		"core":      {"built_in", "reporting", "in_bounds", 0.0},
		"vp-clock":  {"operator", "reporting", "out_of_bounds", -3000.0},
		"vp-far":    {"operator", "reporting", "in_bounds", 0.0},
		"vp-silent": {"operator", "not_reporting", "in_bounds", 0.0},
	} {
		clock := items[name]["clock"].(map[string]any)
		if got := []any{items[name]["class"], items[name]["state"], clock["state"], clock["offsetMilliseconds"]}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	a.clk.Advance(24 * time.Hour)
	viewer = a.signIn("viewer@first.example", "canary-viewer-password")
	if got := byName(list())["core"]["checks24h"]; !reflect.DeepEqual(got, map[string]any{"total": 0.0, "undecided": 0.0}) {
		t.Errorf("a day later: %v", got)
	}
}

func TestOperatorManagesVantagePoints(t *testing.T) {
	a, operator := newOrgApp(t)
	builtIn := a.fake.Enrol("core", evidence.BuiltIn)
	create := func(name string) *response {
		t.Helper()
		return operator.do("POST", "/api/v1/vantage-enrolment-tokens", map[string]any{"name": name})
	}
	made := create("vp-a").want(201, "")
	if made.str("expiresAt") != a.clk.Now().Add(time.Hour).Format(time.RFC3339) {
		t.Errorf("token = %s", made.raw)
	}
	create("vp-a").want(409, "vantage_name_taken")
	create("core").want(409, "vantage_name_taken")
	for _, name := range []string{"", "VP", "a_b", "-a", "a-", "a b", strings.Repeat("a", 64)} {
		if r := create(name).want(422, "validation_failed"); !slices.Equal(r.fields(), []string{"name"}) {
			t.Errorf("%q: fields = %q", name, r.fields())
		}
	}
	// A token is not a credential, neither here nor for the vantage API.
	a.withKey(made.str("token")).do("GET", "/api/v1/vantages", nil).want(401, "unauthenticated")
	a.withKey(made.str("token")).do("POST", "/vantage/v1/leases", map[string]any{}).want(401, "unauthenticated")

	v := a.fake.Enrol("vp-b", evidence.Operator)
	late := operator.addOrganization("late") // Its ledger begins with both.
	path := "/api/v1/vantages/" + v.ID.String()
	operator.with("X-CSRF-Token", "").do("DELETE", path, nil).want(403, "csrf_token_invalid")
	operator.do("DELETE", "/api/v1/vantages/"+builtIn.ID.String(), nil).want(409, "built_in_vantage")
	operator.do("DELETE", path, nil).want(204, "")
	operator.do("DELETE", path, nil).want(204, "")
	for _, unknown := range []string{testID, "x"} {
		operator.do("DELETE", "/api/v1/vantages/"+unknown, nil).want(404, "not_found")
	}
	if got := byName(operator.do("GET", "/api/v1/vantages", nil).want(200, ""))["vp-b"]; got["state"] != "revoked" || got["revokedAt"] != a.clk.Now().Format(time.RFC3339) {
		t.Errorf("revoked = %v", got)
	}

	// The ledger of each organisation says so.
	keyEvents := func() (out []string) {
		t.Helper()
		for _, e := range operator.do("GET", "/api/v1/ledger/entries?kind=key-event", nil).want(200, "").items() {
			out = append(out, e["event"].(string)+" "+e["actor"].(map[string]any)["type"].(string))
		}
		slices.Reverse(out)
		return out
	}
	if got := keyEvents(); !slices.Equal(got, []string{"genesis system", "vantage_enrolled system", "vantage_enrolled system", "vantage_revoked user"}) {
		t.Errorf("events = %q", got)
	}
	if got := operator.events("?action=vantage.revoked"); len(got) != 1 {
		t.Errorf("audit events = %q", got)
	}
	event := operator.do("GET", "/api/v1/audit-events?action=vantage.revoked", nil).want(200, "").items()[0]
	if !reflect.DeepEqual(event["target"], map[string]any{"type": "vantage", "id": v.ID.String()}) || event["details"].(map[string]any)["name"] != "vp-b" {
		t.Errorf("event = %v", event)
	}
	operator.switchTo(late)
	if got := keyEvents(); !slices.Equal(got, []string{"genesis user", "vantage_enrolled system", "vantage_enrolled vantage", "vantage_revoked user"}) {
		t.Errorf("events of the late organisation = %q", got)
	}
}

func TestPagesOfVantagePoints(t *testing.T) {
	a, operator := newOrgApp(t)
	want := []string{"core active"}
	a.fake.Enrol("core", evidence.BuiltIn)
	// The same name again and again, which is possible among revoked ones.
	for range 3 {
		a.fake.Enrol("vp-again", evidence.Operator).Revoke()
	}
	for i := range 4 {
		a.fake.Enrol(fmt.Sprintf("vp-%d", 3-i), evidence.Operator)
		want = append(want, fmt.Sprintf("vp-%d active", i))
	}
	want = append(want, "vp-again revoked", "vp-again revoked", "vp-again revoked")
	for _, limit := range []int{1, 3, 8, 50} {
		var got []string
		seen := map[string]bool{}
		for next := ""; ; {
			r := operator.do("GET", fmt.Sprintf("/api/v1/vantages?limit=%d%s", limit, next), nil).want(200, "")
			for _, item := range r.items() {
				state := "active"
				if item["state"] == "revoked" {
					state = "revoked"
				}
				got = append(got, item["name"].(string)+" "+state)
				seen[item["id"].(string)] = true
			}
			cursor, more := r.json["nextCursor"].(string)
			if !more {
				break
			}
			next = "&cursor=" + cursor
		}
		if !slices.Equal(got, want) || len(seen) != len(want) {
			t.Errorf("limit %d: %q", limit, got)
		}
	}
	for _, cursor := range []string{"x", "MCBh", "MiB2cC0wIDAxYTJhNWM4LTkzMjgtNzNkNS1hZTQyLWI5ZmU5MWUxYTk5Mg"} {
		operator.do("GET", "/api/v1/vantages?cursor="+cursor, nil).want(422, "validation_failed")
	}
}
