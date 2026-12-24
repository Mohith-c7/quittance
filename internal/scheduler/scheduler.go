// Package scheduler does the periodic work of the server: it asks each package again and again whether something is due for
// an organisation.
//
// It keeps no plan of its own. What is due follows from the times in the database and the clock, so a server that starts
// after a crash goes on where the last one stopped. Several servers may run at once: every task decides under a lock
// whether the work is still to be done.
//
// No organisation can keep the others waiting for long. Each task bounds what it does for one organisation in a round, and has a
// limited time for it. After a round that is cut short, the next one goes on after the organisation that it had come to.
package scheduler

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/tenancy"
)

// Interval is the time between two rounds. It bounds how late something is done.
const Interval = 5 * time.Second

const (
	// roundTimeout ends a round that takes too long. The next one goes on after the organisation where it stopped.
	roundTimeout = 5 * time.Minute
	// taskTimeout ends a task that hangs for one organisation, for example on a lock that a stuck session holds. Tasks do their
	// work in small transactions, so one that is only slow goes on in the next round where it was.
	taskTimeout = 30 * time.Second
)

// Task is one kind of work. Do does whatever is due for one organisation, and must be safe to run twice at the same time and to
// be cut short at any point.
type Task struct {
	Name string
	Do   func(ctx context.Context, orgID uuid.UUID) error
	// Limit replaces taskTimeout if it is set.
	Limit time.Duration
}

// Scheduler runs tasks.
type Scheduler struct {
	st     *store.Store
	logger *slog.Logger
	tasks  []Task
	// taskTimeout is the constant, except in tests.
	taskTimeout time.Duration
	// last is the organisation that the round has come to, or Nil after a round that has come to its end.
	last uuid.UUID
}

// New returns a scheduler. The tasks run in the order given.
func New(st *store.Store, logger *slog.Logger, tasks ...Task) *Scheduler {
	return &Scheduler{st: st, logger: logger, tasks: tasks, taskTimeout: taskTimeout}
}

// Round does everything that is due now. A task that fails or hangs for one organisation is logged and tried again in the next
// round. It holds up neither the other tasks nor, for longer than its time limit, the other organisations. If ctx ends before
// all organisations have had their turn, the next round begins after the one that it had come to. A scheduler does one round
// at a time.
func (s *Scheduler) Round(ctx context.Context) error {
	orgs, err := tenancy.OrganizationIDs(ctx, s.st)
	if err != nil {
		return fmt.Errorf("list organisations: %w", err)
	}
	// OrganizationIDs has a fixed order. An organisation that has been removed meanwhile only means a start at the first.
	next := slices.Index(orgs, s.last) + 1
	for _, orgID := range slices.Concat(orgs[next:], orgs[:next]) {
		for _, task := range s.tasks {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.last = orgID
			if err := s.do(ctx, task, orgID); err != nil && ctx.Err() == nil {
				s.logger.ErrorContext(ctx, "scheduled work failed and will be tried again",
					"task", task.Name, "org_id", orgID.String(), "error", err.Error())
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.last = uuid.Nil()
	return nil
}

func (s *Scheduler) do(ctx context.Context, task Task, orgID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(task.Limit, s.taskTimeout))
	defer cancel()
	return task.Do(ctx, orgID)
}

// Run does a round every interval until ctx is cancelled. It does nothing as long as ready returns an error, which is the
// case while the database has not been migrated.
func (s *Scheduler) Run(ctx context.Context, interval time.Duration, ready func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		round, cancel := context.WithTimeout(ctx, roundTimeout)
		if ready(round) == nil { // Whoever makes the server ready logs why it is not.
			if err := s.Round(round); err != nil && ctx.Err() == nil {
				s.logger.ErrorContext(ctx, "a round of scheduled work failed", "error", err.Error())
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
