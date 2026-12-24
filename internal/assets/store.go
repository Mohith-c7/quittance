package assets

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
)

// The functions of this file that look for one row return pgx.ErrNoRows, wrapped, if it does not exist.

func insertDomain(ctx context.Context, tx store.Tx, c ledger.Caller, p proof) error {
	if _, err := tx.Exec(ctx, `
		insert into public.domains (id, org_id, name, added_by_type, added_by_id, added_at) values ($1, $2, $3, $4, $5, $6)`,
		p.DomainID, c.OrgID, p.Domain, string(c.Actor.Type), c.Actor.ID, p.AddedAt); err != nil {
		return fmt.Errorf("add domain: %w", err)
	}
	return nil
}

func countDomains(ctx context.Context, tx store.Tx, orgID uuid.UUID, name string) (exists bool, count int, err error) {
	if err := tx.QueryRow(ctx, `
		select coalesce(bool_or(name = $2), false), count(*) from public.domains where org_id = $1`, orgID, name).Scan(&exists, &count); err != nil {
		return false, 0, fmt.Errorf("count domains: %w", err)
	}
	return exists, count, nil
}

func insertProof(ctx context.Context, tx store.Tx, orgID uuid.UUID, p proof) error {
	if _, err := tx.Exec(ctx, `
		insert into public.ownership_proofs (domain_id, org_id, challenge, state, consecutive_misses, issued_seq, answers_seq, next_check_at)
		values ($1, $2, $3, $4, 0, $5, $6, $7)`,
		p.DomainID, orgID, p.Challenge, string(p.State), p.IssuedSeq, p.AnswersSeq, p.NextCheckAt); err != nil {
		return fmt.Errorf("add ownership proof: %w", err)
	}
	return nil
}

func updateProof(ctx context.Context, tx store.Tx, orgID uuid.UUID, p proof) error {
	if _, err := tx.Exec(ctx, `
		update public.ownership_proofs set state = $3, verified_at = $4, expires_at = $5, consecutive_misses = $6, decided_seq = $7,
			answers_seq = $8, next_check_at = $9
		where org_id = $1 and domain_id = $2`,
		orgID, p.DomainID, string(p.State), p.VerifiedAt, p.ExpiresAt, p.Misses, p.DecidedSeq, p.AnswersSeq, p.NextCheckAt); err != nil {
		return fmt.Errorf("change ownership proof: %w", err)
	}
	return nil
}

const proofColumns = `d.id, d.name, d.added_at, p.challenge, p.state, p.verified_at, p.expires_at, p.consecutive_misses,
	p.issued_seq, p.decided_seq, p.answers_seq, p.next_check_at`

func (p *proof) fields() []any {
	return []any{
		&p.DomainID, &p.Domain, &p.AddedAt, &p.Challenge, &p.State, &p.VerifiedAt, &p.ExpiresAt, &p.Misses,
		&p.IssuedSeq, &p.DecidedSeq, &p.AnswersSeq, &p.NextCheckAt,
	}
}

func getProof(ctx context.Context, tx store.Tx, orgID, domainID uuid.UUID) (p proof, err error) {
	err = tx.QueryRow(ctx, `
		select `+proofColumns+` from public.domains d
		join public.ownership_proofs p on p.org_id = d.org_id and p.domain_id = d.id
		where d.org_id = $1 and d.id = $2`, orgID, domainID).Scan(p.fields()...)
	if err != nil {
		return p, fmt.Errorf("read domain: %w", err)
	}
	return p, nil
}

func proofOfHostname(ctx context.Context, tx store.Tx, orgID uuid.UUID, name string) (p proof, err error) {
	err = tx.QueryRow(ctx, `
		select `+proofColumns+` from public.hostnames h
		join public.domains d on d.org_id = h.org_id and d.id = h.domain_id
		join public.ownership_proofs p on p.org_id = d.org_id and p.domain_id = d.id
		where h.org_id = $1 and h.name = $2`, orgID, name).Scan(p.fields()...)
	if err != nil {
		return p, fmt.Errorf("read domain of host name: %w", err)
	}
	return p, nil
}

func deleteDomain(ctx context.Context, tx store.Tx, orgID, id uuid.UUID) error {
	// The proof and the host names go with it. Runs stay, without the domain.
	if _, err := tx.Exec(ctx, `delete from public.domains where org_id = $1 and id = $2`, orgID, id); err != nil {
		return fmt.Errorf("remove domain: %w", err)
	}
	return nil
}

func overdueProofs(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, limit int) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `
		select domain_id from public.ownership_proofs where org_id = $1 and state = 'valid' and expires_at <= $2
		order by expires_at, domain_id limit $3`, orgID, now, limit)
	if err != nil {
		return nil, fmt.Errorf("look for ended proofs: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("look for ended proofs: %w", err)
	}
	return ids, nil
}

// notRunning leaves out the domains that are being checked. Their next check is planned when that one has ended.
const notRunning = `
	not exists (select from public.runs r where r.org_id = p.org_id and r.domain_id = p.domain_id and r.concluded_at is null)`

// dueProofs returns the valid proofs first, and then those whose last check was longest ago, so that all get their turn if a
// quota leaves room for only a few.
func dueProofs(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, limit int) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `
		select p.domain_id from public.ownership_proofs p
		where p.org_id = $1 and p.next_check_at <= $2 and `+notRunning+`
		order by p.state = 'valid' desc,
			(select max(r.created_at) from public.runs r where r.org_id = p.org_id and r.domain_id = p.domain_id) nulls first,
			p.next_check_at, p.domain_id
		limit $3`, orgID, now, limit)
	if err != nil {
		return nil, fmt.Errorf("look for due proofs: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("look for due proofs: %w", err)
	}
	return ids, nil
}

// postponeChecks puts off all checks until then, except those of valid proofs.
func postponeChecks(ctx context.Context, tx store.Tx, orgID uuid.UUID, until time.Time) error {
	if _, err := tx.Exec(ctx, `
		update public.ownership_proofs p set next_check_at = $2
		where p.org_id = $1 and p.next_check_at < $2 and p.state <> 'valid' and `+notRunning, orgID, until); err != nil {
		return fmt.Errorf("put off checks of domains: %w", err)
	}
	return nil
}

// actor is who added something, with the name that the installation has for them now.
type actor struct {
	Type evidence.ActorType `json:"type"`
	ID   uuid.UUID          `json:"id"`
	Name string             `json:"name,omitempty"`
}

// domainRow is a domain as lists show it.
type domainRow struct {
	proof
	AddedBy   actor
	Hostnames int
	// Shown is the state in the words of the API.
	Shown proofState
}

// proofState is the state of a proof in the API.
type proofState string

const (
	notProven    proofState = "not_proven"
	proven       proofState = "proven"
	failing      proofState = "failing"
	proofExpired proofState = "expired"
)

// The states of the API in the order of the list: first what needs attention.
var stateRank = map[proofState]string{failing: "1", proofExpired: "1", notProven: "2", proven: "3"}

// selectDomains works out the state that is shown and its rank. $2 is the current time: a proof whose time is up has
// expired, also if no entry says so yet.
const selectDomains = `
	select * from (
		select ` + proofColumns + `, d.added_by_type, d.added_by_id, coalesce(u.display_name, k.name, ''),
			(select count(*) from public.hostnames h where h.org_id = d.org_id and h.domain_id = d.id),
			s.shown, case s.shown when 'proven' then '3' when 'not_proven' then '2' else '1' end || ' ' || d.name as list_key
		from public.domains d
		join public.ownership_proofs p on p.org_id = d.org_id and p.domain_id = d.id
		cross join lateral (select case
			when p.state = 'pending' then 'not_proven'
			when p.state = 'expired' or p.state = 'valid' and p.expires_at <= $2 then 'expired'
			when p.state = 'failed' or p.consecutive_misses > 0 then 'failing'
			else 'proven' end as shown) s
		left join public.users u on d.added_by_type = 'user' and u.id = d.added_by_id
		left join public.api_keys k on d.added_by_type = 'api_key' and k.org_id = d.org_id and k.id = d.added_by_id
		where d.org_id = $1) x `

func scanDomain(row pgx.CollectableRow) (d domainRow, err error) {
	var key string
	err = row.Scan(append(d.fields(), &d.AddedBy.Type, &d.AddedBy.ID, &d.AddedBy.Name, &d.Hostnames, &d.Shown, &key)...)
	return d, err
}

func (d domainRow) listKey() string { return stateRank[d.Shown] + " " + d.Domain }

// listDomains returns one more than the page holds if there are more. filter and search can be empty.
func listDomains(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, filter proofState, search string, page httpx.KeyPage) ([]domainRow, error) {
	rows, err := tx.Query(ctx, selectDomains+`
		where ($3 = '' or shown = $3) and strpos(name, $4) > 0 and list_key collate "C" > $5
		order by list_key collate "C" limit $6`, orgID, now, string(filter), strings.ToLower(search), page.After, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list domains: %w", err)
	}
	domains, err := pgx.CollectRows(rows, scanDomain)
	if err != nil {
		return nil, fmt.Errorf("list domains: %w", err)
	}
	return domains, nil
}

func getDomain(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, id uuid.UUID) (domainRow, error) {
	rows, err := tx.Query(ctx, selectDomains+`where id = $3`, orgID, now, id)
	if err != nil {
		return domainRow{}, fmt.Errorf("read domain: %w", err)
	}
	d, err := pgx.CollectExactlyOneRow(rows, scanDomain)
	if err != nil {
		return domainRow{}, fmt.Errorf("read domain: %w", err)
	}
	return d, nil
}

type hostnameRow struct {
	ID      uuid.UUID
	Name    string
	Origin  string
	AddedBy actor
	AddedAt time.Time
}

const selectHostname = `
	select h.id, h.name, h.origin, h.added_by_type, h.added_by_id, coalesce(u.display_name, k.name, ''), h.added_at
	from public.hostnames h
	left join public.users u on h.added_by_type = 'user' and u.id = h.added_by_id
	left join public.api_keys k on h.added_by_type = 'api_key' and k.org_id = h.org_id and k.id = h.added_by_id
	where h.org_id = $1 and h.domain_id = $2 `

func scanHostname(row pgx.CollectableRow) (h hostnameRow, err error) {
	err = row.Scan(&h.ID, &h.Name, &h.Origin, &h.AddedBy.Type, &h.AddedBy.ID, &h.AddedBy.Name, &h.AddedAt)
	return h, err
}

func listHostnames(ctx context.Context, tx store.Tx, orgID, domainID uuid.UUID, search string, page httpx.KeyPage) ([]hostnameRow, error) {
	rows, err := tx.Query(ctx, selectHostname+`
		and strpos(h.name, $3) > 0 and h.name collate "C" > $4
		order by h.name collate "C" limit $5`, orgID, domainID, strings.ToLower(search), page.After, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list host names: %w", err)
	}
	hostnames, err := pgx.CollectRows(rows, scanHostname)
	if err != nil {
		return nil, fmt.Errorf("list host names: %w", err)
	}
	return hostnames, nil
}

func getHostname(ctx context.Context, tx store.Tx, orgID, domainID, id uuid.UUID) (hostnameRow, error) {
	rows, err := tx.Query(ctx, selectHostname+`and h.id = $3`, orgID, domainID, id)
	if err != nil {
		return hostnameRow{}, fmt.Errorf("read host name: %w", err)
	}
	h, err := pgx.CollectExactlyOneRow(rows, scanHostname)
	if err != nil {
		return hostnameRow{}, fmt.Errorf("read host name: %w", err)
	}
	return h, nil
}

// domainOf returns the longest domain of the organisation that the name is, or is below.
func domainOf(ctx context.Context, tx store.Tx, orgID uuid.UUID, name string) (id uuid.UUID, err error) {
	err = tx.QueryRow(ctx, `
		select id from public.domains where org_id = $1 and (name = $2 or right($2, length(name) + 1) = '.' || name)
		order by length(name) desc limit 1`, orgID, name).Scan(&id)
	if err != nil {
		return id, fmt.Errorf("look for the domain of a name: %w", err)
	}
	return id, nil
}

func countHostnames(ctx context.Context, tx store.Tx, orgID uuid.UUID, name string) (exists bool, count int64, err error) {
	if err := tx.QueryRow(ctx, `
		select coalesce(bool_or(name = $2), false), count(*) from public.hostnames where org_id = $1`, orgID, name).Scan(&exists, &count); err != nil {
		return false, 0, fmt.Errorf("count host names: %w", err)
	}
	return exists, count, nil
}

func insertHostname(ctx context.Context, tx store.Tx, c ledger.Caller, id, domainID uuid.UUID, name string, at time.Time) error {
	if _, err := tx.Exec(ctx, `
		insert into public.hostnames (id, org_id, domain_id, name, origin, added_by_type, added_by_id, added_at)
		values ($1, $2, $3, $4, 'manual', $5, $6, $7)`,
		id, c.OrgID, domainID, name, string(c.Actor.Type), c.Actor.ID, at); err != nil {
		return fmt.Errorf("add host name: %w", err)
	}
	return nil
}

func deleteHostname(ctx context.Context, tx store.Tx, orgID, domainID, id uuid.UUID) (name string, err error) {
	err = tx.QueryRow(ctx, `delete from public.hostnames where org_id = $1 and domain_id = $2 and id = $3 returning name`, orgID, domainID, id).Scan(&name)
	if err != nil {
		return "", fmt.Errorf("remove host name: %w", err)
	}
	return name, nil
}
