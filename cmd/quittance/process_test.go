package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/scheduler"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

// A test can run `quittance server` and `quittance vantage` as processes of their own: this test binary, started again with
// processVar. They are the real commands with these differences: their guard, still the strict policy, may reach the fakes of the
// test on loopback, they wait less between two questions, and a test can move their clock. "command" is any other command, with
// nothing replaced.
const (
	processVar   = "QUITTANCE_TEST_PROCESS"
	networkVar   = "QUITTANCE_TEST_NETWORK"
	argumentsVar = "QUITTANCE_TEST_ARGUMENTS"
)

// network is what a process has to know of the fake network.
type network struct {
	NameServers    []netip.AddrPort
	NameServerPort uint16
	// Targets are the other addresses that may be reached.
	Targets []netip.AddrPort
	// Clock is the file of a movedClock, or empty for that of the operating system.
	Clock string
	// Round is the time between two rounds of the scheduler, or 0 for that of the product.
	Round time.Duration
}

// movedClock is the clock of the operating system plus what a file says. All processes of a test read the same file, so the
// test can let a month pass for all of them at once.
type movedClock struct{ file string }

func (c movedClock) Now() time.Time {
	for range 1000 {
		content, err := os.ReadFile(c.file)
		// The number is there twice, so that a reader notices if it is being written.
		first, second, ok := strings.Cut(string(content), " ")
		moved, parseErr := strconv.ParseInt(first, 10, 64)
		if err == nil && ok && first == second && parseErr == nil {
			return time.Now().UTC().Add(time.Duration(moved))
		}
		time.Sleep(time.Millisecond)
	}
	panic("the clock of the test cannot be read") // Any other time would make the test lie.
}

// set makes the clock differ by d from now on.
func (c movedClock) set(d time.Duration) error {
	f, err := os.OpenFile(c.file, os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%019d %019d", int64(d), int64(d))
	return errors.Join(err, f.Close())
}

// testPoll makes vantage points ask often, so that the test does not wait for them.
const testPoll = 200 * time.Millisecond

func runTestProcess(name string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { // Windows has no signal that one process can send another. The end of the input is what stops this one.
		_, _ = io.Copy(io.Discard, os.Stdin)
		cancel()
	}()
	var n network
	if err := json.Unmarshal([]byte(os.Getenv(networkVar)), &n); err != nil {
		return err
	}
	if name == "command" {
		if code := run(ctx, strings.Split(os.Getenv(argumentsVar), "\n"), os.Getenv, os.Stdout, os.Stderr); code != 0 {
			os.Exit(code)
		}
		return nil
	}
	around := surroundings{poll: testPoll, clock: clock.Real{}, round: cmp.Or(n.Round, scheduler.Interval), newGuard: func(cfg config.Checks) (*netguard.Guard, error) {
		resolver, err := netguard.NewResolver(cfg.DNSResolvers)
		if err != nil {
			return nil, err
		}
		guard, err := netguard.New(fakenet.StrictWithAllow(slices.Concat(n.NameServers, n.Targets)...), resolver)
		if err != nil {
			return nil, err
		}
		return guard.WithHooksForTest(netguard.HooksForTest{NameServerPort: n.NameServerPort}), nil
	}}
	if n.Clock != "" {
		around.clock = movedClock{n.Clock}
	}
	switch name {
	case "server":
		cfg, err := config.LoadServer(os.Getenv)
		if err != nil {
			return err
		}
		return runServerWithin(ctx, startLimits{database: startupTimeout, ledgers: ledgerCheckTimeout}, cfg, newLogger(os.Stdout, cfg.LogLevel), false, around)
	case "vantage":
		cfg, err := config.LoadVantage(os.Getenv)
		if err != nil {
			return err
		}
		return runVantage(ctx, cfg, newLogger(os.Stdout, cfg.LogLevel), around)
	}
	return fmt.Errorf("unknown process %q", name)
}

// process is a command in a process of its own.
type process struct {
	t     *testing.T
	name  string
	cmd   *exec.Cmd
	input io.Closer
	logs  *syncBuffer // Standard output and standard error.
	ended chan error
}

func startProcess(t *testing.T, name string, n network, env map[string]string) *process {
	t.Helper()
	encoded, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := &process{t: t, name: name, cmd: exec.Command(self), logs: &syncBuffer{}, ended: make(chan error, 1)}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "QUITTANCE_") {
			p.cmd.Env = append(p.cmd.Env, kv)
		}
	}
	p.cmd.Env = append(p.cmd.Env, processVar+"="+name, networkVar+"="+string(encoded))
	for k, v := range env {
		p.cmd.Env = append(p.cmd.Env, k+"="+v)
	}
	p.cmd.Stdout, p.cmd.Stderr = p.logs, p.logs
	if p.input, err = p.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { p.ended <- p.cmd.Wait() }()
	t.Cleanup(p.kill)
	return p
}

// kill ends the process without letting it do anything, as a power failure does.
func (p *process) kill() {
	_ = p.cmd.Process.Kill() // It may have ended.
	p.wait()
}

// wait returns how the process has ended.
func (p *process) wait() error {
	p.t.Helper()
	select {
	case err := <-p.ended:
		p.ended <- err
		return err
	case <-time.After(time.Minute):
		p.t.Errorf("%s does not end:\n%s", p.name, p.logs)
		return nil
	}
}

func (p *process) stop() error { p.t.Helper(); _ = p.input.Close(); return p.wait() }

func (p *process) waitFor(text string) {
	p.t.Helper()
	p.t.Logf("waiting for %s", text)
	for deadline := time.Now().Add(time.Minute); !strings.Contains(p.logs.String(), text); time.Sleep(20 * time.Millisecond) {
		select {
		case err := <-p.ended:
			p.ended <- err
			p.t.Fatalf("%s has ended: %v\n%s", p.name, err, p.logs)
		default:
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: no %s after a minute:\n%s", p.name, text, p.logs)
		}
	}
}

// freePort returns an address on which a server can be started again after it was killed.
func freePort(t *testing.T) string {
	t.Helper()
	return fakenet.New(t).ClosedPort(1).String()
}

// The whole protocol between real processes: a server with the vantage point inside it, and three that run `quittance vantage`.
// They prove a domain in a fake DNS. Then one is killed during a job, one is stopped, one is revoked, and the server is killed,
// each in the middle of a run. Every run ends with a verdict, and at the end the offline verifier accepts the ledger.
func TestVantageProcesses(t *testing.T) {
	const canary = "canary-secret-in-the-zone"
	db, fake := testutil.NewDB(t), fakenet.New(t)
	servers := []*fakenet.DNSServer{fake.NameServer(2), fake.NameServer(3)}
	n := network{NameServers: []netip.AddrPort{servers[0].Addr(), servers[1].Addr()}, NameServerPort: servers[0].Addr().Port()}

	address := freePort(t)
	var logs []*syncBuffer // Of every process.
	start := func(name string, env map[string]string) *process {
		t.Helper()
		env[config.DNSResolversVar] = fake.Resolver().Addr().String()
		p := startProcess(t, name, n, env)
		logs = append(logs, p.logs)
		return p
	}
	startServerProcess := func() *process {
		t.Helper()
		p := start("server", map[string]string{
			config.DatabaseURLVar: db.RuntimeURL, config.MasterKeyVar: testutil.MasterKey('m'), config.SetupTokenVar: setupToken, config.ListenAddrVar: address,
		})
		p.waitFor(`"msg":"server started"`)
		return p
	}
	server := startServerProcess()
	a := &app{t: t, db: db, clk: clock.NewFake(time.Now()), doc: loadContract(t), logs: server.logs, url: "http://" + address}
	a.anonymous().do("POST", "/api/v1/setup", setupBody()).want(201, "")
	operator := a.signIn(adminEmail, adminPassword)
	org := uuid.MustParse(operator.do("GET", "/api/v1/session", nil).want(200, "").str("activeOrganization.id"))

	query := func(sql string, args ...any) string { t.Helper(); return db.QueryAdmin(t, sql, args...) }
	eventually := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				var all strings.Builder
				for _, l := range logs {
					for line := range strings.Lines(l.String()) {
						if !strings.Contains(line, `"msg":"http request"`) {
							all.WriteString(line)
						}
					}
				}
				t.Fatalf("not within a minute: %s\njobs: %s\n%s", what, query(`select coalesce(string_agg(concat_ws(' ', v.name, j.state, j.attempts), ', '), '') from jobs j join vantages v on v.id = j.vantage_id`), all.String())
			}
		}
	}

	// Enrolment. Each gets its token once and has its secrets in a file afterwards.
	var secretsSeen []string
	names := []string{"vp-1", "vp-2", "vp-3"}
	vantages, environments := map[string]*process{}, map[string]map[string]string{}
	ids := map[string]string{}
	for _, name := range names {
		token := operator.do("POST", "/api/v1/vantage-enrolment-tokens", map[string]any{"name": name}).want(201, "").str("token")
		env := map[string]string{
			config.VantageServerURLVar: a.url, config.VantageStateFileVar: filepath.Join(t.TempDir(), "state.json"), config.VantageEnrolmentTokenVar: token,
		}
		vantages[name] = start("vantage", env)
		vantages[name].waitFor(`"msg":"vantage point started"`)
		delete(env, config.VantageEnrolmentTokenVar) // It works without from now on.
		environments[name] = env
		var state struct{ VantageID, Credential, PrivateKey string }
		content, err := os.ReadFile(env[config.VantageStateFileVar])
		if err != nil || json.Unmarshal(content, &state) != nil || state.Credential == "" {
			t.Fatalf("state file: %v", err)
		}
		ids[name] = state.VantageID
		secretsSeen = append(secretsSeen, token, state.Credential, state.PrivateKey)
	}
	eventually("four vantage points that report", func() bool {
		return operator.do("GET", "/api/v1/vantages", nil).want(200, "").at("quorum.available") == 4.0
	})

	// Three of four take part, and all three agree.
	added := operator.do("POST", "/api/v1/domains", map[string]any{"name": "example.com"}).want(201, "")
	domain := added.str("domain.id")
	// publish makes every step of a check slow, one after the other: the name servers, their addresses, the record. A check then
	// takes long enough to be disturbed, and no answer comes near the 2 seconds after which it would count as missing.
	publish := func(delay time.Duration) {
		slow := func(reply fakenet.DNSReply) fakenet.DNSReply { reply.Delay = delay; return reply }
		fake.Resolver().Set("example.com", dns.TypeNS, slow(fakenet.Records("NS ns1.example.net.", "NS ns2.example.net.")))
		for i, s := range servers {
			name := fmt.Sprintf("ns%d.example.net", i+1)
			fake.Resolver().Set(name, dns.TypeA, slow(fakenet.Records("A "+s.Addr().Addr().String())))
			fake.Resolver().Set(name, dns.TypeAAAA, slow(fakenet.NoData()))
			s.Set(added.str("record.name"), dns.TypeTXT, slow(fakenet.Records(`TXT "`+added.str("record.value")+`"`, `TXT "`+canary+`"`)))
		}
	}
	publish(0)
	check := func() (runID string) {
		t.Helper()
		var r *response
		eventually("a run", func() bool { // The spacing of checks is 10 seconds.
			r = operator.do("POST", "/api/v1/domains/"+domain+"/checks", nil)
			return r.status == 202
		})
		return r.str("runningCheck.runId")
	}
	concluded := func(runID string) *response {
		t.Helper()
		var r *response
		eventually("a verdict", func() bool {
			r = operator.do("GET", "/api/v1/runs/"+runID, nil).want(200, "")
			return r.at("run.state") == "concluded"
		})
		return r
	}
	states := func(run *response) (out []string) {
		for _, item := range run.at("run.results").([]any) {
			result := item.(map[string]any)
			state := result["vantage"].(map[string]any)["name"].(string) + " " + result["state"].(string)
			if o, ok := result["observation"].(map[string]any); ok {
				state += " " + o["signature"].(string)
			}
			out = append(out, state)
		}
		return out
	}
	first := concluded(check())
	observed := states(first)
	if first.at("run.verdict") != "exposed" || first.at("run.reason") != "quorum" || first.at("run.netguard") != "enforced" || len(observed) != 3 ||
		slices.ContainsFunc(observed, func(s string) bool { return !strings.HasSuffix(s, "observed valid") }) {
		t.Fatalf("first run = %s", first.raw)
	}
	if got := operator.domain(domain).at("domain.proof.state"); got != "proven" {
		t.Errorf("proof = %v", got)
	}

	// From now on every vantage point takes part in every run, and the name servers are slow, so that a run can be disturbed.
	current := operator.do("GET", "/api/v1/policy", nil).want(200, "")
	changed := map[string]any{"version": current.at("version"), "policy": current.at("policy"), "quotas": current.at("quotas")}
	changed["policy"].(map[string]any)["quorumM"], changed["policy"].(map[string]any)["quorumN"] = 3, 4
	changed["quotas"].(map[string]any)["minCheckSpacingSeconds"] = 10
	operator.do("PUT", "/api/v1/policy", changed).want(200, "")
	publish(700 * time.Millisecond)
	disturb := func() (runID string) {
		t.Helper()
		runID = check()
		eventually("all four at work", func() bool {
			return query(`select count(*)::text from jobs where run_id = $1 and state = 'leased'`, runID) == "4"
		})
		return runID
	}
	// later does to one job what the passage of its lease does. The rules about time themselves are tested with a clock that can
	// be moved, in internal/checks.
	later := func(runID, vantage string, silent bool) {
		t.Helper()
		db.ExecAdmin(t, fmt.Sprintf(`update jobs set available_at = available_at - interval '2 minutes', leased_at = leased_at - interval '2 minutes',
			lease_expires_at = lease_expires_at - interval '2 minutes' where state = 'leased' and run_id = '%s' and vantage_id = (select id from vantages where name = '%s')`, runID, vantage))
		if silent {
			db.ExecAdmin(t, fmt.Sprintf(`update vantages set last_seen_at = last_seen_at - interval '2 minutes', clock_right_at = clock_right_at - interval '2 minutes' where name = '%s'`, vantage))
		}
	}
	want := func(run *response, verdict string, eligible float64, results ...string) {
		t.Helper()
		if got := states(run); run.at("run.verdict") != verdict || run.at("run.eligibleVantages") != eligible || !slices.Equal(got, results) {
			t.Errorf("run = %v with %v eligible: %q, want %s with %v: %q\n%s", run.at("run.verdict"), run.at("run.eligibleVantages"), got, verdict, eligible, results, run.raw)
		}
	}

	t.Log("a vantage point is killed during a job")
	run := disturb()
	vantages["vp-3"].kill()
	eventually("the results of the others", func() bool {
		return query(`select count(*)::text from observations where run_id = $1`, run) == "3"
	})
	later(run, "vp-3", true)
	want(concluded(run), "exposed", 4, "core observed valid", "vp-1 observed valid", "vp-2 observed valid", "vp-3 no_answer")
	vantages["vp-3"] = start("vantage", environments["vp-3"]) // The state file is enough.
	vantages["vp-3"].waitFor(`"msg":"vantage point started"`)
	eventually("its report", func() bool {
		return operator.do("GET", "/api/v1/vantages", nil).want(200, "").at("quorum.available") == 4.0
	})

	t.Log("a vantage point is stopped during a job and started again")
	run = disturb()
	if err := vantages["vp-1"].stop(); err != nil || !strings.Contains(vantages["vp-1"].logs.String(), `"msg":"vantage point stopped"`) {
		t.Errorf("stop: %v\n%s", err, vantages["vp-1"].logs)
	}
	if got := query(`select state || ' ' || attempts from jobs where run_id = $1 and vantage_id = $2::uuid`, run, ids["vp-1"]); got != "queued 1" {
		t.Errorf("its job is %s", got)
	}
	vantages["vp-1"] = start("vantage", environments["vp-1"])
	want(concluded(run), "exposed", 4, "core observed valid", "vp-1 observed valid", "vp-2 observed valid", "vp-3 observed valid")

	t.Log("the server is killed during a run and started again")
	run = disturb()
	server.kill()
	time.Sleep(3 * time.Second) // The vantage points finish their work and find nobody to give it to.
	server = startServerProcess()
	eventually("the results that were waiting", func() bool {
		return query(`select count(*)::text from observations where run_id = $1`, run) == "3"
	})
	later(run, "core", false) // The one inside the server has lost its work, and does it again.
	want(concluded(run), "exposed", 4, "core observed valid", "vp-1 observed valid", "vp-2 observed valid", "vp-3 observed valid")
	if got := query(`select attempts::text from jobs j join vantages v on v.id = j.vantage_id where run_id = $1 and v.name = 'core'`, run); got != "2" {
		t.Errorf("the job of the vantage point inside the server was leased %s times", got)
	}
	if got := query(`select count(*)::text from vantages where operator_class = 'built_in'`); got != "1" {
		t.Errorf("%s vantage points inside the server", got)
	}

	t.Log("a vantage point is revoked during a run")
	run = disturb()
	operator.do("DELETE", "/api/v1/vantages/"+ids["vp-2"], nil).want(204, "")
	want(concluded(run), "exposed", 3, "core observed valid", "vp-1 observed valid", "vp-2 revoked", "vp-3 observed valid")
	if err := vantages["vp-2"].wait(); err == nil || !strings.Contains(vantages["vp-2"].logs.String(), "it has been revoked") {
		t.Errorf("the revoked vantage point has ended with %v:\n%s", err, vantages["vp-2"].logs)
	}

	for _, p := range []*process{vantages["vp-1"], vantages["vp-3"], server} {
		if err := p.stop(); err != nil {
			t.Errorf("stop: %v\n%s", err, p.logs)
		}
	}

	// What others get: the ledger, which the verifier accepts, with every signed observation.
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	if err != nil {
		t.Fatal(err)
	}
	reader := &fakevantage.Installation{T: t, DB: db, Clock: a.clk, Logs: &fakevantage.Buffer{}}
	reader.Ledger = ledger.New(clock.Real{}, master, reader.Logger())
	if r := reader.Verify(org); r.Observations != 3+3+4+4+3 || len(r.Observers) != 4 || !r.NoIndependentObserver {
		t.Errorf("result = %+v", r)
	}
	var events []string
	for _, e := range reader.Entries(org) {
		if k, ok := e.Predicate.(*evidence.KeyEvent); ok {
			events = append(events, string(k.Event))
		}
	}
	if !slices.Equal(events, []string{"genesis", "vantage_enrolled", "vantage_enrolled", "vantage_enrolled", "vantage_enrolled", "vantage_revoked"}) {
		t.Errorf("key events = %q", events)
	}

	// The canary is in the zone beside the record. Nothing may have it, and nothing but the answers that hand them out may have
	// the secrets of the vantage points.
	places := map[string]string{
		"API answers":  a.answers.String(),
		"observations": query(`select string_agg(convert_from(decode(convert_from(envelope, 'UTF8')::jsonb->>'payload', 'base64'), 'UTF8'), '') from observations`),
		"ledger":       query(`select string_agg(convert_from(decode(convert_from(envelope, 'UTF8')::jsonb->>'payload', 'base64'), 'UTF8'), '') from ledger_entries`),
	}
	for i, l := range logs {
		places[fmt.Sprintf("log of process %d", i+1)] = l.String()
	}
	for _, table := range strings.Fields(query(`select string_agg(tablename, ' ') from pg_tables where schemaname = 'public'`)) {
		places["table "+table] = query(`select coalesce(string_agg(x::text, ''), '') from public.` + table + ` x`)
	}
	for place, text := range places {
		if strings.Contains(text, canary) {
			t.Errorf("%s: contains the canary", place)
		}
		for i, secret := range secretsSeen {
			isToken := i%3 == 0
			if strings.Contains(text, secret) && !(isToken && place == "API answers") {
				t.Errorf("%s: contains secret %d", place, i)
			}
		}
		if strings.HasPrefix(place, "log") && strings.Contains(text, `"level":"ERROR"`) && !strings.Contains(text, "does not accept vantage point") {
			t.Errorf("%s has errors:\n%s", place, text)
		}
	}
}
