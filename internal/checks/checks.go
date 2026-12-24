// Package checks makes the runs of checks. A run asks every vantage point that takes part in it for one signed
// observation, by a job that the vantage point leases, and turns the observations into a verdict. It owns `runs`,
// `jobs` and `observations`.
//
// # The life of a run
//
//  1. Create makes the run and its jobs, in the transaction of the change that needs it and under the lock of the ledger.
//  2. Each vantage point takes its job with Lease, observes the target and sends the signed observation to Accept.
//  3. When no job is open any more, or the deadline has passed, the run is concluded once: the verdict is worked out with
//     rules.Quorum and handed to the package that asked for the run, which writes the ledger entry in the same
//     transaction. Accept does this after the last observation. Sweep does it for whatever is left, for example after a
//     crash, so nothing depends on a process that goes on running.
//
// # Locks
//
// Create and the conclusion hold the lock of the ledger (see internal/ledger). Accept and Lease do not, because they add
// no entry. Accept locks the run and then the job, as the conclusion does. Lease locks only jobs, and passes over those
// that somebody else has locked.
package checks

import (
	"context"
	"errors"
	"log/slog"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/store"
)

// The times of a run. docs/decisions/0013-domains-and-runs.md gives the reasons.
const (
	// ClockBound is how far the clock of a vantage point may be from that of the server. One that is further off gets no
	// work.
	ClockBound = 2 * time.Second
	// StartDelay lies between the entry that a run answers and its first job. It is longer than ClockBound, so that no
	// observation seems to be older than that entry.
	StartDelay = 5 * time.Second
	// LeaseTime is enough for a recipe, which ends after 45 seconds at the latest, and for sending the result.
	LeaseTime = 90 * time.Second
	// MaxAttempts is how often a job is leased.
	MaxAttempts = 3
	// ReportInterval is how often a vantage point has to ask for work, also if there is none.
	ReportInterval = 30 * time.Second
	// SilentAfter is when a vantage point counts as not reporting: two reports are missing, with some room for delays.
	SilentAfter = 2*ReportInterval + 10*time.Second
	// RunTime is how long a run may take. It leaves time for jobs that wait because the vantage points are busy. The jobs of a
	// silent vantage point, and of one whose clock is off, are given up after SilentAfter.
	RunTime = 15 * time.Minute
	// maxOwnershipSpacing bounds the spacing of ownership checks, whatever the policy says. They ask name servers and not the
	// host that the spacing protects, and an organisation must not be able to put off the check that ends its own right.
	maxOwnershipSpacing = 15 * time.Minute
)

// MaxObservationBytes is the largest envelope that is accepted. The bounds of recipes.md stay far below it.
const MaxObservationBytes = 256 << 10

// Subject is what a run is about, as far as it decides whether the run is allowed.
type Subject struct {
	Purpose evidence.Purpose
	Target  string
	// Params are in canonical form.
	Params []byte
	// DomainID is set for ownership runs, as long as the organisation has the domain, and CaseID for all others.
	DomainID, CaseID uuid.UUID
}

// Authority says whether a target may be checked. It is asked when a run is created and again whenever a job is leased.
type Authority interface {
	// AuthoriseTarget returns ErrNotAuthorised, wrapped or not, if the target may not be checked now. It must not lock or
	// change anything.
	AuthoriseTarget(ctx context.Context, tx store.Tx, orgID uuid.UUID, s Subject) error
}

// VerdictHandler is the package that asked for a run.
type VerdictHandler interface {
	// ConcludeRun applies the verdict of a run and writes its ledger entry, if it has one. If what the run was made for has
	// moved on, it changes nothing and returns an Effect that says so. An error undoes everything, and the run is concluded
	// again later.
	ConcludeRun(ctx context.Context, tx store.Tx, w *ledger.Writer, c *Conclusion) (Effect, error)
}

// Conclusion is the result of a run.
type Conclusion struct {
	Subject
	RunID uuid.UUID
	// AnswersState and AnswersSeq are those of the Request.
	AnswersState string
	AnswersSeq   uint64
	Attempt      int
	// Run has the verdict and the observations that count, for the rules on several runs. Its Seq is not set.
	Run rules.Run
	// Statements are what the vantage points signed, in the order of Run.Observations.
	Statements []*evidence.Observation

	verdict evidence.Verdict
}

// Verdict returns the block for the ledger entry with this header. It fails if an observation has finished after the
// time of the entry, which the verifier would refuse.
func (c *Conclusion) Verdict(h evidence.EntryHeader) (*evidence.Verdict, error) {
	if c.Run.Time().After(h.RecordedAt.Time()) {
		return nil, errAheadOfClock
	}
	v := c.verdict
	return &v, nil
}

// Effect is what a VerdictHandler has done.
type Effect struct {
	// Applied is false if the subject had left the state that the run was made for.
	Applied bool
	// Entry is the ledger entry with the verdict, or nil if there is none.
	Entry *ledger.Entry
	// CleanStreak is set for verify_fix.
	CleanStreak *int
}

var (
	// ErrNotAuthorised means that the target may not be checked: its domain is not proven, or it is unknown.
	ErrNotAuthorised = errors.New("the target may not be checked")
	// ErrRunning means that another run of the same domain or case is under way.
	ErrRunning = errors.New("a run is under way")

	errAheadOfClock = errors.New("an observation has finished after the time that the entry would get")
)

// Limit is the reason of a LimitError, and the code of the problem that the API answers with.
type Limit string

const (
	// LimitSpacing: the target was checked a short time ago.
	LimitSpacing Limit = "check_spacing"
	// LimitQuota: the organisation has too many runs under way, or has started too many in the last hour.
	LimitQuota Limit = "run_quota_exceeded"
)

// LimitError means that a run cannot start yet.
type LimitError struct {
	Limit Limit
	// RetryAfter is when it is worth trying again. It is at least a second.
	RetryAfter time.Duration
}

func (e *LimitError) Error() string {
	return "no run can start yet: " + string(e.Limit) + ", try again in " + e.RetryAfter.String()
}

// Options are what the service needs.
type Options struct {
	Store   *store.Store
	Clock   clock.Clock
	Ledger  *ledger.Ledger
	Recipes *recipes.Registry
	Logger  *slog.Logger
}

// Service makes runs. SetAuthority and Handle must be called before it is used, and not after.
type Service struct {
	st        *store.Store
	clk       clock.Clock
	ledger    *ledger.Ledger
	recipes   *recipes.Registry
	logger    *slog.Logger
	authority Authority
	handlers  map[evidence.Purpose]VerdictHandler
	limit     int // How many runs one Sweep concludes.
}

// New returns a service that makes no runs until it has an authority and a handler.
func New(o Options) *Service {
	return &Service{
		st: o.Store, clk: o.Clock, ledger: o.Ledger, recipes: o.Recipes, logger: o.Logger,
		handlers: map[evidence.Purpose]VerdictHandler{}, limit: sweepLimit,
	}
}

// SetAuthority registers who decides about targets.
func (s *Service) SetAuthority(a Authority) { s.authority = a }

// Handle registers who gets the verdicts of the runs with this purpose. Runs with a purpose that nobody handles cannot be
// created.
func (s *Service) Handle(p evidence.Purpose, h VerdictHandler) { s.handlers[p] = h }

// now is the time of the clock in the precision of the database.
func (s *Service) now() time.Time { return s.clk.Now().Round(0).UTC().Truncate(time.Microsecond) }
