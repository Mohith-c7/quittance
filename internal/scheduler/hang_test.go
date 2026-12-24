package scheduler

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/testutil/fakevantage"
)

// A task that hangs for one organisation is cut off, and the others get their turn in the same round.
func TestATaskThatHangsIsCutOff(t *testing.T) {
	i := fakevantage.New(t)
	orgs := []uuid.UUID{i.NewOrg(nil), i.NewOrg(nil), i.NewOrg(nil)}
	var done []uuid.UUID
	s := New(i.DB.Store, i.Logger(),
		Task{Name: "hangs for one", Do: func(ctx context.Context, orgID uuid.UUID) error {
			if orgID == orgs[0] {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}},
		Task{Name: "works", Do: func(ctx context.Context, orgID uuid.UUID) error { done = append(done, orgID); return ctx.Err() }},
	)
	if s.taskTimeout*2 > roundTimeout {
		t.Errorf("a task may take %s of the %s of a round", s.taskTimeout, roundTimeout)
	}
	s.taskTimeout = 20 * time.Millisecond
	if err := s.Round(i.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(done, orgs) {
		t.Errorf("done for %v, want %v", done, orgs)
	}
	if log := i.Logs.String(); strings.Count(log, "scheduled work failed") != 1 || strings.Count(log, "deadline exceeded") != 1 || !strings.Contains(log, "hangs for one") {
		t.Errorf("log = %s", log)
	}
}

// A round whose time is up goes on in the next one, so that no organisation is always the one that is left out.
func TestARoundGoesOnWhereTheLastOneStopped(t *testing.T) {
	i := fakevantage.New(t)
	orgs := []uuid.UUID{i.NewOrg(nil), i.NewOrg(nil), i.NewOrg(nil)}
	var end context.CancelFunc
	var visits []int
	s := New(i.DB.Store, i.Logger(), Task{Name: "takes the whole round for one", Do: func(ctx context.Context, orgID uuid.UUID) error {
		visits = append(visits, slices.Index(orgs, orgID))
		if orgID == orgs[0] {
			end()
		}
		return ctx.Err()
	}})
	for range 3 {
		var ctx context.Context
		ctx, end = context.WithCancel(i.Context())
		if err := s.Round(ctx); err == nil {
			t.Error("a round whose time was up has not said so")
		}
		end()
	}
	if want := []int{0, 1, 2, 0, 1, 2, 0}; !slices.Equal(visits, want) {
		t.Errorf("visits = %v, want %v", visits, want)
	}
}
