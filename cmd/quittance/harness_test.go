package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/packs"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
	"github.com/Mohith-c7/quittance/internal/testutil/ledgertest"
)

const (
	setupToken    = "canary-setup-token-0123456789abcdefgh"
	adminEmail    = "admin@example.com"
	adminPassword = "canary-admin-password"
)

// app is the complete API with a clock that the test controls and cheap password hashes.
type app struct {
	t   *testing.T
	db  *testutil.DB
	clk *clock.Fake
	// fake makes vantage points that work for this server.
	fake   *fakevantage.Installation
	work   work
	doc    *openapi3.T
	routes *auth.Routes
	master *secrets.MasterKey
	// observations has those of the organisations whose ledger a test has stored.
	observations ledgertest.Observations
	url          string
	logs         *syncBuffer
	nextIP       int
	// answers has every response so far, headers included.
	answers syncBuffer
}

// eitherStore has the observations of the server, and those that belong to ledgers which a test has stored.
type eitherStore struct{ server, added packs.Observations }

func (e eitherStore) Envelopes(ctx context.Context, tx store.Tx, orgID uuid.UUID, digests []evidence.Digest) (map[evidence.Digest][]byte, error) {
	found, err := e.server.Envelopes(ctx, tx, orgID, digests)
	if err != nil {
		return nil, err
	}
	added, err := e.added.Envelopes(ctx, tx, orgID, digests)
	maps.Copy(found, added)
	return found, err
}

func (a *app) recordAnswer(r *response) {
	fmt.Fprintf(&a.answers, "%s %d %q\n%s\n", r.what, r.status, r.header, r.raw)
}

func newApp(t *testing.T) *app { return newAppIn(t, config.Production) }

func newAppIn(t *testing.T, environment config.Environment) *app {
	t.Helper()
	a := &app{
		t: t, db: testutil.NewDB(t), clk: clock.NewFake(time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)),
		doc: loadContract(t), logs: &syncBuffer{}, observations: ledgertest.Observations{},
	}
	cfg := config.Server{
		Common: config.Common{Environment: environment},
		Access: config.Access{
			SessionIdleTimeout: 30 * time.Minute, SessionAbsoluteTimeout: 12 * time.Hour,
			// The tests are the proxy, which lets them choose the client address.
			TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		},
	}
	logger := slog.New(slog.NewJSONHandler(a.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	if err != nil {
		t.Fatal(err)
	}
	ledgers := ledger.New(a.clk, master, logger)
	if a.work, err = newWork(a.db.Store, a.clk, ledgers, master, logger); err != nil {
		t.Fatal(err)
	}
	a.master = master
	a.fake = &fakevantage.Installation{T: t, DB: a.db, Clock: a.clk, Ledger: ledgers, Checks: a.work.checks, Logs: &fakevantage.Buffer{}}
	a.routes = newRoutes(services{
		store: a.db.Store, clock: a.clk, logger: logger, cfg: cfg,
		hasher:     auth.NewHasher(auth.HashParams{MemoryKiB: 64, Iterations: 1, Parallelism: 1}),
		ledger:     ledgers,
		work:       a.work,
		setupToken: setupToken, observations: eitherStore{a.work.checks, a.observations},
		ready: []httpx.ReadinessCheck{
			{Name: "database", Check: a.db.Store.Ping},
			{Name: "migrations", Check: a.db.Store.CheckMigrations},
			{Name: "role", Check: a.db.Store.CheckRuntimeRole},
		},
	})
	srv := httptest.NewServer(newHandler(cfg, logger, a.clk, a.routes.Router()))
	t.Cleanup(srv.Close)
	a.url = srv.URL
	return a
}

// newOrgApp is newApp after the setup, which creates the organisation "first" and its admin, the operator.
func newOrgApp(t *testing.T) (*app, *client) {
	t.Helper()
	a := newApp(t)
	a.anonymous().do("POST", "/api/v1/setup", setupBody()).want(201, "")
	return a, a.signIn(adminEmail, adminPassword)
}

func setupBody() map[string]any {
	return map[string]any{
		"setupToken": setupToken, "organizationName": "First", "organizationSlug": "first",
		"email": adminEmail, "displayName": "Ada Admin", "password": adminPassword,
	}
}

// client is one caller. The zero credentials make it anonymous.
type client struct {
	a      *app
	ip     string
	cookie *http.Cookie
	csrf   string
	bearer string
	header http.Header // Additional or overriding headers.
}

// anonymous returns a caller at an address that no other caller has.
func (a *app) anonymous() *client {
	a.nextIP++
	return &client{a: a, ip: fmt.Sprintf("198.51.%d.%d", 100+a.nextIP/250, 1+a.nextIP%250), header: http.Header{}}
}

func (a *app) signIn(email, password string) *client {
	a.t.Helper()
	c := a.anonymous()
	c.adopt(c.do("POST", "/api/v1/session", map[string]any{"email": email, "password": password}).want(200, ""))
	return c
}

func (a *app) withKey(secret string) *client {
	c := a.anonymous()
	c.bearer = secret
	return c
}

// adopt continues with the session that a response has started.
func (c *client) adopt(r *response) {
	c.a.t.Helper()
	cookies := (&http.Response{Header: r.header}).Cookies()
	if len(cookies) != 1 {
		c.a.t.Fatalf("Set-Cookie = %q", r.header.Values("Set-Cookie"))
	}
	c.cookie, c.csrf = cookies[0], r.str("csrfToken")
}

// with returns a copy that sends another header; an empty value removes it.
func (c *client) with(name, value string) *client {
	other := *c
	other.header = c.header.Clone()
	other.header.Set(name, value)
	return &other
}

type response struct {
	t      *testing.T
	what   string
	status int
	header http.Header
	raw    []byte
	json   map[string]any
}

// do sends a request as a browser on the same origin or a program would, and checks the response against
// the contract, so every use of it in any test is a contract test as well.
func (c *client) do(method, target string, body any) *response {
	t := c.a.t
	t.Helper()
	var encoded []byte
	if body != nil {
		var err error
		if raw, ok := body.(string); ok {
			encoded = []byte(raw)
		} else if encoded, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, c.a.url+target, bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-For", c.ip)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	if c.cookie != nil {
		req.AddCookie(&http.Cookie{Name: c.cookie.Name, Value: c.cookie.Value})
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Origin", c.a.url)
		if method != http.MethodGet {
			req.Header.Set("X-CSRF-Token", c.csrf)
		}
	}
	for name := range c.header {
		if v := c.header.Get(name); v == "" {
			req.Header.Del(name)
		} else {
			req.Header.Set(name, v)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	r := &response{t: t, what: method + " " + target, status: res.StatusCode, header: res.Header}
	if r.raw, err = io.ReadAll(res.Body); err != nil {
		t.Fatal(err)
	}
	if len(r.raw) > 0 {
		if err := json.Unmarshal(r.raw, &r.json); err != nil {
			t.Errorf("%s: body %q: %v", r.what, r.raw, err)
		}
	}
	c.a.checkContract(method, target, req.Header.Get("Content-Type"), encoded, r)
	c.a.recordAnswer(r)
	return r
}

// operation finds the documented operation for a request.
func (a *app) operation(method, target string) (string, *openapi3.Operation) {
	path, _, _ := strings.Cut(target, "?")
	if item := a.doc.Paths.Value(path); item != nil { // As the router does: /cases/counts is not /cases/{caseId}.
		if op := item.GetOperation(method); op != nil {
			return path, op
		}
	}
	want := strings.Split(path, "/")
	for template, item := range a.doc.Paths.Map() {
		parts := strings.Split(template, "/")
		if slices.EqualFunc(parts, want, func(part, segment string) bool { return part == segment || strings.HasPrefix(part, "{") }) {
			if op := item.GetOperation(method); op != nil {
				return template, op
			}
		}
	}
	return "", nil
}

func (a *app) checkContract(method, target, contentType string, body []byte, r *response) {
	a.t.Helper()
	template, op := a.operation(method, target)
	if op == nil {
		return // Not a documented operation: the router answers, and TestResponsesMatchTheContract covers it.
	}
	if err := validateResponse(a.doc, method, template, r.status, r.header, r.raw); err != nil {
		a.t.Errorf("%s: response %d does not match the contract: %v\nbody: %s", r.what, r.status, err, r.raw)
	}
	if r.status >= 400 || op.RequestBody == nil {
		return
	}
	// A body that the server accepts must be one that the contract allows.
	req, err := http.NewRequest(method, target, bytes.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	if err := openapi3filter.ValidateRequestBody(context.Background(), &openapi3filter.RequestValidationInput{
		Request: req, Route: &routers.Route{Spec: a.doc, Path: template, PathItem: a.doc.Paths.Value(template), Method: method, Operation: op},
	}, op.RequestBody.Value); err != nil {
		a.t.Errorf("%s: the server accepted a request that the contract forbids: %v", r.what, err)
	}
}

// want checks the status and, for an error, the code.
func (r *response) want(status int, code string) *response {
	r.t.Helper()
	got, _ := r.json["code"].(string)
	if r.status != status || got != code {
		r.t.Fatalf("%s = %d %s, want %d %q", r.what, r.status, r.raw, status, code)
	}
	return r
}

// at returns a member of the body by its path, such as "user.email".
func (r *response) at(path string) any {
	r.t.Helper()
	var v any = r.json
	for name := range strings.SplitSeq(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			r.t.Fatalf("%s: no %s in %s", r.what, path, r.raw)
		}
		v = m[name]
	}
	return v
}

func (r *response) str(path string) string {
	r.t.Helper()
	s, ok := r.at(path).(string)
	if !ok {
		r.t.Fatalf("%s: %s is not a string in %s", r.what, path, r.raw)
	}
	return s
}

// fields returns the names of the fields that a validation error is about.
func (r *response) fields() []string {
	var out []string
	list, _ := r.json["errors"].([]any)
	for _, e := range list {
		out = append(out, e.(map[string]any)["field"].(string))
	}
	return out
}

func (r *response) items() []map[string]any {
	r.t.Helper()
	list, ok := r.json["items"].([]any)
	if !ok {
		r.t.Fatalf("%s: no items in %s", r.what, r.raw)
	}
	out := []map[string]any{}
	for _, item := range list {
		out = append(out, item.(map[string]any))
	}
	return out
}

// addMember creates a user in the client's organisation, replaces the temporary password with password,
// and returns the user's id.
func (c *client) addMember(email string, role auth.Role, password string) string {
	c.a.t.Helper()
	id := c.do("POST", "/api/v1/members", map[string]any{
		"email": email, "role": role, "displayName": "User " + email, "temporaryPassword": "canary-temporary-password",
	}).want(201, "").str("userId")
	c.a.signIn(email, "canary-temporary-password").do("PUT", "/api/v1/account/password", map[string]any{
		"currentPassword": "canary-temporary-password", "newPassword": password,
	}).want(200, "")
	return id
}

func (c *client) addKey(name string, role auth.Role) (id, secret string) {
	c.a.t.Helper()
	r := c.do("POST", "/api/v1/api-keys", map[string]any{"name": name, "role": role}).want(201, "")
	return r.str("apiKey.id"), r.str("secret")
}

// addOrganization creates an organisation of which the operator c is admin, and returns its id.
func (c *client) addOrganization(slug string) string {
	c.a.t.Helper()
	return c.do("POST", "/api/v1/organizations", map[string]any{"name": "Org " + slug, "slug": slug}).want(201, "").str("id")
}

func (c *client) switchTo(orgID string) *client {
	c.a.t.Helper()
	c.do("PUT", "/api/v1/session/organization", map[string]any{"organizationId": orgID}).want(200, "")
	return c
}

// events returns the actions in the audit log of the client's organisation, the newest first.
func (c *client) events(query string) []string {
	c.a.t.Helper()
	var out []string
	for _, e := range c.do("GET", "/api/v1/audit-events"+query, nil).want(200, "").items() {
		out = append(out, e["action"].(string))
	}
	return out
}
