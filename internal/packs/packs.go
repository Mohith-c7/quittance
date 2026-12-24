// Package packs makes evidence packs: everything that the ledger recorded in a period, with what a recipient needs to
// check it offline (docs/architecture/evidence-spec.md, sections 8 and 9). It owns `packs`.
//
// # One consistent state
//
// Other transactions go on appending while a pack is made. The state that a pack shows is fixed in a short transaction
// that holds the lock of the ledger: its head, a checkpoint of the head and the range of the period. What is read
// afterwards, without the lock, cannot have changed since, because entries and observations are append-only and only
// entries up to that head are read. The checkpoint commits to all of them, and the verifier checks every pack against it
// before it is stored.
package packs

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
)

// MaxBytes is the size limit of a pack. It is lower than that of the format, because the server has the whole file in
// memory several times over while it makes and verifies it. The table has the same limit.
const MaxBytes = 64 << 20

// MaxDailyBytes is how much an organisation can store in packs within quotaPeriod. The last pack may go beyond it. Packs
// are kept for good, so without a limit one caller could fill the disk that all organisations share in a day.
const (
	MaxDailyBytes = 512 << 20
	quotaPeriod   = 24 * time.Hour
)

var (
	errEmptyPeriod = errors.New("the ledger has no entry in the period")
	errTooLarge    = errors.New("the pack is larger than the limit")
)

// Observations gives access to the signed observations that entries refer to. They belong to internal/checks, whose store
// implements this and is passed in where cmd builds the route table. Until that package exists nothing can write an entry
// that refers to an observation, and cmd passes an implementation that has none.
type Observations interface {
	// Envelopes returns the exact envelope bytes of the observations of the organisation with these digests. One that is
	// not stored is missing from the result, and the pack is then not made.
	Envelopes(ctx context.Context, tx store.Tx, orgID uuid.UUID, digests []evidence.Digest) (map[evidence.Digest][]byte, error)
}

// observationBatch is how many observations are asked for at a time.
const observationBatch = 100

// quotaError says that the organisation has used up its quota of stored packs.
type quotaError struct{ until time.Time }

func (e quotaError) Error() string {
	return "the quota of packs is used up until " + e.until.Format(time.RFC3339)
}

// Contents is what a verified pack says about itself.
type Contents struct {
	OrgID                   evidence.ID
	FromSeq, ToSeq, HeadSeq uint64
}

// Verify checks a pack as a recipient does who trusts the ledger key with the fingerprint trusted. cmd passes in
// pkg/verifier, which no package of the server may import, so that it stays independent of how packs are made.
type Verify func(pack []byte, trusted evidence.Digest) (Contents, error)

// Options are what the package needs.
type Options struct {
	Store        *store.Store
	Ledger       *ledger.Ledger
	Clock        clock.Clock
	Logger       *slog.Logger
	Observations Observations
	Verify       Verify
	// Generator names the program in the pack, for information only.
	Generator string
	Caller    func(context.Context) ledger.Caller
	// MaxBytes and MaxDailyBytes lower the limits, for tests. 0 means the constant of that name.
	MaxBytes, MaxDailyBytes int
}

// API has the handlers of this package.
type API struct {
	Options
	*turns
}

// New returns the handlers.
func New(o Options) *API {
	if o.MaxBytes == 0 {
		o.MaxBytes = MaxBytes
	}
	if o.MaxDailyBytes == 0 {
		o.MaxDailyBytes = MaxDailyBytes
	}
	return &API{Options: o, turns: newTurns()}
}

// state is what a pack shows: see the package documentation.
type state struct {
	at          time.Time
	first, last uint64
	checkpoint  ledger.Checkpoint
	key         evidence.Digest
}

func (a *API) create(ctx context.Context, c ledger.Caller, from, to time.Time) (Pack, error) {
	release, err := a.acquire(ctx, c.OrgID)
	if err != nil {
		return Pack{}, err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, workTimeout)
	defer cancel()
	if err := a.checkQuota(ctx, c.OrgID); err != nil {
		return Pack{}, err
	}
	s, err := a.fix(ctx, c, from, to)
	if err != nil {
		return Pack{}, err
	}
	p := Pack{
		ID: uuid.NewV7(), From: from, To: to, FromEntry: s.first, ToEntry: s.last, HeadEntry: s.checkpoint.Seq,
		LedgerKey: s.key, CreatedAt: s.at,
	}
	content, err := a.build(ctx, c.OrgID, s, &p)
	if err != nil {
		return Pack{}, err
	}
	if err := a.check(content, c.OrgID, p); err != nil {
		return Pack{}, err
	}
	p.Digest = sha256.Sum256(content)
	err = a.Store.TenantTx(ctx, c.OrgID, func(ctx context.Context, tx store.Tx) error {
		if err := insert(ctx, tx, c, p, content); err != nil {
			return err
		}
		if p, err = read(ctx, tx, c.OrgID, p.ID); err != nil { // With the name of the creator.
			return err
		}
		return audit.Record(ctx, tx, p.event(c, s.at, audit.PackCreated, map[string]string{
			"fromEntry": strconv.FormatUint(p.FromEntry, 10), "toEntry": strconv.FormatUint(p.ToEntry, 10),
			"headEntry": strconv.FormatUint(p.HeadEntry, 10), "from": from.Format(time.RFC3339Nano), "to": to.Format(time.RFC3339Nano),
		}))
	})
	return p, err
}

// checkQuota returns a quotaError if the organisation has stored too much lately. It is asked during the turn of the
// organisation, so no other pack is being made that would count.
func (a *API) checkQuota(ctx context.Context, orgID uuid.UUID) error {
	var last *time.Time
	if err := a.Store.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) (err error) {
		last, err = quotaUsedUpBy(ctx, tx, orgID, a.Clock.Now().Add(-quotaPeriod), a.MaxDailyBytes)
		return err
	}); err != nil {
		return err
	}
	if last != nil {
		return quotaError{last.Add(quotaPeriod)}
	}
	return nil
}

// fix determines the state that the pack will show. It is the only step that keeps others from appending.
func (a *API) fix(ctx context.Context, c ledger.Caller, from, to time.Time) (s state, err error) {
	err = a.Ledger.Write(ctx, a.Store, c.OrgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) (err error) {
		if s.first, s.last, err = ledger.ReadPeriod(ctx, tx, c.OrgID, from, to); err != nil {
			return err
		}
		if s.first == 0 {
			return errEmptyPeriod
		}
		var issued bool
		if s.checkpoint, issued, err = w.Checkpoint(ctx); err != nil {
			return err
		}
		key, err := ledger.KeyFor(ctx, tx, c.OrgID, s.checkpoint.Seq+1)
		if err != nil {
			return err
		}
		s.key = key.Fingerprint()
		s.at = a.Clock.Now().Round(0).UTC().Truncate(time.Microsecond) // The precision of the database.
		if !issued {
			return nil
		}
		return audit.Record(ctx, tx, c.AuditEvent(s.checkpoint.IssuedAt, audit.CheckpointIssued, map[string]string{
			"seq": strconv.FormatUint(s.checkpoint.Seq, 10), "checkpointId": s.checkpoint.ID.String(),
		}))
	})
	return s, err
}

// Sizes in the file of what is in it once for each entry of the ledger, or of the pack.
const (
	digestBytes = 2*sha256.Size + 3 // Quotes and comma.
	entryBytes  = len(`{"seq":1,"envelope":""},`)
)

// build makes the file, and adds to p what it has counted in it.
func (a *API) build(ctx context.Context, orgID uuid.UUID, s state, p *Pack) ([]byte, error) {
	head := s.checkpoint.Seq
	size := 0
	// add counts what goes into the file, so that too large a pack is given up before all of it is in memory.
	add := func(n int) error {
		if size += n; size > a.MaxBytes {
			return errTooLarge
		}
		return nil
	}
	if head > evidence.MaxLedgerEntries {
		return nil, errTooLarge
	}
	if err := add(int(head) * digestBytes); err != nil {
		return nil, err
	}
	src := evidence.PackSource{
		OrgID: evidence.ID(orgID), Ledger: make([]*evidence.Envelope, head), Chain: make([]evidence.Digest, 0, head),
		FromSeq: s.first, ToSeq: s.last, Checkpoint: s.checkpoint.Envelope,
		Info: evidence.PackInfo{GeneratedAt: evidence.At(s.at).String(), Generator: a.Generator},
	}
	observations := map[evidence.Digest][]byte{}
	if err := a.Store.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		outlines := make([]evidence.Predicate, 0, head)
		if err := ledger.ReadRange(ctx, tx, orgID, 1, head, func(e ledger.Entry) error {
			src.Chain, outlines = append(src.Chain, e.Envelope.Digest()), append(outlines, evidence.Outline(e.Predicate))
			return nil
		}); err != nil {
			return err
		}
		var seqs []uint64
		for i, selected := range evidence.SelectEntries(outlines, s.first, s.last) {
			if selected {
				seqs = append(seqs, uint64(i+1))
			}
		}
		var digests []evidence.Digest
		if err := ledger.ReadEntries(ctx, tx, orgID, seqs, func(e ledger.Entry) error {
			src.Ledger[e.Seq-1] = e.Envelope
			if verdict := evidence.VerdictOf(e.Predicate); verdict != nil {
				p.SingleVantagePoint = p.SingleVantagePoint || verdict.Policy.N == 1
				for _, ref := range verdict.Observations {
					digests = append(digests, ref.EnvelopeDigest)
				}
			}
			return add(entryBytes + base64.StdEncoding.EncodedLen(len(e.Envelope.Bytes())))
		}); err != nil {
			return err
		}
		return a.readObservations(ctx, tx, orgID, digests, func(d evidence.Digest, raw []byte) error {
			observations[d] = raw
			return add(base64.StdEncoding.EncodedLen(len(raw)))
		})
	}); err != nil {
		return nil, err
	}
	src.Observation = func(d evidence.Digest) ([]byte, error) {
		if raw, ok := observations[d]; ok {
			return raw, nil
		}
		return nil, errors.New("it is not stored")
	}
	pack, err := evidence.BuildPack(src)
	if err != nil {
		return nil, fmt.Errorf("make pack: %w", err)
	}
	p.Observations = len(pack.Observations)
	content, err := pack.Marshal()
	if err != nil {
		return nil, fmt.Errorf("make pack: %w", err)
	}
	return content, add(len(content) - size)
}

func (a *API) readObservations(ctx context.Context, tx store.Tx, orgID uuid.UUID, digests []evidence.Digest, fn func(evidence.Digest, []byte) error) error {
	for len(digests) > 0 {
		n := min(len(digests), observationBatch)
		found, err := a.Observations.Envelopes(ctx, tx, orgID, digests[:n])
		if err != nil {
			return fmt.Errorf("read observations: %w", err)
		}
		for d, raw := range found {
			if err := fn(d, raw); err != nil {
				return err
			}
		}
		digests = digests[n:]
	}
	return nil
}

// check verifies a pack as its recipient will, and that p says about it what it contains.
func (a *API) check(content []byte, orgID uuid.UUID, p Pack) error {
	got, err := a.Verify(content, p.LedgerKey)
	if err != nil {
		return fmt.Errorf("pack %s does not verify: %w", p.ID, err)
	}
	if want := (Contents{evidence.ID(orgID), p.FromEntry, p.ToEntry, p.HeadEntry}); got != want {
		return fmt.Errorf("pack %s contains %+v, not %+v", p.ID, got, want)
	}
	return nil
}

// open returns a stored pack for its download, which it records. It verifies the pack again: whoever can write to the
// database could have stored another one, and the recipient would find out only later. Whoever keeps the content after the
// turn has ended has to bound the memory for it: Download reads it again in parts.
func (a *API) open(ctx context.Context, c ledger.Caller, id uuid.UUID) (p Pack, content []byte, err error) {
	release, err := a.acquire(ctx, c.OrgID)
	if err != nil {
		return Pack{}, nil, err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, workTimeout)
	defer cancel()
	if err := a.Store.TenantTx(ctx, c.OrgID, func(ctx context.Context, tx store.Tx) error {
		if p, err = read(ctx, tx, c.OrgID, id); err != nil {
			return err
		}
		if content, err = readContent(ctx, tx, c.OrgID, p); err != nil {
			return err
		}
		key, err := ledger.KeyFor(ctx, tx, c.OrgID, p.HeadEntry+1)
		if err == nil && key.Fingerprint() != p.LedgerKey {
			err = fmt.Errorf("pack %s names another ledger key than the ledger", id)
		}
		return err
	}); err != nil {
		return Pack{}, nil, err
	}
	if sha256.Sum256(content) != p.Digest {
		return Pack{}, nil, fmt.Errorf("pack %s has another digest than its row", id)
	}
	if err := a.check(content, c.OrgID, p); err != nil {
		return Pack{}, nil, err
	}
	return p, content, a.Store.TenantTx(ctx, c.OrgID, func(ctx context.Context, tx store.Tx) error {
		return audit.Record(ctx, tx, p.event(c, a.Clock.Now(), audit.PackDownloaded, map[string]string{}))
	})
}

func (p Pack) event(c ledger.Caller, at time.Time, action audit.Action, details map[string]string) audit.Event {
	details["sha256"] = p.Digest.String()
	e := c.AuditEvent(at, action, details)
	e.TargetType, e.TargetID = audit.TargetPack, p.ID
	return e
}
