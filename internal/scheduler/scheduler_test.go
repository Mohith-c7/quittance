package scheduler_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/assets"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/scheduler"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

func TestMain(m *testing.M) { testutil.Main(m) }

func TestARoundVisitsEveryOrganisation(t *testing.T) {
	i := fakevantage.New(t)
	orgs := []uuid.UUID{i.NewOrg(nil), i.NewOrg(nil), i.NewOrg(nil)}
	var done []uuid.UUID
	s := scheduler.New(i.DB.Store, i.Logger(),
		scheduler.Task{Name: "fails for one", Do: func(_ context.Context, orgID uuid.UUID) error {
			if orgID == orgs[1] {
				return errors.New("canary failure")
			}
			return nil
		}},
		scheduler.Task{Name: "works", Do: func(_ context.Context, orgID uuid.UUID) error { done = append(done, orgID); return nil }},
	)
	if err := s.Round(i.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(done, orgs) {
		t.Errorf("done for %v, want %v", done, orgs)
	}
	if log := i.Logs.String(); strings.Count(log, "canary failure") != 1 || !strings.Contains(log, orgs[1].String()) || !strings.Contains(log, "fails for one") {
		t.Errorf("log = %s", log)
	}
	ctx, cancel := context.WithCancel(i.Context())
	cancel()
	if err := s.Round(ctx); err == nil || len(done) != 3 {
		t.Errorf("a cancelled round: %v, %d tasks", err, len(done))
	}
}

// Work that takes too long is cut off, for one task and one organisation.
func TestSlowWorkHoldsUpNobody(t *testing.T) {
	i := fakevantage.New(t)
	orgs := []uuid.UUID{i.NewOrg(nil), i.NewOrg(nil), i.NewOrg(nil)}
	var done []uuid.UUID
	s := scheduler.New(i.DB.Store, i.Logger(),
		scheduler.Task{Name: "hangs for one", Limit: 50 * time.Millisecond, Do: func(ctx context.Context, orgID uuid.UUID) error {
			if orgID == orgs[0] {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}},
		scheduler.Task{Name: "works", Do: func(ctx context.Context, orgID uuid.UUID) error { done = append(done, orgID); return ctx.Err() }},
	)
	if err := s.Round(i.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(done, orgs) {
		t.Errorf("done for %v, want %v", done, orgs)
	}
	if log := i.Logs.String(); strings.Count(log, "deadline exceeded") != 1 || !strings.Contains(log, "hangs for one") {
		t.Errorf("log = %s", log)
	}
}

// When rounds are too short for all organisations, they take turns: the next round goes on where the last one was cut short.
func TestShortRoundsReachEveryOrganisation(t *testing.T) {
	i := fakevantage.New(t)
	var orgs []uuid.UUID
	for range 5 {
		orgs = append(orgs, i.NewOrg(nil))
	}
	var done []uuid.UUID
	var stop context.CancelFunc
	s := scheduler.New(i.DB.Store, i.Logger(), scheduler.Task{Name: "x", Do: func(_ context.Context, orgID uuid.UUID) error {
		if done = append(done, orgID); len(done)%2 == 0 {
			stop() // Every round is over after two organisations.
		}
		return nil
	}})
	for range 5 {
		ctx, cancel := context.WithCancel(i.Context())
		stop = cancel
		if err := s.Round(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	if want := slices.Concat(orgs, orgs); !slices.Equal(done, want) {
		t.Errorf("done for %v, want %v", done, want)
	}
	// A round that is not cut short reaches everybody, from there on.
	done, stop = nil, func() {}
	if err := s.Round(i.Context()); err != nil || !slices.Equal(done, orgs) {
		t.Errorf("done for %v, %v", done, err)
	}
}

func TestRunWaitsUntilTheServerIsReady(t *testing.T) {
	i := fakevantage.New(t)
	i.NewOrg(nil)
	rounds := make(chan struct{}, 100)
	s := scheduler.New(i.DB.Store, i.Logger(), scheduler.Task{Name: "x", Do: func(context.Context, uuid.UUID) error { rounds <- struct{}{}; return nil }})
	var mu sync.Mutex
	asked := 0
	ctx, cancel := context.WithCancel(i.Context())
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		s.Run(ctx, time.Millisecond, func(context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			if asked++; asked < 5 {
				if len(rounds) > 0 {
					t.Error("work was done before the server was ready")
				}
				return errors.New("not ready")
			}
			return nil
		})
	}()
	for range 3 {
		select {
		case <-rounds:
		case <-ctx.Done():
			t.Fatal("no round")
		}
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("it does not stop")
	}
}

// Two servers drive the proofs of two organisations, with everything that they do interleaved. One of them stops in the
// middle of a check and a new one goes on. In the end each ledger verifies, and nothing was done twice.
func TestTwoServersAndARestart(t *testing.T) {
	i := fakevantage.New(t)
	orgs := []uuid.UUID{i.NewOrg(nil), i.NewOrg(nil)}
	vantages := i.EnrolThree()
	user := uuid.NewV7()
	if _, err := i.DB.Pool.Exec(i.Context(), `
		insert into users (id, email, display_name, password_hash, created_at) values ($1, 'ada@example.com', 'Ada', '$argon2id$x', now())`, user); err != nil {
		t.Fatal(err)
	}
	type server struct {
		*scheduler.Scheduler
		checks *checks.Service
		assets *assets.Service
	}
	start := func() server {
		c := i.NewChecks(i.Clock)
		a := assets.New(assets.Options{Store: i.DB.Store, Clock: i.Clock, Ledger: i.Ledger, Checks: c, Logger: i.Logger()})
		c.SetAuthority(a)
		c.Handle(evidence.PurposeOwnership, a)
		return server{scheduler.New(i.DB.Store, i.Logger(), scheduler.Task{Name: "runs", Do: c.Sweep}, scheduler.Task{Name: "proofs", Do: a.Sweep}), c, a}
	}
	servers := []server{start(), start()}
	for _, orgID := range orgs {
		api := assets.NewAPI(servers[0].assets, func(context.Context) ledger.Caller {
			return ledger.Caller{OrgID: orgID, UserID: user, Actor: evidence.Actor{Type: evidence.ActorUser, ID: user.String(), AuthMethod: evidence.AuthSession}}
		})
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"example.com"}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if api.AddDomain(w, r); w.Code != http.StatusCreated {
			t.Fatalf("add domain: %d %s", w.Code, w.Body)
		}
	}
	rounds := func() {
		var wg sync.WaitGroup
		for _, s := range servers {
			wg.Go(func() {
				if err := s.Round(i.Context()); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	count := func(sql string) string { return i.DB.QueryAdmin(t, sql) }

	i.Clock.Advance(15 * time.Minute)
	rounds()
	if got := count(`select concat_ws(' ', count(*), count(distinct org_id)) from runs`); got != "2 2" {
		t.Fatalf("runs, organisations = %s", got)
	}
	// The vantage points work for whichever server they reach.
	answer := func(v *fakevantage.Vantage, s server) {
		for range orgs {
			job, err := s.checks.Lease(i.Context(), v.ID, v.Report())
			if err != nil || job == nil {
				t.Fatalf("lease: %v, %v", job, err)
			}
			if err := s.checks.Accept(i.Context(), v.ID, v.Sign(*job, v.Result(recipes.ReasonValuePublished), nil)); err != nil {
				t.Fatal(err)
			}
		}
	}
	answer(vantages[0], servers[0])
	answer(vantages[1], servers[1])
	// The third takes its jobs and vanishes, and so does the server that it talked to.
	for range orgs {
		if job, err := servers[1].checks.Lease(i.Context(), vantages[2].ID, vantages[2].Report()); err != nil || job == nil {
			t.Fatalf("lease: %v, %v", job, err)
		}
	}
	servers[1] = start()
	i.Clock.Advance(checks.LeaseTime)
	rounds()
	if got := count(`select string_agg(concat_ws(' ', verdict, applied, entry_seq is not null), ', ') from runs`); got != "exposed t t, exposed t t" {
		t.Errorf("runs = %s", got)
	}
	if got := count(`select string_agg(state, ' ') from ownership_proofs`); got != "valid valid" {
		t.Errorf("proofs = %s", got)
	}
	// A month without any vantage point: the proofs end, once.
	i.Clock.Advance(31 * 24 * time.Hour)
	rounds()
	rounds()
	for _, orgID := range orgs {
		var events []evidence.OwnershipEventType
		for _, e := range i.Entries(orgID) {
			if p, ok := e.Predicate.(*evidence.OwnershipProof); ok {
				events = append(events, p.Event)
			}
		}
		if want := []evidence.OwnershipEventType{evidence.OwnershipIssued, evidence.OwnershipVerified, evidence.OwnershipExpired}; !slices.Equal(events, want) {
			t.Errorf("events = %q, want %q", events, want)
		}
		i.Verify(orgID)
	}
	if strings.Contains(i.Logs.String(), "level=ERROR") {
		t.Errorf("log = %s", i.Logs)
	}
}
