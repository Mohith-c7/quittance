package packs

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Pack describes a stored pack.
type Pack struct {
	ID uuid.UUID
	// From is included in the period, To is not.
	From, To time.Time
	// FromEntry and ToEntry are the first and the last entry of the period, HeadEntry the last one of the ledger.
	FromEntry, ToEntry, HeadEntry uint64
	Observations                  int
	// SingleVantagePoint is true if a verdict in the pack was made with a quorum of 1 of 1.
	SingleVantagePoint bool
	Size               int64
	Digest             evidence.Digest
	// LedgerKey is the fingerprint of the key that signed the checkpoint.
	LedgerKey evidence.Digest
	CreatedAt time.Time
	CreatedBy Creator
}

// Creator is the person or the API key that made a pack.
type Creator struct {
	Type evidence.ActorType `json:"type"`
	ID   uuid.UUID          `json:"id"`
	Name string             `json:"name"`
}

func insert(ctx context.Context, tx store.Tx, c ledger.Caller, p Pack, content []byte) error {
	var user, key *uuid.UUID
	if c.UserID != uuid.Nil() {
		user = &c.UserID
	} else {
		id, err := uuid.Parse(c.Actor.ID)
		if err != nil {
			return fmt.Errorf("store pack: the caller is neither a person nor an API key: %w", err)
		}
		key = &id
	}
	if _, err := tx.Exec(ctx, `
		insert into public.packs (id, org_id, created_at, created_by_user_id, created_by_key_id, period_from, period_to,
			from_seq, to_seq, head_seq, observations, single_vantage_point, ledger_key, content, digest)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
		p.ID, c.OrgID, p.CreatedAt, user, key, p.From, p.To, p.FromEntry, p.ToEntry, p.HeadEntry, p.Observations,
		p.SingleVantagePoint, p.LedgerKey[:], content, p.Digest[:]); err != nil {
		return fmt.Errorf("store pack: %w", err)
	}
	return nil
}

const selectPack = `
	select p.id, p.period_from, p.period_to, p.from_seq, p.to_seq, p.head_seq, p.observations, p.single_vantage_point,
		octet_length(p.content), p.digest, p.ledger_key, p.created_at,
		case when p.created_by_key_id is null then 'user' else 'api_key' end,
		coalesce(p.created_by_key_id, p.created_by_user_id), coalesce(k.name, u.display_name)
	from public.packs p
	left join public.users u on u.id = p.created_by_user_id
	left join public.api_keys k on k.id = p.created_by_key_id and k.org_id = p.org_id
	where p.org_id = $1 `

func scan(row pgx.CollectableRow) (Pack, error) {
	var p Pack
	var digest, key []byte
	if err := row.Scan(&p.ID, &p.From, &p.To, &p.FromEntry, &p.ToEntry, &p.HeadEntry, &p.Observations, &p.SingleVantagePoint,
		&p.Size, &digest, &key, &p.CreatedAt, &p.CreatedBy.Type, &p.CreatedBy.ID, &p.CreatedBy.Name); err != nil {
		return Pack{}, err
	}
	p.From, p.To, p.CreatedAt = p.From.UTC(), p.To.UTC(), p.CreatedAt.UTC()
	p.Digest, p.LedgerKey = evidence.Digest(digest), evidence.Digest(key) // The table has checked their lengths.
	return p, nil
}

// read returns pgx.ErrNoRows, wrapped, if there is no such pack.
func read(ctx context.Context, tx store.Tx, orgID, id uuid.UUID) (Pack, error) {
	rows, err := tx.Query(ctx, selectPack+`and p.id = $2`, orgID, id)
	if err != nil {
		return Pack{}, fmt.Errorf("read pack: %w", err)
	}
	p, err := pgx.CollectExactlyOneRow(rows, scan)
	if err != nil {
		return Pack{}, fmt.Errorf("read pack: %w", err)
	}
	return p, nil
}

// partBytes is how much of a file is read from the database at a time. The connection needs a buffer of twice that.
const partBytes = 256 << 10

// readContent returns the whole file. A single row of its size would take up to three times the memory.
func readContent(ctx context.Context, tx store.Tx, orgID uuid.UUID, p Pack) ([]byte, error) {
	content := make([]byte, 0, p.Size)
	for int64(len(content)) < p.Size {
		part, err := readPart(ctx, tx, orgID, p, int64(len(content)))
		if err != nil {
			return nil, err
		}
		content = append(content, part...)
	}
	return content, nil
}

// readPart returns the next bytes of the file from offset on, which must be inside it. The column is stored so that this
// reads no more than them.
func readPart(ctx context.Context, tx store.Tx, orgID uuid.UUID, p Pack, offset int64) (part []byte, err error) {
	if err := tx.QueryRow(ctx, `select substring(content from $3::int for $4::int) from public.packs where org_id = $1 and id = $2`,
		orgID, p.ID, offset+1, partBytes).Scan(&part); err != nil {
		return nil, fmt.Errorf("read content of pack: %w", err)
	}
	if len(part) == 0 {
		return nil, fmt.Errorf("the content of pack %s ends after %d of %d bytes", p.ID, offset, p.Size)
	}
	return part, nil
}

// quotaUsedUpBy returns when the pack was made that has to become older than since before the packs made after since are
// smaller than limit together, or nil if they are.
func quotaUsedUpBy(ctx context.Context, tx store.Tx, orgID uuid.UUID, since time.Time, limit int) (at *time.Time, err error) {
	if err := tx.QueryRow(ctx, `
		select max(created_at) from (
			select created_at, sum(octet_length(content)) over (order by created_at desc, id desc) as total
			from public.packs where org_id = $1 and created_at > $2) recent
		where total >= $3`, orgID, since, limit).Scan(&at); err != nil {
		return nil, fmt.Errorf("read quota of packs: %w", err)
	}
	return at, nil
}

// list returns the newest packs first, and one more than the page holds if there are more.
func list(ctx context.Context, tx store.Tx, orgID uuid.UUID, page httpx.Page) ([]Pack, error) {
	var afterTime *time.Time
	var afterID *uuid.UUID
	if page.After != nil {
		afterTime, afterID = &page.After.Time, &page.After.ID
	}
	rows, err := tx.Query(ctx, selectPack+`
		and ($2::timestamptz is null or (p.created_at, p.id) < ($2, $3::uuid))
		order by p.created_at desc, p.id desc
		limit $4`, orgID, afterTime, afterID, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list packs: %w", err)
	}
	packs, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return nil, fmt.Errorf("list packs: %w", err)
	}
	return packs, nil
}
