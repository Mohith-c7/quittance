package assets_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

// wantLedgerAgrees requires that the table of proofs says what the ledger says, that every run with an entry is the run of that
// entry, and that nothing is on the ledger that no run has.
func (e *env) wantLedgerAgrees(org uuid.UUID) {
	e.t.Helper()
	fromLedger := map[string]string{}
	verdicts := 0
	for _, entry := range e.Entries(org) {
		p, ok := entry.Predicate.(*evidence.OwnershipProof)
		if !ok {
			continue
		}
		switch p.Event {
		case evidence.OwnershipIssued:
			fromLedger[p.Domain] = "pending -"
		case evidence.OwnershipVerified, evidence.OwnershipRenewed:
			fromLedger[p.Domain] = "valid " + p.ValidUntil.Time().UTC().Format("2006-01-02 15:04:05")
		case evidence.OwnershipFailed, evidence.OwnershipExpired:
			_, until, _ := strings.Cut(fromLedger[p.Domain], " ")
			fromLedger[p.Domain] = string(p.Event) + " " + until
		case evidence.OwnershipSuspended:
			delete(fromLedger, p.Domain)
		}
		if p.Verdict != nil {
			verdicts++
			got := e.DB.QueryAdmin(e.t, fmt.Sprintf(`select concat_ws(' ', entry_seq, verdict, reason, applied) from runs where id = '%s'`, uuid.UUID(p.Verdict.RunID)))
			if want := fmt.Sprintf("%d %s %s t", entry.Seq, p.Verdict.Verdict, p.Verdict.Reason); got != want {
				e.t.Errorf("run of entry %d = %q, want %q", entry.Seq, got, want)
			}
		}
	}
	for domain, want := range fromLedger {
		if got := e.DB.QueryAdmin(e.t, fmt.Sprintf(`
			select coalesce((select p.state || ' ' || coalesce(to_char(p.expires_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS'), '-')
				from ownership_proofs p join domains d on d.id = p.domain_id where d.org_id = '%s' and d.name = '%s'), 'none')`, org, domain)); got != want {
			e.t.Errorf("%s: the table says %q, the ledger %q", domain, got, want)
		}
	}
	if got := e.DB.QueryAdmin(e.t, fmt.Sprintf(`select count(*)::text from domains where org_id = '%s'`, org)); got != fmt.Sprint(len(fromLedger)) {
		e.t.Errorf("%s domains, but the ledger has %d", got, len(fromLedger))
	}
	if got := e.DB.QueryAdmin(e.t, fmt.Sprintf(`select count(entry_seq)::text from runs where org_id = '%s'`, org)); got != fmt.Sprint(verdicts) {
		e.t.Errorf("%s runs have an entry, but %d entries have a verdict", got, verdicts)
	}
	if got := e.DB.QueryAdmin(e.t, fmt.Sprintf(`select count(*)::text from runs where org_id = '%s' and concluded_at is null`, org)); got != "0" {
		e.t.Errorf("%s runs are still open", got)
	}
	if got := e.DB.QueryAdmin(e.t, fmt.Sprintf(`select count(*)::text from runs where org_id = '%s' and verdict = 'exposed' and applied and entry_seq is null`, org)); got != "0" {
		e.t.Errorf("%s successful runs have no entry", got)
	}
}

// Whatever happens in whatever order (late and conflicting results, vantage points that come and go, another quorum in the
// middle of a run, domains that are removed and added again, proofs that end), the ledger verifies and the tables agree with it.
func TestQARandomHistoriesVerify(t *testing.T) {
	covered := map[evidence.OwnershipEventType]int{}
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			e := newEnv(t)
			r := rand.New(rand.NewPCG(seed, 3))
			orgs := []uuid.UUID{e.org, e.NewOrg(nil)}
			domains := map[uuid.UUID]map[string]string{orgs[0]: {}, orgs[1]: {}}
			type held struct {
				v   *fakevantage.Vantage
				job checks.Job
			}
			var late []held
			world := published // What most vantage points see at the moment.
			answer := func(h held) {
				reason := world
				if r.IntN(8) == 0 {
					reason = []recipes.Reason{published, absent, unclear}[r.IntN(3)]
				}
				if err := h.v.Answer(h.job, h.v.Result(reason)); err != nil {
					if _, refused := errors.AsType[*checks.Refusal](err); !refused && !errors.Is(err, checks.ErrUnknownVantage) {
						t.Fatalf("answer: %v", err)
					}
				}
			}
			sweep := func() {
				for _, e.org = range orgs {
					e.sweep()
				}
			}
			names := []string{"example.com", "a.example.com", "example.org"}
			enrolled := 3
			for range 700 {
				e.org = orgs[r.IntN(2)]
				name := names[r.IntN(len(names))]
				id := domains[e.org][name]
				if r.IntN(60) == 0 {
					world = []recipes.Reason{published, published, absent, absent, unclear}[r.IntN(5)]
				}
				switch n := r.IntN(100); {
				case n < 12 && id == "":
					domains[e.org][name] = e.add(name)
				case n < 1 && id != "":
					r2 := e.call(e.api.RemoveDomain, "", "", id)
					if r2.status != 204 {
						t.Fatalf("remove = %d %v", r2.status, r2.json)
					}
					delete(domains[e.org], name)
				case n < 25 && id != "":
					if a := e.call(e.api.CheckDomain, "", "", id); a.status >= 500 {
						t.Fatalf("check = %d", a.status)
					}
				case n < 26 && len(e.vantages) > 1:
					i := r.IntN(len(e.vantages))
					e.vantages[i].Revoke()
					e.vantages = append(e.vantages[:i:i], e.vantages[i+1:]...)
				case n < 29 && len(e.vantages) < 5:
					enrolled++
					e.vantages = append(e.vantages, e.Enrol(fmt.Sprintf("vp-%d", enrolled), evidence.Operator))
				case n < 30:
					q := [][2]int{{1, 1}, {2, 2}, {2, 3}, {2, 3}, {3, 5}}[r.IntN(5)]
					e.ChangePolicy(e.org, func(s *policy.Settings) { s.Policy.QuorumM, s.Policy.QuorumN = q[0], q[1] })
				case n < 36:
					sweep()
				case n < 40:
					e.Clock.Advance([]time.Duration{time.Second, 6 * time.Second, time.Minute, 5 * time.Minute, time.Hour, 20 * time.Hour, 24 * 24 * time.Hour}[r.IntN(7)])
				case n < 45 && len(late) > 0:
					i := r.IntN(len(late))
					answer(late[i])
					late = append(late[:i:i], late[i+1:]...)
				default:
					v := e.vantages[r.IntN(len(e.vantages))]
					e.Clock.Advance(6 * time.Second)
					if job := v.Lease(); job != nil {
						if h := (held{v, *job}); r.IntN(15) == 0 {
							late = append(late, h)
						} else {
							answer(h)
						}
					}
				}
			}
			// Nobody answers any more: every run comes to an end by itself.
			for range 4 {
				e.Clock.Advance(checks.RunTime / 2)
				for _, org := range orgs {
					if err := e.Checks.Sweep(e.Context(), org); err != nil {
						t.Fatal(err)
					}
				}
			}
			entries := 0
			for _, org := range orgs {
				e.wantLedgerAgrees(org)
				entries += e.Verify(org).Observations
				for _, p := range e.events(org) {
					covered[p.Event]++
				}
			}
			t.Logf("%d observations support entries; runs by verdict: %s", entries,
				e.DB.QueryAdmin(t, `select coalesce(string_agg(v || '=' || n, ' '), '') from (select verdict || '/' || reason || '/' || applied as v, count(*) as n from runs group by 1 order by 1) x`))
		})
	}
	t.Logf("events: %v", covered)
	for _, event := range []evidence.OwnershipEventType{
		evidence.OwnershipVerified, evidence.OwnershipRenewed, evidence.OwnershipFailed, evidence.OwnershipExpired, evidence.OwnershipSuspended,
	} {
		if covered[event] == 0 {
			t.Errorf("no history has the event %s", event)
		}
	}
}

// Everything at once, in two servers: vantage points that ask and answer, two schedulers, and people who add, check and remove
// domains. Nothing deadlocks or fails, no job is worked on twice at a time, and the ledger verifies.
func TestQAEverythingAtOnce(t *testing.T) {
	e := newEnv(t)
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Quotas.MinCheckSpacing = 10 })
	secondChecks := e.NewChecks(e.Clock)
	second := e.newAssets(secondChecks)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	loop := func(what string, fn func() error) {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := fn(); err != nil {
					t.Errorf("%s: %v", what, err)
					return
				}
			}
		})
	}
	var mu sync.Mutex
	holders, accepted := map[uuid.UUID]int{}, 0
	for _, v := range e.vantages {
		for _, s := range []*checks.Service{e.Checks, secondChecks} {
			loop(v.Name, func() error {
				job, err := s.Lease(ctx, v.ID, v.Report())
				if errors.Is(err, checks.ErrClock) || err == nil && job == nil {
					time.Sleep(5 * time.Millisecond)
					return nil // The clock of the test has moved on between the report and its receipt.
				}
				if err != nil {
					return err
				}
				mu.Lock()
				holders[job.ID]++
				twice := holders[job.ID] > 1
				mu.Unlock()
				if twice {
					return fmt.Errorf("job %s is leased twice", job.ID)
				}
				err = s.Accept(ctx, v.ID, v.Sign(*job, v.Result([]recipes.Reason{published, published, absent, unclear}[rand.IntN(4)]), nil))
				if refusal, ok := errors.AsType[*checks.Refusal](err); ok && refusal.Code == checks.RefusedNoLease {
					return nil // The deadline has passed.
				}
				if err == nil {
					mu.Lock()
					accepted++
					mu.Unlock()
				}
				return err
			})
		}
	}
	for _, s := range []interface {
		Sweep(context.Context, uuid.UUID) error
	}{e.Checks, secondChecks, e.assets, second} {
		loop("sweep", func() error { time.Sleep(10 * time.Millisecond); return s.Sweep(ctx, e.org) })
	}
	for i := range 4 {
		name := fmt.Sprintf("d%d.example", i)
		id, rounds := e.add(name), 0
		loop(name, func() error {
			rounds++
			time.Sleep(20 * time.Millisecond)
			a := e.call(e.api.CheckDomain, "", "", id)
			if rounds%15 == 0 {
				if a = e.call(e.api.RemoveDomain, "", "", id); a.status == 204 {
					a = e.call(e.api.AddDomain, "", fmt.Sprintf(`{"name":%q}`, name))
					if a.status == 201 {
						id = a.at("domain.id").(string)
					}
				}
			}
			if a.status >= 500 {
				return fmt.Errorf("answer = %d %v", a.status, a.json)
			}
			return nil
		})
	}
	// Leases last 90 seconds of this clock, and a worker takes far less than the 100 steps that this is.
	for range 200 {
		time.Sleep(50 * time.Millisecond)
		e.Clock.Advance(900 * time.Millisecond)
	}
	close(stop)
	wg.Wait()
	for range 3 {
		e.Clock.Advance(checks.RunTime)
		if err := e.Checks.Sweep(ctx, e.org); err != nil {
			t.Fatal(err)
		}
	}
	if accepted < 20 {
		t.Errorf("only %d results were accepted, so little was tested", accepted)
	}
	if got := e.DB.QueryAdmin(t, `select count(*)::text from observations`); got != fmt.Sprint(accepted) {
		t.Errorf("%s observations are stored, %d were accepted", got, accepted)
	}
	e.wantLedgerAgrees(e.org)
	t.Logf("%d results, %d observations support entries", accepted, e.Verify(e.org).Observations)
}

// A vantage point whose clock is off gets no job (ADR 0013), so nothing can come from the one that it has. It must not hold up the
// runs any more than one that has vanished (requirement E4.6), whose job is given up after checks.SilentAfter.
func TestQAWrongClockDoesNotStallARun(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	e.vantages[2].ClockOffset = 3 * time.Second
	e.Clock.Advance(time.Minute)
	e.call(e.api.CheckDomain, "", "", id).want(202, "")
	e.Clock.Advance(checks.StartDelay)
	e.vantages[0].Work(published)
	e.vantages[1].Work(published)
	started := e.Clock.Now()
	for e.Clock.Now().Sub(started) < checks.RunTime+time.Minute {
		if _, err := e.Checks.Lease(e.Context(), e.vantages[2].ID, e.vantages[2].Report()); !errors.Is(err, checks.ErrClock) {
			t.Fatalf("lease: %v", err)
		}
		e.sweep()
		if e.proof(id) == "proven true" {
			break
		}
		e.Clock.Advance(checks.ReportInterval)
	}
	if took := e.Clock.Now().Sub(started); took > 2*checks.SilentAfter {
		t.Errorf("two of three vantage points saw the record at once, but the proof took %s, because the third has a wrong clock", took)
	}
}

// ADR 0013, item 2: the checks of the hosts stop within about 26 hours of the removal of the record. The longest spacing that a policy
// can have is a day.
func TestQAProofFailsInTimeWithTheLongestSpacing(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	e.check(id, published)
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Quotas.MinCheckSpacing = 24 * 60 * 60 })
	removed := e.Clock.Now()
	for e.Clock.Now().Sub(removed) < 5*24*time.Hour && e.detail(id).at("domain.proof.checksAllowed") == true {
		e.Clock.Advance(10 * time.Minute)
		e.sweep()
		e.Clock.Advance(checks.StartDelay)
		for _, v := range e.vantages {
			if job := v.Lease(); job != nil {
				if err := v.Answer(*job, v.Result(absent)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if took := e.Clock.Now().Sub(removed); took > 30*time.Hour {
		t.Errorf("the hosts could still be checked %s after the record was removed", took.Round(time.Minute))
	}
}

// Names at the edge of a domain. Only the domain itself and names below it belong to it.
func TestQAHostnamesAtTheEdge(t *testing.T) {
	e := newEnv(t)
	id := e.add("example.com")
	for _, name := range []string{"example.com", "WWW.Example.COM.", "a.b.c.example.com", "_dmarc.example.com"} {
		e.call(e.api.AddHostname, "", fmt.Sprintf(`{"name":%q}`, name), id).want(201, "")
	}
	for _, name := range []string{
		"badexample.com", "example.com.evil.net", "com", "example.org", "www.example.com%00.evil.net", "*.example.com", "www..example.com",
		".example.com", "www.example.com/", "www.example.com:443", "http://www.example.com", "203.0.113.7", "www.example.com ", "",
	} {
		e.call(e.api.AddHostname, "", fmt.Sprintf(`{"name":%q}`, name), id).want(422, "validation_failed")
	}
	e.call(e.api.AddHostname, "", `{"name":"www.example.com"}`, id).want(409, "hostname_exists")
	// A domain of another organisation is unknown, whatever is asked of it.
	e.org = e.NewOrg(nil)
	e.call(e.api.AddHostname, "", `{"name":"x.example.com"}`, id).want(404, "not_found")
	e.call(e.api.CheckDomain, "", "", id).want(404, "not_found")
	e.call(e.api.RemoveDomain, "", "", id).want(404, "not_found")
	e.call(e.api.ListHostnames, "", "", id).want(404, "not_found")
}
