package ledger

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// ErrBusy means that a transaction did not get its turn to write to the ledger. Nothing has happened, and it can be tried again.
var ErrBusy = fmt.Errorf("others are writing to the ledger of the organisation: %w", httpx.ErrBusy)

const (
	// maxWaiting is how many writers of one organisation wait at a time in this process, besides the one that writes.
	maxWaiting = 32
	// turnTimeout bounds the wait in this process, and lockTimeout the wait for a writer in another one. The largest upload holds
	// the lock for about ten seconds. Together they are less than the time in which the server has to answer.
	turnTimeout = 20 * time.Second
	lockTimeout = 30 * time.Second
)

// Write runs fn in a transaction that holds the lock of the ledger, as described above.
//
// Writers of one organisation wait for each other before they take a connection. All organisations share the connections, so
// if they waited in PostgreSQL, a few requests of one organisation could leave none for the others. fn must not call Write for the
// same organisation, which would wait for itself.
func (l *Ledger) Write(ctx context.Context, st *store.Store, orgID uuid.UUID, fn func(context.Context, store.Tx, *Writer) error) error {
	leave, err := l.queue.enter(ctx, orgID)
	if err != nil {
		return err
	}
	defer leave()
	return st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		w, err := l.Lock(ctx, tx, orgID)
		if err != nil {
			return err
		}
		return fn(ctx, tx, w)
	})
}

// queue lets one writer of each organisation go on at a time.
type queue struct {
	timeout time.Duration
	max     int

	mu   sync.Mutex
	orgs map[uuid.UUID]*turn // those with a writer
}

type turn struct {
	taken   chan struct{}
	writers int // that write or wait
}

func newQueue() *queue {
	return &queue{timeout: turnTimeout, max: maxWaiting, orgs: map[uuid.UUID]*turn{}}
}

// enter waits for the turn of a writer, who then has to call leave.
func (q *queue) enter(ctx context.Context, orgID uuid.UUID) (leave func(), err error) {
	q.mu.Lock()
	t := q.orgs[orgID]
	if t == nil {
		t = &turn{taken: make(chan struct{}, 1)}
		q.orgs[orgID] = t
	}
	if t.writers > q.max {
		q.mu.Unlock()
		return nil, ErrBusy
	}
	t.writers++
	q.mu.Unlock()
	forget := func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		if t.writers--; t.writers == 0 {
			delete(q.orgs, orgID)
		}
	}
	timer := time.NewTimer(q.timeout)
	defer timer.Stop()
	select {
	case t.taken <- struct{}{}:
		return func() {
			<-t.taken
			forget()
		}, nil
	case <-timer.C:
		err = ErrBusy
	case <-ctx.Done():
		err = fmt.Errorf("wait for the ledger: %w", ctx.Err())
	}
	forget()
	return nil, err
}

// isLockTimeout reports whether PostgreSQL gave up waiting for a lock (lock_not_available).
func isLockTimeout(err error) bool {
	e, ok := errors.AsType[*pgconn.PgError](err)
	return ok && e.Code == "55P03"
}
