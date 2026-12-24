package main

import (
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// stage is an installation of real processes: the server with the vantage point in it, and two that run `quittance vantage`. The
// test plays the owner of example.com, whose database and web server are open or closed, and moves the clock.
type stage struct {
	*app
	t *testing.T
	// near is the resolver of the server, far that of the other two vantage points. They answer alike, unless the test wants the
	// vantage points to see different things.
	near, far *fakenet.DNSServer
	authority *fakenet.DNSServer
	database  *fakenet.Door
	web       *fakenet.HTTPServer
	leaking   atomic.Bool // whether the web server gives out the file

	network      network
	clock        movedClock
	moved        time.Duration
	server       *process
	vantages     map[string]*process
	environments map[string]map[string]string
	processes    []*process
	admin        *client
	domain       string
	record       [2]string // Name and value of the TXT record.
}

func newStage(t *testing.T) *stage {
	t.Helper()
	fake := fakenet.New(t)
	s := &stage{t: t, vantages: map[string]*process{}, environments: map[string]map[string]string{}}
	s.near, s.far, s.authority, s.database = fake.Resolver(), fake.StartResolver(), fake.NameServer(2), fake.Door(3)
	s.web = fake.HTTPHandler(fakenet.Any(4), nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.leaking.Load() || r.URL.Path != "/.git/config" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "[core]\n\trepositoryformatversion = 0\n")
	}))
	for _, resolver := range []*fakenet.DNSServer{s.near, s.far} {
		resolver.Set("example.com", dns.TypeNS, fakenet.Records("NS ns1.example.net."))
		resolver.SetHost("ns1.example.net", s.authority.Addr().Addr().String())
		resolver.SetHost("db.example.com", s.database.Addr().Addr().String())
	}
	s.split(false)
	s.clock = movedClock{filepath.Join(t.TempDir(), "clock")}
	s.move(0)
	s.network = network{
		NameServers: []netip.AddrPort{s.authority.Addr()}, NameServerPort: s.authority.Addr().Port(),
		Targets: []netip.AddrPort{s.database.Addr(), s.web.Addr()}, Clock: s.clock.file, Round: 250 * time.Millisecond,
	}
	s.app = &app{t: t, db: testutil.NewDB(t), clk: clock.NewFake(time.Now()), doc: loadContract(t), url: "http://" + freePort(t)}
	s.startServer()
	s.anonymous().do("POST", "/api/v1/setup", setupBody()).want(201, "")
	s.signInAgain()
	for _, name := range []string{"vp-1", "vp-2"} {
		s.environments[name] = map[string]string{
			config.VantageServerURLVar: s.url, config.VantageStateFileVar: filepath.Join(t.TempDir(), "state.json"),
			config.VantageEnrolmentTokenVar: s.admin.do("POST", "/api/v1/vantage-enrolment-tokens", map[string]any{"name": name}).want(201, "").str("token"),
		}
		s.startVantage(name)
	}
	return s
}

func (s *stage) start(name string, resolver *fakenet.DNSServer, env map[string]string) *process {
	s.t.Helper()
	env[config.DNSResolversVar] = resolver.Addr().String()
	p := startProcess(s.t, name, s.network, env)
	s.processes = append(s.processes, p)
	return p
}

func (s *stage) startServer() {
	s.t.Helper()
	const month = "720h"
	s.server = s.start("server", s.near, map[string]string{
		config.DatabaseURLVar: s.db.RuntimeURL, config.MasterKeyVar: testutil.MasterKey('m'), config.SetupTokenVar: setupToken,
		config.ListenAddrVar: strings.TrimPrefix(s.url, "http://"), config.SessionIdleTimeoutVar: month, config.SessionAbsoluteTimeoutVar: month,
	})
	s.logs = s.server.logs
	s.server.waitFor(`"msg":"server started"`)
}

func (s *stage) startVantage(name string) {
	s.t.Helper()
	s.vantages[name] = s.start("vantage", s.far, s.environments[name])
	s.vantages[name].waitFor(`"msg":"vantage point started"`)
	s.reporting(1 + len(s.vantages))
}

func (s *stage) signInAgain() { s.admin = s.signIn(adminEmail, adminPassword) }

// move lets time pass for all processes.
func (s *stage) move(d time.Duration) {
	s.t.Helper()
	s.moved += d
	if err := s.clock.set(s.moved); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stage) query(sql string, args ...any) string {
	s.t.Helper()
	return s.db.QueryAdmin(s.t, sql, args...)
}

// until waits for something that the processes do by themselves. Every second it moves the clock by ten, because they wait for
// it now and then: a run starts five seconds after what it answers, and a host is checked once a minute. Any longer time the
// test has to let pass itself.
func (s *stage) until(what string, ok func() bool) {
	s.t.Helper()
	s.t.Logf("%s: waiting for %s", s.clock.Now().Format(time.DateTime), what)
	next := time.Now().Add(time.Second)
	for deadline := time.Now().Add(90 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			var logs strings.Builder
			for _, p := range s.processes {
				for line := range strings.Lines(p.logs.String()) {
					if !strings.Contains(line, `"msg":"http request"`) {
						logs.WriteString(p.name + ": " + line)
					}
				}
			}
			s.t.Fatalf("not within 90 seconds: %s\ncases: %s\nruns: %s\n%s", what,
				s.query(`select coalesce(string_agg(concat_ws(' ', id, state, clean_runs, undecided, running_run_id, next_at), E'\n'), '') from cases`),
				s.query(`select coalesce(string_agg(concat_ws(' ', purpose, created_at, concluded_at, verdict, reason), E'\n' order by created_at), '') from runs`), logs.String())
		}
		if time.Now().After(next) {
			s.move(10 * time.Second)
			next = time.Now().Add(time.Second)
		}
	}
}

// later lets a longer time pass, after which the vantage points count as silent until they have asked for work again. It waits for
// runs that are under way, whose leases would run out.
func (s *stage) later(d time.Duration, vantages int) {
	s.t.Helper()
	s.until("all runs to end", func() bool {
		return s.query(`select count(*)::text from runs where concluded_at is null`) == "0"
	})
	s.move(d)
	s.reporting(vantages)
}

func (s *stage) reporting(vantages int) {
	s.t.Helper()
	s.until(fmt.Sprintf("%d vantage points", vantages), func() bool {
		return s.admin.do("GET", "/api/v1/vantages", nil).want(200, "").at("quorum.available") == float64(vantages)
	})
}

// split makes the name of the web server unknown to the two vantage points elsewhere, or not.
func (s *stage) split(on bool) {
	s.near.SetHost("www.example.com", s.web.Addr().Addr().String())
	s.far.SetHost("www.example.com", s.web.Addr().Addr().String())
	if on {
		s.far.Set("www.example.com", dns.TypeA, fakenet.NXDomain())
		s.far.Set("www.example.com", dns.TypeAAAA, fakenet.NXDomain())
	}
}

func (s *stage) publish(on bool) {
	if on {
		s.authority.Set(s.record[0], dns.TypeTXT, fakenet.Records(`TXT "`+s.record[1]+`"`))
	} else {
		s.authority.Set(s.record[0], dns.TypeTXT, fakenet.NoData())
	}
}

func (s *stage) checkDomain() {
	s.t.Helper()
	before := s.query(`select count(*)::text from runs where purpose = 'ownership' and concluded_at is not null`)
	s.later(time.Minute, 3) // The spacing of checks.
	s.until("a check of the domain", func() bool {
		r := s.admin.do("POST", "/api/v1/domains/"+s.domain+"/checks", nil)
		return r.status == http.StatusAccepted
	})
	s.until("its result", func() bool {
		return s.query(`select count(*)::text from runs where purpose = 'ownership' and concluded_at is not null`) != before
	})
}

// is waits until a case has a state for a reason. The reason is that of the last change of its state.
func (s *stage) is(id, state, reason string) *response {
	s.t.Helper()
	var d *response
	s.until("the case to be "+state+" "+reason, func() bool {
		d = s.admin.getCase(id)
		return d.at("case.state") == state && (reason == "" || d.at("case.stateChange.reason") == reason)
	})
	return d
}

func (s *stage) cleanRuns(id string, n int) {
	s.t.Helper()
	s.until(fmt.Sprintf("%d clean runs", n), func() bool {
		d := s.admin.getCase(id)
		return d.at("case.state") == "verifying" && d.at("case.verification.cleanRuns") == float64(n)
	})
}

// lastRun returns the verdict, its reason and the outcomes of the last run of a case, by the name of the vantage point.
func (s *stage) lastRun(id string) string {
	s.t.Helper()
	return s.query(`select concat_ws(' ', r.verdict, r.reason, r.eligible_vantages) || ': ' || (
			select string_agg(v.name || ' ' || coalesce(convert_from(decode(convert_from(o.envelope, 'UTF8')::jsonb->>'payload', 'base64'), 'UTF8')::jsonb->'predicate'->>'outcome', j.state), ', ' order by v.name)
			from jobs j join vantages v on v.id = j.vantage_id left join observations o on o.job_id = j.id where j.run_id = r.id)
		from runs r where r.case_id = $1::uuid and r.concluded_at is not null order by r.created_at desc limit 1`, id)
}

// command runs another command of the program, in a process of its own, and returns what it prints and its exit code.
func (s *stage) command(env map[string]string, args ...string) (output string, code int) {
	s.t.Helper()
	env[argumentsVar] = strings.Join(args, "\n")
	p := startProcess(s.t, "command", network{}, env)
	_ = p.wait() // The exit code says it.
	return p.logs.String(), p.cmd.ProcessState.ExitCode()
}

// export makes a pack of everything, and checks it as its recipient does: with `quittance verify` and the fingerprint that the
// operator has read with `quittance key`.
func (s *stage) export() *verifier.Result {
	s.t.Helper()
	now := s.clock.Now()
	pack := s.admin.downloadPack(s.admin.createPack(period(now.AddDate(-1, 0, 0).Format(time.RFC3339), now.Add(time.Minute).Format(time.RFC3339))))
	path := filepath.Join(s.t.TempDir(), "pack.json")
	if err := os.WriteFile(path, pack.raw, 0o600); err != nil {
		s.t.Fatal(err)
	}
	keys, code := s.command(map[string]string{config.DatabaseURLVar: s.db.RuntimeURL}, "key", "first")
	fingerprint := regexp.MustCompile(`(?m)^  (\S+)  signs entries from 1 on, current key$`).FindStringSubmatch(keys)
	if code != 0 || fingerprint == nil {
		s.t.Fatalf("quittance key: exit code %d\n%s", code, keys)
	}
	output, code := s.command(map[string]string{}, "verify", path, "--trusted-key", fingerprint[1])
	if code != 0 || !strings.Contains(output, "VERIFIED") {
		s.t.Fatalf("quittance verify: exit code %d\n%s", code, output)
	}
	wrong := evidence.FormatFingerprint(evidence.Digest{})
	if output, code := s.command(map[string]string{}, "verify", path, "--trusted-key", wrong); code == 0 {
		s.t.Errorf("the pack is accepted with the key of somebody else:\n%s", output)
	}
	trusted, err := evidence.ParseFingerprint(fingerprint[1])
	if err != nil {
		s.t.Fatal(err)
	}
	result, err := verifier.Verify(pack.raw, verifier.Options{TrustedKey: &trusted})
	if err != nil {
		s.t.Fatal(err)
	}
	return result
}

// The whole product between real processes, over a month: a domain is proven, a file of a scanner is uploaded, two exposures are
// reproduced by the quorum, one fix is none, another is verified by three clean runs, although the server and a vantage point
// are killed on the way, the exposure comes back and is fixed again, and the recipient of the evidence accepts it. The second case
// goes the unhappy ways: vantage points that disagree, a proof that is lost, and an attempt that comes to nothing.
func TestTheClosureLoopBetweenProcesses(t *testing.T) {
	s := newStage(t)
	added := s.admin.do("POST", "/api/v1/domains", map[string]any{"name": "example.com"}).want(201, "")
	s.domain, s.record = added.str("domain.id"), [2]string{added.str("record.name"), added.str("record.value")}
	s.publish(true)

	// Both exposures are there. The file has a line about a host of somebody else, too.
	s.database.Open()
	s.leaking.Store(true)
	webURL := fmt.Sprintf("http://www.example.com:%d/.git/config", s.web.Addr().Port())
	upload := s.admin.upload(
		nucleiLine("redis-detect", "tcp", fmt.Sprintf("db.example.com:%d", s.database.Addr().Port())),
		nucleiLine("git-config", "http", webURL), nucleiLine("git-config", "http", "https://www.example.edu/.git/config"),
	).want(200, "")
	if upload.at("openedCases") != 2.0 || upload.at("rejected") != 1.0 {
		t.Fatalf("upload = %s", upload.raw)
	}
	// Nothing is checked before the domain is proven.
	if got := s.query(`select count(*)::text from runs where case_id is not null`); got != "0" {
		t.Fatalf("%s runs before the proof", got)
	}
	s.checkDomain()
	if got := s.admin.domain(s.domain).at("domain.proof.checksAllowed"); got != true {
		t.Fatalf("checksAllowed = %v", got)
	}
	ids := map[string]string{}
	for _, c := range s.admin.do("GET", "/api/v1/cases", nil).want(200, "").items() {
		ids[strings.TrimPrefix(c["title"].(string), "Claim of ")] = c["id"].(string)
	}
	database, web := ids["redis-detect"], ids["git-config"]
	s.is(database, "confirmed", "")
	s.is(web, "confirmed", "")
	for _, id := range []string{database, web} {
		if got := s.lastRun(id); got != "exposed quorum 3: core exposed, vp-1 exposed, vp-2 exposed" {
			t.Errorf("the reproduction: %s", got)
		}
	}

	t.Log("a fix that is none")
	s.admin.act(web, "fix-claims").want(200, "")
	s.later(time.Minute, 3)
	s.is(web, "confirmed", "still_exposed")

	t.Log("a fix that holds, while the server and a vantage point are killed")
	s.database.Close()
	s.admin.act(database, "fix-claims").want(200, "")
	s.cleanRuns(database, 1)
	runs := s.query(`select count(*)::text from runs where case_id = $1::uuid`, database)
	s.move(30 * time.Minute)
	s.until("a run under way", func() bool {
		return s.query(`select count(*)::text from runs where case_id = $1::uuid`, database) != runs
	})
	s.server.kill()
	s.move(2 * time.Minute) // The leases run out.
	s.startServer()
	s.reporting(3)
	s.cleanRuns(database, 2)
	s.vantages["vp-2"].kill()
	s.move(31 * time.Minute)
	closed := s.is(database, "closed_verified", "")
	if got := s.lastRun(database); !strings.HasPrefix(got, "not_exposed quorum 3: ") || strings.Count(got, "not_exposed") != 3 || !strings.Contains(got, "vp-2 abandoned") {
		t.Errorf("the last clean run: %s", got)
	}
	if n := len(closed.at("closure.runEntries").([]any)); n != 3 {
		t.Errorf("the closure rests on %d runs", n)
	}
	s.startVantage("vp-2")
	first := s.export()
	if i := slices.IndexFunc(first.Cases, func(c verifier.CaseSummary) bool { return c.ID.String() == database }); i < 0 || first.Cases[i].State != evidence.StateClosedVerified {
		t.Errorf("the pack says %+v", first.Cases)
	}

	t.Log("the exposure comes back")
	s.later(24*time.Hour, 3)
	s.until("a clean re-check", func() bool {
		return s.query(`select count(*)::text from runs where purpose = 'regression' and verdict = 'not_exposed' and applied`) == "1"
	})
	s.database.Open()
	s.later(24*time.Hour, 3)
	if d := s.is(database, "confirmed", ""); d.at("case.stateChange.event") != "regression" {
		t.Errorf("case = %s", d.raw)
	}

	t.Log("the second fix")
	s.database.Close()
	s.admin.act(database, "fix-claims").want(200, "")
	s.later(time.Minute, 3)
	for n := 1; n <= 2; n++ {
		s.cleanRuns(database, n)
		s.later(31*time.Minute, 3)
	}
	if d := s.is(database, "closed_verified", ""); d.at("case.fixAttempts") != 2.0 {
		t.Errorf("case = %s", d.raw)
	}

	t.Log("the vantage points disagree")
	s.split(true)
	s.admin.act(web, "fix-claims").want(200, "")
	s.until("a run without a result", func() bool { return strings.HasPrefix(s.lastRun(web), "inconclusive split 3: ") })
	if d := s.is(web, "verifying", ""); d.at("case.verification.cleanRuns") != 0.0 {
		t.Errorf("case = %s", d.raw)
	}

	t.Log("the proof is lost and comes back")
	s.publish(false)
	for range 3 {
		s.checkDomain()
	}
	suspended := func(want string) func() bool {
		return func() bool {
			return s.query(`select count(*)::text from cases where suspended_seq is not null`) == want
		}
	}
	s.until("the end of the checks", suspended("2"))
	runs = s.query(`select count(*)::text from runs where case_id is not null`)
	ownership := s.query(`select count(*)::text from runs where purpose = 'ownership'`)
	s.later(6*time.Hour, 3)
	s.until("the check of the domain that is due", func() bool { // The scheduler has had its turn then.
		return s.query(`select count(*)::text from runs where purpose = 'ownership'`) != ownership
	})
	if got := s.query(`select count(*)::text from runs where case_id is not null`); got != runs {
		t.Errorf("%s runs of cases, %s before the proof was lost", got, runs)
	}
	s.is(web, "verifying", "")
	s.publish(true)
	s.checkDomain()
	s.until("the checks to go on", suspended("0"))

	t.Log("an attempt whose week is over")
	s.later(8*24*time.Hour, 3)
	s.is(web, "confirmed", "verification_stalled")
	s.until("the re-check that was due", func() bool {
		return s.admin.getCase(database).at("case.lastRun.purpose") == "regression"
	})

	result := s.export()
	states := map[string]string{}
	for _, c := range result.Cases {
		states[c.ID.String()] = string(c.State)
	}
	if states[database] != "closed_verified" || states[web] != "confirmed" || len(result.Observers) != 3 {
		t.Errorf("the pack says %+v by %d observers", states, len(result.Observers))
	}
	for _, p := range []*process{s.vantages["vp-1"], s.vantages["vp-2"], s.server} {
		if err := p.stop(); err != nil {
			t.Errorf("stop: %v\n%s", err, p.logs)
		}
	}
	for _, p := range s.processes {
		for line := range strings.Lines(p.logs.String()) {
			// A result that was ready when the server was killed comes after the lease has run out, and is refused.
			if strings.Contains(line, `"level":"ERROR"`) && !strings.Contains(line, "lease_expired") {
				t.Errorf("%s: %s", p.name, line)
			}
		}
	}
}
