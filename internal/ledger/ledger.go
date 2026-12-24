// Package ledger keeps the signed, hash-chained ledger of each organisation in the database
// (docs/architecture/evidence-spec.md, sections 5 and 6). It owns `signing_keys`, `ledger_entries` and
// `ledger_checkpoints`.
//
// # Writing
//
// Whoever changes something that the ledger must record does all of it in one transaction:
//
//	err := ledger.Write(ctx, st, orgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
//		// Read the state, decide, change it.
//		_, err := w.Append(ctx, actor, func(ctx context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
//			return &evidence.CaseEvent{EntryHeader: h, ...}, nil
//		})
//		return err // An error undoes the change as well as the entry, so it must be returned.
//	})
//
// # Lock order
//
// These rules keep transactions from waiting for each other in a circle:
//
//  1. A transaction that appends takes the lock of the ledger before it changes or locks any row. Lock refuses
//     anything else with ErrLockOrder. All writers of one organisation therefore act one after the other, and what
//     they lock afterwards, and in which order, does not matter among them.
//  2. A transaction that does not append never waits for the lock, because Lock is the only way to it. If it locks
//     several rows that writers lock too, it needs an order for them, as any transaction does.
//  3. A transaction holds the lock of one ledger. store.TenantTx sees to that, as one transaction has one
//     organisation. Work for all organisations takes one transaction for each.
//  4. The only lock that may be taken before it is the advisory lock of the first-run setup.
//  5. While it holds the lock a transaction does no network I/O, hashes no password and opens no other transaction:
//     others wait for it, and the connections of the pool are few.
//  6. Whoever may have to wait for the lock uses Write, which queues the writers of an organisation before they take a
//     connection. Lock alone is for the first-run setup, whose organisation nobody knows yet.
package ledger

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
)

var (
	// ErrLockOrder means that a transaction asked for the lock too late. See the lock order above.
	ErrLockOrder = errors.New("the ledger must be locked before the transaction changes or locks a row")
	// ErrNoLedger means that the organisation has no genesis entry.
	ErrNoLedger = errors.New("the organisation has no ledger")
	// ErrKeyChanged means that another rotation came first.
	ErrKeyChanged = errors.New("the current ledger key is another one")
	// ErrVantageKey means that an event about the key of a vantage point breaks a rule of evidence-spec.md, section 4.3.
	ErrVantageKey = errors.New("the ledger does not allow this event about the key of a vantage point")
)

// Ledger signs entries with the keys that the master key protects.
type Ledger struct {
	clk    clock.Clock
	master *secrets.MasterKey
	logger *slog.Logger
	queue  *queue
}

// New returns a ledger service.
func New(clk clock.Clock, master *secrets.MasterKey, logger *slog.Logger) *Ledger {
	return &Ledger{clk: clk, master: master, logger: logger, queue: newQueue()}
}

// Head is the last entry of a ledger, or the zero value for an empty one.
type Head struct {
	Seq        uint64
	Hash       evidence.Digest
	RecordedAt time.Time
}

// Writer appends to the ledger of one organisation. It is valid until its transaction ends, and is not safe for
// concurrent use.
type Writer struct {
	l     *Ledger
	tx    store.Tx
	orgID uuid.UUID
	head  Head
	key   *signer // The active key, once it has been needed.
	held  time.Time
	// While together is set, entries wait in pending until there are enough of them for one statement.
	together bool
	pending  []Entry
}

// signer is a key that can sign.
type signer struct {
	id      uuid.UUID
	private ed25519.PrivateKey
}

func (s *signer) public() ed25519.PublicKey { return s.private.Public().(ed25519.PublicKey) }

// lockClass is the first half of the advisory lock keys of ledgers ("qtnl" in ASCII). Keys of two halves never
// meet those of one 64-bit number, which the migrations and the setup use.
const lockClass int32 = 0x71746e6c

// lockKey is the second half. Two organisations with the same one wait for each other, which does no harm.
func lockKey(orgID uuid.UUID) int32 { return int32(binary.BigEndian.Uint32(orgID[12:])) }

// Lock waits until no other transaction writes to the ledger of the organisation and keeps it that way until tx
// ends. It must come before anything in tx that changes or locks a row. What is read after it is what the entry
// can rely on. It fails with ErrBusy if that takes too long.
func (l *Ledger) Lock(ctx context.Context, tx store.Tx, orgID uuid.UUID) (*Writer, error) {
	late, err := hasWritten(ctx, tx)
	if err != nil {
		return nil, err
	}
	if late {
		return nil, ErrLockOrder
	}
	if err := waitForLock(ctx, tx, orgID); err != nil {
		return nil, err
	}
	// A new statement, so that it sees what the previous holder of the lock committed.
	head, err := ReadHead(ctx, tx, orgID)
	if err != nil {
		return nil, err
	}
	if behind := head.RecordedAt.Sub(l.clk.Now()); behind > time.Second {
		l.logger.WarnContext(ctx, "the clock of this machine is behind the last ledger entry; new entries get the time of that entry",
			"org_id", orgID.String(), "seq", head.Seq, "behind", behind.String())
	}
	return &Writer{l: l, tx: tx, orgID: orgID, head: head}, nil
}

// Head returns the last entry.
func (w *Writer) Head() Head { return w.head }

// OrgID returns the organisation of the ledger.
func (w *Writer) OrgID() uuid.UUID { return w.orgID }

// Now returns the time that an entry would get now. It is never before the time of the last entry.
func (w *Writer) Now() time.Time { return w.now() }

// Hold returns Now and lets every further entry of this transaction have that time. Whoever decides something by the time
// before the entry about it is written needs both to be the same.
func (w *Writer) Hold() time.Time {
	w.held = w.now()
	return w.held
}

// now is the time for what is signed next: that of the clock, or of the last entry if the clock has stepped back.
// The database keeps microseconds, so a signed time has no more than that.
func (w *Writer) now() time.Time {
	if !w.held.IsZero() {
		return w.held
	}
	t := w.l.clk.Now().Round(0).UTC().Truncate(time.Microsecond)
	if t.Before(w.head.RecordedAt) {
		return w.head.RecordedAt
	}
	return t
}

// Build makes the content of an entry. The header has the position, the time and the actor that will be signed.
type Build func(ctx context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error)

// Append signs what build returns as the next entry. It does not accept events about ledger keys, which belong to
// Genesis and Rotate. Events about keys of vantage points must follow evidence-spec.md, section 4.3; otherwise it fails with
// ErrVantageKey. If it fails, the transaction must be rolled back.
func (w *Writer) Append(ctx context.Context, actor evidence.Actor, build Build) (Entry, error) {
	key, err := w.activeKey(ctx)
	if err != nil {
		return Entry{}, err
	}
	return w.append(ctx, actor, func(ctx context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
		p, err := build(ctx, h)
		if e, ok := p.(*evidence.KeyEvent); ok && err == nil {
			if e.Key.Role != evidence.RoleVantage {
				return nil, errors.New("a ledger key is changed with Rotate only")
			}
			err = w.checkVantageKey(ctx, e)
		}
		return p, err
	}, key.private)
}

// checkVantageKey allows a vantage point one key at a time, and every key to be introduced once, in whatever role. The
// verifier rejects a ledger that breaks this, and what is on it cannot be taken back. The lock keeps the answer true until
// the entry is there.
func (w *Writer) checkVantageKey(ctx context.Context, e *evidence.KeyEvent) error {
	events, err := readKeyEvents(ctx, w.tx, w.orgID)
	if err != nil {
		return err
	}
	fingerprint := evidence.FormatFingerprint(e.Key.Fingerprint)
	current, enrolled := activeVantageKeys(events)[e.Key.VantageID]
	switch e.Event {
	case evidence.KeyVantageEnrolled:
		if enrolled {
			return fmt.Errorf("%w: vantage point %s has key %s, which is not revoked", ErrVantageKey, e.Key.VantageID, evidence.FormatFingerprint(current.Fingerprint))
		}
		if slices.ContainsFunc(events, func(old *evidence.KeyEvent) bool { return old.Key.Fingerprint == e.Key.Fingerprint }) {
			return fmt.Errorf("%w: key %s has been used before", ErrVantageKey, fingerprint)
		}
	case evidence.KeyVantageRevoked:
		if !enrolled || current.Fingerprint != e.Key.Fingerprint {
			return fmt.Errorf("%w: %s is not the enrolled key of vantage point %s", ErrVantageKey, fingerprint, e.Key.VantageID)
		}
	default:
		return fmt.Errorf("%w: %q is not an event about a vantage point", ErrVantageKey, e.Event)
	}
	return nil
}

func (w *Writer) append(ctx context.Context, actor evidence.Actor, build Build, keys ...ed25519.PrivateKey) (Entry, error) {
	seq := w.head.Seq + 1
	h := evidence.EntryHeader{
		Ledger:     evidence.Position{OrgID: evidence.ID(w.orgID), Seq: seq, PrevEntryHash: w.head.Hash},
		RecordedAt: evidence.At(w.now()),
		Actor:      actor,
	}
	p, err := build(ctx, h)
	if err != nil {
		return Entry{}, fmt.Errorf("ledger entry %d: %w", seq, err)
	}
	*p.Header() = h // Whatever build did with it: the position is not its choice.
	env, err := evidence.Sign(p, keys...)
	if err != nil {
		return Entry{}, fmt.Errorf("ledger entry %d: %w", seq, err)
	}
	e := Entry{
		Seq: seq, Kind: kinds[p.PredicateType()], RecordedAt: h.RecordedAt.Time(),
		Hash: evidence.EntryHash(h.Ledger.OrgID, seq, w.head.Hash, env.Digest()), Envelope: env, Predicate: p,
	}
	if w.pending = append(w.pending, e); !w.together || len(w.pending) == entriesPerStatement {
		if err := w.flush(ctx); err != nil {
			return Entry{}, err
		}
	}
	w.head = Head{Seq: seq, Hash: e.Hash, RecordedAt: e.RecordedAt}
	return e, nil
}

// entriesPerStatement bounds the size of one statement.
const entriesPerStatement = 500

// Together runs fn and stores the entries that it appends in as few statements as possible, which makes thousands of them
// several times faster. They are all stored when it returns. fn must not refer to them in the database.
func (w *Writer) Together(ctx context.Context, fn func() error) error {
	w.together = true
	defer func() { w.together = false }()
	if err := fn(); err != nil {
		return err // The transaction must be rolled back, so nobody misses what was not stored.
	}
	return w.flush(ctx)
}

func (w *Writer) flush(ctx context.Context) error {
	entries := w.pending
	w.pending = nil
	return insertEntries(ctx, w.tx, w.orgID, entries)
}

// Genesis starts the ledger of a new organisation with its first key.
func (w *Writer) Genesis(ctx context.Context, actor evidence.Actor) (Entry, error) {
	if w.head.Seq != 0 {
		return Entry{}, errors.New("the organisation has a ledger already")
	}
	first, err := newSigner()
	if err != nil {
		return Entry{}, err
	}
	e, err := w.append(ctx, actor, keyEvent(evidence.KeyGenesis, first), first.private)
	if err != nil {
		return Entry{}, err
	}
	if err := w.storeKey(ctx, first, e.Seq, e.RecordedAt); err != nil {
		return Entry{}, err
	}
	w.key = first
	return e, nil
}

// Rotate replaces the ledger key, if it is still the one with the fingerprint current; otherwise it fails with
// ErrKeyChanged. Both keys sign the entry. After that nothing needs the private part of the outgoing key, not even
// a checkpoint, so it is erased.
func (w *Writer) Rotate(ctx context.Context, actor evidence.Actor, current evidence.Digest) (Entry, error) {
	outgoing, err := w.activeKey(ctx)
	if err != nil {
		return Entry{}, err
	}
	if evidence.Fingerprint(outgoing.public()) != current {
		return Entry{}, ErrKeyChanged
	}
	incoming, err := newSigner()
	if err != nil {
		return Entry{}, err
	}
	e, err := w.append(ctx, actor, keyEvent(evidence.KeyLedgerKeyRotated, incoming), outgoing.private, incoming.private)
	if err != nil {
		return Entry{}, err
	}
	if err := retireKey(ctx, w.tx, w.orgID, outgoing.id, e.Seq, e.RecordedAt); err != nil {
		return Entry{}, err
	}
	if err := w.storeKey(ctx, incoming, e.Seq+1, e.RecordedAt); err != nil {
		return Entry{}, err
	}
	w.key = incoming
	return e, nil
}

func keyEvent(event evidence.KeyEventType, key *signer) Build {
	return func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
		return &evidence.KeyEvent{EntryHeader: h, Event: event, Key: evidence.LedgerKey(key.public())}, nil
	}
}

// checkpointInterval is how long a checkpoint is given out again while the ledger does not grow. Checkpoints cannot
// be deleted, and this bounds how many somebody can make.
const checkpointInterval = time.Minute

// Checkpoint returns a signed checkpoint of the head. It is signed by the key that would sign the next entry. issued
// is false if there is a valid one from the last minute, which is then returned.
func (w *Writer) Checkpoint(ctx context.Context) (c Checkpoint, issued bool, err error) {
	key, err := w.activeKey(ctx)
	if err != nil {
		return Checkpoint{}, false, err
	}
	now := w.now()
	c, found, invalid, err := recentCheckpoint(ctx, w.tx, w.orgID, w.head.Seq, key.public(), now.Add(-checkpointInterval), now)
	if invalid != nil {
		// Somebody has written to the database. The caller gets a checkpoint that is worth something all the same.
		w.l.logger.ErrorContext(ctx, "a stored checkpoint is not valid and is not given out", "org_id", w.orgID.String(), "error", invalid.Error())
	}
	if err != nil || found {
		return c, false, err
	}
	env, err := evidence.Sign(&evidence.Checkpoint{
		HeadHash: w.head.Hash, OrgID: evidence.ID(w.orgID), Seq: w.head.Seq, IssuedAt: evidence.At(now),
	}, key.private)
	if err != nil {
		return Checkpoint{}, false, fmt.Errorf("checkpoint of entry %d: %w", w.head.Seq, err)
	}
	c = Checkpoint{ID: uuid.NewV7(), Seq: w.head.Seq, HeadHash: w.head.Hash, IssuedAt: now, Envelope: env}
	return c, true, insertCheckpoint(ctx, w.tx, w.orgID, c)
}

func newSigner() (*signer, error) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ledger key: %w", err)
	}
	return &signer{id: uuid.NewV7(), private: private}, nil
}

func keyLocation(orgID, keyID uuid.UUID) secrets.Location {
	return secrets.Location{Table: "signing_keys", Column: "encrypted_private_key", OrgID: orgID, RowID: keyID}
}

func (w *Writer) storeKey(ctx context.Context, s *signer, fromSeq uint64, at time.Time) error {
	ciphertext, err := w.l.master.Encrypt(s.private.Seed(), keyLocation(w.orgID, s.id))
	if err != nil {
		return fmt.Errorf("encrypt ledger key: %w", err)
	}
	return insertKey(ctx, w.tx, w.orgID, Key{ID: s.id, Public: s.public(), ActiveFromSeq: fromSeq, CreatedAt: at}, ciphertext)
}

func (w *Writer) activeKey(ctx context.Context) (*signer, error) {
	if w.key != nil {
		return w.key, nil
	}
	key, from, err := w.l.loadActiveKey(ctx, w.tx, w.orgID)
	if err != nil {
		return nil, err
	}
	if w.head.Seq == 0 || key == nil {
		return nil, ErrNoLedger
	}
	if from > w.head.Seq+1 {
		return nil, fmt.Errorf("the active ledger key signs from entry %d on, but the last entry is %d", from, w.head.Seq)
	}
	w.key = key
	return key, nil
}

// loadActiveKey returns nil if the organisation has no active key.
func (l *Ledger) loadActiveKey(ctx context.Context, tx store.Tx, orgID uuid.UUID) (key *signer, fromSeq uint64, err error) {
	stored, ciphertext, err := readActiveKey(ctx, tx, orgID)
	if err != nil || ciphertext == nil {
		return nil, 0, err
	}
	key, err = l.open(orgID, stored, ciphertext)
	return key, stored.ActiveFromSeq, err
}

// open decrypts the private part of a key.
func (l *Ledger) open(orgID uuid.UUID, stored Key, ciphertext []byte) (*signer, error) {
	seed, err := l.master.Decrypt(ciphertext, keyLocation(orgID, stored.ID))
	if err != nil {
		return nil, fmt.Errorf("decrypt ledger key %s: %w", evidence.FormatFingerprint(stored.Fingerprint()), err)
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("ledger key %s has the wrong length", evidence.FormatFingerprint(stored.Fingerprint()))
	}
	s := &signer{id: stored.ID, private: ed25519.NewKeyFromSeed(seed)}
	if !s.public().Equal(stored.Public) {
		return nil, fmt.Errorf("ledger key %s does not belong to its public key", evidence.FormatFingerprint(stored.Fingerprint()))
	}
	return s, nil
}

// CheckKey verifies that the keys of the organisation are those that its ledger introduces, and that the master key opens
// the active one. It reports false if the organisation has no ledger at all.
func (l *Ledger) CheckKey(ctx context.Context, tx store.Tx, orgID uuid.UUID) (exists bool, err error) {
	keys, ciphertext, err := readKeys(ctx, tx, orgID)
	if err != nil || len(keys) == 0 {
		return false, err
	}
	if _, err := l.open(orgID, keys[len(keys)-1], ciphertext); err != nil {
		return false, err
	}
	return true, nil
}
