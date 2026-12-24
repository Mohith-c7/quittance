package packs

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/store"
)

// auditEnv has a ledger of more than n entries.
func auditEnv(t *testing.T, n int) *env {
	t.Helper()
	l := evidencetest.NewReady(t, "audit")
	for i := 0; len(l.Entries) < n; i++ {
		c := l.NewCase(evidencetest.PortCheck(fmt.Sprintf("h%d.example.com", i), `{"port":5432}`))
		c.Reproduce(evidencetest.E, evidencetest.E, evidencetest.E)
		c.ClaimFix()
		c.VerifyClean(3)
		c.Close()
	}
	return newEnvWith(t, l)
}

// pipeListener accepts connections without the buffers of the operating system. Windows takes a write of any size into the
// memory of the kernel at once, where a test cannot see it. Linux takes a few megabytes, and the rest stays with the program.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
}

func (l pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l pipeListener) Close() error   { close(l.closed); return nil }
func (l pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

// The server works on one pack at a time because "several large ones at once could use up the memory of the machine"
// (API.working). Clients that do not read what they asked for must not get around that: each keeps a whole file in memory
// until transferTimeout is over.
func TestAuditStalledDownloadsDoNotPileUpInMemory(t *testing.T) {
	e := auditEnv(t, 20)
	p, err := e.create(t.Context(), e.caller, always[0], always[1])
	if err != nil {
		t.Fatal(err)
	}
	// A large file in the place of a pack that takes minutes to make. Only its size matters here, so nothing verifies it.
	content := make([]byte, 32<<20)
	_, _ = rand.Read(content)
	p.ID, p.Digest, p.Size = uuid.NewV7(), sha256.Sum256(content), int64(len(content))
	if err := e.db.Store.TenantTx(t.Context(), e.caller.OrgID, func(ctx context.Context, tx store.Tx) error {
		return insert(ctx, tx, e.caller, p, content)
	}); err != nil {
		t.Fatal(err)
	}
	content = nil
	e.Verify = func([]byte, evidence.Digest) (Contents, error) {
		return Contents{evidence.ID(e.caller.OrgID), p.FromEntry, p.ToEntry, p.HeadEntry}, nil
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /packs/{packId}/download", e.Download)
	ln := pipeListener{make(chan net.Conn), make(chan struct{})}
	srv := &http.Server{Handler: mux, ReadTimeout: time.Minute, WriteTimeout: time.Minute}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := heap()
	const clients = 8
	for range clients {
		conn, server := net.Pipe()
		t.Cleanup(func() { _ = conn.Close() })
		ln.conns <- server
		fmt.Fprintf(conn, "GET /packs/%s/download HTTP/1.1\r\nHost: test\r\n\r\n", p.ID)
		// The answer has begun, so the turn was given to the next request. Nothing more is read.
		res, err := http.ReadResponse(bufio.NewReaderSize(conn, 16), nil)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%v, %v\n%s", res, err, e.logs)
		}
	}
	time.Sleep(time.Second)
	after := heap()
	held := after - min(before, after)
	t.Logf("a pack of %d bytes; %d stalled downloads hold %d bytes", p.Size, clients, held)
	if held > 3*uint64(p.Size) {
		t.Errorf("%d stalled downloads keep %.1f whole packs in memory at the same time", clients, float64(held)/float64(p.Size))
	}
}

// One organisation must not be able to keep all others from making and downloading packs.
func TestAuditOneOrganisationCannotKeepOthersFromTheirPacks(t *testing.T) {
	e := auditEnv(t, 200)
	start := time.Now()
	if _, err := e.create(t.Context(), e.caller, always[0], always[1]); err != nil {
		t.Fatal(err)
	}
	one := time.Since(start)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	const queued = 12
	done := make(chan struct{}, queued)
	for range queued {
		go func() { _, _ = e.create(ctx, e.caller, always[0], always[1]); done <- struct{}{} }()
	}
	time.Sleep(one / 2)
	other := e.caller
	other.OrgID = e.caller.UserID // Another organisation. It has no ledger, but it does not get that far.
	// The time limit of a request, on the scale of these small packs.
	wait, cancel := context.WithTimeout(t.Context(), 4*one)
	defer cancel()
	_, err := e.create(wait, other, always[0], always[1])
	if errors.Is(err, context.DeadlineExceeded) && strings.Contains(err.Error(), "wait for another pack") {
		t.Errorf("the other organisation did not get its turn within the time of 4 packs: %v", err)
	}
	stop()
	for range queued {
		<-done
	}
}
