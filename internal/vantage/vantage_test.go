package vantage

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

func TestMain(m *testing.M) { testutil.Main(m) }

// env is a server with this package, over real HTTP. A stub stands for the packages above internal/checks.
type env struct {
	*fakevantage.Installation
	t        *testing.T
	svc      *Service
	server   *url.URL
	org      uuid.UUID
	operator auth.Principal
}

// anything allows every target and takes every verdict without an entry.
type anything struct{}

func (anything) AuthoriseTarget(context.Context, store.Tx, uuid.UUID, checks.Subject) error {
	return nil
}
func (anything) ConcludeRun(context.Context, store.Tx, *ledger.Writer, *checks.Conclusion) (checks.Effect, error) {
	return checks.Effect{Applied: true}, nil
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{Installation: fakevantage.New(t), t: t}
	e.Checks.SetAuthority(anything{})
	e.Checks.Handle(evidence.PurposeReproduce, anything{})
	e.svc = e.newService('m')
	e.org = e.NewOrg(func(s *policy.Settings) { s.Quotas.MinCheckSpacing = 10 })
	e.operator = auth.Principal{UserID: uuid.NewV7(), OrgID: e.org, Operator: true}
	e.DB.ExecAdmin(t, fmt.Sprintf(`insert into users (id, email, display_name, password_hash, is_operator, created_at)
		values ('%s', 'operator@example.com', 'Olga', '$argon2id$x', true, now())`, e.operator.UserID))
	srv := httptest.NewServer(e.handler())
	t.Cleanup(srv.Close)
	var err error
	if e.server, err = url.Parse(srv.URL); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) newService(masterKey byte) *Service {
	e.t.Helper()
	master, err := secrets.ParseMasterKey(testutil.MasterKey(masterKey))
	if err != nil {
		e.t.Fatal(err)
	}
	return New(Options{Store: e.DB.Store, Clock: e.Clock, Ledger: e.Ledger, Checks: e.Checks, Master: master, Logger: e.Logger()})
}

func (e *env) handler() http.Handler {
	access := auth.New(auth.Options{
		Store: e.DB.Store, Clock: e.Clock, Logger: e.Logger(),
		VantageOf: func(ctx context.Context, credential string) (uuid.UUID, bool, error) {
			id, err := e.Checks.Authenticate(ctx, credential)
			if errors.Is(err, checks.ErrUnknownVantage) {
				return id, false, nil
			}
			return id, err == nil, err
		},
	})
	rt := access.NewRoutes()
	NewAPI(e.svc, e.Clock).Register(rt)
	return httpx.Standard(rt.Router(), httpx.Options{
		Logger: e.Logger(), Clock: e.Clock, MaxBodyBytes: httpx.DefaultMaxBodyBytes,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, // The tests choose their address.
	})
}

func (e *env) token(name string) string {
	e.t.Helper()
	token, _, err := e.svc.createToken(e.Context(), e.operator, name)
	if err != nil {
		e.t.Fatal(err)
	}
	return token
}

func (e *env) stateFile() string { return filepath.Join(e.t.TempDir(), "state.json") }

// enrolRemote enrols a vantage point over HTTP as `quittance vantage` does.
func (e *env) enrolRemote(name string) Identity {
	e.t.Helper()
	e.Clock.Advance(time.Minute) // Each of them has its own budget of attempts.
	id, err := Enrol(e.Context(), e.server, e.token(name), e.stateFile(), e.Logger())
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) remote(credential string) *Remote {
	e.t.Helper()
	r, err := NewRemote(e.server, credential)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) report() checks.Report {
	return checks.Report{Clock: e.Clock.Now(), AgentVersion: "v1", Families: []string{"ipv4"}}
}

// newRun creates a run about a port and waits until its jobs can be leased.
func (e *env) newRun(target string) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.Write(e.org, func(ctx context.Context, tx store.Tx, w *ledger.Writer) (err error) {
		id, err = e.Checks.Create(ctx, tx, w, checks.Request{
			Subject: checks.Subject{Purpose: evidence.PurposeReproduce, Target: target, Params: []byte(`{"port":6379}`), CaseID: uuid.NewV7()},
			Recipe:  evidence.Recipe{ID: "tcp.port_open", Version: 1}, Attempt: 1, AnswersState: "new", AnswersSeq: w.Head().Seq,
		})
		return err
	}); err != nil {
		e.t.Fatal(err)
	}
	e.Clock.Advance(checks.StartDelay)
	return id
}

// events returns the key events about vantage points on a ledger, as "event actor".
func (e *env) events(orgID uuid.UUID) (out []string) {
	e.t.Helper()
	for _, entry := range e.Entries(orgID) {
		if k, ok := entry.Predicate.(*evidence.KeyEvent); ok && k.Key.Role == evidence.RoleVantage {
			out = append(out, string(k.Event)+" "+string(k.Actor.Type))
		}
	}
	return out
}

func (e *env) count(sql string) string { e.t.Helper(); return e.DB.QueryAdmin(e.t, sql) }

func TestEnrolment(t *testing.T) {
	e := newEnv(t)
	other := e.NewOrg(nil)
	token, path := e.token("vp-frankfurt"), e.stateFile()
	id, err := Enrol(e.Context(), e.server, token, path, e.Logger())
	if err != nil {
		t.Fatal(err)
	}
	if id.Name != "vp-frankfurt" || !strings.HasPrefix(id.Credential, "qtc_") {
		t.Errorf("identity = %s %q", id.ID, id.Name)
	}
	loaded, enrolled, err := LoadIdentity(path)
	if err != nil || !enrolled || loaded.ID != id.ID || loaded.Name != id.Name || loaded.Credential != id.Credential || !loaded.Key.Equal(id.Key) {
		t.Errorf("loaded = %v, %v", enrolled, err)
	}
	if job, err := e.remote(id.Credential).Lease(e.Context(), e.report()); job != nil || err != nil {
		t.Errorf("lease = %v, %v", job, err)
	}

	// Every ledger names the key, and the verifier accepts it.
	for _, org := range []uuid.UUID{e.org, other} {
		if got := e.events(org); !slices.Equal(got, []string{"vantage_enrolled vantage"}) {
			t.Errorf("events = %q", got)
		}
		e.Verify(org)
	}
	// Neither secret nor private key is in the database or in the log. The hashes are.
	for what, secret := range map[string]string{"token": token, "credential": id.Credential, "private key": fmt.Sprintf("%x", id.Key.Seed())} {
		for _, table := range []string{"vantages", "vantage_enrolment_tokens", "audit_events"} {
			if rows := e.count(fmt.Sprintf(`select coalesce(string_agg(x::text, ''), '') from %s x`, table)); strings.Contains(rows, secret) {
				t.Errorf("%s contains the %s", table, what)
			}
		}
		if strings.Contains(e.Logs.String(), secret) {
			t.Errorf("the log contains the %s", what)
		}
	}
	if got := e.count(`select string_agg(action || ' ' || coalesce(target_type, '-') || ' ' || (details->>'name') || ' ' || (actor_user_id is not null), ', ' order by occurred_at, id)
		from audit_events where action like 'vantage.%'`); got != "vantage.token_created - vp-frankfurt true, vantage.enrolled vantage vp-frankfurt false" {
		t.Errorf("audit events = %s", got)
	}
}

// signEnrolment makes the request that a vantage point sends in the second step.
func signEnrolment(key ed25519.PrivateKey, token string, challenge []byte) enrolmentRequest {
	return enrolmentRequest{Token: token, PublicKey: []byte(publicOf(key)), Signature: ed25519.Sign(key, enrolmentMessage(challenge, token, publicOf(key)))}
}

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func wantCode(t *testing.T, what string, err error, code string) {
	t.Helper()
	if answer, ok := errors.AsType[*answerError](err); !ok || answer.code != code {
		t.Errorf("%s: err = %v, want %s", what, err, code)
	}
}

func TestEnrolmentIsRefused(t *testing.T) {
	e := newEnv(t)
	first := e.enrolRemote("vp-first")
	revoked := e.enrolRemote("vp-revoked")
	if err := e.svc.revoke(e.Context(), e.operator, revoked.ID); err != nil {
		t.Fatal(err)
	}
	before := e.count(`select count(*)::text from vantages`)
	challengeFor := func(token string) []byte {
		t.Helper()
		var out challengeResponse
		if err := e.remote("").send(e.Context(), pathChallenges, challengeRequest{token}, &out); err != nil {
			t.Fatal(err)
		}
		return out.Challenge
	}
	key := newKey(t)
	n := 0
	for _, tt := range []struct {
		name, code string
		// request gets a new token.
		request func(token string) enrolmentRequest
	}{
		{"unknown token", codeTokenInvalid, func(token string) enrolmentRequest {
			return signEnrolment(key, tokenPrefix+auth.NewToken(), challengeFor(token))
		}},
		{"the hash of the token instead of the token", codeTokenInvalid, func(token string) enrolmentRequest {
			return signEnrolment(key, e.count(`select encode(token_hash, 'hex') from vantage_enrolment_tokens order by created_at desc, id desc limit 1`), challengeFor(token))
		}},
		{"token older than an hour", codeTokenInvalid, func(token string) enrolmentRequest {
			e.Clock.Advance(tokenLifetime - time.Minute)
			r := signEnrolment(key, token, challengeFor(token))
			e.Clock.Advance(time.Minute)
			return r
		}},
		{"no challenge", codeProofInvalid, func(token string) enrolmentRequest {
			return signEnrolment(key, token, make([]byte, challengeSize))
		}},
		{"challenge older than five minutes", codeProofInvalid, func(token string) enrolmentRequest {
			r := signEnrolment(key, token, challengeFor(token))
			e.Clock.Advance(challengeLifetime)
			return r
		}},
		{"challenge that another has replaced", codeProofInvalid, func(token string) enrolmentRequest {
			r := signEnrolment(key, token, challengeFor(token))
			challengeFor(token)
			return r
		}},
		{"challenge of another token", codeProofInvalid, func(token string) enrolmentRequest {
			challengeFor(token)
			return signEnrolment(key, token, challengeFor(e.token("vp-other")))
		}},
		{"public key of somebody else", codeProofInvalid, func(token string) enrolmentRequest {
			r := signEnrolment(key, token, challengeFor(token))
			r.PublicKey = []byte(publicOf(newKey(t)))
			return r
		}},
		{"signature over the challenge alone", codeProofInvalid, func(token string) enrolmentRequest {
			c := challengeFor(token)
			r := signEnrolment(key, token, c)
			r.Signature = ed25519.Sign(key, c)
			return r
		}},
		{"key of another vantage point", codeKeyUsed, func(token string) enrolmentRequest {
			return signEnrolment(first.Key, token, challengeFor(token))
		}},
		{"key of a revoked vantage point", codeKeyUsed, func(token string) enrolmentRequest {
			return signEnrolment(revoked.Key, token, challengeFor(token))
		}},
	} {
		n++
		e.Clock.Advance(2 * time.Minute)
		request := tt.request(e.token(fmt.Sprintf("vp-%d", n)))
		wantCode(t, tt.name, e.remote("").send(e.Context(), pathEnrolments, request, nil), tt.code)
	}
	if got := e.count(`select count(*)::text from vantages`); got != before {
		t.Errorf("%s vantage points, before %s", got, before)
	}

	// Whoever has recorded a request that succeeded cannot use it again, and a token works once.
	e.Clock.Advance(2 * time.Minute)
	token := e.token("vp-once")
	request := signEnrolment(key, token, challengeFor(token))
	if err := e.remote("").send(e.Context(), pathEnrolments, request, nil); err != nil {
		t.Fatal(err)
	}
	wantCode(t, "replay", e.remote("").send(e.Context(), pathEnrolments, request, nil), codeTokenInvalid)
	wantCode(t, "challenge for a used token", e.remote("").send(e.Context(), pathChallenges, challengeRequest{token}, nil), codeTokenInvalid)
	for _, secret := range []string{token, "qtv_"} {
		if strings.Contains(e.Logs.String(), secret) {
			t.Errorf("the log contains %q", secret)
		}
	}
}

func TestATokenEnrolsOnlyOne(t *testing.T) {
	e := newEnv(t)
	token := e.token("vp-one")
	nonce, _, err := e.svc.challenge(e.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	const n = 6
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		request := signEnrolment(newKey(t), token, nonce)
		wg.Go(func() {
			_, errs[i] = e.svc.enrol(e.Context(), token, ed25519.PublicKey(request.PublicKey), request.Signature)
		})
	}
	wg.Wait()
	enrolled := 0
	for _, err := range errs {
		if err == nil {
			enrolled++
		} else if !errors.Is(err, errToken) {
			t.Errorf("err = %v", err)
		}
	}
	if got := e.count(`select count(*)::text from vantages`); enrolled != 1 || got != "1" {
		t.Errorf("%d enrolled, %s in the table", enrolled, got)
	}
}

func TestEnrolmentIsRateLimited(t *testing.T) {
	e := newEnv(t)
	attempt := func(address, path string) *http.Response {
		t.Helper()
		req, err := http.NewRequest("POST", e.server.String()+path, strings.NewReader(`{"token":"qtv_guess"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", address)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	for i := range 10 {
		if res := attempt("192.0.2.1", pathChallenges); res.StatusCode != 403 {
			t.Fatalf("attempt %d = %d", i, res.StatusCode)
		}
	}
	for _, path := range []string{pathChallenges, pathEnrolments} {
		if res := attempt("192.0.2.1", path); res.StatusCode != 429 || res.Header.Get("Retry-After") != "6" {
			t.Errorf("%s = %d, Retry-After %q", path, res.StatusCode, res.Header.Get("Retry-After"))
		}
	}
	if res := attempt("192.0.2.2", pathChallenges); res.StatusCode != 403 {
		t.Errorf("another address = %d", res.StatusCode)
	}
}

func TestNamesAreGivenOnce(t *testing.T) {
	e := newEnv(t)
	create := func(name string) error {
		_, _, err := e.svc.createToken(e.Context(), e.operator, name)
		return err
	}
	const n = 5
	errs := make(chan error, n)
	for range n {
		go func() { errs <- create("vp-a") }()
	}
	created := 0
	for range n {
		if err := <-errs; err == nil {
			created++
		} else if !errors.Is(err, errNameTaken) {
			t.Error(err)
		}
	}
	if created != 1 {
		t.Errorf("%d tokens for one name", created)
	}
	e.Clock.Advance(tokenLifetime)
	id := e.enrolRemote("vp-a") // The first token has expired.
	if err := create("vp-a"); !errors.Is(err, errNameTaken) {
		t.Errorf("name of a vantage point: %v", err)
	}
	if err := e.svc.revoke(e.Context(), e.operator, id.ID); err != nil {
		t.Fatal(err)
	}
	if again := e.enrolRemote("vp-a"); again.ID == id.ID {
		t.Error("the new vantage point has the id of the revoked one")
	}
	// An operator who belongs to no organisation can do it too.
	if _, _, err := e.svc.createToken(e.Context(), auth.Principal{UserID: e.operator.UserID, Operator: true}, "vp-b"); err != nil {
		t.Error(err)
	}
}

// A token is good only while its operator is one. Its name is free meanwhile, and the token is not used up.
func TestTokenFollowsItsOperator(t *testing.T) {
	e := newEnv(t)
	set := func(change string) {
		e.DB.ExecAdmin(t, fmt.Sprintf(`update users set %s where id = '%s'`, change, e.operator.UserID))
	}
	second := auth.Principal{UserID: uuid.NewV7(), OrgID: e.org, Operator: true}
	e.DB.ExecAdmin(t, fmt.Sprintf(`insert into users (id, email, display_name, password_hash, is_operator, created_at)
		values ('%s', 'second@example.com', 'Otto', '$argon2id$x', true, now())`, second.UserID))
	server, key := e.remote(""), newKey(t)
	token := e.token("vp-a")
	var c challengeResponse
	if err := server.send(e.Context(), pathChallenges, challengeRequest{token}, &c); err != nil {
		t.Fatal(err)
	}
	request := signEnrolment(key, token, c.Challenge)
	// Locked out between the two requests of an enrolment.
	set("disabled_at = now()")
	wantCode(t, "enrolment", server.send(e.Context(), pathEnrolments, request, nil), codeTokenInvalid)
	wantCode(t, "challenge", server.send(e.Context(), pathChallenges, challengeRequest{token}, nil), codeTokenInvalid)
	if _, _, err := e.svc.createToken(e.Context(), second, "vp-a"); err != nil {
		t.Errorf("the name is still taken: %v", err)
	}
	set("disabled_at = null")
	if err := server.send(e.Context(), pathEnrolments, request, nil); err != nil {
		t.Errorf("the operator is back: %v", err)
	}
	// The statement of the runbook withdraws a token.
	token = e.token("vp-b")
	e.DB.ExecAdmin(t, `delete from vantage_enrolment_tokens where name = 'vp-b' and used_at is null`)
	wantCode(t, "withdrawn token", server.send(e.Context(), pathChallenges, challengeRequest{token}, nil), codeTokenInvalid)
}

// The server can stop after the vantage point is in the table and before, or while, the ledgers get their entries. Whatever
// is missing then is recorded later, once, and in an order that the verifier accepts.
func TestLedgersCatchUp(t *testing.T) {
	e := newEnv(t)
	orgs := []uuid.UUID{e.org}
	for range 7 {
		orgs = append(orgs, e.NewOrg(nil))
	}
	syncAll := func(orgs []uuid.UUID) {
		t.Helper()
		for _, org := range orgs {
			if err := e.svc.Sync(e.Context(), org); err != nil {
				t.Error(err)
			}
		}
	}
	insert := func(name string) uuid.UUID {
		t.Helper()
		id := uuid.NewV7()
		e.Clock.Advance(time.Second)
		if err := e.DB.Store.SystemTx(e.Context(), func(ctx context.Context, tx store.Tx) error {
			return insertVantage(ctx, tx, id, name, evidence.Operator, publicOf(newKey(t)), hashSecret(name), nil, e.svc.now())
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	revoke := func(id uuid.UUID) {
		t.Helper()
		if err := e.DB.Store.SystemTx(e.Context(), func(ctx context.Context, tx store.Tx) error {
			return setRevoked(ctx, tx, id, e.operator.UserID, e.svc.now())
		}); err != nil {
			t.Fatal(err)
		}
	}
	a := insert("vp-a")
	syncAll(orgs[:3]) // The server stops after three of eight.
	insert("vp-b")
	revoke(a)
	short := insert("vp-short") // Comes and goes before any ledger has it.
	revoke(short)
	for _, org := range orgs[3:] {
		if got := e.events(org); len(got) != 0 {
			t.Errorf("events = %q", got)
		}
	}

	// Two servers go on at the same time.
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { syncAll(orgs) })
	}
	wg.Wait()
	syncAll(orgs)
	for i, org := range orgs {
		want := []string{"vantage_enrolled vantage"}
		if i < 3 {
			want = []string{"vantage_enrolled vantage", "vantage_revoked user", "vantage_enrolled vantage"}
		}
		if got := e.events(org); !slices.Equal(got, want) {
			t.Errorf("organisation %d: events = %q, want %q", i, got, want)
		}
		e.Verify(org)
	}

	// An organisation that is created later begins with what there is now.
	late := uuid.NewV7()
	if err := e.Write(late, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		if _, err := tx.Exec(ctx, `insert into organizations (id, slug, name, created_at) values ($1, 'late', 'Late', $2)`, late, e.Clock.Now()); err != nil {
			return err
		}
		if _, err := w.Genesis(ctx, evidence.SystemActor()); err != nil {
			return err
		}
		return e.svc.RecordAll(ctx, tx, w)
	}); err != nil {
		t.Fatal(err)
	}
	if got := e.events(late); !slices.Equal(got, []string{"vantage_enrolled vantage"}) {
		t.Errorf("events = %q", got)
	}

	// Somebody with write access to the database brings a revoked key back. No ledger takes it again, and the others go on.
	e.DB.ExecAdmin(t, `update vantages set revoked_at = null, revoked_by = null where name = 'vp-a'`)
	insert("vp-c")
	if err := e.svc.Sync(e.Context(), orgs[0]); !errors.Is(err, ledger.ErrVantageKey) {
		t.Errorf("err = %v", err)
	}
	if got := e.events(orgs[0]); len(got) != 4 {
		t.Errorf("events = %q", got)
	}
	e.Verify(orgs[0])
}

func TestRevocation(t *testing.T) {
	e := newEnv(t)
	good, bad := e.enrolRemote("vp-good"), e.enrolRemote("vp-bad")
	e.newRun("db.example.com")
	server := e.remote(bad.Credential)
	job, err := server.Lease(e.Context(), e.report())
	if err != nil || job == nil {
		t.Fatalf("lease = %v, %v", job, err)
	}
	if err := e.svc.revoke(e.Context(), e.operator, bad.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.revoke(e.Context(), e.operator, bad.ID); err != nil {
		t.Errorf("again: %v", err)
	}
	if err := e.svc.revoke(e.Context(), e.operator, uuid.NewV7()); !errors.Is(err, errNotFound) {
		t.Errorf("unknown: %v", err)
	}
	// Whatever it does now, it is nobody.
	if _, err := server.Lease(e.Context(), e.report()); !errors.Is(err, checks.ErrUnknownVantage) {
		t.Errorf("lease: %v", err)
	}
	envelope := e.sign(bad, *job, recipes.ReasonConnectionRefused)
	if err := server.Accept(e.Context(), envelope); !errors.Is(err, checks.ErrUnknownVantage) {
		t.Errorf("observation: %v", err)
	}
	if err := server.Return(e.Context(), *job); !errors.Is(err, checks.ErrUnknownVantage) {
		t.Errorf("return: %v", err)
	}
	// Not with the credential of another vantage point either.
	refusal := &checks.Refusal{}
	if err := e.remote(good.Credential).Accept(e.Context(), envelope); !errors.As(err, &refusal) || refusal.Code != checks.RefusedSignature {
		t.Errorf("through another vantage point: %v", err)
	}
	if got := e.events(e.org); !slices.Equal(got, []string{"vantage_enrolled vantage", "vantage_enrolled vantage", "vantage_revoked user"}) {
		t.Errorf("events = %q", got)
	}
	if got := e.count(`select count(*)::text from audit_events where action = 'vantage.revoked'`); got != "1" {
		t.Errorf("%s audit events", got)
	}
	e.Verify(e.org)
}

// sign makes the envelope for a job with an invented result.
func (e *env) sign(id Identity, job checks.Job, reason recipes.Reason, change ...func(*evidence.Observation)) []byte {
	e.t.Helper()
	outcome, _ := recipes.OutcomeOf(reason)
	now := e.Clock.Now()
	o, err := job.Observation(recipes.Result{
		Outcome: outcome, OutcomeReason: reason, Control: recipes.Control{Resolver: "192.0.2.53:53", Resolved: true},
		Netguard: "enforced", StartedAt: now, FinishedAt: now,
	}, "v1")
	if err != nil {
		e.t.Fatal(err)
	}
	for _, c := range change {
		c(o)
	}
	env, err := evidence.Sign(o, id.Key)
	if err != nil {
		e.t.Fatal(err)
	}
	return env.Bytes()
}

// What a vantage point that has been taken over, or somebody on the way, can send instead of its result.
func TestForgedResultsOverHTTP(t *testing.T) {
	e := newEnv(t)
	a, b := e.enrolRemote("vp-a"), e.enrolRemote("vp-b")
	e.newRun("db.example.com")
	lease := func(id Identity) checks.Job {
		t.Helper()
		job, err := e.remote(id.Credential).Lease(e.Context(), e.report())
		if err != nil || job == nil {
			t.Fatalf("lease = %v, %v", job, err)
		}
		return *job
	}
	jobA, jobB := lease(a), lease(b)
	honest := e.sign(a, jobA, recipes.ReasonConnectionAccepted)
	const canary = "canary-secret-of-the-target"
	for _, tt := range []struct {
		name string
		from Identity
		body []byte
		code checks.RefusalCode
	}{
		{"job of another vantage point, own signature", b, e.sign(b, jobA, recipes.ReasonConnectionRefused), checks.RefusedUnknownJob},
		{"job of another vantage point under the own name", b, e.sign(b, jobA, recipes.ReasonConnectionRefused, func(o *evidence.Observation) { o.VantageID = evidence.ID(b.ID) }), checks.RefusedUnknownJob},
		{"result of another vantage point", b, honest, checks.RefusedSignature},
		{"signature of another vantage point", a, e.sign(b, jobA, recipes.ReasonConnectionAccepted), checks.RefusedSignature},
		{"job that does not exist", a, e.sign(a, jobA, recipes.ReasonConnectionRefused, func(o *evidence.Observation) { o.JobID = evidence.ID(uuid.NewV7()) }), checks.RefusedUnknownJob},
		{"another organisation", a, e.sign(a, jobA, recipes.ReasonConnectionRefused, func(o *evidence.Observation) { o.OrgID = evidence.ID(uuid.NewV7()) }), checks.RefusedUnknownJob},
		{"another target", a, e.sign(a, jobA, recipes.ReasonConnectionRefused, func(o *evidence.Observation) { o.Target = "closed.example.com" }), checks.RefusedMismatch},
		{"another port", a, e.sign(a, jobA, recipes.ReasonConnectionRefused, func(o *evidence.Observation) { o.Params = []byte(`{"port":1,"controlPorts":[80,443]}`) }), checks.RefusedMismatch},
		{"another recipe", a, e.sign(a, jobA, recipes.ReasonConnectionRefused, func(o *evidence.Observation) { o.Recipe.ID = "http.path_exposed" }), checks.RefusedMismatch},
		{"from before the run", a, e.sign(a, jobA, recipes.ReasonConnectionRefused, func(o *evidence.Observation) { o.StartedAt = evidence.At(e.Clock.Now().Add(-time.Hour)) }), checks.RefusedTooOld},
		{"from the future", a, e.sign(a, jobA, recipes.ReasonConnectionRefused, func(o *evidence.Observation) { o.FinishedAt = evidence.At(e.Clock.Now().Add(time.Second)) }), checks.RefusedAhead},
		{"more than recipes record", a, e.sign(a, jobA, recipes.ReasonConnectionRefused, func(o *evidence.Observation) { o.Facts = []byte(`{"body":"` + canary + `"}`) }), checks.RefusedMalformed},
		{"outcome that does not belong to the reason", a, e.sign(a, jobA, recipes.ReasonConnectionAccepted, func(o *evidence.Observation) { o.Outcome = evidence.NotExposed }), checks.RefusedMalformed},
		{"changed after signing", a, bytes.Replace(honest, []byte(`"payload":"ey`), []byte(`"payload":"eY`), 1), checks.RefusedSignature},
		{"no envelope", a, []byte(`{"note":"` + canary + `"}`), checks.RefusedMalformed},
		{"too large", a, []byte(`{"note":"` + strings.Repeat("x", checks.MaxObservationBytes) + `"}`), checks.RefusedMalformed},
	} {
		err := e.remote(tt.from.Credential).Accept(e.Context(), tt.body)
		if r, ok := errors.AsType[*checks.Refusal](err); !ok || r.Code != tt.code {
			t.Errorf("%s: err = %v, want %s", tt.name, err, tt.code)
		}
	}
	if got := e.count(`select count(*)::text from observations`); got != "0" {
		t.Errorf("%s observations were stored", got)
	}
	if strings.Contains(e.Logs.String(), canary) {
		t.Error("the log contains what a refused observation said")
	}
	// The real one is still accepted, any number of times, and then no other.
	server := e.remote(a.Credential)
	for range 2 {
		if err := server.Accept(e.Context(), honest); err != nil {
			t.Fatal(err)
		}
	}
	if r, ok := errors.AsType[*checks.Refusal](server.Accept(e.Context(), e.sign(a, jobA, recipes.ReasonConnectionRefused))); !ok || r.Code != checks.RefusedAnswered {
		t.Errorf("second result: %v", r)
	}
	// Nobody gives back the lease of another, and an attempt that cannot be is refused.
	for _, attempt := range []int{0, checks.MaxAttempts + 1, 1 << 40} {
		job := jobB
		job.Attempt = attempt
		if answer, ok := errors.AsType[*answerError](server.Return(e.Context(), job)); !ok || answer.status != http.StatusUnprocessableEntity {
			t.Errorf("attempt %d: %v", attempt, answer)
		}
	}
	if err := server.Return(e.Context(), jobB); err != nil {
		t.Error(err)
	}
	if got := e.count(`select state from jobs where id = '` + jobB.ID.String() + `'`); got != "leased" {
		t.Errorf("the job of the other vantage point is %s", got)
	}
}

// The number of the lease goes to the vantage point and back, over HTTP and inside the server, so only that lease ends.
func TestReturnNamesTheLease(t *testing.T) {
	e := newEnv(t)
	id := e.enrolRemote("vp-a")
	for i, source := range []Source{e.remote(id.Credential), BuiltIn(e.Checks, id.ID)} {
		run := e.newRun(fmt.Sprintf("host-%d.example.com", i))
		lease := func() checks.Job {
			t.Helper()
			job, err := source.Lease(e.Context(), e.report())
			if err != nil || job == nil {
				t.Fatalf("%T: lease = %v, %v", source, job, err)
			}
			return *job
		}
		giveBack := func(job checks.Job, want string) {
			t.Helper()
			if err := source.Return(e.Context(), job); err != nil {
				t.Errorf("%T: %v", source, err)
			}
			if got := e.count(fmt.Sprintf(`select state || ' ' || attempts from jobs where run_id = '%s'`, run)); got != want {
				t.Errorf("%T: job = %s, want %s", source, got, want)
			}
		}
		first := lease()
		giveBack(first, "queued 1")
		second := lease()
		giveBack(first, "leased 2") // It comes a second time, late.
		giveBack(second, "queued 2")
		giveBack(lease(), "abandoned 3")
	}
}

func TestOnlyCredentialsOfVantagePointsAreAccepted(t *testing.T) {
	e := newEnv(t)
	id := e.enrolRemote("vp-a")
	post := func(header http.Header) int {
		t.Helper()
		body, err := json.Marshal(leaseRequest{Clock: e.Clock.Now(), AgentVersion: "v1", AddressFamilies: []string{}})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest("POST", e.server.String()+pathLeases, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header = header
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode
	}
	good := "Bearer " + id.Credential
	for name, tt := range map[string]struct {
		header http.Header
		want   int
	}{
		"credential":             {http.Header{"Authorization": {good}}, 200},
		"none":                   {http.Header{}, 401},
		"empty":                  {http.Header{"Authorization": {"Bearer "}}, 401},
		"two":                    {http.Header{"Authorization": {good, good}}, 401},
		"another scheme":         {http.Header{"Authorization": {"Basic " + id.Credential}}, 401},
		"one letter less":        {http.Header{"Authorization": {good[:len(good)-1]}}, 401},
		"its hash":               {http.Header{"Authorization": {"Bearer " + e.count(`select encode(credential_hash, 'hex') from vantages`)}}, 401},
		"in the session cookie":  {http.Header{"Cookie": {"__Host-quittance_session=" + id.Credential}}, 401},
		"form of an API key":     {http.Header{"Authorization": {"Bearer qtn_" + id.Credential[4:]}}, 401},
		"with a cookie as noise": {http.Header{"Authorization": {good}, "Cookie": {"__Host-quittance_session=x"}}, 200},
	} {
		if got := post(tt.header); got != tt.want {
			t.Errorf("%s = %d, want %d", name, got, tt.want)
		}
	}
}

func TestReportsThatAreNotValid(t *testing.T) {
	e := newEnv(t)
	server := e.remote(e.enrolRemote("vp-a").Credential)
	for name, r := range map[string]leaseRequest{
		"no version":      {Clock: e.Clock.Now()},
		"long version":    {Clock: e.Clock.Now(), AgentVersion: strings.Repeat("é", 101)},
		"control in it":   {Clock: e.Clock.Now(), AgentVersion: "v1\n"},
		"no clock":        {AgentVersion: "v1"},
		"unknown family":  {Clock: e.Clock.Now(), AgentVersion: "v1", AddressFamilies: []string{"ipv5"}},
		"family repeated": {Clock: e.Clock.Now(), AgentVersion: "v1", AddressFamilies: []string{"ipv4", "ipv4"}},
	} {
		if r.AddressFamilies == nil {
			r.AddressFamilies = []string{}
		}
		wantCode(t, name, server.send(e.Context(), pathLeases, r, nil), httpx.CodeValidationFailed)
	}
	r := e.report()
	r.Clock = r.Clock.Add(-checks.ClockBound - time.Millisecond)
	if _, err := server.Lease(e.Context(), r); !errors.Is(err, checks.ErrClock) {
		t.Errorf("err = %v", err)
	}
}

func TestBuiltInVantagePoint(t *testing.T) {
	e := newEnv(t)
	id, key, err := e.svc.OpenBuiltIn(e.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Every start, and every server, is the same vantage point.
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if again, sameKey, err := e.newService('m').OpenBuiltIn(e.Context()); err != nil || again != id || !sameKey.Equal(key) {
				t.Errorf("again = %s, %v", again, err)
			}
		})
	}
	wg.Wait()
	if stored := e.count(`select encode(encrypted_private_key, 'hex') from vantages`); strings.Contains(stored, fmt.Sprintf("%x", key.Seed())) {
		t.Error("the private key is not encrypted")
	}
	if err := e.svc.Sync(e.Context(), e.org); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.revoke(e.Context(), e.operator, id); !errors.Is(err, errBuiltIn) {
		t.Errorf("revoke: %v", err)
	}
	// Nobody can speak for it over HTTP: it has no credential.
	if _, err := e.remote("qtc_"+auth.NewToken()).Lease(e.Context(), e.report()); !errors.Is(err, checks.ErrUnknownVantage) {
		t.Errorf("err = %v", err)
	}

	// Its key cannot be opened: with another master key, and with a row that was changed.
	e.Clock.Advance(time.Second)
	second, secondKey, err := e.newService('x').OpenBuiltIn(e.Context())
	if err != nil || second == id || secondKey.Equal(key) {
		t.Errorf("second = %s, %v", second, err)
	}
	e.Clock.Advance(time.Second)
	e.DB.ExecAdmin(t, `update vantages set encrypted_private_key = '\x00' where revoked_at is null`)
	third, _, err := e.newService('x').OpenBuiltIn(e.Context())
	if err != nil || third == second {
		t.Errorf("third = %s, %v", third, err)
	}
	if err := e.svc.Sync(e.Context(), e.org); err != nil {
		t.Fatal(err)
	}
	if got := e.events(e.org); !slices.Equal(got, []string{"vantage_enrolled system", "vantage_revoked system", "vantage_enrolled system"}) {
		t.Errorf("events = %q", got)
	}
	if got := e.count(`select count(*)::text from vantages where revoked_at is not null and encrypted_private_key is not null`); got != "0" {
		t.Errorf("%s revoked keys were kept", got)
	}
	e.Verify(e.org)
}
