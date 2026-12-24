package ledger

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

func TestQueue(t *testing.T) {
	t.Parallel()
	q := newQueue()
	q.max = 1
	a, b := uuid.New(), uuid.New()
	leave, err := q.enter(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	other, err := q.enter(t.Context(), b)
	if err != nil {
		t.Fatalf("another organisation waits: %v", err)
	}
	other()
	next := make(chan func())
	go func() {
		leave, err := q.enter(context.Background(), a)
		if err != nil {
			t.Error(err)
		}
		next <- leave
	}()
	for full := false; !full; time.Sleep(time.Millisecond) {
		q.mu.Lock()
		full = q.orgs[a].writers == 2
		q.mu.Unlock()
	}
	if _, err := q.enter(t.Context(), a); !errors.Is(err, ErrBusy) || !errors.Is(err, httpx.ErrBusy) {
		t.Errorf("a third writer: %v", err)
	}
	select {
	case <-next:
		t.Fatal("two write at the same time")
	case <-time.After(20 * time.Millisecond):
	}
	leave()
	(<-next)()

	// Those that give up leave no trace.
	if leave, err = q.enter(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := q.enter(ctx, a); !errors.Is(err, context.Canceled) {
		t.Errorf("a request that was given up: %v", err)
	}
	q.timeout = time.Millisecond
	if _, err := q.enter(t.Context(), a); !errors.Is(err, ErrBusy) {
		t.Errorf("a writer whose time is over: %v", err)
	}
	leave()
	if len(q.orgs) != 0 {
		t.Errorf("%d organisations are left", len(q.orgs))
	}
}

// Writers wait for each other without a connection: with two, of which one writes, another organisation can go on.
func TestWritersWaitWithoutAConnection(t *testing.T) {
	e := newEnv(t)
	org, other := e.newOrg(), e.newOrg()
	st, err := store.Open(testContext(t), withParameter(e.db.RuntimeURL, "pool_max_conns=2"))
	e.must(err)
	defer st.Close()
	const waiting = 10
	done := make(chan error, waiting)
	e.must(e.Write(testContext(t), st, org, func(context.Context, store.Tx, *Writer) error {
		for range waiting {
			go func() {
				done <- e.Write(testContext(t), st, org, func(context.Context, store.Tx, *Writer) error { return nil })
			}()
		}
		for all := false; !all; time.Sleep(time.Millisecond) {
			e.queue.mu.Lock()
			all = e.queue.orgs[org].writers == waiting+1
			e.queue.mu.Unlock()
		}
		ctx, cancel := context.WithTimeout(testContext(t), 5*time.Second)
		defer cancel()
		return e.Write(ctx, st, other, func(context.Context, store.Tx, *Writer) error { return nil })
	}))
	for range waiting {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

func withParameter(url, parameter string) string {
	if strings.Contains(url, "?") {
		return url + "&" + parameter
	}
	return url + "?" + parameter
}

// shortened makes the time to wait for a lock shorter.
type shortened struct{ store.Tx }

func (s shortened) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if _, err := s.Tx.Exec(ctx, `set local lock_timeout = '50ms'`); err != nil {
		return pgconn.CommandTag{}, err
	}
	return s.Tx.Exec(ctx, sql, args...)
}

// The test after this one shortens the wait, so it cannot tell whether Lock limits it.
func TestLockLimitsTheWaitForOtherProcesses(t *testing.T) {
	e := newEnv(t)
	e.must(e.write(e.newOrg(), func(ctx context.Context, tx store.Tx, _ *Writer) error {
		var ms int64
		if err := tx.QueryRow(ctx, `select setting::bigint from pg_settings where name = 'lock_timeout' and unit = 'ms'`).Scan(&ms); err != nil {
			return err
		}
		if got := time.Duration(ms) * time.Millisecond; got != lockTimeout {
			t.Errorf("lock_timeout = %s, want %s", got, lockTimeout)
		}
		return nil
	}))
}

// PostgreSQL gives up waiting for a writer of another process.
func TestALockTimeoutMeansBusy(t *testing.T) {
	e := newEnv(t)
	org := e.newOrg()
	e.must(e.write(org, func(context.Context, store.Tx, *Writer) error {
		if err := e.db.Store.TenantTx(testContext(t), org, func(ctx context.Context, tx store.Tx) error {
			_, err := e.Lock(ctx, shortened{tx}, org)
			return err
		}); !errors.Is(err, ErrBusy) {
			t.Errorf("err = %v, want ErrBusy", err)
		}
		return nil
	}))
}
