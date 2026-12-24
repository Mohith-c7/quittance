package tenancy

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// setupLockKey identifies the advisory lock that makes concurrent set-ups wait for each other. The value
// is arbitrary ("qtnsetup" in ASCII).
const setupLockKey int64 = 0x71746e7365747570

func lockSetup(ctx context.Context, tx store.Tx) error {
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock($1)`, setupLockKey); err != nil {
		return fmt.Errorf("take setup lock: %w", err)
	}
	return nil
}

func noOrganization(ctx context.Context, tx store.Tx) (none bool, err error) {
	if err := tx.QueryRow(ctx, `select not exists (select from public.organizations)`).Scan(&none); err != nil {
		return false, fmt.Errorf("look for organisations: %w", err)
	}
	return none, nil
}

var errSlugTaken = errors.New("slug is taken")

// insertOrganization must run in the tenant transaction of the new organisation, because its first
// membership is written in the same transaction.
func insertOrganization(ctx context.Context, tx store.Tx, o organization) error {
	tag, err := tx.Exec(ctx, `
		insert into public.organizations (id, slug, name, created_at) values ($1, $2, $3, $4)
		on conflict (slug) do nothing`, o.ID, o.Slug, o.Name, o.CreatedAt)
	if err != nil {
		return fmt.Errorf("create organisation: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errSlugTaken
	}
	return nil
}

func listOrganizations(ctx context.Context, tx store.Tx, page httpx.Page) ([]organization, error) {
	var afterTime *time.Time
	var afterID *uuid.UUID
	if page.After != nil {
		afterTime, afterID = &page.After.Time, &page.After.ID
	}
	rows, err := tx.Query(ctx, `
		select id, slug, name, created_at from public.organizations
		where $1::timestamptz is null or (created_at, id) > ($1, $2::uuid)
		order by created_at, id
		limit $3`, afterTime, afterID, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list organisations: %w", err)
	}
	return collectOrganizations(rows)
}

func collectOrganizations(rows pgx.Rows) ([]organization, error) {
	orgs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (o organization, err error) {
		err = row.Scan(&o.ID, &o.Slug, &o.Name, &o.CreatedAt)
		o.CreatedAt = o.CreatedAt.UTC()
		return o, err
	})
	if err != nil {
		return nil, fmt.Errorf("list organisations: %w", err)
	}
	return orgs, nil
}

func allOrganizations(ctx context.Context, tx store.Tx) ([]organization, error) {
	rows, err := tx.Query(ctx, `select id, slug, name, created_at from public.organizations order by created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list organisations: %w", err)
	}
	return collectOrganizations(rows)
}

func organizationBySlug(ctx context.Context, tx store.Tx, slug string) (id uuid.UUID, name string, err error) {
	err = tx.QueryRow(ctx, `select id, name from public.organizations where slug = $1`, slug).Scan(&id, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, "", ErrUnknownOrganization
	}
	if err != nil {
		return id, "", fmt.Errorf("look up organisation: %w", err)
	}
	return id, name, nil
}

// insertMembership reports false if the user is a member already, disabled or not.
func insertMembership(ctx context.Context, tx store.Tx, orgID, userID uuid.UUID, role auth.Role, now time.Time) (bool, error) {
	tag, err := tx.Exec(ctx, `
		insert into public.memberships (org_id, user_id, role, created_at) values ($1, $2, $3, $4)
		on conflict (org_id, user_id) do nothing`, orgID, userID, string(role), now)
	if err != nil {
		return false, fmt.Errorf("create membership: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

const selectMember = `
	select m.user_id, u.email, u.display_name, m.role, m.created_at, m.disabled_at,
	       (select count(*) from public.api_keys k
	        where k.org_id = m.org_id and k.created_by = m.user_id and k.revoked_at is null)
	from public.memberships m
	join public.users u on u.id = m.user_id
	where m.org_id = $1 `

func scanMember(row pgx.CollectableRow) (m member, err error) {
	err = row.Scan(&m.UserID, &m.Email, &m.DisplayName, &m.Role, &m.CreatedAt, &m.DisabledAt, &m.ActiveAPIKeys)
	m.CreatedAt, m.DisabledAt = m.CreatedAt.UTC(), auth.UTC(m.DisabledAt)
	return m, err
}

// getMember returns pgx.ErrNoRows, wrapped, if the user is not a member. suffix may add a locking clause.
func getMember(ctx context.Context, tx store.Tx, orgID, userID uuid.UUID, suffix string) (member, error) {
	rows, err := tx.Query(ctx, selectMember+`and m.user_id = $2 `+suffix, orgID, userID)
	if err != nil {
		return member{}, fmt.Errorf("look up member: %w", err)
	}
	m, err := pgx.CollectExactlyOneRow(rows, scanMember)
	if err != nil {
		return member{}, fmt.Errorf("look up member: %w", err)
	}
	return m, nil
}

func listMembers(ctx context.Context, tx store.Tx, orgID uuid.UUID, page httpx.Page) ([]member, error) {
	var afterTime *time.Time
	var afterID *uuid.UUID
	if page.After != nil {
		afterTime, afterID = &page.After.Time, &page.After.ID
	}
	rows, err := tx.Query(ctx, selectMember+`
		and ($2::timestamptz is null or (m.created_at, m.user_id) > ($2, $3::uuid))
		order by m.created_at, m.user_id
		limit $4`, orgID, afterTime, afterID, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	members, err := pgx.CollectRows(rows, scanMember)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	return members, nil
}

// lockAdmins returns the active admins in the order of their ids and keeps them as they are until the transaction
// ends.
func lockAdmins(ctx context.Context, tx store.Tx, orgID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `
		select m.user_id from public.memberships m
		join public.users u on u.id = m.user_id
		where m.org_id = $1 and m.role = 'admin' and m.disabled_at is null and u.disabled_at is null
		order by m.user_id
		for update of m`, orgID)
	if err != nil {
		return nil, fmt.Errorf("lock admins: %w", err)
	}
	admins, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("lock admins: %w", err)
	}
	return admins, nil
}

func setMembership(ctx context.Context, tx store.Tx, orgID, userID uuid.UUID, role auth.Role, disabledAt *time.Time) error {
	if _, err := tx.Exec(ctx, `update public.memberships set role = $3, disabled_at = $4 where org_id = $1 and user_id = $2`,
		orgID, userID, string(role), disabledAt); err != nil {
		return fmt.Errorf("update member: %w", err)
	}
	return nil
}
