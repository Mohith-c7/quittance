package checks

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/store"
)

var (
	// ErrUnknownVantage means that no vantage point has the credential or the id, or that it has been revoked.
	ErrUnknownVantage = errors.New("unknown or revoked vantage point")
	// ErrClock means that the clock of the vantage point differs from that of the server by more than ClockBound.
	ErrClock = errors.New("the clock of the vantage point is too far off")
)

// Authenticate finds the vantage point that has the bearer credential.
func (s *Service) Authenticate(ctx context.Context, credential string) (uuid.UUID, error) {
	hash := sha256.Sum256([]byte(credential))
	var id uuid.UUID
	err := s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		id, err = vantageByCredential(ctx, tx, hash[:])
		return err
	})
	return id, err
}

// Report is what a vantage point says about itself when it asks for work.
type Report struct {
	// Clock is the time of its clock when it sent the report.
	Clock        time.Time
	AgentVersion string
	// Families are the address families for which it has a route: "ipv4" and "ipv6".
	Families []string
	// Busy means that it only reports, because it has as much work as it can do.
	Busy bool
}

// Validate checks the form of a report.
func (r Report) Validate() error {
	if r.AgentVersion == "" || len(r.AgentVersion) > 200 {
		return errors.New("the version must have 1 to 200 bytes")
	}
	for i, f := range r.Families {
		if (f != "ipv4" && f != "ipv6") || i > 0 && f == r.Families[0] || i > 1 {
			return errors.New("the address families must be ipv4 and ipv6, at most once each")
		}
	}
	return nil
}

// Job is a leased job: everything that a vantage point needs to observe and to sign.
type Job struct {
	ID, RunID, OrgID, VantageID uuid.UUID
	Recipe                      evidence.Recipe
	Params                      []byte
	Target                      string
	// Attempt counts the leases of the job, this one included, so it tells this lease from the others.
	Attempt int
	// LeaseExpiresAt is when the result has to be here, by the clock of the server.
	LeaseExpiresAt time.Time
}

// Observation makes the statement about a job from the result of its recipe. The vantage point signs it.
func (j Job) Observation(r recipes.Result, agentVersion string) (*evidence.Observation, error) {
	facts, err := encodeFacts(r.Facts)
	if err != nil {
		return nil, err
	}
	return &evidence.Observation{
		OrgID: evidence.ID(j.OrgID), RunID: evidence.ID(j.RunID), JobID: evidence.ID(j.ID), VantageID: evidence.ID(j.VantageID),
		Recipe: j.Recipe, Params: j.Params, Target: j.Target,
		StartedAt: evidence.At(r.StartedAt), FinishedAt: evidence.At(r.FinishedAt),
		Outcome: evidence.Outcome(r.Outcome), OutcomeReason: string(r.OutcomeReason),
		Control: evidence.Control{
			Resolver: r.Control.Resolver, Resolved: r.Control.Resolved,
			EndpointReachable: r.Control.EndpointReachable, EndpointFamilies: r.Control.EndpointFamilies,
		},
		Facts: facts, Netguard: evidence.Netguard(r.Netguard), AgentVersion: agentVersion,
	}, nil
}

// Lease records the report of a vantage point and gives it a job, or nil if there is none. A vantage point calls it at
// least once every ReportInterval, and can call it several times at once to work on several jobs.
//
// The organisations that have work take turns: the first is the one that this vantage point has not worked for the longest.
// An organisation with a long queue therefore delays the others by one job and not by its queue.
//
// Whether the target may be checked is asked again. If not, the job is given up.
func (s *Service) Lease(ctx context.Context, vantageID uuid.UUID, r Report) (*Job, error) {
	if err := r.Validate(); err != nil {
		return nil, fmt.Errorf("report of vantage point %s: %w", vantageID, err)
	}
	now := s.now()
	offset := r.Clock.Sub(now)
	var orgs []uuid.UUID
	if err := s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := recordReport(ctx, tx, vantageID, r, offset, now); err != nil {
			return err
		}
		if offset.Abs() > ClockBound || r.Busy {
			return nil // The report is kept, so that people see why the vantage point gets no work.
		}
		var err error
		orgs, err = organizationsWithJobs(ctx, tx, vantageID, now)
		return err
	}); err != nil {
		return nil, err
	}
	if offset.Abs() > ClockBound {
		return nil, ErrClock
	}
	for _, orgID := range orgs {
		job, givenUp, err := s.leaseFrom(ctx, orgID, vantageID)
		if err != nil {
			return nil, err
		}
		for _, runID := range givenUp {
			s.concludeSoon(ctx, orgID, runID)
		}
		if job != nil {
			return job, nil
		}
	}
	return nil, nil
}

// Return gives back the lease of a job that the vantage point will not finish, for example because it is stopping. Somebody
// may then lease the job at once. The lease counts as an attempt, so a job is not handed out for ever. attempt is that of the
// Job. If the vantage point does not have this lease any more, nothing happens: the job may have been leased again meanwhile,
// also to the same vantage point.
func (s *Service) Return(ctx context.Context, vantageID, orgID, jobID uuid.UUID, attempt int) error {
	var runID uuid.UUID
	err := s.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) (err error) {
		runID, err = returnJob(ctx, tx, orgID, jobID, vantageID, attempt)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	s.concludeSoon(ctx, orgID, runID) // It was the last attempt, perhaps.
	return nil
}

// leaseFrom leases the job of one organisation that has waited longest. givenUp are the runs whose job it gave up on the way.
func (s *Service) leaseFrom(ctx context.Context, orgID, vantageID uuid.UUID) (job *Job, givenUp []uuid.UUID, err error) {
	err = s.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		for {
			now := s.now()
			j, subject, err := lockNextJob(ctx, tx, orgID, vantageID, now)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // Another process has taken it, or the run is over.
			}
			if err != nil {
				return err
			}
			switch err := s.authority.AuthoriseTarget(ctx, tx, orgID, subject); {
			case errors.Is(err, ErrNotAuthorised):
				if err := abandonJob(ctx, tx, orgID, j.ID); err != nil {
					return err
				}
				givenUp = append(givenUp, j.RunID)
				continue
			case err != nil:
				return err
			}
			j.Attempt++
			j.LeaseExpiresAt = now.Add(LeaseTime)
			if err := leaseJob(ctx, tx, orgID, j.ID, now, j.LeaseExpiresAt); err != nil {
				return err
			}
			job = &j
			return nil
		}
	})
	if err != nil {
		return nil, nil, err
	}
	return job, givenUp, nil
}
