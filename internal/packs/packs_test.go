package packs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/ledgertest"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

func TestMain(m *testing.M) { testutil.Main(m) }

func verify(pack []byte, trusted evidence.Digest) (Contents, error) {
	r, err := verifier.Verify(pack, verifier.Options{TrustedKey: &trusted})
	if err != nil {
		return Contents{}, err
	}
	return Contents{r.OrgID, r.FromSeq, r.ToSeq, r.HeadSeq}, nil
}

// env is an organisation with the full scenario of evidencetest on its ledger.
type env struct {
	*API
	t      testing.TB
	db     *testutil.DB
	clk    *clock.Fake
	l      *evidencetest.Ledger
	marks  evidencetest.Marks
	caller ledger.Caller
	logs   *bytes.Buffer
}

func newEnv(t testing.TB) *env {
	t.Helper()
	l, marks := evidencetest.FullScenario(t)
	e := newEnvWith(t, l)
	e.marks = marks
	return e
}

func newEnvWith(t testing.TB, l *evidencetest.Ledger) *env {
	t.Helper()
	e := &env{t: t, db: testutil.NewDB(t), logs: &bytes.Buffer{}, l: l}
	e.clk = clock.NewFake(e.l.Now.Add(time.Hour))
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	if err != nil {
		t.Fatal(err)
	}
	org := ledgertest.Store(t, e.db.Store, master, "acme", e.l)
	user := uuid.NewV7()
	e.db.ExecAdmin(t, `insert into users (id, email, display_name, password_hash, created_at) values ('`+user.String()+`', 'ada@example.com', 'Ada', '$argon2id$x', now())`)
	e.caller = ledger.Caller{OrgID: org, UserID: user, Actor: evidence.Actor{Type: evidence.ActorUser, ID: user.String(), AuthMethod: evidence.AuthSession}}
	logger := slog.New(slog.NewTextHandler(e.logs, nil))
	e.API = New(Options{
		Store: e.db.Store, Ledger: ledger.New(e.clk, master, logger), Clock: e.clk, Logger: logger,
		Observations: ledgertest.Observations{org: e.l}, Verify: verify, Generator: "test",
		Caller: func(context.Context) ledger.Caller { return e.caller },
	})
	return e
}

// timeOf returns when an entry was recorded.
func (e *env) timeOf(seq uint64) time.Time {
	p, err := e.l.Entries[seq-1].Statement()
	if err != nil {
		e.t.Fatal(err)
	}
	return p.(evidence.LedgerPredicate).Header().RecordedAt.Time()
}

// count returns how many packs are stored.
func (e *env) count() string { return e.db.QueryAdmin(e.t, `select count(*)::text from packs`) }

var always = [2]time.Time{time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)}

// The pack for a period is what evidence.BuildPack makes of the whole ledger in memory, for every kind of range.
func TestPackHasWhatThePeriodNeeds(t *testing.T) {
	e := newEnv(t)
	head := uint64(len(e.l.Entries))
	m := e.marks
	for _, tt := range [][2]uint64{
		{1, head}, {1, 1}, {head, head}, {6, 7}, {m.FirstClosure, m.FirstClosure}, {m.Recheck, m.Recheck}, {m.FixClaimed, m.FixClaimed},
		{m.Reproduced, m.Reproduced}, {m.Regression, m.Rotation}, {m.Rotation, m.Rotation}, {m.SecondClosure, m.SecondClosure},
	} {
		p, err := e.create(t.Context(), e.caller, e.timeOf(tt[0]), e.timeOf(tt[1]).Add(time.Microsecond))
		if err != nil {
			t.Fatalf("entries %d to %d: %v", tt[0], tt[1], err)
		}
		_, content, err := e.open(t.Context(), e.caller, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		got, err := evidence.ParsePack(content)
		if err != nil {
			t.Fatal(err)
		}
		want := e.l.Pack(tt[0], tt[1])
		if p.FromEntry != tt[0] || p.ToEntry != tt[1] || p.HeadEntry != head || p.Observations != len(want.Observations) || p.Size != int64(len(content)) {
			t.Errorf("entries %d to %d: %+v", tt[0], tt[1], p)
		}
		same := func(a, b []byte) bool { return bytes.Equal(a, b) }
		if !slices.EqualFunc(got.Entries, want.Entries, func(a, b evidence.PackEntry) bool { return a.Seq == b.Seq && same(a.Envelope, b.Envelope) }) ||
			!slices.EqualFunc(got.Observations, want.Observations, same) || !slices.Equal(got.Chain, want.Chain) {
			t.Errorf("entries %d to %d: the pack differs from that of the ledger in memory", tt[0], tt[1])
		}
		if got.Info.Generator != "test" || got.Info.GeneratedAt != e.clk.Now().Format(time.RFC3339) {
			t.Errorf("info = %+v", got.Info)
		}
	}
}

func TestPeriodBounds(t *testing.T) {
	e := newEnv(t)
	head := uint64(len(e.l.Entries))
	first, last := e.timeOf(1), e.timeOf(head)
	const tick = time.Microsecond
	for name, tt := range map[string]struct {
		from, to    time.Time
		first, last uint64 // 0 if the period is empty
	}{
		"everything":                {always[0], always[1], 1, head},
		"exactly the ledger":        {first, last.Add(tick), 1, head},
		"the end is not included":   {first, last, 1, head - 1},
		"the start is included":     {last, always[1], head, head},
		"after the last entry":      {last.Add(tick), always[1], 0, 0},
		"before the first entry":    {always[0], first, 0, 0},
		"between two entries":       {first.Add(tick), e.timeOf(2), 0, 0},
		"one entry in the middle":   {e.timeOf(9), e.timeOf(10), 9, 9},
		"longest possible in years": {time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC), 1, head},
	} {
		p, err := e.create(t.Context(), e.caller, tt.from, tt.to)
		if tt.first == 0 {
			if !errors.Is(err, errEmptyPeriod) {
				t.Errorf("%s: %+v, %v", name, p, err)
			}
			continue
		}
		if err != nil || p.FromEntry != tt.first || p.ToEntry != tt.last || !p.From.Equal(tt.from) || !p.To.Equal(tt.to) {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
}

// Whatever goes wrong, no pack is stored and none is handed out.
func TestPacksThatAreRefused(t *testing.T) {
	e := newEnv(t)
	refuse := func(name string, want string) {
		t.Helper()
		p, err := e.create(t.Context(), e.caller, always[0], always[1])
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %+v, %v, want %q", name, p, err, want)
		}
		if got := e.count(); got != "0" {
			t.Errorf("%s: %s packs are stored", name, got)
		}
	}
	observations := e.Observations
	e.Observations = ledgertest.Observations{}
	refuse("an observation is missing", "it is not stored")
	e.Observations = failing{}
	refuse("the observations cannot be read", "out of order")
	e.Observations = changed{observations}
	refuse("an observation was changed", "does not verify")
	e.Observations = observations

	e.Verify = func([]byte, evidence.Digest) (Contents, error) { return Contents{}, errors.New("no") }
	refuse("the verifier refuses", "does not verify: no")
	e.Verify = func([]byte, evidence.Digest) (Contents, error) { return Contents{FromSeq: 1}, nil }
	refuse("the verifier finds something else", "not {OrgID")
	e.Verify = verify

	// The limit applies to the finished file, to the byte.
	full, err := e.create(t.Context(), e.caller, always[0], always[1])
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		limit int
		ok    bool
	}{{int(full.Size), true}, {int(full.Size) - 1, false}, {int(full.Size) / 2, false}, {len(e.l.Entries) * 60, false}, {1, false}} {
		e.MaxBytes = tt.limit
		if _, err := e.create(t.Context(), e.caller, always[0], always[1]); (err == nil) != tt.ok || !tt.ok && !errors.Is(err, errTooLarge) {
			t.Errorf("limit %d for %d bytes: %v", tt.limit, full.Size, err)
		}
	}
	if got := e.count(); got != "2" {
		t.Errorf("%s packs are stored", got)
	}
}

type failing struct{}

func (failing) Envelopes(context.Context, store.Tx, uuid.UUID, []evidence.Digest) (map[evidence.Digest][]byte, error) {
	return nil, errors.New("out of order")
}

// changed returns observations with a byte more.
type changed struct{ Observations }

func (c changed) Envelopes(ctx context.Context, tx store.Tx, org uuid.UUID, digests []evidence.Digest) (map[evidence.Digest][]byte, error) {
	found, err := c.Observations.Envelopes(ctx, tx, org, digests)
	for d, raw := range found {
		found[d] = append(slices.Clone(raw), ' ')
	}
	return found, err
}

// Whoever can write to the database could store a pack of their own. It is not handed out.
func TestStoredPacksAreVerifiedBeforeTheyAreHandedOut(t *testing.T) {
	e := newEnv(t)
	good, err := e.create(t.Context(), e.caller, always[0], always[1])
	if err != nil {
		t.Fatal(err)
	}
	other := evidencetest.NewReady(t, "other")
	otherPack, err := other.Pack(1, 0).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	earlier, err := e.l.Pack(2, 7).Marshal() // A true pack, but not of the range in the row.
	if err != nil {
		t.Fatal(err)
	}
	otherKey := other.Fingerprint()
	for name, tt := range map[string]struct {
		content []byte
		key     evidence.Digest
		want    string
	}{
		"not a pack":                         {[]byte("{}"), good.LedgerKey, "does not verify"},
		"of another ledger":                  {otherPack, good.LedgerKey, "does not verify"},
		"of another ledger, with its key":    {otherPack, otherKey, "names another ledger key"},
		"another range than the row says":    {earlier, good.LedgerKey, "contains"},
		"the same with an older trusted key": {earlier, evidence.Fingerprint(evidencetest.Public(evidencetest.Key("acme ledger 1"))), "names another ledger key"},
	} {
		forged := good
		forged.ID, forged.Digest, forged.LedgerKey = uuid.NewV7(), sha256.Sum256(tt.content), tt.key
		if err := e.db.Store.TenantTx(t.Context(), e.caller.OrgID, func(ctx context.Context, tx store.Tx) error {
			return insert(ctx, tx, e.caller, forged, tt.content)
		}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, _, err := e.open(t.Context(), e.caller, forged.ID); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", name, err, tt.want)
		}
	}
	if got := e.db.QueryAdmin(t, `select count(*)::text from audit_events where action = 'pack.downloaded'`); got != "0" {
		t.Errorf("%s downloads are recorded, but nothing was handed out", got)
	}
	if _, _, err := e.open(t.Context(), e.caller, good.ID); err != nil {
		t.Error(err)
	}
}

// Whether a verdict in the pack rests on one vantage point has to be shown wherever the pack is.
func TestSingleVantagePointIsReported(t *testing.T) {
	e := newEnv(t)
	l := evidencetest.New(t, "single")
	l.Genesis()
	p := evidencetest.DefaultPolicy()
	p.QuorumM, p.QuorumN = 1, 1
	l.SetPolicy(p)
	l.Enrol("a", evidence.BuiltIn)
	l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`)).Reproduce(evidencetest.E)
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	if err != nil {
		t.Fatal(err)
	}
	org := ledgertest.Store(t, e.db.Store, master, "single", l)
	e.Observations.(ledgertest.Observations)[org] = l
	c := e.caller
	c.OrgID = org
	reproduced := l.Now.Add(-time.Minute) // When the last entry was recorded.
	for name, tt := range map[string]struct {
		c        ledger.Caller
		from, to time.Time
		want     bool
	}{
		"one of one":             {c, always[0], always[1], true},
		"before the verdict":     {c, always[0], reproduced, false},
		"two of three":           {e.caller, always[0], always[1], false},
		"only the verdict":       {c, reproduced, always[1], true},
		"without any run at all": {e.caller, e.timeOf(1), e.timeOf(3), false},
	} {
		got, err := e.create(t.Context(), tt.c, tt.from, tt.to)
		if err != nil || got.SingleVantagePoint != tt.want {
			t.Errorf("%s: %v, %v", name, got.SingleVantagePoint, err)
		}
	}
}

// The state of a pack is fixed at one moment, whatever is appended before, during and after that. The writers do not wait
// for the pack: they append while it is being built.
func TestWritersGoOnWhileAPackIsMade(t *testing.T) {
	e := newEnv(t)
	head := uint64(len(e.l.Entries))
	appendOne := func() error {
		return e.db.Store.TenantTx(t.Context(), e.caller.OrgID, func(ctx context.Context, tx store.Tx) error {
			w, err := e.Ledger.Lock(ctx, tx, e.caller.OrgID)
			if err != nil {
				return err
			}
			_, err = w.Append(ctx, evidence.SystemActor(), func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
				return &evidence.PolicyEvent{EntryHeader: h, Event: evidence.PolicySet, Policy: e.l.Policy}, nil
			})
			return err
		})
	}
	// While the observations are read, three more entries are written and the ledger key is replaced.
	during := &hook{Observations: e.Observations, do: sync.OnceValue(func() error {
		for range 3 {
			if err := appendOne(); err != nil {
				return err
			}
		}
		return e.db.Store.TenantTx(t.Context(), e.caller.OrgID, func(ctx context.Context, tx store.Tx) error {
			w, err := e.Ledger.Lock(ctx, tx, e.caller.OrgID)
			if err != nil {
				return err
			}
			_, err = w.Rotate(ctx, evidence.SystemActor(), e.l.Fingerprint())
			return err
		})
	})}
	e.Observations = during
	p, err := e.create(t.Context(), e.caller, always[0], always[1])
	if err != nil {
		t.Fatal(err)
	}
	if p.HeadEntry != head || p.ToEntry != head || p.LedgerKey != e.l.Fingerprint() {
		t.Errorf("pack = %+v, want the state before the entries that were added meanwhile, with head %d", p, head)
	}
	if _, _, err := e.open(t.Context(), e.caller, p.ID); err != nil { // Also after the rotation.
		t.Error(err)
	}
	if p, err = e.create(t.Context(), e.caller, always[0], always[1]); err != nil || p.HeadEntry != head+4 || p.LedgerKey == e.l.Fingerprint() {
		t.Errorf("the next pack = %+v, %v", p, err)
	}
}

type hook struct {
	Observations
	do func() error
}

func (h *hook) Envelopes(ctx context.Context, tx store.Tx, org uuid.UUID, digests []evidence.Digest) (map[evidence.Digest][]byte, error) {
	if err := h.do(); err != nil {
		return nil, err
	}
	return h.Observations.Envelopes(ctx, tx, org, digests)
}

// One pack at a time for the whole server, and whoever gives up waiting leaves the turn to the others.
func TestPacksAreMadeOneAtATime(t *testing.T) {
	e := newEnv(t)
	release, err := e.acquire(t.Context(), uuid.NewV7()) // Of another organisation.
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := e.create(ctx, e.caller, always[0], always[1]); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a second pack: %v", err)
	}
	if _, _, err := e.open(ctx, e.caller, uuid.NewV7()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a download: %v", err)
	}
	if len(e.orgs) != 1 {
		t.Errorf("%d organisations are remembered, want only the one that works", len(e.orgs))
	}
	release()
	if _, err := e.create(t.Context(), e.caller, always[0], always[1]); err != nil {
		t.Error(err)
	}
	if len(e.orgs) != 0 {
		t.Errorf("%d organisations are remembered after their requests", len(e.orgs))
	}
}

// However many requests an organisation has waiting, another one waits only for the pack that is being made.
func TestOrganisationsTakeTurns(t *testing.T) {
	turns := newTurns()
	many, one := uuid.NewV7(), uuid.NewV7()
	release, err := turns.acquire(t.Context(), many)
	if err != nil {
		t.Fatal(err)
	}
	order := make(chan uuid.UUID, 6)
	var wg sync.WaitGroup
	request := func(org uuid.UUID) {
		wg.Go(func() {
			release, err := turns.acquire(t.Context(), org)
			if err != nil {
				t.Error(err)
				return
			}
			order <- org
			release()
		})
	}
	waiting := func(org uuid.UUID, n int) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			turns.mu.Lock()
			o := turns.orgs[org]
			ready := o != nil && o.requests == n && len(o.turn) == 1
			turns.mu.Unlock()
			if ready {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the requests do not wait")
			}
		}
		time.Sleep(20 * time.Millisecond) // From having the turn of the organisation to waiting for that of the server.
	}
	for range 5 {
		request(many)
	}
	waiting(many, 6)
	request(one)
	waiting(one, 1)
	release()
	wg.Wait()
	if first := <-order; first != one {
		t.Error("the organisation with many requests got two turns in a row while another one waited")
	}
}

// A request that has waited in vain is told to come back. That is not a fault of the server, so the log has no error.
func TestABusyServerSaysSo(t *testing.T) {
	e := newEnv(t)
	p, err := e.create(t.Context(), e.caller, always[0], always[1])
	if err != nil {
		t.Fatal(err)
	}
	release, err := e.acquire(t.Context(), uuid.NewV7())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond) // The time is up sooner than waitTimeout.
	defer cancel()
	for name, serve := range map[string]func(*httptest.ResponseRecorder){
		"create": func(w *httptest.ResponseRecorder) {
			r := httptest.NewRequestWithContext(ctx, "POST", "/packs", strings.NewReader(`{"from":"2000-01-01T00:00:00Z","to":"2100-01-01T00:00:00Z"}`))
			r.Header.Set("Content-Type", "application/json")
			e.Create(withDeadlines{w}, r)
		},
		"download": func(w *httptest.ResponseRecorder) {
			r := httptest.NewRequestWithContext(ctx, "GET", "/", nil)
			r.SetPathValue("packId", p.ID.String())
			e.Download(withDeadlines{w}, r)
		},
	} {
		w := httptest.NewRecorder()
		serve(w)
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "30" || !strings.Contains(w.Body.String(), `"packs_busy"`) {
			t.Errorf("%s: %d, %v, %s", name, w.Code, w.Header(), w.Body)
		}
	}
	if e.logs.Len() > 0 {
		t.Errorf("log:\n%s", e.logs)
	}
}

// withDeadlines is a recorder that accepts deadlines, as a connection does.
type withDeadlines struct{ *httptest.ResponseRecorder }

func (withDeadlines) SetWriteDeadline(time.Time) error { return nil }

// An organisation can store only so much within a day. The quota is that of each organisation, and comes back by itself.
func TestQuotaOfStoredPacks(t *testing.T) {
	e := newEnv(t)
	url := e.serve(time.Minute)
	first, err := e.create(t.Context(), e.caller, always[0], always[1])
	if err != nil {
		t.Fatal(err)
	}
	refused := func(when, retryAfter string) {
		t.Helper()
		stored := e.count()
		res := e.post(url)
		defer res.Body.Close()
		var problem struct{ Code string }
		if err := json.NewDecoder(res.Body).Decode(&problem); err != nil || res.StatusCode != http.StatusTooManyRequests ||
			problem.Code != "pack_quota_exceeded" || res.Header.Get("Retry-After") != retryAfter {
			t.Errorf("%s: %d, %+v, retry after %q, want %s", when, res.StatusCode, problem, res.Header.Get("Retry-After"), retryAfter)
		}
		if got := e.count(); got != stored {
			t.Errorf("%s: a pack was stored", when)
		}
	}
	accepted := func(when string) {
		t.Helper()
		res := e.post(url)
		defer res.Body.Close()
		if res.StatusCode != http.StatusCreated {
			t.Errorf("%s: %d", when, res.StatusCode)
		}
	}
	e.MaxDailyBytes = int(first.Size) * 3 / 2
	e.clk.Advance(time.Hour)
	accepted("below the quota")
	e.clk.Advance(time.Hour)
	refused("above it", "79200") // Until the first is a day old, 22 hours later. The second alone is below the quota.
	other := evidencetest.NewReady(t, "other")
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	if err != nil {
		t.Fatal(err)
	}
	theirs := e.caller
	theirs.OrgID = ledgertest.Store(t, e.db.Store, master, "other", other)
	if _, err := e.create(t.Context(), theirs, always[0], always[1]); err != nil {
		t.Errorf("another organisation: %v", err)
	}
	e.clk.Advance(22*time.Hour - time.Microsecond)
	refused("a microsecond too early", "1")
	e.clk.Advance(time.Microsecond)
	accepted("when the first is a day old")
	e.MaxDailyBytes = 1
	refused("when a single pack is above the quota", "86400")
}

// The file is read again while it is sent. If somebody has changed it since it was verified, the client gets no whole file.
func TestAFileThatChangesWhileItIsSentIsCutOff(t *testing.T) {
	e := newEnv(t)
	p, err := e.create(t.Context(), e.caller, always[0], always[1])
	if err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int{"one part": 1000, "several parts": 2*partBytes + 10} {
		content := bytes.Repeat([]byte("a"), size)
		large := p
		large.ID, large.Digest, large.Size = uuid.NewV7(), sha256.Sum256(content), int64(size)
		if err := e.db.Store.TenantTx(t.Context(), e.caller.OrgID, func(ctx context.Context, tx store.Tx) error {
			return insert(ctx, tx, e.caller, large, content)
		}); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { e.send(w, r, e.caller.OrgID, large) }))
		defer srv.Close()
		get := func() (int, []byte, error) {
			res, err := http.Get(srv.URL)
			if err != nil {
				return 0, nil, err
			}
			defer res.Body.Close()
			got, err := io.ReadAll(res.Body)
			return res.StatusCode, got, err
		}
		if status, got, err := get(); status != 200 || err != nil || !bytes.Equal(got, content) {
			t.Errorf("%s: %d with %d bytes, %v", name, status, len(got), err)
		}
		large.Digest = sha256.Sum256([]byte("what was verified"))
		if status, got, err := get(); status == 200 && err == nil || len(got) == size {
			t.Errorf("%s, changed: %d with %d bytes, %v", name, status, len(got), err)
		}
		if !strings.Contains(e.logs.String(), "changed after it was verified") {
			t.Errorf("%s: the log does not say so:\n%s", name, e.logs)
		}
		e.logs.Reset()
	}
}

// serve starts a server that gives requests only the time timeout, and returns its address.
func (e *env) serve(timeout time.Duration) string {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /packs", e.Create)
	mux.HandleFunc("GET /packs/{packId}/download", e.Download)
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.ReadTimeout, srv.Config.WriteTimeout = timeout, timeout
	srv.Start()
	e.t.Cleanup(srv.Close)
	return srv.URL
}

// post asks for a pack of everything.
func (e *env) post(url string) *http.Response {
	e.t.Helper()
	res, err := http.Post(url+"/packs", "application/json", strings.NewReader(`{"from":"2000-01-01T00:00:00Z","to":"2100-01-01T00:00:00Z"}`))
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func TestAPackOverTheLimitIsAConflict(t *testing.T) {
	e := newEnv(t)
	e.MaxBytes = 10_000
	res := e.post(e.serve(time.Minute))
	defer res.Body.Close()
	var problem struct{ Code, Detail string }
	if err := json.NewDecoder(res.Body).Decode(&problem); err != nil || res.StatusCode != 409 || problem.Code != "pack_too_large" || !strings.Contains(problem.Detail, "64 MiB") {
		t.Errorf("status %d, %+v, %v", res.StatusCode, problem, err)
	}
}

// A pack may take longer than the server allows other requests.
func TestAPackMayTakeLongerThanOtherRequests(t *testing.T) {
	e := newEnv(t)
	const limit = 300 * time.Millisecond
	e.Verify = func(pack []byte, trusted evidence.Digest) (Contents, error) {
		time.Sleep(3 * limit)
		return verify(pack, trusted)
	}
	url := e.serve(limit)
	res := e.post(url)
	defer res.Body.Close()
	var created struct{ ID, SHA256 string }
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil || res.StatusCode != 201 {
		t.Fatalf("create = %d, %v\n%s", res.StatusCode, err, e.logs)
	}
	res, err := http.Get(url + "/packs/" + created.ID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	content, err := io.ReadAll(res.Body)
	if digest := sha256.Sum256(content); err != nil || res.StatusCode != 200 || hex.EncodeToString(digest[:]) != created.SHA256 {
		t.Errorf("download = %d with %d bytes, %v\n%s", res.StatusCode, len(content), err, e.logs)
	}
}

func TestLimitIsThatOfTheTable(t *testing.T) {
	e := newEnv(t)
	if got := e.db.QueryAdmin(t, `select pg_get_constraintdef(oid) from pg_constraint where conname = 'packs_content_check'`); !strings.Contains(got, fmt.Sprint("<= ", MaxBytes)) {
		t.Errorf("the table has the limit %s, the program %d", got, MaxBytes)
	}
}
