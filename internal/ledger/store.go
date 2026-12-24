package ledger

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Kind is the type of an entry, by which lists are filtered.
type Kind string

const (
	KindKeyEvent       Kind = "key-event"
	KindPolicyEvent    Kind = "policy-event"
	KindOwnershipProof Kind = "ownership-proof"
	KindCaseEvent      Kind = "case-event"
	KindActionEvent    Kind = "action-event"
)

var kinds = map[string]Kind{
	evidence.TypeKeyEvent:       KindKeyEvent,
	evidence.TypePolicyEvent:    KindPolicyEvent,
	evidence.TypeOwnershipProof: KindOwnershipProof,
	evidence.TypeCaseEvent:      KindCaseEvent,
	evidence.TypeActionEvent:    KindActionEvent,
}

// Entry is an entry of a ledger.
type Entry struct {
	Seq        uint64
	Kind       Kind
	RecordedAt time.Time
	Hash       evidence.Digest
	Envelope   *evidence.Envelope
	Predicate  evidence.LedgerPredicate
}

// Key is a ledger key without its private part. It signs the entries ActiveFromSeq to RetiredAtSeq, which is 0 for
// the active key.
type Key struct {
	ID            uuid.UUID
	Public        ed25519.PublicKey
	ActiveFromSeq uint64
	RetiredAtSeq  uint64
	CreatedAt     time.Time
	RetiredAt     *time.Time
}

// Fingerprint identifies the key.
func (k Key) Fingerprint() evidence.Digest { return evidence.Fingerprint(k.Public) }

// Checkpoint is a signed statement about the head of a ledger.
type Checkpoint struct {
	ID       uuid.UUID
	Seq      uint64
	HeadHash evidence.Digest
	IssuedAt time.Time
	Envelope *evidence.Envelope
}

// hasWritten reports whether the transaction has changed or locked a row, which is when PostgreSQL gives it an id.
func hasWritten(ctx context.Context, tx store.Tx) (written bool, err error) {
	if err := tx.QueryRow(ctx, `select pg_current_xact_id_if_assigned() is not null`).Scan(&written); err != nil {
		return false, fmt.Errorf("check lock order: %w", err)
	}
	return written, nil
}

// waitForLock takes the lock of the ledger of an organisation, which ends with the transaction. It fails with ErrBusy after
// lockTimeout, which from then on bounds every wait for a lock in tx.
func waitForLock(ctx context.Context, tx store.Tx, orgID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `select set_config('lock_timeout', $1, true)`, strconv.FormatInt(lockTimeout.Milliseconds(), 10)); err != nil {
		return fmt.Errorf("lock ledger: %w", err)
	}
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock($1, $2)`, lockClass, lockKey(orgID)); isLockTimeout(err) {
		return ErrBusy
	} else if err != nil {
		return fmt.Errorf("lock ledger: %w", err)
	}
	return nil
}

// ReadHead returns the last entry of the ledger, or the zero Head if it is empty. Without the lock there may be a
// newer one by the time that the caller looks at it.
func ReadHead(ctx context.Context, tx store.Tx, orgID uuid.UUID) (Head, error) {
	var h Head
	var hash []byte
	err := tx.QueryRow(ctx, `
		select seq, entry_hash, recorded_at from public.ledger_entries where org_id = $1 order by seq desc limit 1`, orgID).
		Scan(&h.Seq, &hash, &h.RecordedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Head{}, nil
	}
	if err != nil {
		return Head{}, fmt.Errorf("read head of ledger: %w", err)
	}
	if len(hash) != len(h.Hash) {
		return Head{}, fmt.Errorf("the hash of ledger entry %d has %d bytes", h.Seq, len(hash))
	}
	h.Hash, h.RecordedAt = evidence.Digest(hash), h.RecordedAt.UTC()
	return h, nil
}

// insertEntries adds entries in their order. The database checks each against the one before it.
func insertEntries(ctx context.Context, tx store.Tx, orgID uuid.UUID, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	var seqs []uint64
	var kinds []string
	var times []time.Time
	var hashes, envelopes [][]byte
	for _, e := range entries {
		seqs, kinds, times = append(seqs, e.Seq), append(kinds, string(e.Kind)), append(times, e.RecordedAt)
		hashes, envelopes = append(hashes, slices.Clone(e.Hash[:])), append(envelopes, e.Envelope.Bytes())
	}
	if _, err := tx.Exec(ctx, `
		insert into public.ledger_entries (org_id, seq, kind, recorded_at, entry_hash, envelope)
		select $1, * from unnest($2::bigint[], $3::text[], $4::timestamptz[], $5::bytea[], $6::bytea[]) x (seq, kind, recorded_at, entry_hash, envelope)
		order by seq`, orgID, seqs, kinds, times, hashes, envelopes); err != nil {
		return fmt.Errorf("append ledger entries %d to %d: %w", entries[0].Seq, entries[len(entries)-1].Seq, err)
	}
	return nil
}

const selectEntry = `select seq, kind, recorded_at, entry_hash, envelope from public.ledger_entries where org_id = $1 `

// newEntry checks that the columns of a row say the same as the signed statement, so that a row that was changed is not
// passed on. It does not check the signature; the verifier does.
func newEntry(orgID uuid.UUID, seq uint64, kind Kind, recordedAt time.Time, hash, raw []byte) (Entry, error) {
	e := Entry{Seq: seq, Kind: kind, RecordedAt: recordedAt.UTC()}
	var err error
	if e.Envelope, err = evidence.ParseEnvelope(raw); err != nil {
		return Entry{}, fmt.Errorf("ledger entry %d: %w", seq, err)
	}
	statement, err := e.Envelope.Statement()
	if err != nil {
		return Entry{}, fmt.Errorf("ledger entry %d: %w", seq, err)
	}
	p, ok := statement.(evidence.LedgerPredicate)
	if !ok {
		return Entry{}, fmt.Errorf("ledger entry %d is a %s", seq, statement.PredicateType())
	}
	e.Predicate = p
	h := p.Header()
	e.Hash = evidence.EntryHash(evidence.ID(orgID), seq, h.Ledger.PrevEntryHash, e.Envelope.Digest())
	if h.Ledger.OrgID != evidence.ID(orgID) || h.Ledger.Seq != seq || string(hash) != string(e.Hash[:]) ||
		kinds[p.PredicateType()] != kind || !h.RecordedAt.Time().Equal(recordedAt) {
		return Entry{}, fmt.Errorf("ledger entry %d: the stored row does not match the signed statement", seq)
	}
	return e, nil
}

func scanEntry(orgID uuid.UUID) pgx.RowToFunc[Entry] {
	return func(row pgx.CollectableRow) (Entry, error) {
		var seq uint64
		var kind Kind
		var recordedAt time.Time
		var hash, raw []byte
		if err := row.Scan(&seq, &kind, &recordedAt, &hash, &raw); err != nil {
			return Entry{}, err
		}
		return newEntry(orgID, seq, kind, recordedAt, hash, raw)
	}
}

// ReadEntry returns pgx.ErrNoRows, wrapped, if there is no such entry.
func ReadEntry(ctx context.Context, tx store.Tx, orgID uuid.UUID, seq uint64) (Entry, error) {
	if seq > math.MaxInt64 {
		return Entry{}, fmt.Errorf("read ledger entry %d: %w", seq, pgx.ErrNoRows)
	}
	rows, err := tx.Query(ctx, selectEntry+`and seq = $2`, orgID, seq)
	if err != nil {
		return Entry{}, fmt.Errorf("read ledger entry %d: %w", seq, err)
	}
	e, err := pgx.CollectExactlyOneRow(rows, scanEntry(orgID))
	if err != nil {
		return Entry{}, fmt.Errorf("read ledger entry %d: %w", seq, err)
	}
	return e, nil
}

// ReadRange calls fn for every entry from seq `from` to `to`, in order. It fails if one is missing. fn must not use
// the transaction.
func ReadRange(ctx context.Context, tx store.Tx, orgID uuid.UUID, from, to uint64, fn func(Entry) error) error {
	if from < 1 || from > to || to > math.MaxInt64 {
		return fmt.Errorf("ledger range %d to %d is not valid", from, to)
	}
	rows, err := tx.Query(ctx, selectEntry+`and seq between $2 and $3 order by seq`, orgID, from, to)
	if err != nil {
		return fmt.Errorf("read ledger entries: %w", err)
	}
	defer rows.Close()
	next, scan := from, scanEntry(orgID)
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return fmt.Errorf("read ledger entries: %w", err)
		}
		if e.Seq != next {
			break
		}
		if err := fn(e); err != nil {
			return err
		}
		next++
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read ledger entries: %w", err)
	}
	if next != to+1 {
		return fmt.Errorf("ledger entry %d is missing", next)
	}
	return nil
}

// ReadVantageKeys returns the vantage keys that the ledger has as enrolled and not revoked, which are those that the next
// entry can rely on (evidence-spec.md, section 6). A caller that writes this entry holds the lock.
func ReadVantageKeys(ctx context.Context, tx store.Tx, orgID uuid.UUID) (map[evidence.ID]evidence.Key, error) {
	events, err := readKeyEvents(ctx, tx, orgID)
	return activeVantageKeys(events), err
}

func activeVantageKeys(events []*evidence.KeyEvent) map[evidence.ID]evidence.Key {
	keys := map[evidence.ID]evidence.Key{}
	for _, event := range events {
		switch event.Event {
		case evidence.KeyVantageEnrolled:
			keys[event.Key.VantageID] = event.Key
		case evidence.KeyVantageRevoked:
			delete(keys, event.Key.VantageID)
		}
	}
	return keys
}

// readKeyEvents returns every event about a key, of ledgers and vantage points, in their order.
func readKeyEvents(ctx context.Context, tx store.Tx, orgID uuid.UUID) ([]*evidence.KeyEvent, error) {
	rows, err := tx.Query(ctx, selectEntry+`and kind = 'key-event' order by seq`, orgID)
	if err != nil {
		return nil, fmt.Errorf("read key events: %w", err)
	}
	scan := scanEntry(orgID)
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*evidence.KeyEvent, error) {
		e, err := scan(row)
		if err != nil {
			return nil, err
		}
		event, ok := e.Predicate.(*evidence.KeyEvent)
		if !ok {
			return nil, fmt.Errorf("entry %d is no key event", e.Seq)
		}
		return event, nil
	})
	if err != nil {
		return nil, fmt.Errorf("read key events: %w", err)
	}
	return events, nil
}

// ReadEntries calls fn for the entries with these numbers, in ascending order. It fails if one is missing. fn must not use
// the transaction.
func ReadEntries(ctx context.Context, tx store.Tx, orgID uuid.UUID, seqs []uint64, fn func(Entry) error) error {
	rows, err := tx.Query(ctx, selectEntry+`and seq = any($2::bigint[]) order by seq`, orgID, seqs)
	if err != nil {
		return fmt.Errorf("read ledger entries: %w", err)
	}
	defer rows.Close()
	found, scan := 0, scanEntry(orgID)
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return fmt.Errorf("read ledger entries: %w", err)
		}
		if err := fn(e); err != nil {
			return err
		}
		found++
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read ledger entries: %w", err)
	}
	if found != len(seqs) {
		return fmt.Errorf("the ledger has %d of %d entries", found, len(seqs))
	}
	return nil
}

// ReadPeriod returns the first and the last entry recorded at or after from and before to, or 0 and 0 if there is none.
// The time never decreases along a ledger, so everything between the two was recorded in the period as well.
func ReadPeriod(ctx context.Context, tx store.Tx, orgID uuid.UUID, from, to time.Time) (first, last uint64, err error) {
	if err := tx.QueryRow(ctx, `
		select
			coalesce((select seq from public.ledger_entries where org_id = $1 and recorded_at >= $2 order by recorded_at, seq limit 1), 0),
			coalesce((select seq from public.ledger_entries where org_id = $1 and recorded_at < $3 order by recorded_at desc, seq desc limit 1), 0)`,
		orgID, from, to).Scan(&first, &last); err != nil {
		return 0, 0, fmt.Errorf("find the ledger entries of a period: %w", err)
	}
	if first == 0 || first > last {
		return 0, 0, nil
	}
	return first, last, nil
}

// Filter selects entries. Zero values select everything.
type Filter struct {
	Kind Kind
	// From is included, To is not.
	From, To *time.Time
}

// List returns the newest entries first, and one more than the page holds if there are more.
func List(ctx context.Context, tx store.Tx, orgID uuid.UUID, f Filter, page httpx.SeqPage) ([]Entry, error) {
	rows, err := tx.Query(ctx, selectEntry+`
		and ($2 = '' or kind = $2)
		and ($3::timestamptz is null or recorded_at >= $3)
		and ($4::timestamptz is null or recorded_at < $4)
		and ($5::bigint = 0 or seq < $5)
		order by seq desc
		limit $6`, orgID, string(f.Kind), f.From, f.To, page.Before, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list ledger entries: %w", err)
	}
	entries, err := pgx.CollectRows(rows, scanEntry(orgID))
	if err != nil {
		return nil, fmt.Errorf("list ledger entries: %w", err)
	}
	return entries, nil
}

// ErrDamaged means that the stored keys are not the ones that the signed entries introduce. It takes write access to the
// database to get there.
var ErrDamaged = errors.New("the ledger and its keys do not fit together")

// keyRow is a key event and the key that signs from the next entry on, either of which can be missing.
type keyRow struct {
	seq        uint64 // 0 without an entry.
	kind       Kind
	recordedAt *time.Time
	hash, raw  []byte

	key        Key // Public is nil without a key.
	createdAt  *time.Time
	ciphertext []byte
}

// readKeys returns the ledger keys in the order of their use, with the encrypted private part of the active one, which is
// the last. There are none if the organisation has no ledger.
//
// People take the fingerprint that they trust from what this returns, so it does not believe the table of keys. It follows
// the keys through the signed entries as the verifier does: the genesis entry is signed by the key that it names, and every
// rotation by the outgoing and the incoming key. The table must say the same. Otherwise it fails with ErrDamaged.
//
// It is one statement, so that a rotation or a genesis entry that is committed meanwhile is seen as a whole or not at all.
func readKeys(ctx context.Context, tx store.Tx, orgID uuid.UUID) (keys []Key, active []byte, err error) {
	rows, err := tx.Query(ctx, `
		select coalesce(e.seq, 0), coalesce(e.kind, ''), e.recorded_at, e.entry_hash, e.envelope,
			coalesce(k.id, '00000000-0000-0000-0000-000000000000'), k.public_key, coalesce(k.active_from_seq, 0), coalesce(k.retired_at_seq, 0),
			k.created_at, k.retired_at, k.encrypted_private_key
		from (select *, case when seq = 1 then 1 else seq + 1 end as signs_from
			from public.ledger_entries where org_id = $1 and (kind = 'key-event' or seq = 1)) e
		full join (select * from public.signing_keys where org_id = $1) k on k.active_from_seq = e.signs_from
		order by coalesce(e.signs_from, k.active_from_seq)`, orgID)
	if err != nil {
		return nil, nil, fmt.Errorf("read ledger keys: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (r keyRow, err error) {
		var public []byte
		err = row.Scan(&r.seq, &r.kind, &r.recordedAt, &r.hash, &r.raw,
			&r.key.ID, &public, &r.key.ActiveFromSeq, &r.key.RetiredAtSeq, &r.createdAt, &r.key.RetiredAt, &r.ciphertext)
		r.key.Public = public
		return r, err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("read ledger keys: %w", err)
	}
	for _, r := range found {
		if keys, err = follow(orgID, keys, r); err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrDamaged, err)
		}
		if r.key.Public != nil {
			active = r.ciphertext
		}
	}
	if n := len(keys); n > 0 && keys[n-1].RetiredAtSeq != 0 {
		return nil, nil, fmt.Errorf("%w: key %s is retired, but no entry names another", ErrDamaged, evidence.FormatFingerprint(keys[n-1].Fingerprint()))
	}
	return keys, active, nil
}

// follow adds the key of r to those before it, if r is the next step that the ledger allows.
func follow(orgID uuid.UUID, keys []Key, r keyRow) ([]Key, error) {
	if r.seq == 0 {
		return nil, fmt.Errorf("one of them is missing: no entry introduces key %s", evidence.FormatFingerprint(r.key.Fingerprint()))
	}
	e, err := newEntry(orgID, r.seq, r.kind, *r.recordedAt, r.hash, r.raw)
	if err != nil {
		return nil, err
	}
	event, ok := e.Predicate.(*evidence.KeyEvent)
	if !ok || (event.Event == evidence.KeyGenesis) != (r.seq == 1) {
		return nil, fmt.Errorf("entry %d: entry 1, and only entry 1, must be the genesis entry", r.seq)
	}
	fingerprint := evidence.FormatFingerprint(event.Key.Fingerprint)
	if event.Key.Role != evidence.RoleLedger {
		if r.key.Public != nil {
			return nil, fmt.Errorf("entry %d does not introduce key %s", r.seq, evidence.FormatFingerprint(r.key.Fingerprint()))
		}
		return keys, nil
	}
	signers := []ed25519.PublicKey{event.Key.Public()}
	if r.seq > 1 {
		if len(keys) == 0 {
			return nil, errors.New("one of them is missing: there is no genesis entry")
		}
		outgoing := keys[len(keys)-1]
		signers = append(signers, outgoing.Public)
		if outgoing.RetiredAtSeq != r.seq || outgoing.RetiredAt == nil || !outgoing.RetiredAt.Equal(e.RecordedAt) {
			return nil, fmt.Errorf("key %s is not retired by entry %d, which replaces it", evidence.FormatFingerprint(outgoing.Fingerprint()), r.seq)
		}
	}
	if !e.Envelope.SignedBy(signers...) {
		return nil, fmt.Errorf("entry %d introduces key %s without the signatures that this needs", r.seq, fingerprint)
	}
	if r.key.Public == nil {
		return nil, fmt.Errorf("one of them is missing: entry %d introduces key %s", r.seq, fingerprint)
	}
	if !r.key.Public.Equal(event.Key.Public()) || !r.createdAt.Equal(e.RecordedAt) {
		return nil, fmt.Errorf("the stored key does not match entry %d, which introduces key %s", r.seq, fingerprint)
	}
	r.key.CreatedAt = r.createdAt.UTC()
	if r.key.RetiredAt != nil {
		r.key.RetiredAt = new(r.key.RetiredAt.UTC())
	}
	return append(keys, r.key), nil
}

// ReadKeys returns every ledger key, the newest and thus the active one first. It fails with ErrDamaged if they are not
// the keys that the signed entries introduce.
func ReadKeys(ctx context.Context, tx store.Tx, orgID uuid.UUID) ([]Key, error) {
	keys, _, err := readKeys(ctx, tx, orgID)
	slices.Reverse(keys)
	return keys, err
}

// ListKeys returns a page of ReadKeys, and one more than it holds if there are more. The page counts by ActiveFromSeq.
func ListKeys(ctx context.Context, tx store.Tx, orgID uuid.UUID, page httpx.SeqPage) ([]Key, error) {
	keys, err := ReadKeys(ctx, tx, orgID)
	if err != nil {
		return nil, err
	}
	if page.Before != 0 {
		keys = slices.DeleteFunc(keys, func(k Key) bool { return k.ActiveFromSeq >= page.Before })
	}
	return keys[:min(len(keys), page.Limit+1)], nil
}

// KeyFor returns the key that signs entry seq. That of the next entry also signs a checkpoint of the head.
func KeyFor(ctx context.Context, tx store.Tx, orgID uuid.UUID, seq uint64) (Key, error) {
	keys, err := ReadKeys(ctx, tx, orgID)
	if err != nil {
		return Key{}, err
	}
	for _, k := range keys {
		if k.ActiveFromSeq <= seq {
			return k, nil
		}
	}
	return Key{}, fmt.Errorf("ledger entry %d has no key", seq)
}

// readActiveKey returns a nil ciphertext if there is no active key.
func readActiveKey(ctx context.Context, tx store.Tx, orgID uuid.UUID) (k Key, ciphertext []byte, err error) {
	var public []byte
	err = tx.QueryRow(ctx, `
		select id, public_key, active_from_seq, encrypted_private_key
		from public.signing_keys where org_id = $1 and retired_at_seq is null`, orgID).
		Scan(&k.ID, &public, &k.ActiveFromSeq, &ciphertext)
	if errors.Is(err, pgx.ErrNoRows) {
		return Key{}, nil, nil
	}
	if err != nil {
		return Key{}, nil, fmt.Errorf("read ledger key: %w", err)
	}
	k.Public = public
	return k, ciphertext, nil
}

func insertKey(ctx context.Context, tx store.Tx, orgID uuid.UUID, k Key, ciphertext []byte) error {
	fingerprint := k.Fingerprint()
	if _, err := tx.Exec(ctx, `
		insert into public.signing_keys (id, org_id, public_key, fingerprint, encrypted_private_key, active_from_seq, created_at)
		values ($1, $2, $3, $4, $5, $6, $7)`,
		k.ID, orgID, []byte(k.Public), fingerprint[:], ciphertext, k.ActiveFromSeq, k.CreatedAt); err != nil {
		return fmt.Errorf("store ledger key: %w", err)
	}
	return nil
}

func retireKey(ctx context.Context, tx store.Tx, orgID, id uuid.UUID, seq uint64, at time.Time) error {
	tag, err := tx.Exec(ctx, `
		update public.signing_keys set encrypted_private_key = null, retired_at_seq = $3, retired_at = $4
		where org_id = $1 and id = $2 and retired_at_seq is null`, orgID, id, seq, at)
	if err != nil {
		return fmt.Errorf("retire ledger key: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("retire ledger key: it is not active")
	}
	return nil
}

const selectCheckpoint = `
	select c.id, c.seq, c.issued_at, c.envelope, e.entry_hash
	from public.ledger_checkpoints c join public.ledger_entries e on e.org_id = c.org_id and e.seq = c.seq
	where c.org_id = $1 `

// scanCheckpoint also checks that the signed statement says the same as the columns and the ledger. The caller checks the
// signature.
func scanCheckpoint(orgID uuid.UUID) pgx.RowToFunc[Checkpoint] {
	return func(row pgx.CollectableRow) (Checkpoint, error) {
		var c Checkpoint
		var raw, hash []byte
		if err := row.Scan(&c.ID, &c.Seq, &c.IssuedAt, &raw, &hash); err != nil {
			return Checkpoint{}, err
		}
		c.IssuedAt = c.IssuedAt.UTC()
		var err error
		if c.Envelope, err = evidence.ParseEnvelope(raw); err != nil {
			return Checkpoint{}, fmt.Errorf("checkpoint %s: %w", c.ID, err)
		}
		statement, err := c.Envelope.Statement()
		if err != nil {
			return Checkpoint{}, fmt.Errorf("checkpoint %s: %w", c.ID, err)
		}
		p, ok := statement.(*evidence.Checkpoint)
		if !ok || p.OrgID != evidence.ID(orgID) || p.Seq != c.Seq || !p.IssuedAt.Time().Equal(c.IssuedAt) || string(p.HeadHash[:]) != string(hash) {
			return Checkpoint{}, fmt.Errorf("checkpoint %s: the stored row does not match the signed statement or the ledger", c.ID)
		}
		c.HeadHash = p.HeadHash
		return c, nil
	}
}

// ReadCheckpoint returns pgx.ErrNoRows, wrapped, if there is no such checkpoint. It passes on only what the ledger key has
// signed.
func ReadCheckpoint(ctx context.Context, tx store.Tx, orgID, id uuid.UUID) (Checkpoint, error) {
	rows, err := tx.Query(ctx, selectCheckpoint+`and c.id = $2`, orgID, id)
	if err != nil {
		return Checkpoint{}, fmt.Errorf("read checkpoint: %w", err)
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanCheckpoint(orgID))
	if err != nil {
		return Checkpoint{}, fmt.Errorf("read checkpoint: %w", err)
	}
	key, err := KeyFor(ctx, tx, orgID, c.Seq+1)
	if err != nil {
		return Checkpoint{}, fmt.Errorf("read checkpoint: %w", err)
	}
	if !c.Envelope.SignedBy(key.Public) {
		return Checkpoint{}, fmt.Errorf("checkpoint %s is not signed by the ledger key", c.ID)
	}
	return c, nil
}

// recentCheckpoint returns the newest checkpoint of entry seq from that time that key has signed. Rows that are not valid
// are returned as invalid, for the log.
func recentCheckpoint(ctx context.Context, tx store.Tx, orgID uuid.UUID, seq uint64, key ed25519.PublicKey, after, until time.Time) (c Checkpoint, found bool, invalid, err error) {
	rows, err := tx.Query(ctx, selectCheckpoint+`
		and c.seq = $2 and c.issued_at > $3 and c.issued_at <= $4 order by c.issued_at desc, c.id desc`, orgID, seq, after, until)
	if err != nil {
		return Checkpoint{}, false, nil, fmt.Errorf("look for a recent checkpoint: %w", err)
	}
	defer rows.Close()
	scan := scanCheckpoint(orgID)
	for rows.Next() {
		c, err := scan(rows)
		if err == nil && c.Envelope.SignedBy(key) {
			return c, true, invalid, nil
		}
		if err == nil {
			err = fmt.Errorf("checkpoint %s is not signed by the ledger key", c.ID)
		}
		invalid = err
	}
	// A failure to read a row ends up here too.
	if err := rows.Err(); err != nil {
		return Checkpoint{}, false, nil, fmt.Errorf("look for a recent checkpoint: %w", err)
	}
	return Checkpoint{}, false, invalid, nil
}

func insertCheckpoint(ctx context.Context, tx store.Tx, orgID uuid.UUID, c Checkpoint) error {
	if _, err := tx.Exec(ctx, `
		insert into public.ledger_checkpoints (id, org_id, seq, issued_at, envelope) values ($1, $2, $3, $4, $5)`,
		c.ID, orgID, c.Seq, c.IssuedAt, c.Envelope.Bytes()); err != nil {
		return fmt.Errorf("store checkpoint: %w", err)
	}
	return nil
}
