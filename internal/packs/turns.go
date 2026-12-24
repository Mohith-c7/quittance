package packs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"uuid"
)

// waitTimeout bounds how long a request waits for its turn.
const waitTimeout = 2 * time.Minute

var errBusy = errors.New("wait for another pack")

// turns lets one request at a time work on a pack, because several large ones at once could use up the memory of the
// machine. An organisation gets one turn after another only if no other one is waiting: its requests first wait for each other,
// so that at most one of them is among those that wait for the server. However many it sends, the others wait for one pack of
// it and not for all.
type turns struct {
	server chan struct{}

	mu   sync.Mutex
	orgs map[uuid.UUID]*orgTurn // those with a request that waits or works
}

type orgTurn struct {
	turn     chan struct{}
	requests int
}

func newTurns() *turns {
	return &turns{server: make(chan struct{}, 1), orgs: map[uuid.UUID]*orgTurn{}}
}

// acquire waits for the turn of a request of the organisation, which must call release. The error is errBusy, and the reason
// why the wait ended.
func (t *turns) acquire(ctx context.Context, orgID uuid.UUID) (release func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, waitTimeout)
	defer cancel()
	org := t.enter(orgID)
	if err := take(ctx, org.turn); err != nil {
		t.leave(orgID, org)
		return nil, err
	}
	if err := take(ctx, t.server); err != nil {
		<-org.turn
		t.leave(orgID, org)
		return nil, err
	}
	return func() {
		<-t.server
		<-org.turn
		t.leave(orgID, org)
	}, nil
}

func take(ctx context.Context, turn chan struct{}) error {
	select {
	case turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%w: %w", errBusy, ctx.Err())
	}
}

func (t *turns) enter(orgID uuid.UUID) *orgTurn {
	t.mu.Lock()
	defer t.mu.Unlock()
	org := t.orgs[orgID]
	if org == nil {
		org = &orgTurn{turn: make(chan struct{}, 1)}
		t.orgs[orgID] = org
	}
	org.requests++
	return org
}

func (t *turns) leave(orgID uuid.UUID, org *orgTurn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if org.requests--; org.requests == 0 {
		delete(t.orgs, orgID)
	}
}
