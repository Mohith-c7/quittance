package packs

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/ledgertest"
)

// "One pack at a time" is there because "several large ones at once could use up the memory of the machine" (packs.go). A
// download gives up its turn before the file is sent, and keeps the file in memory until the client has taken it, for up to
// ten minutes. So clients that do not read can make the server hold any number of files.
func TestQASlowDownloadsDoNotPileUpInMemory(t *testing.T) {
	e := newEnv(t)
	good, err := e.create(t.Context(), e.caller, always[0], always[1])
	if err != nil {
		t.Fatal(err)
	}
	const size, clients = 4 << 20, 16
	big := good
	big.ID = uuid.NewV7()
	content := make([]byte, size) // The verifier would need a real ledger of this size, so it is replaced.
	_, _ = rand.Read(content)
	big.Digest = sha256.Sum256(content)
	if err := e.db.Store.TenantTx(t.Context(), e.caller.OrgID, func(ctx context.Context, tx store.Tx) error {
		return insert(ctx, tx, e.caller, big, content)
	}); err != nil {
		t.Fatal(err)
	}
	content = nil
	e.Verify = func([]byte, evidence.Digest) (Contents, error) {
		return Contents{evidence.ID(e.caller.OrgID), good.FromEntry, good.ToEntry, good.HeadEntry}, nil
	}
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := heap()
	sending, read := make(chan struct{}, clients), make(chan struct{})
	var wg sync.WaitGroup
	for range clients {
		wg.Go(func() {
			r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
			r.SetPathValue("packId", big.ID.String())
			e.Download(&slowClient{ResponseWriter: httptest.NewRecorder(), sending: sending, read: read}, r)
		})
	}
	reached := 0
	for wait := time.After(20 * time.Second); reached < clients; reached++ {
		select {
		case <-sending:
			continue
		case <-wait:
		}
		break
	}
	held := heap() - before
	close(read)
	wg.Wait()
	t.Logf("%d of %d downloads are being sent at once and keep %d MiB in memory", reached, clients, held>>20)
	if held > 4*size {
		t.Errorf("%d downloads of %d MiB that nobody reads keep %d MiB of the server", reached, size>>20, held>>20)
	}
}

// slowClient is the connection of a client that does not read: a write blocks until read is closed.
type slowClient struct {
	http.ResponseWriter
	sending chan<- struct{}
	read    <-chan struct{}
}

func (c *slowClient) SetWriteDeadline(time.Time) error { return nil }

func (c *slowClient) Write(b []byte) (int, error) {
	select {
	case c.sending <- struct{}{}:
	case <-c.read: // A download can take several writes, and nobody counts those that come after the client has begun to read.
	}
	<-c.read
	runtime.KeepAlive(b)
	return len(b), nil
}

// Many people of two organisations at once: everybody gets a pack of their own ledger, each is whole, and each step has
// its audit event.
func TestQAManyAtOnceInTwoOrganisations(t *testing.T) {
	e := newEnv(t)
	other := evidencetest.NewReady(t, "other")
	other.NewCase(evidencetest.PortCheck("db.other.example", `{"port":22}`)).Reproduce(evidencetest.E, evidencetest.E)
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	if err != nil {
		t.Fatal(err)
	}
	org := ledgertest.Store(t, e.db.Store, master, "other", other)
	e.Observations.(ledgertest.Observations)[org] = other
	theirs := e.caller
	theirs.OrgID = org
	const each = 6
	var wg sync.WaitGroup
	for i := range 2 * each {
		c := e.caller
		if i%2 == 1 {
			c = theirs
		}
		wg.Go(func() {
			p, err := e.create(t.Context(), c, always[0], always[1])
			if err != nil {
				t.Errorf("create: %v", err)
				return
			}
			got, content, err := e.open(t.Context(), c, p.ID)
			if err != nil {
				t.Errorf("open: %v", err)
				return
			}
			pack, err := evidence.ParsePack(content)
			if err != nil || pack.OrgID != evidence.ID(c.OrgID) || got.Digest != p.Digest {
				t.Errorf("the pack of %s: %v", c.OrgID, err)
			}
			// The id of a pack of the other organisation is unknown here.
			wrong := e.caller
			if c.OrgID == e.caller.OrgID {
				wrong = theirs
			}
			if _, content, err := e.open(t.Context(), wrong, p.ID); err == nil || content != nil {
				t.Error("a pack was given to the other organisation")
			}
		})
	}
	wg.Wait()
	if got := e.db.QueryAdmin(t, `select string_agg(org || ' ' || action || ' ' || n, ', ' order by org, action) from (
		select case when org_id = '`+org.String()+`' then 'theirs' else 'ours' end as org, action, count(*)::text as n
		from audit_events where action like 'pack.%' group by 1, 2) x`); got != "ours pack.created 6, ours pack.downloaded 6, theirs pack.created 6, theirs pack.downloaded 6" {
		t.Errorf("events: %s", got)
	}
}

// A client that goes away while its pack is made leaves nothing behind, and the turn to the next.
func TestQAAClientThatGoesAwayLeavesItsTurn(t *testing.T) {
	e := newEnv(t)
	started, goOn := make(chan struct{}), make(chan struct{})
	var once sync.Once
	e.Verify = func(pack []byte, trusted evidence.Digest) (Contents, error) {
		once.Do(func() { close(started); <-goOn })
		return verify(pack, trusted)
	}
	url := e.serve(time.Minute)
	ctx, cancel := context.WithCancel(t.Context())
	gone := make(chan error, 1)
	go func() {
		req, err := http.NewRequestWithContext(ctx, "POST", url+"/packs", strings.NewReader(`{"from":"2000-01-01T00:00:00Z","to":"2100-01-01T00:00:00Z"}`))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			var res *http.Response
			if res, err = http.DefaultClient.Do(req); err == nil {
				res.Body.Close()
			}
		}
		gone <- err
	}()
	select {
	case <-started:
	case err := <-gone:
		t.Fatalf("the request ended before the pack was verified: %v", err)
	}
	cancel()
	if err := <-gone; err == nil {
		t.Fatal("the client got an answer")
	}
	time.Sleep(200 * time.Millisecond) // Until the server has noticed.
	close(goOn)
	res := e.post(url)
	defer res.Body.Close()
	var created struct{ ID string }
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("the next client: %d, %v", res.StatusCode, err)
	}
	if got := e.count(); got != "1" {
		t.Errorf("%s packs are stored, want only that of the second client", got)
	}
}

// Every period of the ledger, by the times of its entries: the pack verifies, has every entry of the period, and discloses
// from outside it only keys, policies and earlier entries of cases that are in it.
func TestQAEveryPeriodVerifiesAndDisclosesNoMore(t *testing.T) {
	e := newEnv(t)
	head := uint64(len(e.l.Entries))
	predicates := map[uint64]evidence.Predicate{}
	for i, env := range e.l.Entries {
		p, err := env.Statement()
		if err != nil {
			t.Fatal(err)
		}
		predicates[uint64(i+1)] = p
	}
	for from := uint64(1); from <= head; from += 2 {
		for _, to := range []uint64{from, min(from+5, head), head} {
			what := fmt.Sprintf("entries %d to %d of %d", from, to, head)
			p, err := e.create(t.Context(), e.caller, e.timeOf(from), e.timeOf(to).Add(time.Microsecond))
			if err != nil {
				t.Errorf("%s: %v", what, err)
				continue
			}
			_, content, err := e.open(t.Context(), e.caller, p.ID)
			if err != nil {
				t.Errorf("%s: %v", what, err)
				continue
			}
			pack, err := evidence.ParsePack(content)
			if err != nil {
				t.Fatal(err)
			}
			has, inRange := map[uint64]bool{}, map[evidence.ID]bool{}
			for seq := p.FromEntry; seq <= p.ToEntry; seq++ {
				if c, ok := predicates[seq].(*evidence.CaseEvent); ok {
					inRange[c.CaseID] = true
				}
			}
			for _, entry := range pack.Entries {
				has[entry.Seq] = true
				if entry.Seq >= p.FromEntry && entry.Seq <= p.ToEntry {
					continue
				}
				switch outside := predicates[entry.Seq].(type) {
				case *evidence.KeyEvent, *evidence.PolicyEvent:
				case *evidence.CaseEvent:
					if !inRange[outside.CaseID] || entry.Seq > p.ToEntry {
						t.Errorf("%s: discloses entry %d, %s of a case that is not in the period", what, entry.Seq, outside.Event)
					}
				default:
					t.Errorf("%s: discloses entry %d, a %T", what, entry.Seq, outside)
				}
			}
			for seq := p.FromEntry; seq <= p.ToEntry; seq++ {
				if !has[seq] {
					t.Errorf("%s: entry %d is missing", what, seq)
				}
			}
		}
	}
}

// What a download says must be what it sends, also when the file is asked for in part or only its header.
func TestQAPartsOfAPack(t *testing.T) {
	e := newEnv(t)
	url := e.serve(time.Minute)
	p, err := e.create(t.Context(), e.caller, always[0], always[1])
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*http.Request){
		"whole": func(*http.Request) {}, "range": func(r *http.Request) { r.Header.Set("Range", "bytes=0-9") },
		"conditional": func(r *http.Request) { r.Header.Set("If-None-Match", "*") },
	} {
		req, err := http.NewRequestWithContext(t.Context(), "GET", url+"/packs/"+p.ID.String()+"/download", nil)
		if err != nil {
			t.Fatal(err)
		}
		change(req)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || sha256.Sum256(content) != p.Digest {
			t.Errorf("%s: %d with %d bytes, %v", name, res.StatusCode, len(content), err)
		}
	}
}
