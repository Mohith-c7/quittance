package checks_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

func TestMain(m *testing.M) { testutil.Main(m) }

const target = "www.example.com"

// owner stands for the packages above: it decides about targets and takes the verdicts.
type owner struct {
	mu sync.Mutex
	// denied are the targets that may not be checked.
	denied map[string]bool
	// conclude, if set, replaces the handler that applies every verdict without an entry.
	conclude    func(context.Context, store.Tx, *ledger.Writer, *checks.Conclusion) (checks.Effect, error)
	conclusions []checks.Conclusion
}

func (o *owner) AuthoriseTarget(_ context.Context, _ store.Tx, _ uuid.UUID, s checks.Subject) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.denied[s.Target] {
		return fmt.Errorf("%w: denied by the test", checks.ErrNotAuthorised)
	}
	return nil
}

func (o *owner) ConcludeRun(ctx context.Context, tx store.Tx, w *ledger.Writer, c *checks.Conclusion) (checks.Effect, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	effect := checks.Effect{Applied: true}
	if o.conclude != nil {
		var err error
		if effect, err = o.conclude(ctx, tx, w, c); err != nil {
			return effect, err
		}
	}
	o.conclusions = append(o.conclusions, *c)
	return effect, nil
}

func (o *owner) deny(target string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.denied[target] = true
}

type env struct {
	*fakevantage.Installation
	t     *testing.T
	owner *owner
	org   uuid.UUID
}

// relaxed quotas, so that tests of other rules do not meet them.
func unlimited(s *policy.Settings) { s.Quotas.MinCheckSpacing = 10 }

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{Installation: fakevantage.New(t), t: t, owner: &owner{denied: map[string]bool{}}}
	e.register(e.Checks)
	e.org = e.NewOrg(unlimited)
	return e
}

func (e *env) register(s *checks.Service) {
	s.SetAuthority(e.owner)
	for _, p := range []evidence.Purpose{evidence.PurposeReproduce, evidence.PurposeVerifyFix, evidence.PurposeRegression} {
		s.Handle(p, e.owner)
	}
}

func portCheck(target string) checks.Request {
	return checks.Request{
		Subject: checks.Subject{Purpose: evidence.PurposeReproduce, Target: target, Params: []byte(`{"port": 6379}`), CaseID: uuid.NewV7()},
		Recipe:  evidence.Recipe{ID: "tcp.port_open", Version: 1}, Attempt: 1, AnswersState: "new",
	}
}

// try creates a run that answers the last entry.
func (e *env) try(org uuid.UUID, req checks.Request) (id uuid.UUID, err error) {
	err = e.Write(org, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		if req.AnswersSeq == 0 {
			req.AnswersSeq = w.Head().Seq
		}
		id, err = e.Checks.Create(ctx, tx, w, req)
		return err
	})
	return id, err
}

func (e *env) create(org uuid.UUID, req checks.Request) uuid.UUID {
	e.t.Helper()
	id, err := e.try(org, req)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// ready creates a run and waits until its jobs can be leased.
func (e *env) ready(target string) uuid.UUID {
	e.t.Helper()
	id := e.create(e.org, portCheck(target))
	e.Clock.Advance(checks.StartDelay)
	return id
}

func (e *env) sweep() {
	e.t.Helper()
	if err := e.Checks.Sweep(e.Context(), e.org); err != nil {
		e.t.Fatal(err)
	}
}

// run describes a run: "running", or its verdict, its reason, the number of eligible vantage points and whether it was
// applied.
func (e *env) run(id uuid.UUID) string {
	e.t.Helper()
	return e.DB.QueryAdmin(e.t, `
		select case when concluded_at is null then 'running' else concat_ws(' ', verdict, reason, eligible_vantages, applied) end
		from runs where id = $1`, id)
}

func (e *env) want(id uuid.UUID, want string) {
	e.t.Helper()
	if got := e.run(id); got != want {
		e.t.Errorf("run = %q, want %q", got, want)
	}
}

// jobs returns the states of the jobs of a run by the name of the vantage point.
func (e *env) jobs(id uuid.UUID) string {
	e.t.Helper()
	return e.DB.QueryAdmin(e.t, `select coalesce(string_agg(j.state, ' ' order by v.name), '') from jobs j join vantages v on v.id = j.vantage_id where run_id = $1`, id)
}

func wantRefusal(t *testing.T, err error, code checks.RefusalCode) {
	t.Helper()
	if r, ok := errors.AsType[*checks.Refusal](err); !ok || r.Code != code {
		t.Errorf("error = %v, want %s", err, code)
	}
}

func TestRunFromCreationToVerdict(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	id := e.create(e.org, portCheck(target))
	if got := e.DB.QueryAdmin(t, `select concat_ws('|', purpose, target, recipe, recipe_version, params, answers_state, answers_seq, quorum_m, quorum_n) from runs`); got !=
		`reproduce|www.example.com|tcp.port_open|1|{"port":6379,"controlPorts":[80,443]}|new|6|2|3` {
		t.Errorf("run = %s", got)
	}
	if got := e.jobs(id); got != "queued queued queued" {
		t.Errorf("jobs = %s", got)
	}
	// Not before the clocks can differ from the entry that the run answers.
	e.Clock.Advance(checks.StartDelay - time.Millisecond)
	if job := vantages[0].Lease(); job != nil {
		t.Errorf("a job was leased too early: %+v", job)
	}
	e.Clock.Advance(time.Millisecond)
	raw := map[uuid.UUID][]byte{}
	for i, reason := range []recipes.Reason{recipes.ReasonConnectionAccepted, recipes.ReasonConnectionRefused, recipes.ReasonConnectionAccepted} {
		job := vantages[i].MustLease()
		if job.RunID != id || job.OrgID != e.org || job.VantageID != vantages[i].ID || job.Target != target || string(job.Params) != `{"port":6379,"controlPorts":[80,443]}` ||
			!job.LeaseExpiresAt.Equal(e.Clock.Now().Add(checks.LeaseTime)) {
			t.Errorf("job = %+v", job)
		}
		if second := vantages[i].Lease(); second != nil {
			t.Errorf("%s gets a second job: %+v", vantages[i].Name, second)
		}
		e.want(id, "running")
		raw[job.ID] = vantages[i].Sign(job, vantages[i].Result(reason), nil)
		if err := e.Checks.Accept(e.Context(), vantages[i].ID, raw[job.ID]); err != nil {
			t.Fatal(err)
		}
	}
	e.want(id, "exposed quorum 3 t")
	if got := e.jobs(id); got != "answered answered answered" {
		t.Errorf("jobs = %s", got)
	}
	// The bytes are those that were sent.
	for jobID, sent := range raw {
		if got := e.DB.QueryAdmin(t, `select encode(envelope, 'base64') from observations where job_id = $1`, jobID); strings.ReplaceAll(got, "\n", "") != base64.StdEncoding.EncodeToString(sent) {
			t.Errorf("the stored envelope of job %s differs", jobID)
		}
	}
	if len(e.owner.conclusions) != 1 {
		t.Fatalf("%d conclusions", len(e.owner.conclusions))
	}
	c := e.owner.conclusions[0]
	block, err := c.Verdict(evidence.EntryHeader{RecordedAt: evidence.At(e.Clock.Now())})
	if err != nil || block.EligibleVantages != 3 || len(block.Observations) != 3 || block.Policy != (evidence.QuorumPolicy{M: 2, N: 3}) ||
		c.AnswersState != "new" || c.AnswersSeq != 6 || len(c.Run.Observations) != 3 || c.Run.Verdict != evidence.Exposed {
		t.Errorf("conclusion = %+v, %+v, %v", c, block, err)
	}
	if _, err := c.Verdict(evidence.EntryHeader{RecordedAt: evidence.At(e.Clock.Now().Add(-time.Microsecond))}); err == nil {
		t.Error("an entry from before the end of the observations gets the verdict")
	}
}

func TestVerdictsFollowTheQuorum(t *testing.T) {
	accepted, refused, unknown := recipes.ReasonConnectionAccepted, recipes.ReasonConnectionRefused, recipes.ReasonHostUnreachable
	e := newEnv(t)
	vantages := e.EnrolThree()
	for i, tt := range []struct {
		reasons []recipes.Reason
		want    string
	}{
		{[]recipes.Reason{refused, refused, refused}, "not_exposed quorum 3 t"},
		{[]recipes.Reason{refused, refused, unknown}, "not_exposed quorum 3 t"},
		{[]recipes.Reason{refused, refused, accepted}, "inconclusive split 3 t"},
		{[]recipes.Reason{refused, unknown, unknown}, "inconclusive insufficient_results 3 t"},
	} {
		id := e.ready(fmt.Sprintf("h%d.example.com", i))
		for j, v := range vantages {
			v.Work(tt.reasons[j])
		}
		e.want(id, tt.want)
	}
}

func TestCreateRefuses(t *testing.T) {
	e := newEnv(t)
	e.owner.deny("denied.example.com")
	for name, change := range map[string]func(*checks.Request){
		"purpose without a handler":   func(r *checks.Request) { r.Purpose, r.Recipe.ID = evidence.PurposeOwnership, evidence.OwnershipRecipe },
		"ownership recipe for a case": func(r *checks.Request) { r.Recipe.ID = evidence.OwnershipRecipe },
		"unknown recipe":              func(r *checks.Request) { r.Recipe.ID = "tcp.port_closed" },
		"unknown version":             func(r *checks.Request) { r.Recipe.Version = 2 },
		"parameters":                  func(r *checks.Request) { r.Params = []byte(`{"port":0}`) },
		"IP address with a port":      func(r *checks.Request) { r.Target = "192.0.2.1:80" },
		"denied target":               func(r *checks.Request) { r.Target = "denied.example.com" },
		"quorum without a majority":   func(r *checks.Request) { r.Quorum = evidence.QuorumPolicy{M: 1, N: 2} },
		"entry that does not exist":   func(r *checks.Request) { r.AnswersSeq = 99 },
	} {
		req := portCheck(target)
		change(&req)
		_, err := e.try(e.org, req)
		if err == nil {
			t.Errorf("%s: a run was created", name)
		}
		if (name == "denied target") != errors.Is(err, checks.ErrNotAuthorised) {
			t.Errorf("%s: %v", name, err)
		}
		if _, ok := errors.AsType[*recipes.ParamError](err); (name == "parameters") != ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := e.DB.QueryAdmin(t, `select count(*)::text from runs`); got != "0" {
		t.Errorf("%s runs", got)
	}
}

func TestLimitsOfRuns(t *testing.T) {
	e := newEnv(t)
	e.ChangePolicy(e.org, func(s *policy.Settings) {
		s.Quotas.MinCheckSpacing, s.Quotas.MaxRunsPerHour, s.Quotas.MaxPendingRuns = 60, 4, 2
	})
	refused := func(req checks.Request, limit checks.Limit, retry time.Duration) {
		t.Helper()
		_, err := e.try(e.org, req)
		if l, ok := errors.AsType[*checks.LimitError](err); !ok || l.Limit != limit || l.RetryAfter != retry {
			t.Errorf("error = %v, want %s after %s", err, limit, retry)
		}
	}
	first := portCheck(target)
	id := e.create(e.org, first) // 0:00
	if _, err := e.try(e.org, first); !errors.Is(err, checks.ErrRunning) {
		t.Errorf("a second run of the case: %v", err)
	}
	e.Clock.Advance(20 * time.Second)
	refused(portCheck(target), checks.LimitSpacing, 40*time.Second) // Another case about the same host.
	e.sweep()                                                       // No vantage point, so the run ends.
	e.want(id, "inconclusive insufficient_vantages 0 t")
	refused(first, checks.LimitSpacing, 40*time.Second)
	e.Clock.Advance(40 * time.Second)
	e.create(e.org, first)                      // 1:00
	e.create(e.org, portCheck("a.example.com")) // 1:00
	refused(portCheck("b.example.com"), checks.LimitQuota, time.Minute)
	e.sweep()
	e.create(e.org, portCheck("b.example.com")) // 1:00, the fourth in this hour
	e.sweep()
	e.Clock.Advance(9 * time.Minute)
	refused(portCheck("c.example.com"), checks.LimitQuota, 50*time.Minute) // Until the first is an hour old.
	other := e.NewOrg(nil)
	e.create(other, portCheck(target)) // The limits of one organisation are not those of another.
	e.Clock.Advance(50 * time.Minute)
	e.create(e.org, portCheck("c.example.com"))
}

// Many requests at once do not get past the limits.
func TestLimitsHoldUnderConcurrency(t *testing.T) {
	e := newEnv(t)
	e.ChangePolicy(e.org, func(s *policy.Settings) { s.Quotas.MaxPendingRuns = 3 })
	same := portCheck(target)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			req := same
			if i%2 == 0 {
				req = portCheck(fmt.Sprintf("h%d.example.com", i))
			}
			_, err := e.try(e.org, req)
			_, limited := errors.AsType[*checks.LimitError](err)
			if err != nil && !limited && !errors.Is(err, checks.ErrRunning) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := e.DB.QueryAdmin(t, `select count(*) || ' ' || max(n) from (select count(*) n from runs group by target) x`); got != "3 1" {
		t.Errorf("runs, most for one target = %s", got)
	}
}

func TestRunsUseAtMostNVantagePoints(t *testing.T) {
	e := newEnv(t)
	byID := map[uuid.UUID]*fakevantage.Vantage{}
	for i := range 6 {
		v := e.Enrol(fmt.Sprintf("vp-%d", i), evidence.Operator)
		byID[v.ID] = v
		if i > 0 { // vp-0 does not report.
			v.Lease()
		}
	}
	used := map[string]int{}
	for i := range 12 {
		id := e.create(e.org, portCheck(fmt.Sprintf("h%d.example.com", i)))
		names := strings.Fields(e.DB.QueryAdmin(t, `select string_agg(v.name, ' ') from jobs j join vantages v on v.id = j.vantage_id where run_id = $1`, id))
		if len(names) != 3 {
			t.Errorf("a run asks %q", names)
		}
		for _, n := range names {
			used[n]++
		}
	}
	if len(used) != 5 || used["vp-0"] != 0 {
		t.Errorf("used = %v, want the five that report", used)
	}
	// The number of eligible ones is not limited by N, and three answers are enough.
	e.Clock.Advance(checks.StartDelay)
	for _, v := range byID {
		for job := v.Lease(); job != nil; job = v.Lease() {
			if err := v.Answer(*job, v.Result(recipes.ReasonConnectionRefused)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := e.DB.QueryAdmin(t, `select string_agg(distinct concat_ws(' ', verdict, eligible_vantages), ', ') from runs`); got != "not_exposed 6" {
		t.Errorf("verdicts = %s", got)
	}
}

func TestLeasesExpireAndAreBounded(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	id := e.ready(target)
	v := vantages[0]
	job := v.MustLease()
	for attempt := 2; attempt <= checks.MaxAttempts; attempt++ {
		e.Clock.Advance(checks.LeaseTime - time.Microsecond)
		if again := v.Lease(); again != nil {
			t.Fatalf("leased again while the lease lasts: %+v", again)
		}
		e.Clock.Advance(time.Microsecond)
		// The result of the old lease comes too late, whether or not there is a new one.
		wantRefusal(t, v.Answer(job, v.Result(recipes.ReasonConnectionAccepted)), checks.RefusedNoLease)
		if again := v.MustLease(); again.ID != job.ID {
			t.Fatalf("another job: %+v", again)
		}
	}
	e.Clock.Advance(checks.LeaseTime)
	if again := v.Lease(); again != nil {
		t.Errorf("attempt %d: %+v", checks.MaxAttempts+1, again)
	}
	e.sweep()
	// The two others have never reported, so nobody waits for them either.
	if got := e.jobs(id); got != "abandoned abandoned abandoned" {
		t.Errorf("jobs = %s", got)
	}
	e.want(id, "inconclusive insufficient_results 3 t")
}

func TestReturnedLeases(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	a, b := vantages[0], vantages[1]
	id := e.ready(target)
	for _, v := range vantages[1:] {
		v.Work(recipes.ReasonConnectionRefused)
	}
	give := func(v *fakevantage.Vantage, job checks.Job) {
		t.Helper()
		if err := e.Checks.Return(e.Context(), v.ID, job.OrgID, job.ID, job.Attempt); err != nil {
			t.Fatal(err)
		}
	}
	first := a.MustLease()
	give(b, first) // Not its lease.
	if job := a.Lease(); job != nil {
		t.Errorf("a job that is leased was leased again: %+v", job)
	}
	give(a, first)
	if err := a.Answer(first, a.Result(recipes.ReasonConnectionRefused)); err == nil {
		t.Error("a result was accepted without a lease")
	}
	second := a.MustLease() // At once, without waiting for the lease to run out.
	give(a, second)
	give(a, second)
	e.want(id, "running")
	// Each lease counts, so a vantage point cannot hold up a run by giving its job back again and again.
	third := a.MustLease()
	give(a, third)
	e.want(id, "not_exposed quorum 3 t")
	if got := e.jobs(id); got != "abandoned answered answered" {
		t.Errorf("jobs = %s", got)
	}
	give(a, third)
	give(a, checks.Job{OrgID: uuid.NewV7(), ID: uuid.NewV7()})
}

// A vantage point that has enough to do reports without getting more.
func TestBusyReport(t *testing.T) {
	e := newEnv(t)
	v := e.Enrol("vp-a", evidence.Operator)
	e.ready(target)
	e.Clock.Advance(time.Minute)
	r := v.Report()
	r.Busy = true
	if job, err := e.Checks.Lease(e.Context(), v.ID, r); job != nil || err != nil {
		t.Errorf("job = %v, %v", job, err)
	}
	if got := e.DB.QueryAdmin(t, `select (last_seen_at = $1)::text from vantages`, e.Clock.Now()); got != "true" {
		t.Error("the report was not recorded")
	}
	v.MustLease()
}

func TestSilentVantagePointsDoNotStallARun(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	id := e.ready(target)
	vanished := vantages[2].MustLease()
	vantages[0].Work(recipes.ReasonConnectionRefused)
	vantages[1].Work(recipes.ReasonConnectionRefused)
	e.want(id, "running")
	e.Clock.Advance(checks.LeaseTime - time.Second)
	e.sweep()
	e.want(id, "running") // It may still answer.
	e.Clock.Advance(time.Second)
	e.sweep()
	e.want(id, "not_exposed quorum 3 t")
	if got := e.jobs(id); got != "answered answered abandoned" {
		t.Errorf("jobs = %s", got)
	}
	wantRefusal(t, vantages[2].Answer(vanished, vantages[2].Result(recipes.ReasonConnectionAccepted)), checks.RefusedNoLease)
	e.want(id, "not_exposed quorum 3 t")
}

// A vantage point that is busy with other work reports, so its jobs wait. The deadline of the run ends that.
func TestDeadlineEndsARun(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	id := e.ready(target)
	vantages[0].Work(recipes.ReasonConnectionAccepted)
	report := func() {
		r := vantages[1].Report()
		r.Busy = true
		if job, err := e.Checks.Lease(e.Context(), vantages[1].ID, r); job != nil || err != nil {
			t.Fatalf("lease = %v, %v", job, err)
		}
	}
	for elapsed := time.Duration(0); elapsed < checks.RunTime-time.Minute; elapsed += time.Minute {
		report()
		e.Clock.Advance(time.Minute)
		e.sweep()
	}
	report()
	e.want(id, "running")
	if got := e.jobs(id); got != "answered queued abandoned" {
		t.Errorf("jobs = %s", got)
	}
	e.Clock.Advance(time.Minute)
	e.sweep()
	e.want(id, "inconclusive split 3 t")
	if got := e.jobs(id); got != "answered abandoned abandoned" {
		t.Errorf("jobs = %s", got)
	}
}

// A vantage point whose clock is off reports, but gets no work until the clock is right, so its jobs are given up like those of one
// that is silent. That includes one that had a job when its clock went wrong, and one that is off by a hair.
func TestWrongClockDoesNotHoldUpARun(t *testing.T) {
	for name, offset := range map[string]time.Duration{
		"ahead": checks.ClockBound + time.Microsecond, "behind": -checks.ClockBound - time.Microsecond, "far off": time.Hour,
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			vantages := e.EnrolThree()
			id := e.ready(target)
			vantages[0].Work(recipes.ReasonConnectionRefused)
			vantages[1].Work(recipes.ReasonConnectionRefused)
			late := vantages[2]
			late.MustLease()
			late.ClockOffset = offset
			report := func(want error) {
				t.Helper()
				if _, err := e.Checks.Lease(e.Context(), late.ID, late.Report()); !errors.Is(err, want) {
					t.Fatalf("lease: %v", err)
				}
			}
			e.Clock.Advance(checks.LeaseTime - time.Second)
			report(checks.ErrClock)
			e.sweep()
			e.want(id, "running") // The lease has not run out, and a result would still be accepted.
			e.Clock.Advance(time.Second)
			report(checks.ErrClock)
			e.sweep()
			e.want(id, "not_exposed quorum 3 t")
		})
	}
	// A clock that is corrected soon costs nothing.
	e := newEnv(t)
	vantages := e.EnrolThree()
	id := e.ready(target)
	vantages[0].Work(recipes.ReasonConnectionRefused)
	vantages[1].Work(recipes.ReasonConnectionRefused)
	vantages[2].ClockOffset = time.Minute
	if _, err := e.Checks.Lease(e.Context(), vantages[2].ID, vantages[2].Report()); !errors.Is(err, checks.ErrClock) {
		t.Fatalf("lease: %v", err)
	}
	e.Clock.Advance(checks.SilentAfter - checks.StartDelay)
	e.sweep()
	e.want(id, "running")
	vantages[2].ClockOffset = 0
	vantages[2].Work(recipes.ReasonConnectionAccepted)
	e.want(id, "inconclusive split 3 t")
}

// The offset of a clock includes the time that the report travels. A vantage point that is busy for longer than SilentAfter keeps its
// jobs if one of its reports is slow, because it gets them with the next one.
func TestOneSlowReportCostsNoJob(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	id := e.ready(target)
	vantages[0].Work(recipes.ReasonConnectionRefused)
	vantages[1].Work(recipes.ReasonConnectionRefused)
	busy := vantages[2]
	report := func(want error) {
		t.Helper()
		r := busy.Report()
		r.Busy = true
		if job, err := e.Checks.Lease(e.Context(), busy.ID, r); job != nil || !errors.Is(err, want) {
			t.Fatalf("lease = %v, %v", job, err)
		}
	}
	for elapsed := time.Duration(0); elapsed <= checks.SilentAfter; elapsed += checks.ReportInterval {
		report(nil)
		e.Clock.Advance(checks.ReportInterval)
	}
	busy.ClockOffset = -checks.ClockBound - 500*time.Millisecond
	report(checks.ErrClock)
	e.sweep()
	e.want(id, "running")
	busy.ClockOffset = 0
	busy.Work(recipes.ReasonConnectionRefused)
	e.want(id, "not_exposed quorum 3 t")
	if got := e.jobs(id); got != "answered answered answered" {
		t.Errorf("jobs = %s", got)
	}
}

func TestOrganisationsTakeTurns(t *testing.T) {
	e := newEnv(t)
	small := e.NewOrg(unlimited)
	v := e.Enrol("core", evidence.BuiltIn)
	for i := range 6 {
		e.create(e.org, portCheck(fmt.Sprintf("h%d.example.com", i)))
	}
	for i := range 2 {
		e.create(small, portCheck(fmt.Sprintf("h%d.example.com", i)))
	}
	e.Clock.Advance(checks.StartDelay)
	var turns []bool
	for range 8 {
		e.Clock.Advance(time.Second)
		turns = append(turns, v.MustLease().OrgID == small)
	}
	// Whoever is first, the small organisation is served at the second and the fourth turn at the latest.
	if !turns[0] && !turns[1] || !turns[2] && !turns[3] {
		t.Errorf("the small organisation was served at %v", turns)
	}
	if job := v.Lease(); job != nil {
		t.Errorf("a ninth job: %+v", job)
	}
}

// Several processes ask for the same vantage point at the same time. Every job is leased once.
func TestConcurrentLeases(t *testing.T) {
	e := newEnv(t)
	v := e.Enrol("core", evidence.BuiltIn)
	const jobs = 12
	for i := range jobs {
		e.create(e.org, portCheck(fmt.Sprintf("h%d.example.com", i)))
	}
	e.Clock.Advance(checks.StartDelay)
	var mu sync.Mutex
	leased := map[uuid.UUID]int{}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			for range jobs {
				job, err := e.Checks.Lease(e.Context(), v.ID, v.Report())
				if err != nil {
					t.Error(err)
				}
				if job != nil {
					mu.Lock()
					leased[job.ID]++
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	for id, n := range leased {
		if n != 1 {
			t.Errorf("job %s was leased %d times", id, n)
		}
	}
	if len(leased) != jobs {
		t.Errorf("%d of %d jobs were leased", len(leased), jobs)
	}
}

func TestClockAndIdentityOfVantagePoints(t *testing.T) {
	e := newEnv(t)
	v := e.Enrol("vp-frankfurt", evidence.Operator)
	e.ready(target)
	for _, offset := range []time.Duration{checks.ClockBound + time.Millisecond, -checks.ClockBound - time.Millisecond, 24 * time.Hour} {
		v.ClockOffset = offset
		if _, err := e.Checks.Lease(e.Context(), v.ID, v.Report()); !errors.Is(err, checks.ErrClock) {
			t.Errorf("offset %s: %v", offset, err)
		}
		if got := e.DB.QueryAdmin(t, `select clock_offset_ms::text from vantages`); got != fmt.Sprint(offset.Milliseconds()) {
			t.Errorf("recorded offset = %s, want %d", got, offset.Milliseconds())
		}
	}
	// Within the bound it works, and what it signs is not before the entry that the run answers.
	v.ClockOffset = -checks.ClockBound
	v.Work(recipes.ReasonConnectionAccepted)

	for _, r := range []checks.Report{
		{Clock: e.Clock.Now()}, {Clock: e.Clock.Now(), AgentVersion: strings.Repeat("x", 201)},
		{Clock: e.Clock.Now(), AgentVersion: "x", Families: []string{"ipx"}}, {Clock: e.Clock.Now(), AgentVersion: "x", Families: []string{"ipv4", "ipv4"}},
	} {
		if _, err := e.Checks.Lease(e.Context(), v.ID, r); err == nil {
			t.Errorf("the report %+v was accepted", r)
		}
	}
	if id, err := e.Checks.Authenticate(e.Context(), v.Credential); err != nil || id != v.ID {
		t.Errorf("Authenticate = %s, %v", id, err)
	}
	for _, credential := range []string{"", "x", v.Credential + "x"} {
		if _, err := e.Checks.Authenticate(e.Context(), credential); !errors.Is(err, checks.ErrUnknownVantage) {
			t.Errorf("credential %q: %v", credential, err)
		}
	}
	e.ready("two.example.com")
	v.ClockOffset = 0
	job := v.MustLease()
	v.Revoke()
	if _, err := e.Checks.Authenticate(e.Context(), v.Credential); !errors.Is(err, checks.ErrUnknownVantage) {
		t.Errorf("the credential of a revoked vantage point: %v", err)
	}
	if _, err := e.Checks.Lease(e.Context(), v.ID, v.Report()); !errors.Is(err, checks.ErrUnknownVantage) {
		t.Errorf("lease by a revoked vantage point: %v", err)
	}
	if err := v.Answer(job, v.Result(recipes.ReasonConnectionAccepted)); !errors.Is(err, checks.ErrUnknownVantage) {
		t.Errorf("result of a revoked vantage point: %v", err)
	}
}

func TestAcceptRefusesWhatIsNotTheResultOfTheJob(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	v, other := vantages[0], vantages[1]
	foreign := e.NewOrg(nil)
	e.ready("first.example.com")
	id := e.ready(target)
	for _, w := range vantages[:2] {
		w.Work(recipes.ReasonConnectionRefused)
	}
	job, othersJob := v.MustLease(), other.MustLease()
	result := v.Result(recipes.ReasonConnectionAccepted)
	stored := func() string { return e.DB.QueryAdmin(t, `select count(*)::text from observations`) }
	before := stored()

	falsified := func(change func(*evidence.Observation)) []byte { return v.Sign(job, result, change) }
	withFacts := func(facts string) []byte {
		return falsified(func(o *evidence.Observation) { o.Facts = []byte(facts) })
	}
	random := evidence.ID(uuid.NewV7())
	good := falsified(nil)
	// resigned puts another payload under a valid signature of the vantage point.
	resigned := func(old, new string) []byte {
		parsed, err := evidence.ParseEnvelope(good)
		if err != nil {
			t.Fatal(err)
		}
		payload := strings.Replace(string(parsed.Payload()), old, new, 1)
		if payload == string(parsed.Payload()) {
			t.Fatalf("the payload has no %s", old)
		}
		signed, err := evidence.SignEnvelope(evidence.PayloadType, []byte(payload), v.Key)
		if err != nil {
			t.Fatal(err)
		}
		return signed.Bytes()
	}
	checkpoint, err := evidence.Sign(&evidence.Checkpoint{HeadHash: evidence.Digest{1}, OrgID: evidence.ID(e.org), Seq: 1, IssuedAt: evidence.At(e.Clock.Now())}, v.Key)
	if err != nil {
		t.Fatal(err)
	}
	_, stranger, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	impostor := *v
	impostor.Key = stranger
	twoSignatures, err := evidence.SignEnvelope(evidence.PayloadType, mustPayload(t, good), v.Key, stranger)
	if err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		raw  []byte
		code checks.RefusalCode
	}{
		"key of a stranger":            {impostor.Sign(job, result, nil), checks.RefusedSignature},
		"key of another vantage point": {other.Sign(job, result, nil), checks.RefusedSignature},
		"changed after signing":        {[]byte(strings.Replace(string(good), `"payload":"ey`, `"payload":"IA`, 1)), checks.RefusedSignature},
		"another vantage point named":  {falsified(func(o *evidence.Observation) { o.VantageID = evidence.ID(other.ID) }), checks.RefusedUnknownJob},
		"job of another vantage point": {falsified(func(o *evidence.Observation) { o.JobID = evidence.ID(othersJob.ID) }), checks.RefusedUnknownJob},
		"unknown job":                  {falsified(func(o *evidence.Observation) { o.JobID = random }), checks.RefusedUnknownJob},
		"unknown run":                  {falsified(func(o *evidence.Observation) { o.RunID = random }), checks.RefusedUnknownJob},
		"another organisation":         {falsified(func(o *evidence.Observation) { o.OrgID = evidence.ID(foreign) }), checks.RefusedUnknownJob},
		"unknown organisation":         {falsified(func(o *evidence.Observation) { o.OrgID = random }), checks.RefusedUnknownJob},
		"another recipe":               {falsified(func(o *evidence.Observation) { o.Recipe.ID = "http.path_exposed" }), checks.RefusedMismatch},
		"another version":              {falsified(func(o *evidence.Observation) { o.Recipe.Version = 2 }), checks.RefusedMismatch},
		"other parameters":             {falsified(func(o *evidence.Observation) { o.Params = []byte(`{"port":6379,"controlPorts":[80]}`) }), checks.RefusedMismatch},
		"another target":               {falsified(func(o *evidence.Observation) { o.Target = "first.example.com" }), checks.RefusedMismatch},
		"started before the entry": {falsified(func(o *evidence.Observation) {
			o.StartedAt = evidence.At(e.Clock.Now().Add(-2*checks.StartDelay - time.Microsecond))
		}), checks.RefusedTooOld},
		"finished after the receipt":  {falsified(func(o *evidence.Observation) { o.FinishedAt = evidence.At(e.Clock.Now().Add(time.Nanosecond)) }), checks.RefusedAhead},
		"nothing":                     {nil, checks.RefusedMalformed},
		"no envelope":                 {[]byte(`{"payloadType":"x"}`), checks.RefusedMalformed},
		"too large":                   {append(good, []byte(strings.Repeat(" ", checks.MaxObservationBytes))...), checks.RefusedMalformed},
		"another statement":           {checkpoint.Bytes(), checks.RefusedMalformed},
		"two signatures":              {twoSignatures.Bytes(), checks.RefusedMalformed},
		"member beside the signature": {[]byte(strings.Replace(string(good), `{"payloadType"`, `{"note":"canary","payloadType"`, 1)), checks.RefusedMalformed},
		"member of the predicate":     {resigned(`"netguard":`, `"body":"canary","netguard":`), checks.RefusedMalformed},
		"member of the control":       {resigned(`"resolved":`, `"body":"canary","resolved":`), checks.RefusedMalformed},
		"member of the statement":     {resigned(`"_type":`, `"note":"canary","_type":`), checks.RefusedMalformed},
		"unknown reason":              {falsified(func(o *evidence.Observation) { o.OutcomeReason = "canary" }), checks.RefusedMalformed},
		"reason of another outcome":   {falsified(func(o *evidence.Observation) { o.OutcomeReason = "connection_refused" }), checks.RefusedMalformed},
		"reason of another recipe":    {falsified(func(o *evidence.Observation) { o.OutcomeReason = "content_matched" }), checks.RefusedMalformed},
		"reason of another recipe for an address": {withFacts(`{"perAddress":[{"address":"203.0.113.1","outcome":"exposed","reason":"content_matched"}]}`),
			checks.RefusedMalformed},
		"resolver without a port":         {falsified(func(o *evidence.Observation) { o.Control.Resolver = "192.0.2.53" }), checks.RefusedMalformed},
		"resolver with a zone":            {falsified(func(o *evidence.Observation) { o.Control.Resolver = "[fe80::1%canary]:53" }), checks.RefusedMalformed},
		"unknown fact":                    {withFacts(`{"body":"canary"}`), checks.RefusedMalformed},
		"unknown fact of an address":      {withFacts(`{"perAddress":[{"address":"203.0.113.1","outcome":"exposed","reason":"connection_accepted","body":"x"}]}`), checks.RefusedMalformed},
		"null":                            {withFacts(`{"addresses":null}`), checks.RefusedMalformed},
		"address that is none":            {withFacts(`{"addresses":[""]}`), checks.RefusedMalformed},
		"too many addresses":              {withFacts(`{"addresses":["203.0.113.1"` + strings.Repeat(`,"203.0.113.1"`, 16) + `]}`), checks.RefusedMalformed},
		"unknown result of a name server": {withFacts(`{"nameServers":[{"name":"ns.example","address":"203.0.113.1","result":"canary","txtRecords":0}]}`), checks.RefusedMalformed},
		"text instead of a digest": {withFacts(`{"perAddress":[{"address":"203.0.113.1","outcome":"exposed","reason":"content_matched",
			"http":{"status":200,"body":{"length":6,"sha256":"canary","truncated":false,"matcherId":"x","matched":true}}}]}`), checks.RefusedMalformed},
		"unknown service": {withFacts(`{"service":"canary"}`), checks.RefusedMalformed},
	} {
		t.Run(name, func(t *testing.T) {
			err := e.Checks.Accept(e.Context(), v.ID, tt.raw)
			wantRefusal(t, err, tt.code)
			if tt.code == checks.RefusedMalformed && err != nil && strings.Contains(err.Error(), "canary") {
				t.Errorf("the error quotes the content: %v", err)
			}
		})
	}
	if got := stored(); got != before {
		t.Errorf("%s observations, want %s", got, before)
	}

	// None of it has used the job up. White space and another order of members in the parameters are no difference.
	if err := e.Checks.Accept(e.Context(), v.ID, falsified(func(o *evidence.Observation) {
		o.Params = []byte(`{"controlPorts":[80,443],"port":6379}`)
		o.Control.EndpointReachable, o.Control.EndpointFamilies = new(true), []string{"ipv4", "ipv6"}
	})); err != nil {
		t.Errorf("the real result: %v", err)
	}
	e.want(id, "running")
}

func mustPayload(t *testing.T, raw []byte) []byte {
	t.Helper()
	env, err := evidence.ParseEnvelope(raw)
	if err != nil {
		t.Fatal(err)
	}
	return env.Payload()
}

func TestAJobAcceptsOneResult(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	id := e.ready(target)
	v := vantages[0]
	job := v.MustLease()
	raw := v.Sign(job, v.Result(recipes.ReasonConnectionAccepted), nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := e.Checks.Accept(e.Context(), v.ID, raw); err != nil {
				t.Errorf("the same bytes again: %v", err)
			}
		})
	}
	wg.Wait()
	another := v.Sign(job, v.Result(recipes.ReasonConnectionRefused), nil)
	wantRefusal(t, e.Checks.Accept(e.Context(), v.ID, another), checks.RefusedAnswered)
	// The same statement in another wrapper has another digest, but is no second observation.
	wantRefusal(t, e.Checks.Accept(e.Context(), v.ID, append(raw, ' ')), checks.RefusedAnswered)
	vantages[1].Work(recipes.ReasonConnectionAccepted)
	vantages[2].Work(recipes.ReasonConnectionAccepted)
	e.want(id, "exposed quorum 3 t")
	// The answer to the request may have been lost, whatever has happened since.
	e.Clock.Advance(time.Hour)
	if err := e.Checks.Accept(e.Context(), v.ID, raw); err != nil {
		t.Errorf("the same bytes after the conclusion: %v", err)
	}
	if got := e.DB.QueryAdmin(t, `select count(*)::text from observations`); got != "3" {
		t.Errorf("%s observations", got)
	}
}

// recipes.md, section 5.3, point 3.
func TestTimesOfClockDependentRecipes(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	create := func(target string, recipe evidence.Recipe, params string) {
		t.Helper()
		req := portCheck(target)
		req.Recipe, req.Params = recipe, []byte(params)
		e.create(e.org, req)
	}
	create(target, evidence.Recipe{ID: "tls.certificate", Version: 1}, `{"defects":["expired"]}`)
	create("db.example.com", evidence.Recipe{ID: "tcp.port_open", Version: 1}, `{"port":5432}`)
	e.Clock.Advance(10 * time.Minute) // So that nothing is before the entry that the runs answer.
	const tolerance = 5 * time.Minute
	for i, tt := range []struct {
		name            string
		started, finish time.Duration // From the lease and from the receipt.
		code            checks.RefusalCode
	}{
		{"started long before the lease", -tolerance - time.Microsecond, 0, checks.RefusedTooOld},
		{"finished long after the receipt", 0, tolerance + time.Microsecond, checks.RefusedAhead},
		{"at the limit", -tolerance, 0, ""},
	} {
		v := vantages[i]
		for range 2 {
			job := v.MustLease()
			leased := e.Clock.Now()
			e.Clock.Advance(time.Second)
			result := v.Result(recipes.ReasonConnectionRefused)
			result.StartedAt, result.FinishedAt = leased.Add(tt.started), e.Clock.Now().Add(tt.finish)
			err := v.Answer(job, result)
			switch {
			// Only the recipe that reads the clock needs a time near the lease. No result may be from the future.
			case tt.code == "" || tt.code == checks.RefusedTooOld && job.Recipe.ID != "tls.certificate":
				if err != nil {
					t.Errorf("%s, %s: %v", tt.name, job.Recipe.ID, err)
				}
			default:
				wantRefusal(t, err, tt.code)
			}
		}
	}
	// A refused result is no answer.
	e.Clock.Advance(checks.RunTime)
	e.sweep()
	if got := e.DB.QueryAdmin(t, `select string_agg(concat_ws(' ', recipe, verdict, (select count(*) from observations o where o.run_id = r.id)), ', ' order by recipe) from runs r`); got !=
		"tcp.port_open not_exposed 2, tls.certificate inconclusive 1" {
		t.Errorf("runs = %s", got)
	}
}

func TestTargetIsAuthorisedAgainAtTheLease(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	id, fine := e.ready(target), e.ready("fine.example.com")
	vantages[0].Work(recipes.ReasonConnectionAccepted)
	e.owner.deny(target)
	// The other job comes next, in the same request.
	for _, v := range vantages[1:] {
		if job := v.MustLease(); job.RunID != fine {
			t.Errorf("%s gets a job for a target that is not allowed any more", v.Name)
		}
	}
	e.want(id, "inconclusive split 3 t")
	if got := e.jobs(id); got != "answered abandoned abandoned" {
		t.Errorf("jobs = %s", got)
	}
}

// Observations of a vantage point that is revoked before the verdict do not count, and it is not eligible.
func TestRevocationBeforeTheVerdict(t *testing.T) {
	e := newEnv(t)
	for i, revoke := range []func(*fakevantage.Vantage){(*fakevantage.Vantage).Revoke, (*fakevantage.Vantage).RevokeBeforeLedgers} {
		vantages := []*fakevantage.Vantage{}
		for _, name := range []string{"a", "b", "c"} {
			vantages = append(vantages, e.Enrol(fmt.Sprintf("%s-%d", name, i), evidence.Operator))
		}
		id := e.ready(fmt.Sprintf("h%d.example.com", i))
		vantages[0].Work(recipes.ReasonConnectionAccepted)
		vantages[1].Work(recipes.ReasonConnectionAccepted)
		revoke(vantages[0])
		vantages[2].Work(recipes.ReasonConnectionRefused)
		e.want(id, "inconclusive split 2 t")
		if got := e.jobs(id); got != "revoked answered answered" {
			t.Errorf("jobs = %s", got)
		}
		// One that was still to answer is not waited for.
		id = e.ready(fmt.Sprintf("g%d.example.com", i))
		revoke(vantages[1])
		vantages[2].Work(recipes.ReasonConnectionRefused)
		e.sweep()
		e.want(id, "inconclusive insufficient_vantages 1 t")
		if got := e.jobs(id); got != "revoked answered" {
			t.Errorf("jobs = %s", got)
		}
		vantages[2].Revoke()
	}
}

// Whatever goes wrong at the conclusion, the observation is kept and the run is concluded later.
func TestConclusionThatFailsIsRepeated(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	entries := len(e.Entries(e.org))
	failure := errors.New("canary failure")
	e.owner.conclude = func(ctx context.Context, tx store.Tx, w *ledger.Writer, c *checks.Conclusion) (checks.Effect, error) {
		// It fails after it has written an entry, as if the server stopped there.
		if _, err := w.Append(ctx, evidence.SystemActor(), func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
			return &evidence.OwnershipProof{EntryHeader: h, Event: evidence.OwnershipIssued, Domain: "example.com", Method: "dns_txt", ChallengeDigest: evidence.Digest{1}}, nil
		}); err != nil {
			return checks.Effect{}, err
		}
		return checks.Effect{Applied: true}, failure
	}
	id := e.ready(target)
	for _, v := range vantages {
		v.Work(recipes.ReasonConnectionAccepted)
	}
	e.want(id, "running")
	if err := e.Checks.Sweep(e.Context(), e.org); !errors.Is(err, failure) {
		t.Errorf("Sweep = %v", err)
	}
	if !strings.Contains(e.Logs.String(), failure.Error()) {
		t.Error("the failure was not logged")
	}
	if got := len(e.Entries(e.org)); got != entries {
		t.Errorf("%d entries, want %d", got, entries)
	}
	// Another run is not held up by it.
	e.owner.conclude = func(_ context.Context, _ store.Tx, _ *ledger.Writer, c *checks.Conclusion) (checks.Effect, error) {
		if c.RunID == id {
			return checks.Effect{}, failure
		}
		return checks.Effect{Applied: false}, nil
	}
	e.ready("two.example.com")
	for _, v := range vantages {
		v.Work(recipes.ReasonConnectionAccepted)
	}
	if got := e.DB.QueryAdmin(t, `select string_agg(coalesce(applied::text, 'running'), ' ' order by created_at) from runs`); got != "running false" {
		t.Errorf("runs = %s", got)
	}
	// The next server finishes the work.
	e.owner.conclude = nil
	next := e.NewChecks(e.Clock)
	e.register(next)
	if err := next.Sweep(e.Context(), e.org); err != nil {
		t.Fatal(err)
	}
	e.want(id, "exposed quorum 3 t")
}

// One sweep concludes a limited number of runs. Those that fail do not count, or a few broken ones would keep all others waiting
// for ever.
func TestASweepIsBounded(t *testing.T) {
	e := newEnv(t)
	e.EnrolThree()
	broken := map[uuid.UUID]bool{}
	for _, target := range []string{"one.example.com", "two.example.com", "three.example.com"} {
		broken[e.ready(target)] = true
	}
	for _, target := range []string{"four.example.com", "five.example.com", "six.example.com"} {
		e.ready(target)
	}
	failure := errors.New("canary failure")
	e.owner.conclude = func(_ context.Context, _ store.Tx, _ *ledger.Writer, c *checks.Conclusion) (checks.Effect, error) {
		if broken[c.RunID] {
			return checks.Effect{}, failure
		}
		return checks.Effect{}, nil
	}
	e.Checks.SetSweepLimit(2)
	e.Clock.Advance(checks.RunTime) // Nobody has answered.
	for sweep, want := range []string{"2", "3", "3"} {
		if err := e.Checks.Sweep(e.Context(), e.org); !errors.Is(err, failure) {
			t.Errorf("Sweep = %v", err)
		}
		if got := e.DB.QueryAdmin(t, `select count(*)::text from runs where concluded_at is not null`); got != want {
			t.Errorf("%s runs concluded after sweep %d, want %s", got, sweep+1, want)
		}
	}
	e.owner.conclude = nil
	ctx, cancel := context.WithCancel(e.Context())
	cancel()
	if err := e.Checks.Sweep(ctx, e.org); err == nil {
		t.Error("a sweep that was cut short reports no error")
	}
}

// Several servers sweep while the last results arrive. The verdict is handed over once.
func TestRunIsConcludedOnce(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	servers := []*checks.Service{e.Checks, e.NewChecks(e.Clock), e.NewChecks(e.Clock)}
	for _, s := range servers[1:] {
		e.register(s)
	}
	for i := range 4 {
		id := e.ready(fmt.Sprintf("h%d.example.com", i))
		var raw [][]byte
		for _, v := range vantages {
			raw = append(raw, v.Sign(v.MustLease(), v.Result(recipes.ReasonConnectionAccepted), nil))
		}
		var wg sync.WaitGroup
		for j, s := range servers {
			wg.Go(func() {
				if err := s.Accept(e.Context(), vantages[j].ID, raw[j]); err != nil {
					t.Error(err)
				}
			})
			wg.Go(func() {
				if err := s.Sweep(e.Context(), e.org); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		e.want(id, "exposed quorum 3 t")
		if n := len(e.owner.conclusions); n != i+1 {
			t.Fatalf("%d conclusions of %d runs", n, i+1)
		}
	}
}

// Results that arrive at the deadline either count or are refused. Nothing is accepted and then forgotten.
func TestResultsAtTheDeadline(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	for i := range 6 {
		id := e.ready(fmt.Sprintf("h%d.example.com", i))
		deadline, err := time.Parse(time.RFC3339, e.DB.QueryAdmin(t, `select to_char(deadline at time zone 'utc', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') from runs where id = $1`, id))
		if err != nil {
			t.Fatal(err)
		}
		e.Clock.Set(deadline.Add(-time.Second))
		var raw [][]byte
		for _, v := range vantages {
			raw = append(raw, v.Sign(v.MustLease(), v.Result(recipes.ReasonConnectionAccepted), nil))
		}
		e.Clock.Advance(time.Second)
		var accepted sync.Map
		var wg sync.WaitGroup
		for j, v := range vantages {
			wg.Go(func() {
				err := e.Checks.Accept(e.Context(), v.ID, raw[j])
				if err == nil {
					accepted.Store(v.ID, true)
				} else {
					wantRefusal(t, err, checks.RefusedNoLease)
				}
			})
		}
		wg.Go(func() { e.sweep() })
		wg.Wait()
		n := 0
		accepted.Range(func(any, any) bool { n++; return true })
		counted := len(e.owner.conclusions[len(e.owner.conclusions)-1].Run.Observations)
		if got := e.DB.QueryAdmin(t, `select count(*)::text from observations where run_id = $1`, id); got != fmt.Sprint(n) || counted != n {
			t.Errorf("accepted %d, stored %s, counted %d", n, got, counted)
		}
	}
}

// A server whose clock is behind must not record that an observation ended after its entry.
func TestServersWithDifferentClocks(t *testing.T) {
	e := newEnv(t)
	vantages := e.EnrolThree()
	id := e.ready(target)
	e.owner.conclude = func(context.Context, store.Tx, *ledger.Writer, *checks.Conclusion) (checks.Effect, error) {
		return checks.Effect{}, errors.New("not now")
	}
	for _, v := range vantages {
		v.Work(recipes.ReasonConnectionAccepted)
	}
	e.owner.conclude = nil
	e.Clock.Advance(-time.Second) // Also the clock of the ledger.
	if err := e.Checks.Sweep(e.Context(), e.org); err == nil {
		t.Error("the run was concluded before its observations ended")
	}
	e.want(id, "running")
	e.Clock.Advance(time.Second)
	e.sweep()
	e.want(id, "exposed quorum 3 t")
}

// An observation keeps what recipes.md lists and nothing else. A canary in the response of the target is nowhere, neither in
// the database nor in the log.
func TestSecretsOfTheTargetAreNotKept(t *testing.T) {
	const canary = "canary-7f3a9c"
	e := newEnv(t)
	v := e.Enrol("core", evidence.BuiltIn)
	n := fakenet.New(t)
	srv := n.HTTP(fakenet.Any(20), fakenet.HTTPReply{
		Status: 200, Body: "[core]\n\tpassword = " + canary + "\n",
		Header: map[string][]string{"X-Secret": {canary}, "Set-Cookie": {"session=" + canary}},
	})
	n.Resolver().Set(target, dns.TypeA, fakenet.Records("A "+srv.Addr().Addr().String()))
	n.Resolver().Set(target, dns.TypeAAAA, fakenet.NoData())
	req := portCheck(target)
	req.Recipe.ID = "http.path_exposed"
	req.Params = fmt.Appendf(nil, `{"scheme":"http","port":%d,"path":"/.git/config","expectStatus":[200],"matcher":{"id":"git-config","kind":"contains","pattern":"[core]"}}`, srv.Addr().Port())
	id := e.create(e.org, req)
	e.Clock.Advance(checks.StartDelay)
	job := v.MustLease()
	result := v.Observe(n.Env(fakenet.EnvOptions{Clock: e.Clock}), job)
	if result.OutcomeReason != recipes.ReasonContentMatched {
		t.Fatalf("result = %+v", result)
	}
	raw := v.Sign(job, result, nil)
	if err := e.Checks.Accept(e.Context(), v.ID, raw); err != nil {
		t.Fatal(err)
	}
	e.want(id, "inconclusive insufficient_vantages 1 t")
	if strings.Contains(string(mustPayload(t, raw)), canary) || strings.Contains(e.Logs.String(), canary) {
		t.Error("the canary is in the observation or in the log")
	}
	tables := strings.Fields(e.DB.QueryAdmin(t, `select string_agg(tablename, ' ') from pg_tables where schemaname = 'public'`))
	if !slices.Contains(tables, "observations") {
		t.Fatalf("tables = %q", tables)
	}
	for _, table := range tables {
		if got := e.DB.QueryAdmin(t, `select count(*)::text from `+table+` x where strpos(x::text, $1) > 0 or strpos(x::text, encode(convert_to($1, 'UTF8'), 'hex')) > 0`, canary); got != "0" {
			t.Errorf("%s has the canary", table)
		}
	}
	// The payload is in base64 there, so look at it decoded as well.
	if got := e.DB.QueryAdmin(t, `select count(*)::text from observations where strpos(convert_from(decode(convert_from(envelope, 'UTF8')::json->>'payload', 'base64'), 'UTF8'), $1) > 0`, canary); got != "0" {
		t.Error("the stored payload has the canary")
	}
}

// Facts of a real certificate check pass the examination of the server.
func TestRealCertificateResultIsAccepted(t *testing.T) {
	e := newEnv(t)
	v := e.Enrol("core", evidence.BuiltIn)
	n := fakenet.New(t)
	config, _ := n.Certificate("other.example.com")
	srv := n.HTTPS(fakenet.Any(20), config, fakenet.HTTPReply{Status: 200})
	n.Resolver().Set(target, dns.TypeA, fakenet.Records("A "+srv.Addr().Addr().String()))
	n.Resolver().Set(target, dns.TypeAAAA, fakenet.NoData())
	req := portCheck(target)
	req.Recipe.ID, req.Params = "tls.certificate", fmt.Appendf(nil, `{"port":%d,"defects":["name_mismatch"]}`, srv.Addr().Port())
	e.create(e.org, req)
	e.Clock.Advance(checks.StartDelay)
	job := v.MustLease()
	result := v.Observe(n.Env(fakenet.EnvOptions{Clock: e.Clock}), job)
	if result.OutcomeReason != recipes.ReasonCertificateNameMismatch {
		t.Fatalf("result = %+v", result)
	}
	if err := v.Answer(job, result); err != nil {
		t.Error(err)
	}
	var facts map[string]any
	if o, err := job.Observation(result, "x"); err != nil || json.Unmarshal(o.Facts, &facts) != nil || facts["uncheckedAddresses"] != nil {
		t.Errorf("facts = %v, %v", facts, err)
	}
}
