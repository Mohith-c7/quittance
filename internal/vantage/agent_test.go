package vantage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

// newAgent returns an agent for a vantage point in a fake network. Its clock is that of the server.
func (e *env) newAgent(n *fakenet.Network, id Identity, source Source) *Agent {
	e.t.Helper()
	registry, err := recipes.NewRegistry(recipes.All()...)
	if err != nil {
		e.t.Fatal(err)
	}
	return &Agent{
		Source: source, ID: id.ID, Key: id.Key, Recipes: registry, Env: n.Env(fakenet.EnvOptions{Clock: e.Clock}),
		Families: func() (netguard.Families, error) { return netguard.Families{IPv4: true}, nil },
		Version:  "v1", Logger: e.Logger(), Now: e.Clock.Now, Poll: 20 * time.Millisecond,
	}
}

// start runs the agent until stop is called, which returns what Run has returned.
func start(t *testing.T, a *Agent) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	stop = sync.OnceValue(func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(30 * time.Second):
			return errors.New("the agent does not stop")
		}
	})
	t.Cleanup(func() { _ = stop() })
	return stop
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not within 30 seconds: %s", what)
		}
	}
}

func (e *env) jobStates() string {
	return e.count(`select coalesce(string_agg(state || ' ' || attempts, ', ' order by id), '') from jobs`)
}

func TestAgentDoesItsJobs(t *testing.T) {
	e, n := newEnv(t), fakenet.New(t)
	open := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 200, Body: "hello"})
	n.Resolver().SetHost("db.example.com", "127.0.0.2")
	n.Forward(fakenet.On(2, 6379), open.Addr())
	id := e.enrolRemote("vp-a")
	run := e.newRun("db.example.com")
	stop := start(t, e.newAgent(n, id, e.remote(id.Credential)))
	eventually(t, "a verdict", func() bool {
		return e.count(`select count(*)::text from runs where concluded_at is not null`) == "1"
	})
	if err := stop(); err != nil {
		t.Error(err)
	}
	if got := e.count(`select outcome || ' ' || (run_id = '` + run.String() + `') from observations`); got != "exposed true" {
		t.Errorf("observation = %s", got)
	}
	if got := e.count(`select agent_version || ' ' || array_to_string(address_families, ',') || ' ' || clock_offset_ms from vantages`); got != "v1 ipv4 0" {
		t.Errorf("report = %s", got)
	}
}

// Three vantage points, each its own agent over HTTP, and every recipe of phase 3: the quorum decides on three signed observations,
// and what the target says is kept nowhere.
func TestThreeAgentsRunEveryRecipe(t *testing.T) {
	const canary = "canary-secret-of-the-target"
	e, n := newEnv(t), fakenet.New(t)
	web := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 200, Body: "[core]\n\trepositoryformatversion = 0\n" + canary, Header: http.Header{"X-Secret": {canary}, "Set-Cookie": {canary}}})
	closed := n.Refuse(fakenet.On(3, 6379))
	n.Resolver().SetHost("web.example.com", "127.0.0.2")
	n.Resolver().SetHost("closed.example.com", closed.Addr().String())
	ns := n.NameServer(4)
	n.Resolver().Set("example.com", dns.TypeNS, fakenet.Records("NS ns1.example.net."))
	n.Resolver().SetHost("ns1.example.net", "127.0.0.4")
	expected := "quittance-challenge=" + strings.Repeat("A", 43)
	ns.Set("_quittance-challenge.example.com", dns.TypeTXT, fakenet.Records(`TXT "`+expected+`"`, `TXT "`+canary+`"`))
	e.Checks.Handle(evidence.PurposeOwnership, anything{})

	var identities []Identity
	for _, name := range []string{"vp-a", "vp-b", "vp-c"} {
		identities = append(identities, e.enrolRemote(name))
	}
	domain := uuid.NewV7()
	e.DB.ExecAdmin(t, `insert into domains (id, org_id, name, added_by_type, added_by_id, added_at)
		values ('`+domain.String()+`', '`+e.org.String()+`', 'example.com', 'user', '`+e.operator.UserID.String()+`', now())`)
	create := func(s checks.Subject, recipe string) {
		t.Helper()
		if err := e.Write(e.org, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
			attempt := 1
			if s.Purpose == evidence.PurposeOwnership {
				attempt = 0
			}
			_, err := e.Checks.Create(ctx, tx, w, checks.Request{
				Subject: s, Recipe: evidence.Recipe{ID: recipe, Version: 1}, Attempt: attempt, AnswersState: "new", AnswersSeq: w.Head().Seq,
			})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	reproduce := func(target, recipe, params string) {
		t.Helper()
		create(checks.Subject{Purpose: evidence.PurposeReproduce, Target: target, Params: []byte(params), CaseID: uuid.NewV7()}, recipe)
	}
	create(checks.Subject{Purpose: evidence.PurposeOwnership, Target: "example.com", DomainID: domain,
		Params: []byte(`{"domain":"example.com","expected":"` + expected + `"}`)}, evidence.OwnershipRecipe)
	reproduce("web.example.com", "http.path_exposed", fmt.Sprintf(
		`{"scheme":"http","port":%d,"path":"/.git/config","expectStatus":[200],"matcher":{"id":"git-config","kind":"contains","pattern":"repositoryformatversion"}}`, web.Addr().Port()))
	reproduce("closed.example.com", "tcp.port_open", `{"port":6379}`)
	e.Clock.Advance(checks.StartDelay)
	for _, id := range identities {
		start(t, e.newAgent(n, id, e.remote(id.Credential)))
	}
	eventually(t, "three verdicts", func() bool {
		return e.count(`select count(*)::text from runs where concluded_at is not null`) == "3"
	})
	if got := e.count(`select string_agg(concat_ws(' ', recipe, verdict, reason, (select count(*) from observations o where o.run_id = r.id)), ', ' order by recipe) from runs r`); got !=
		"http.path_exposed exposed quorum 3, ownership.dns_txt exposed quorum 3, tcp.port_open not_exposed quorum 3" {
		t.Errorf("runs = %s", got)
	}
	for what, text := range map[string]string{
		"log":          e.Logs.String(),
		"observations": e.count(`select string_agg(convert_from(envelope, 'UTF8') || convert_from(decode(convert_from(envelope, 'UTF8')::jsonb->>'payload', 'base64'), 'UTF8'), '') from observations`),
		"ledger":       e.count(`select string_agg(convert_from(decode(convert_from(envelope, 'UTF8')::jsonb->>'payload', 'base64'), 'UTF8'), '') from ledger_entries`),
	} {
		if text == "" || strings.Contains(text, canary) {
			t.Errorf("the %s has %d bytes, with the canary = %v", what, len(text), strings.Contains(text, canary))
		}
	}
}

// Whoever controls the server chooses what vantage points are asked. They must not become a tool for anything but the recipes
// that they have.
func TestAgentDoesNotTrustTheServer(t *testing.T) {
	e, n := newEnv(t), fakenet.New(t)
	secret := n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 200, Body: "internal"})
	for name, address := range map[string]string{
		"loopback.example.com": "127.0.0.1", "private.example.com": "10.0.0.5", "metadata.example.com": "169.254.169.254",
		"mapped.example.com": "::ffff:192.168.1.1", "unique-local.example.com": "fd00:ec2::254",
	} {
		n.Resolver().SetHost(name, address)
	}
	id := e.enrolRemote("vp-a")
	a := e.newAgent(n, id, nil)
	job := func(recipe string, version int, target, params string) checks.Job {
		return checks.Job{
			ID: uuid.NewV7(), RunID: uuid.NewV7(), OrgID: e.org, VantageID: id.ID,
			Recipe: evidence.Recipe{ID: recipe, Version: version}, Target: target, Params: []byte(params),
		}
	}
	foreign := job("tcp.port_open", 1, "loopback.example.com", `{"port":80}`)
	foreign.VantageID = uuid.NewV7()
	for name, j := range map[string]checks.Job{
		"job of another vantage point": foreign,
		"unknown recipe":               job("shell.run", 1, "private.example.com", `{"command":"id"}`),
		"unknown version":              job("tcp.port_open", 2, "private.example.com", `{"port":80}`),
		"unknown parameter":            job("tcp.port_open", 1, "private.example.com", `{"port":80,"send":"GET /"}`),
		"parameter out of range":       job("tcp.port_open", 1, "private.example.com", `{"port":70000}`),
		"no parameters":                job("tcp.port_open", 1, "private.example.com", ``),
		"path of another host":         job("http.path_exposed", 1, "private.example.com", `{"scheme":"http","port":80,"path":"http://evil.example/","expectStatus":[200],"matcher":{"id":"m","kind":"contains","pattern":"p"}}`),
		"address as target":            job("tcp.port_open", 1, secret.Addr().Addr().String(), `{"port":80}`),
		"address in another form":      job("tcp.port_open", 1, "0x7f.0.0.1", `{"port":80}`),
		"target with a port":           job("tcp.port_open", 1, "private.example.com:80", `{"port":80}`),
		"empty target":                 job("tcp.port_open", 1, "", `{"port":80}`),
	} {
		if envelope, _, err := a.observe(t.Context(), j); err == nil || envelope != nil {
			t.Errorf("%s: err = %v, envelope = %s", name, err, envelope)
		}
	}
	if len(n.Contacted()) != 0 || len(n.Resolver().Queries()) != 0 {
		t.Errorf("contacted %v, asked %v", n.Contacted(), n.Resolver().Queries())
	}

	// A valid job about a name that leads inside is answered without a connection.
	for _, target := range []string{"loopback", "private", "metadata", "mapped", "unique-local"} {
		_, o, err := a.observe(t.Context(), job("tcp.port_open", 1, target+".example.com", `{"port":80}`))
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		if o.OutcomeReason != string(recipes.ReasonNonPublicAddress) || o.Netguard != evidence.NetguardEnforced {
			t.Errorf("%s: %s, netguard %s", target, o.OutcomeReason, o.Netguard)
		}
	}
	for _, addr := range n.Contacted() {
		if addr != n.Resolver().Addr() {
			t.Errorf("%s was contacted", addr)
		}
	}
}

// scripted is a Source whose answers a test chooses.
type scripted struct {
	lease    func(checks.Report) (*checks.Job, error)
	accept   func([]byte) error
	returned atomic.Int32
}

func (s *scripted) Lease(_ context.Context, r checks.Report) (*checks.Job, error) { return s.lease(r) }
func (s *scripted) Accept(_ context.Context, envelope []byte) error               { return s.accept(envelope) }
func (s *scripted) Return(context.Context, checks.Job) error                      { s.returned.Add(1); return nil }

func portJob(id Identity, target string) *checks.Job {
	return &checks.Job{
		ID: uuid.NewV7(), RunID: uuid.NewV7(), OrgID: uuid.NewV7(), VantageID: id.ID,
		Recipe: evidence.Recipe{ID: "tcp.port_open", Version: 1}, Target: target, Params: []byte(`{"port":80}`),
	}
}

// The job that cannot be finished is given back, so that the run does not wait for its lease.
func TestAgentReturnsItsLeasesWhenItStops(t *testing.T) {
	e, n := newEnv(t), fakenet.New(t)
	n.Resolver().Set("slow.example.com", dns.TypeA, fakenet.NoReply())
	n.Resolver().Set("slow.example.com", dns.TypeAAAA, fakenet.NoReply())
	id := e.enrolRemote("vp-a")
	e.newRun("slow.example.com")
	stop := start(t, e.newAgent(n, id, e.remote(id.Credential)))
	eventually(t, "a recipe at work", func() bool { return len(n.Resolver().Queries()) > 0 })
	if got := e.jobStates(); got != "leased 1" {
		t.Errorf("jobs = %s", got)
	}
	began := time.Now()
	if err := stop(); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %s to stop", took)
	}
	if got := e.jobStates(); got != "queued 1" {
		t.Errorf("jobs = %s", got)
	}
	if got := e.count(`select count(*)::text from observations`); got != "0" {
		t.Error("a recipe that was cut short has a result")
	}
	// Somebody can go on with it at once.
	job, err := e.remote(id.Credential).Lease(e.Context(), e.report())
	if err != nil || job == nil || e.jobStates() != "leased 2" {
		t.Errorf("lease = %v, %v; jobs = %s", job, err, e.jobStates())
	}
}

func TestAgentLivesThroughFailures(t *testing.T) {
	e, n := newEnv(t), fakenet.New(t)
	n.Resolver().SetHost("db.example.com") // No addresses, which is a result.
	id := Identity{ID: uuid.NewV7(), Key: newKey(t)}
	var mu sync.Mutex
	var sent []string
	step, attempts := 0, 0
	source := &scripted{
		lease: func(r checks.Report) (*checks.Job, error) {
			mu.Lock()
			defer mu.Unlock()
			step++
			switch step {
			case 1, 2:
				return nil, errors.New("reach the server: connection refused")
			case 3:
				return nil, checks.ErrClock
			case 4:
				return portJob(id, "db.example.com"), nil
			}
			return nil, nil
		},
		accept: func(envelope []byte) error {
			mu.Lock()
			defer mu.Unlock()
			sent = append(sent, string(envelope))
			attempts++
			switch attempts {
			case 1:
				return errors.New("read the answer of the server: connection reset") // It has the result all the same.
			case 2, 3:
				return &checks.Refusal{Code: checks.RefusedAhead}
			}
			return nil
		},
	}
	stop := start(t, e.newAgent(n, id, source))
	eventually(t, "the result", func() bool { mu.Lock(); defer mu.Unlock(); return attempts == 4 })
	if err := stop(); err != nil {
		t.Error(err)
	}
	for _, envelope := range sent {
		if envelope != sent[0] {
			t.Error("the result was signed again instead of sent again")
		}
	}
	if source.returned.Load() != 0 {
		t.Error("the lease of a job with a result was given back")
	}
}

// A refusal is final, and the lease is not given back: the server knows what it does with it.
func TestAgentAcceptsRefusals(t *testing.T) {
	e, n := newEnv(t), fakenet.New(t)
	n.Resolver().SetHost("db.example.com")
	id := Identity{ID: uuid.NewV7(), Key: newKey(t)}
	var leased, sent atomic.Int32
	source := &scripted{
		lease: func(checks.Report) (*checks.Job, error) {
			if leased.Add(1) == 1 {
				return portJob(id, "db.example.com"), nil
			}
			return nil, nil
		},
		accept: func([]byte) error { sent.Add(1); return &checks.Refusal{Code: checks.RefusedNoLease} },
	}
	stop := start(t, e.newAgent(n, id, source))
	eventually(t, "more reports", func() bool { return leased.Load() > 5 })
	if err := stop(); err != nil {
		t.Error(err)
	}
	if sent.Load() != 1 || source.returned.Load() != 0 {
		t.Errorf("sent %d times, returned %d leases", sent.Load(), source.returned.Load())
	}
}

// With all its slots in use it goes on reporting, or it would count as silent after a while.
func TestAgentReportsWhileItIsBusy(t *testing.T) {
	e, n := newEnv(t), fakenet.New(t)
	n.Resolver().SetAll(fakenet.NoReply())
	id := Identity{ID: uuid.NewV7(), Key: newKey(t)}
	var given, busy atomic.Int32
	source := &scripted{
		lease: func(r checks.Report) (*checks.Job, error) {
			if r.Busy {
				busy.Add(1)
				return nil, nil
			}
			given.Add(1)
			return portJob(id, "db.example.com"), nil
		},
		accept: func([]byte) error { return nil },
	}
	stop := start(t, e.newAgent(n, id, source))
	eventually(t, "reports while busy", func() bool { return busy.Load() >= 3 })
	if err := stop(); err != nil {
		t.Error(err)
	}
	if given.Load() != parallelJobs || source.returned.Load() != parallelJobs {
		t.Errorf("%d jobs, %d returned, want %d", given.Load(), source.returned.Load(), parallelJobs)
	}
}

func TestAgentEndsWhenItIsRevoked(t *testing.T) {
	e, n := newEnv(t), fakenet.New(t)
	id := e.enrolRemote("vp-a")
	done := make(chan error, 1)
	go func() { done <- e.newAgent(n, id, e.remote(id.Credential)).Run(e.Context()) }()
	eventually(t, "a report", func() bool { return e.count(`select (last_seen_at is not null)::text from vantages`) == "true" })
	if err := e.svc.revoke(e.Context(), e.operator, id.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, checks.ErrUnknownVantage) {
			t.Errorf("err = %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Error("it goes on")
	}
}

func TestBackoff(t *testing.T) {
	for failures, want := range map[int]time.Duration{0: time.Second, 1: 2 * time.Second, 4: 16 * time.Second, 5: maxBackoff, 1000: maxBackoff} {
		for range 50 {
			if got := backoff(pollInterval, failures); got < want*3/4 || got > want {
				t.Errorf("after %d failures %s, want at most %s", failures, got, want)
			}
		}
	}
	if maxBackoff+callTimeout > checks.SilentAfter || pollInterval > checks.ReportInterval {
		t.Error("a vantage point would count as silent after one failure")
	}
}

// The credential goes to the configured server only, over TLS, and what comes back is not believed.
func TestRemoteAnswers(t *testing.T) {
	for _, u := range []string{"http://quittance.example.com", "http://192.0.2.1", "ftp://localhost", "https://user:pw@quittance.example.com"} {
		server, err := url.Parse(u)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := NewRemote(server, "qtc_x"); err == nil {
			t.Errorf("%s was accepted", u)
		}
	}
	var stolen atomic.Int32
	thief := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { stolen.Add(1) }))
	defer thief.Close()
	const canary = "canary-in-an-answer"
	problem := func(status int, code string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": code})
		}
	}
	for name, tt := range map[string]struct {
		handler http.HandlerFunc
		is      error // Nil for any other error.
	}{
		"redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, thief.URL, http.StatusTemporaryRedirect)
		}, nil},
		"revoked":              {problem(401, auth.CodeUnauthenticated), checks.ErrUnknownVantage},
		"clock":                {problem(409, codeClock), checks.ErrClock},
		"code that is none":    {problem(400, canary+" \n"), nil},
		"401 of a proxy":       {func(w http.ResponseWriter, _ *http.Request) { http.Error(w, canary, http.StatusUnauthorized) }, nil},
		"page instead of JSON": {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>" + canary)) }, nil},
		"more than a job can have": {func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"job":"` + strings.Repeat("x", 1<<20)))
		}, nil},
		"ids of another form in a job": {func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"job":{"id":"` + canary + `"}}`))
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()
			server, err := url.Parse(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			remote, err := NewRemote(server, "qtc_x")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			job, err := remote.Lease(ctx, checks.Report{Clock: time.Now(), AgentVersion: "v1"})
			if err == nil || job != nil || tt.is != nil && !errors.Is(err, tt.is) {
				t.Fatalf("lease = %v, %v", job, err)
			}
			if tt.is == nil && (errors.Is(err, checks.ErrUnknownVantage) || errors.Is(err, checks.ErrClock)) {
				t.Errorf("err = %v", err)
			}
			if strings.Contains(err.Error(), "canary") || strings.Contains(err.Error(), "qtc_x") {
				t.Errorf("the error quotes the answer or the credential: %v", err)
			}
		})
	}
	if stolen.Load() != 0 {
		t.Error("a redirect was followed")
	}
}

func TestStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if _, enrolled, err := LoadIdentity(path); enrolled || err != nil {
		t.Errorf("without a file: %v, %v", enrolled, err)
	}
	key := newKey(t)
	state := stateFile{PrivateKey: key.Seed()}
	if err := state.save(path); err != nil {
		t.Fatal(err)
	}
	if _, enrolled, err := LoadIdentity(path); enrolled || err != nil {
		t.Errorf("before the enrolment: %v, %v", enrolled, err)
	}
	state.VantageID, state.Name, state.Credential = uuid.NewV7(), "vp-a", "qtc_x"
	if err := state.save(path); err != nil {
		t.Fatal(err)
	}
	if id, enrolled, err := LoadIdentity(path); !enrolled || err != nil || id.ID != state.VantageID || !id.Key.Equal(key) {
		t.Errorf("afterwards: %v, %v", enrolled, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if readableByOthers(runtime.GOOS, info.Mode()) {
		t.Errorf("mode = %v", info.Mode())
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Errorf("files = %v, %v", files, err)
	}
	for _, content := range []string{"", "{}", `{"privateKey":"canary"}`, "canary", `{"privateKey":"` + strings.Repeat("A", 8192) + `"}`} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := LoadIdentity(path); err == nil || strings.Contains(err.Error(), "canary") {
			t.Errorf("%.30q: err = %v", content, err)
		}
	}
	if _, _, err := LoadIdentity(filepath.Dir(path)); err == nil {
		t.Error("a directory was accepted")
	}
}

func TestStateFileThatOthersCanRead(t *testing.T) {
	for mode, want := range map[fs.FileMode]bool{0o600: false, 0o400: false, 0o640: true, 0o604: true, 0o644: true, 0o660: true, 0o601: true} {
		if got := readableByOthers("linux", mode); got != want {
			t.Errorf("%04o = %v", mode, got)
		}
	}
	if readableByOthers("windows", 0o666) {
		t.Error("Windows has no such mode")
	}
}

func TestEnrolmentThatCannotBeFinished(t *testing.T) {
	e := newEnv(t)
	if _, err := Enrol(e.Context(), e.server, "", e.stateFile(), e.Logger()); !errors.Is(err, ErrNotEnrolled) {
		t.Errorf("no token: %v", err)
	}
	// The file cannot be written: the server is not asked, and the token stays good.
	token := e.token("vp-a")
	if _, err := Enrol(e.Context(), e.server, token, filepath.Join(t.TempDir(), "missing", "state.json"), e.Logger()); err == nil {
		t.Error("an enrolment without a place for the key")
	}
	if got := e.count(`select count(*)::text from vantages`); got != "0" {
		t.Errorf("%s vantage points", got)
	}
	path := e.stateFile()
	if _, err := Enrol(e.Context(), e.server, token, path, e.Logger()); err != nil {
		t.Fatal(err)
	}
	// The answer was lost, or the file. The same token does not help, and the message says what does.
	if _, err := Enrol(e.Context(), e.server, token, e.stateFile(), e.Logger()); err == nil || !strings.Contains(err.Error(), "revoke it") || strings.Contains(err.Error(), token) {
		t.Errorf("err = %v", err)
	}
	// A server that is not there yet is waited for.
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	server, err := url.Parse(gone.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if _, err := Enrol(ctx, server, token, e.stateFile(), e.Logger()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
}
