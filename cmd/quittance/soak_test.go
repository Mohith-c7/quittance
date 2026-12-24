package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

// The soak test lets two servers, four vantage points and several organisations live through random months on a fake clock, with
// the real database, scheduler and leasing. Exposures come and go, observations are wrong or missing, people claim fixes that are
// none, records vanish from the DNS, policies change, vantage points go silent for days, and servers are cut off in the middle
// of whatever they do. Then the disturbances end, and every case has to reach the state that is true.
//
// Every ledger has to be accepted by the offline verifier. Besides, audit goes through it with rules of its own, written from
// ARCHITECTURE.md and the requirements E5 and E7, and compares it with what the vantage points of the test have really seen.
const (
	// soakVar is how long to go on with further histories, such as 30m. They are larger than the one of an ordinary test run,
	// which has to end in about a minute.
	soakVar     = "QUITTANCE_TEST_SOAK"
	soakSeedVar = "QUITTANCE_TEST_SOAK_SEED" // Begin with this one.
)

// enough is when a history may end before its time.
const enough = time.Minute

// scale is the size of a history.
type scale struct{ orgs, hosts, days int }

func TestSoak(t *testing.T) {
	size := scale{orgs: 2, hosts: 2, days: 62}
	var more time.Duration
	seed := uint64(time.Now().UnixNano())
	var err1, err2 error
	if v := os.Getenv(soakVar); v != "" {
		size = scale{orgs: 3, hosts: 3, days: 75}
		more, err1 = time.ParseDuration(v)
	}
	if v := os.Getenv(soakSeedVar); v != "" {
		seed, err2 = strconv.ParseUint(v, 10, 64)
	}
	if err := errors.Join(err1, err2); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); ; seed++ {
		// The servers work at the same time, so a seed repeats the events but not the order in which the servers get to them.
		if !t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) { newSoak(t, seed, size).run(size.days) }) || time.Since(start) >= more {
			return
		}
	}
}

type soak struct {
	*app
	t       *testing.T
	rnd     *rand.Rand
	servers []*soakServer
	guests  []*soakVantage
	orgs    []*soakOrg
	log     []observed
	sent    map[evidence.Digest]int // Index in log.
	calm    bool                    // No disturbances any more.
	did     map[string]int
}

// soakServer is a server. Its clock can be a little ahead of that of the database and of the other server.
type soakServer struct {
	work
	clk clock.Clock
}

type aheadClock struct {
	clock.Clock
	by time.Duration
}

func (c aheadClock) Now() time.Time { return c.Clock.Now().Add(c.by) }

type soakVantage struct {
	*fakevantage.Vantage
	silentUntil time.Time
}

type soakOrg struct {
	id        uuid.UUID
	slug      string
	key       *client
	domain    string
	published bool
	truth     map[string]bool // By host name: whether the port is open.
	noise     int             // In percent.
}

// observed is what a vantage point of the test has seen and signed.
type observed struct {
	org                  uuid.UUID
	job                  checks.Job
	outcome              evidence.Outcome
	leased, began, ended time.Time
}

func newSoak(t *testing.T, seed uint64, size scale) *soak {
	a, admin := newOrgApp(t)
	s := &soak{app: a, t: t, rnd: rand.New(rand.NewPCG(seed, 1)), sent: map[evidence.Digest]int{}, did: map[string]int{}}
	s.servers = []*soakServer{{work: a.work, clk: a.clk}, nil}
	s.restart(1)
	for i, v := range append(a.fake.EnrolThree(), a.fake.Enrol("vp-lagos", evidence.Operator)) {
		v.ClockOffset = time.Duration(i-1) * 300 * time.Millisecond
		s.guests = append(s.guests, &soakVantage{Vantage: v})
	}
	for i, slug := range []string{"first", "second", "third"}[:size.orgs] {
		if i > 0 {
			admin.switchTo(admin.addOrganization(slug))
		}
		_, secret := admin.addKey("soak", auth.Analyst)
		o := &soakOrg{
			id: uuid.MustParse(admin.do("GET", "/api/v1/session", nil).str("activeOrganization.id")), slug: slug, key: a.withKey(secret),
			published: true, truth: map[string]bool{}, noise: 5,
		}
		o.domain = o.key.addDomain(slug + ".example")
		s.orgs = append(s.orgs, o)
		for n := range size.hosts {
			host := fmt.Sprintf("host%d.%s.example", n, slug)
			o.truth[host] = s.chance(80)
			o.key.addFinding(portFinding(host, 5432))
		}
	}
	return s
}

func (s *soak) chance(percent int) bool { return s.rnd.IntN(100) < percent }

func (s *soak) upTo(d time.Duration) time.Duration { return time.Duration(s.rnd.Int64N(int64(d))) }

// restart replaces a server by one that has just started and knows only what is in the database.
func (s *soak) restart(i int) {
	s.t.Helper()
	clk := clock.Clock(s.clk)
	if i == 1 {
		clk = aheadClock{s.clk, 400 * time.Millisecond}
	}
	logger := slog.New(slog.NewJSONHandler(s.logs, nil))
	w, err := newWork(s.db.Store, clk, ledger.New(clk, s.master, logger), s.master, logger)
	if err != nil {
		s.t.Fatal(err)
	}
	s.servers[i] = &soakServer{work: w, clk: clk}
}

func (s *soak) run(days int) {
	begin, started := s.clk.Now(), time.Now()
	for s.clk.Now().Before(begin.AddDate(0, 0, days)) {
		if time.Since(started) > enough && s.clk.Now().After(begin.AddDate(0, 1, 0)) {
			break // The machine is busy with something else, and a month says enough.
		}
		s.disturb()
		s.step()
		if s.t.Failed() {
			return
		}
	}
	s.recover()
	entries := 0
	for _, o := range s.orgs {
		s.fake.Verify(o.id)
		entries += s.audit(o)
	}
	for line := range strings.Lines(s.logs.String()) {
		if strings.Contains(line, `"level":"ERROR"`) && !cutOff.MatchString(line) {
			s.t.Errorf("log: %s", line)
		}
	}
	s.t.Logf("%.0f days, %d entries, %d observations, %v", s.clk.Now().Sub(begin).Hours()/24, entries, len(s.log), s.did)
	// A history in which nothing happens proves nothing.
	for _, event := range []string{"closed_verified", "regression", "still_exposed", "verification_stalled", "watch_suspended", "watch_resumed", "cut off", "restart"} {
		if s.did[event] == 0 {
			s.t.Logf("no %s in this history", event)
		}
	}
	if s.did["closed_verified"] == 0 || s.did["regression"] == 0 || s.did["cut off"] == 0 {
		s.t.Error("the history has no closure, no regression or no failure of a server")
	}
}

// step lets the clock run until something is due, and usually a little further, because servers are late. Then everybody works.
func (s *soak) step() {
	s.did["step"]++
	now := s.clk.Now()
	next := now.Add(6 * time.Hour)
	for _, o := range s.orgs {
		if at := s.nextDue(o); at.Before(next) {
			next = at
		}
	}
	if next.Before(now.Add(time.Second)) {
		next = now.Add(time.Second)
	}
	switch n := s.rnd.IntN(100); {
	case n < 45:
		next = next.Add(s.upTo(20 * time.Second))
	case n < 80:
		next = next.Add(s.upTo(40 * time.Minute))
	case !s.calm:
		next = next.Add(s.upTo(4 * time.Hour))
	}
	s.clk.Set(next)
	s.vantages(true) // They have reported all the time.

	var wg sync.WaitGroup
	for _, server := range s.servers {
		if !s.calm && s.chance(10) {
			continue // It is down or hangs.
		}
		ctx, cancel := s.fragile(12, 60*time.Millisecond)
		wg.Go(func() {
			defer cancel()
			if err := server.scheduler.Round(ctx); err != nil && ctx.Err() == nil {
				s.t.Error(err)
			}
		})
	}
	wg.Wait()
	s.clk.Advance(checks.StartDelay + time.Second)
	s.vantages(false)
}

// fragile returns a context that, in so many percent of the cases, is cancelled at some moment within the time. Like the end of a
// process, that breaks the connection to the database wherever the work is.
func (s *soak) fragile(percent int, within time.Duration) (context.Context, context.CancelFunc) {
	if s.calm || !s.chance(percent) {
		return context.WithTimeout(s.t.Context(), time.Minute)
	}
	s.did["cut off"]++
	return context.WithTimeout(s.t.Context(), s.upTo(within))
}

// nextDue is when the scheduler or a vantage point has something to do for the organisation, or in a year.
func (s *soak) nextDue(o *soakOrg) (at time.Time) {
	s.t.Helper()
	if err := s.db.Store.TenantTx(s.t.Context(), o.id, func(ctx context.Context, tx store.Tx) error {
		return tx.QueryRow(ctx, `select coalesce(least(
			(select min(next_at) from cases where org_id = $1),
			(select min(next_check_at) from ownership_proofs p where org_id = $1
				and not exists (select from runs r where r.org_id = $1 and r.domain_id = p.domain_id and r.concluded_at is null)),
			(select min(case state when 'queued' then available_at else lease_expires_at end) from jobs where org_id = $1 and state in ('queued', 'leased'))
		), $2)`, o.id, s.clk.Now().AddDate(1, 0, 0)).Scan(&at)
	}); err != nil {
		s.t.Fatal(err)
	}
	return at.UTC()
}

// vantages lets every vantage point that is not silent report, or do all of its jobs.
func (s *soak) vantages(onlyReport bool) {
	s.t.Helper()
	for _, v := range s.guests {
		if s.clk.Now().Before(v.silentUntil) {
			continue
		}
		for range 100 {
			server := s.servers[s.rnd.IntN(len(s.servers))]
			report := v.Report()
			report.Busy = onlyReport
			ctx, cancel := s.fragile(1, 10*time.Millisecond)
			job, err := server.checks.Lease(ctx, v.ID, report)
			broken := ctx.Err() != nil
			cancel()
			if err != nil && !broken {
				s.t.Fatalf("lease: %v", err)
			}
			if job == nil {
				break
			}
			if !s.calm && s.chance(3) {
				continue // It takes the job and is never heard of again.
			}
			s.answer(server, v, *job)
		}
	}
}

func (s *soak) answer(server *soakServer, v *soakVantage, job checks.Job) {
	s.t.Helper()
	o := s.orgs[slices.IndexFunc(s.orgs, func(o *soakOrg) bool { return o.id == job.OrgID })]
	reason := recipes.ReasonConnectionRefused
	switch {
	case job.Recipe.ID == evidence.OwnershipRecipe && o.published:
		reason = recipes.ReasonValuePublished
	case job.Recipe.ID == evidence.OwnershipRecipe:
		reason = recipes.ReasonValueAbsent
	default:
		open := o.truth[job.Target]
		if !s.calm {
			switch n := s.rnd.IntN(100); {
			case n < o.noise:
				open = !open
			case n < 3*o.noise:
				reason = recipes.ReasonResolverFailure
			}
		}
		if open && reason != recipes.ReasonResolverFailure {
			reason = recipes.ReasonConnectionAccepted
		}
	}
	result := v.Result(reason)
	envelope := v.Sign(job, result, nil)
	parsed, err := evidence.ParseEnvelope(envelope)
	if err != nil {
		s.t.Fatal(err)
	}
	s.sent[parsed.Digest()] = len(s.log)
	s.log = append(s.log, observed{job.OrgID, job, evidence.Outcome(result.Outcome), s.clk.Now(), result.StartedAt, result.FinishedAt})
	for range 20 { // As the program of a vantage point does: again, with the same bytes, until there is an answer.
		ctx, cancel := s.fragile(4, 20*time.Millisecond)
		err = server.checks.Accept(ctx, v.ID, envelope)
		broken := ctx.Err() != nil
		cancel()
		refusal, refused := errors.AsType[*checks.Refusal](err)
		switch {
		case err == nil:
			return
		case refused && refusal.Code == checks.RefusedAhead:
			s.clk.Advance(250 * time.Millisecond)
		case broken && s.chance(20):
			return // Both have broken down.
		case !broken:
			s.t.Fatalf("a result was refused: %v", err)
		}
		server = s.servers[s.rnd.IntN(len(s.servers))]
	}
	s.t.Fatal("a result was not accepted")
}

// disturb changes the world, or lets a person do something.
func (s *soak) disturb() {
	o := s.orgs[s.rnd.IntN(len(s.orgs))]
	hosts := slices.Sorted(func(yield func(string) bool) {
		for host := range o.truth {
			if !yield(host) {
				return
			}
		}
	})
	host := hosts[s.rnd.IntN(len(hosts))]
	switch n := s.rnd.IntN(100); {
	case n < 5:
		o.truth[host] = !o.truth[host]
	case n < 25:
		s.person(o)
	case n < 40: // Nothing.
	case n < 44:
		o.key.addFinding(portFinding(host, 5432))
	case n < 47:
		o.published = !o.published || s.chance(30)
	case n < 49:
		s.changePolicy(o)
	case n < 52:
		s.guests[s.rnd.IntN(len(s.guests))].silentUntil = s.clk.Now().Add(s.upTo(72 * time.Hour))
	case n < 55:
		s.restart(1)
		s.did["restart"]++
	case n < 57:
		o.noise = []int{0, 2, 5, 10, 20}[s.rnd.IntN(5)]
	case n < 60 && !o.published:
		o.published = true
	}
}

func (s *soak) cases(o *soakOrg) []map[string]any {
	s.t.Helper()
	return o.key.do("GET", "/api/v1/cases?view=all&limit=200", nil).want(200, "").items()
}

// person does something with the cases of an organisation: usually the owner has fixed what is confirmed, sometimes they
// only believe so.
func (s *soak) person(o *soakOrg) {
	s.t.Helper()
	for _, c := range s.cases(o) {
		id, host := c["id"].(string), c["hostname"].(string)
		switch state := c["state"].(string); {
		case (state == "confirmed" || state == "remediating") && s.chance(60):
			if s.chance(75) {
				o.truth[host] = false
			}
			s.act(o, id, "fix-claims")
		case state == "confirmed" && s.chance(30):
			s.act(o, id, "work")
		case state == "remediating" && s.chance(20):
			s.act(o, id, "work-withdrawals")
		case state == "new" && c["reproduceStatus"] != "retrying":
			s.act(o, id, "reproductions")
		}
	}
}

// act asks for something that may be impossible now. It must not fail for any other reason.
func (s *soak) act(o *soakOrg, id, action string) {
	s.t.Helper()
	if r := o.key.act(id, action); r.status >= 300 && r.status != 409 && r.status != 429 {
		s.t.Errorf("%s = %d %s", r.what, r.status, r.raw)
	}
}

func (s *soak) changePolicy(o *soakOrg) {
	s.t.Helper()
	admin := s.signIn(adminEmail, adminPassword).switchTo(o.id.String())
	quorum := [][2]int{{1, 1}, {2, 2}, {2, 3}, {2, 3}, {3, 3}, {3, 4}}[s.rnd.IntN(6)]
	interval := s.rnd.IntN(3) * 3600
	body := admin.policy()
	for setting, value := range map[string]int{
		"policy.quorumM": quorum[0], "policy.quorumN": quorum[1], "policy.closureK": 1 + s.rnd.IntN(3),
		"policy.closureMinIntervalSeconds": interval, "policy.verificationWindowSeconds": interval + 3600*(3+s.rnd.IntN(90)),
		"policy.recheckIntervalSeconds": 3600 * (12 + s.rnd.IntN(60)), "quotas.minCheckSpacingSeconds": []int{10, 60, 600}[s.rnd.IntN(3)],
		"quotas.maxRunsPerHour": []int{600, 600, 3}[s.rnd.IntN(3)],
	} {
		body = changedPolicy(body, setting, value)
	}
	admin.do("PUT", "/api/v1/policy", body).want(200, "")
}

// recover ends all disturbances and lets the owners do what they are asked to. Everything has to come to rest where it belongs,
// whatever state the failures have left behind.
func (s *soak) recover() {
	s.t.Helper()
	s.calm = true
	for _, v := range s.guests {
		v.silentUntil = time.Time{}
	}
	for _, o := range s.orgs {
		o.published = true
	}
	begin := s.clk.Now()
	for steps := 0; ; steps++ {
		var open []string
		for _, o := range s.orgs {
			for _, c := range s.cases(o) {
				id, host, state := c["id"].(string), c["hostname"].(string), c["state"].(string)
				exposed := o.truth[host]
				switch {
				case exposed && (state == "confirmed" || state == "remediating"), !exposed && (state == "closed_verified" || state == "not_reproduced"):
					if c["block"] == nil {
						continue
					}
				case state == "confirmed" || state == "remediating":
					s.act(o, id, "fix-claims")
				case state == "not_reproduced":
					o.key.addFinding(portFinding(host, 5432))
				case state == "new" && (c["reproduceStatus"] == "exhausted" || c["reproduceStatus"] == "partially_observed"):
					s.act(o, id, "reproductions")
				}
				open = append(open, fmt.Sprintf("%s: %v, %s, exposed: %t, %v", host, state, c["reproduceStatus"], exposed, c["nextStep"]))
			}
		}
		if len(open) == 0 {
			return
		}
		if steps == 1000 || s.clk.Now().Sub(begin) > 40*24*time.Hour {
			s.t.Fatalf("after %d steps and %s without any disturbance these cases are not where they belong:\n%s", steps, s.clk.Now().Sub(begin), strings.Join(open, "\n"))
		}
		s.step()
	}
}
