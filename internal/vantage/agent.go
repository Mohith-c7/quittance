package vantage

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

const (
	// pollInterval is the time between two questions for work while there is none. It is well below checks.ReportInterval, as
	// every question is a report too.
	pollInterval = 5 * time.Second
	// maxBackoff bounds the time between two attempts to reach the server, so that a vantage point counts as reporting soon
	// after the server is back.
	maxBackoff = 25 * time.Second
	// parallelJobs is how many recipes run at the same time.
	parallelJobs = 4
	// callTimeout bounds one request to the server.
	callTimeout = 15 * time.Second
	// aheadPause and aheadAttempts are for a result that the server refuses because it seems to come from the future. The clocks
	// are at most checks.ClockBound apart, so it is accepted after that time.
	aheadPause    = 250 * time.Millisecond
	aheadAttempts = int(2*checks.ClockBound/aheadPause) + 1
)

// Source is where a vantage point gets its jobs from and sends its results to. The errors are those of checks.Service.
type Source interface {
	// Lease reports and asks for a job. Without one it returns nil.
	Lease(ctx context.Context, r checks.Report) (*checks.Job, error)
	Accept(ctx context.Context, envelope []byte) error
	Return(ctx context.Context, job checks.Job) error
}

// BuiltIn is the Source of the vantage point inside the server.
func BuiltIn(s *checks.Service, id uuid.UUID) Source { return builtInSource{s, id} }

type builtInSource struct {
	checks *checks.Service
	id     uuid.UUID
}

func (b builtInSource) Lease(ctx context.Context, r checks.Report) (*checks.Job, error) {
	return b.checks.Lease(ctx, b.id, r)
}
func (b builtInSource) Accept(ctx context.Context, envelope []byte) error {
	return b.checks.Accept(ctx, b.id, envelope)
}
func (b builtInSource) Return(ctx context.Context, j checks.Job) error {
	return b.checks.Return(ctx, b.id, j.OrgID, j.ID, j.Attempt)
}

// Agent is what a vantage point runs. It does what a job says only if it is a recipe that this program has, with parameters
// that the recipe accepts. It signs nothing but the observations that it has made.
type Agent struct {
	Source Source
	ID     uuid.UUID
	Key    ed25519.PrivateKey
	// Recipes and Env are what recipes run with. Families is Guard.RoutedFamilies of the same guard.
	Recipes  *recipes.Registry
	Env      *recipes.Env
	Families func() (netguard.Families, error)
	Version  string
	Logger   *slog.Logger
	// Now is the clock that Env has too.
	Now func() time.Time
	// Poll replaces pollInterval in tests.
	Poll time.Duration
}

// Run works until ctx is cancelled. It then stops the recipes that are running, gives their leases back, and returns nil. It
// returns checks.ErrUnknownVantage if the server does not accept this vantage point any more.
func (a *Agent) Run(ctx context.Context) error {
	poll := cmp.Or(a.Poll, pollInterval)
	// They run in this order at the end: cancel first, then Wait.
	var working sync.WaitGroup
	defer working.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	slots := make(chan struct{}, parallelJobs)
	failures := 0
	for {
		busy := false
		select {
		case slots <- struct{}{}:
		default:
			busy = true
		}
		job, err := a.lease(ctx, busy)
		if job == nil && !busy {
			<-slots
		}
		if job != nil {
			failures = 0
			received := time.Now()
			// Also if ctx has been cancelled meanwhile: work then gives the lease back.
			working.Go(func() {
				defer func() { <-slots }()
				a.work(ctx, *job, received)
			})
			continue
		}
		pause := poll
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, checks.ErrUnknownVantage):
			return err
		case errors.Is(err, checks.ErrClock):
			failures = 0
			a.Logger.WarnContext(ctx, "the clock differs too much from that of the server, so there is no work; synchronise it", "error", err.Error())
		case err != nil:
			pause = backoff(poll, failures)
			failures++
			a.Logger.WarnContext(ctx, "the server cannot be asked for work; trying again", "error", err.Error(), "retry_in", pause.Round(time.Millisecond).String())
		default:
			if failures > 0 {
				a.Logger.InfoContext(ctx, "the server can be reached again")
			}
			failures = 0
		}
		if !sleep(ctx, pause) {
			return nil
		}
	}
}

// backoff returns the time to wait after so many failures in a row: about a second at first, twice as long each time, and not
// always the same, so that vantage points do not all come back to a restarted server at once.
func backoff(poll time.Duration, failures int) time.Duration {
	d := min(poll/5<<min(failures, 10), maxBackoff)
	return d*3/4 + rand.N(d/4+1)
}

// sleep returns false if ctx is cancelled first.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// call runs fn with a time limit, but not cancelled with ctx. A request that is cut off could have leased a job, or stored a
// result, without anybody here knowing.
func call(ctx context.Context, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	return fn(ctx)
}

func (a *Agent) lease(ctx context.Context, busy bool) (job *checks.Job, err error) {
	if ctx.Err() != nil {
		return nil, nil
	}
	routed, familiesErr := a.Families()
	if familiesErr != nil {
		a.Logger.WarnContext(ctx, "the operating system does not say for which address families there is a route", "error", familiesErr.Error())
	}
	families := []string{}
	if routed.IPv4 {
		families = append(families, "ipv4")
	}
	if routed.IPv6 {
		families = append(families, "ipv6")
	}
	err = call(ctx, func(ctx context.Context) (err error) {
		job, err = a.Source.Lease(ctx, checks.Report{Clock: a.Now(), AgentVersion: a.Version, Families: families, Busy: busy})
		return err
	})
	return job, err
}

// work does one job. If there is no result to send, it gives the lease back, so that nobody waits for it.
func (a *Agent) work(ctx context.Context, job checks.Job, received time.Time) {
	logger := a.Logger.With("job_id", job.ID.String(), "run_id", job.RunID.String(), "org_id", job.OrgID.String(), "recipe", job.Recipe.ID)
	envelope, o, err := a.observe(ctx, job)
	if err == nil {
		// Past this time the server would refuse it. The clock that measures it is ours, and does not jump.
		err = a.submit(ctx, envelope, received.Add(checks.LeaseTime))
	}
	if err == nil {
		logger.InfoContext(ctx, "check done", "outcome", string(o.Outcome), "reason", o.OutcomeReason)
		return
	}
	if ctx.Err() != nil {
		logger.InfoContext(ctx, "a check was stopped, because the vantage point is stopping")
	} else {
		logger.ErrorContext(ctx, "a check gave no result", "error", err.Error())
	}
	if _, refused := errors.AsType[*checks.Refusal](err); refused {
		return // The server has decided. It leases the job again when the lease has run out.
	}
	if err := call(ctx, func(ctx context.Context) error { return a.Source.Return(ctx, job) }); err != nil {
		logger.WarnContext(ctx, "the lease could not be given back; it runs out by itself", "error", err.Error())
	}
}

// observe checks the job, runs its recipe and signs the observation. The server is not trusted to say what to do beyond a choice
// from the recipes of this program: nothing is sent for a job that is not such a choice.
func (a *Agent) observe(ctx context.Context, job checks.Job) (envelope []byte, o *evidence.Observation, err error) {
	if job.VantageID != a.ID {
		return nil, nil, fmt.Errorf("the job is for vantage point %s", job.VantageID)
	}
	recipe, ok := a.Recipes.Lookup(job.Recipe.ID, job.Recipe.Version)
	if !ok {
		return nil, nil, fmt.Errorf("this version does not have recipe %q version %d", job.Recipe.ID, job.Recipe.Version)
	}
	if job.Params, err = recipe.CanonicalParams(job.Params); err != nil {
		return nil, nil, fmt.Errorf("the parameters are not valid: %w", err)
	}
	result, err := recipe.Run(ctx, a.Env, job.Target, job.Params)
	if err != nil {
		return nil, nil, fmt.Errorf("the job is not valid: %w", err)
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err() // The recipe was cut short. Its result says something about us and not about the target.
	}
	if o, err = job.Observation(result, a.Version); err != nil {
		return nil, nil, err
	}
	env, err := evidence.Sign(o, a.Key)
	if err != nil {
		return nil, nil, fmt.Errorf("sign the observation: %w", err)
	}
	return env.Bytes(), o, nil
}

// submit sends an observation until the server has it. The same bytes can be sent any number of times: the server keeps the
// first and accepts them again.
func (a *Agent) submit(ctx context.Context, envelope []byte, until time.Time) error {
	ahead := 0
	for failures := 0; ; {
		err := call(ctx, func(ctx context.Context) error { return a.Source.Accept(ctx, envelope) })
		refusal, refused := errors.AsType[*checks.Refusal](err)
		var pause time.Duration
		switch {
		case err == nil:
			return nil
		case refused && refusal.Code == checks.RefusedAhead && ahead < aheadAttempts:
			ahead++
			pause = aheadPause
		case refused, errors.Is(err, checks.ErrUnknownVantage):
			return err
		default:
			pause = backoff(cmp.Or(a.Poll, pollInterval), failures)
			failures++
		}
		if !time.Now().Add(pause).Before(until) || !sleep(ctx, pause) {
			return err
		}
	}
}
