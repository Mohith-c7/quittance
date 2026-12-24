package vantage

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// lockNames makes the transactions that give away a name follow each other. The two halves of the key ("qtvn" in ASCII) never
// meet those of the ledgers. No transaction that takes it writes to a ledger.
func lockNames(ctx context.Context, tx store.Tx) error {
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(x'7174766e'::int, 0)`); err != nil {
		return fmt.Errorf("lock the names of vantage points: %w", err)
	}
	return nil
}

// usableToken is the condition for a row t of vantage_enrolment_tokens with which somebody can enrol at the time $2. A token is
// good only as long as the person who made it may make one, like an API key.
const usableToken = `t.used_at is null and t.expires_at > $2
	and exists (select from public.users u where u.id = t.created_by and u.is_operator and u.disabled_at is null)`

func nameTaken(ctx context.Context, tx store.Tx, name string, now time.Time) (taken bool, err error) {
	if err := tx.QueryRow(ctx, `
		select exists (select from public.vantages where name = $1 and revoked_at is null)
		    or exists (select from public.vantage_enrolment_tokens t where t.name = $1 and `+usableToken+`)`,
		name, now).Scan(&taken); err != nil {
		return false, fmt.Errorf("look for the name of a vantage point: %w", err)
	}
	return taken, nil
}

func insertToken(ctx context.Context, tx store.Tx, name string, hash []byte, operator auth.Principal, now, expires time.Time) error {
	if _, err := tx.Exec(ctx, `
		insert into public.vantage_enrolment_tokens (id, name, token_hash, created_by, created_in_org_id, created_at, expires_at)
		values ($1, $2, $3, $4, $5, $6, $7)`,
		uuid.NewV7(), name, hash, operator.UserID, orNull(operator.OrgID), now, expires); err != nil {
		return fmt.Errorf("store enrolment token: %w", err)
	}
	return nil
}

func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil() {
		return nil
	}
	return &id
}

// setChallenge fails with errToken if no usable token has the hash.
func setChallenge(ctx context.Context, tx store.Tx, hash, nonce []byte, expires, now time.Time) error {
	tag, err := tx.Exec(ctx, `
		update public.vantage_enrolment_tokens t set challenge = $3, challenge_expires_at = $4
		where t.token_hash = $1 and `+usableToken, hash, now, nonce, expires)
	if err != nil {
		return fmt.Errorf("store enrolment challenge: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errToken
	}
	return nil
}

// orgOfToken returns the organisation in which the operator made the token, or Nil.
func orgOfToken(ctx context.Context, tx store.Tx, hash []byte) (uuid.UUID, error) {
	var orgID *uuid.UUID
	err := tx.QueryRow(ctx, `select created_in_org_id from public.vantage_enrolment_tokens where token_hash = $1`, hash).Scan(&orgID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil(), errToken
	case err != nil:
		return uuid.Nil(), fmt.Errorf("look up enrolment token: %w", err)
	case orgID == nil:
		return uuid.Nil(), nil
	}
	return *orgID, nil
}

type lockedToken struct {
	id               uuid.UUID
	name             string
	challenge        []byte
	challengeExpires *time.Time
}

// lockToken returns a usable token, and errToken if it is not usable any more.
func lockToken(ctx context.Context, tx store.Tx, hash []byte, now time.Time) (t lockedToken, err error) {
	err = tx.QueryRow(ctx, `
		select t.id, t.name, t.challenge, t.challenge_expires_at from public.vantage_enrolment_tokens t
		where t.token_hash = $1 and `+usableToken+` for update`, hash, now).
		Scan(&t.id, &t.name, &t.challenge, &t.challengeExpires)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, errToken
	}
	if err != nil {
		return t, fmt.Errorf("look up enrolment token: %w", err)
	}
	return t, nil
}

func useToken(ctx context.Context, tx store.Tx, id, vantageID uuid.UUID, now time.Time) error {
	if _, err := tx.Exec(ctx, `
		update public.vantage_enrolment_tokens set used_at = $2, vantage_id = $3, challenge = null, challenge_expires_at = null
		where id = $1`, id, now, vantageID); err != nil {
		return fmt.Errorf("use enrolment token: %w", err)
	}
	return nil
}

func insertVantage(ctx context.Context, tx store.Tx, id uuid.UUID, name string, class evidence.OperatorClass, key ed25519.PublicKey,
	credentialHash, encryptedKey []byte, now time.Time) error {
	if _, err := tx.Exec(ctx, `
		insert into public.vantages (id, name, operator_class, public_key, credential_hash, encrypted_private_key, enrolled_at)
		values ($1, $2, $3, $4, $5, $6, $7)`, id, name, string(class), []byte(key), credentialHash, encryptedKey, now); err != nil {
		return vantageConflict(err)
	}
	return nil
}

func setRevoked(ctx context.Context, tx store.Tx, id, by uuid.UUID, now time.Time) error {
	if _, err := tx.Exec(ctx, `
		update public.vantages set revoked_at = $2, revoked_by = $3, encrypted_private_key = null
		where id = $1 and revoked_at is null`, id, now, orNull(by)); err != nil {
		return fmt.Errorf("revoke vantage point: %w", err)
	}
	return nil
}

// columns are those of scanRegistered.
const columns = `v.id, v.name, v.operator_class, v.public_key, v.revoked_at, v.last_seen_at, v.clock_offset_ms, v.revoked_by`

func scanRegistered(row pgx.CollectableRow, more ...any) (v registered, err error) {
	var key []byte
	var offset *int64
	var by *uuid.UUID
	err = row.Scan(append([]any{&v.ID, &v.Name, &v.Class, &key, &v.RevokedAt, &v.LastSeenAt, &offset, &by}, more...)...)
	v.PublicKey = key
	if offset != nil {
		v.ClockOffset = new(time.Duration(*offset) * time.Millisecond)
	}
	if by != nil {
		v.revokedBy = *by
	}
	return v, err
}

func queryRegistered(ctx context.Context, tx store.Tx, rest string, args ...any) ([]registered, error) {
	rows, err := tx.Query(ctx, `select `+columns+` from public.vantages v `+rest, args...)
	if err != nil {
		return nil, fmt.Errorf("list vantage points: %w", err)
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (registered, error) { return scanRegistered(row) })
	if err != nil {
		return nil, fmt.Errorf("list vantage points: %w", err)
	}
	return all, nil
}

// listRegistered returns every vantage point that there ever was, in the order in which they enrolled.
func listRegistered(ctx context.Context, tx store.Tx) ([]registered, error) {
	return queryRegistered(ctx, tx, `order by v.enrolled_at, v.id`)
}

func lockVantage(ctx context.Context, tx store.Tx, id uuid.UUID) (registered, error) {
	found, err := queryRegistered(ctx, tx, `where v.id = $1 for update`, id)
	if err != nil {
		return registered{}, err
	}
	if len(found) == 0 {
		return registered{}, errNotFound
	}
	return found[0], nil
}

// builtIn returns pgx.ErrNoRows if there is none.
func builtIn(ctx context.Context, tx store.Tx) (v checks.Vantage, ciphertext []byte, err error) {
	rows, err := tx.Query(ctx, `
		select `+columns+`, v.encrypted_private_key from public.vantages v where v.operator_class = 'built_in' and v.revoked_at is null`)
	if err != nil {
		return v, nil, fmt.Errorf("look up the vantage point inside the server: %w", err)
	}
	found, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (registered, error) { return scanRegistered(row, &ciphertext) })
	if err != nil {
		return v, nil, fmt.Errorf("look up the vantage point inside the server: %w", err)
	}
	return found.Vantage, ciphertext, nil
}

// listed is a row of the list that members see.
type listed struct {
	registered
	EnrolledAt       time.Time
	AgentVersion     *string
	Families         []string
	Total, Undecided int
}

// position is where a vantage point is in the list: those that are not revoked first, then by name. Names can repeat among the
// revoked ones.
func (l listed) position() string {
	group := "0"
	if l.RevokedAt != nil {
		group = "1"
	}
	return group + " " + l.Name + " " + l.ID.String()
}

// parsePosition returns ok = false for a text that position cannot have returned.
func parsePosition(s string) (revoked bool, name string, id uuid.UUID, ok bool) {
	parts := strings.Split(s, " ")
	if len(parts) != 3 || (parts[0] != "0" && parts[0] != "1") || !namePattern.MatchString(parts[1]) {
		return false, "", id, false
	}
	id, err := uuid.Parse(parts[2])
	return parts[0] == "1", parts[1], id, err == nil
}

// list returns one vantage point more than the page holds if there are more. The numbers are those of the organisation since then.
func list(ctx context.Context, tx store.Tx, orgID uuid.UUID, page httpx.KeyPage, since time.Time) ([]listed, error) {
	revoked, name, id, _ := parsePosition(page.After)
	rows, err := tx.Query(ctx, `
		select `+columns+`, v.enrolled_at, v.agent_version, coalesce(v.address_families, '{}'), c.total, c.undecided
		from public.vantages v
		cross join lateral (
			select count(*) as total, count(*) filter (where o.outcome = 'inconclusive') as undecided
			from public.observations o where o.org_id = $1 and o.vantage_id = v.id and o.received_at > $2) c
		where $3 or (v.revoked_at is not null, v.name collate "C", v.id) > ($4, $5 collate "C", $6)
		order by v.revoked_at is not null, v.name collate "C", v.id
		limit $7`, orgID, since, page.After == "", revoked, name, id, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list vantage points: %w", err)
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l listed, err error) {
		l.registered, err = scanRegistered(row, &l.EnrolledAt, &l.AgentVersion, &l.Families, &l.Total, &l.Undecided)
		return l, err
	})
	if err != nil {
		return nil, fmt.Errorf("list vantage points: %w", err)
	}
	return all, nil
}

// available counts the vantage points that can take part in a run now.
func available(ctx context.Context, tx store.Tx, now time.Time) (n int, err error) {
	active, err := queryRegistered(ctx, tx, `where v.revoked_at is null`)
	for _, v := range active {
		if v.Available(now) {
			n++
		}
	}
	return n, err
}
