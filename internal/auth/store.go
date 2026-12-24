package auth

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// touchInterval is the least time between two writes that record the use of a session or key.
const touchInterval = time.Minute

type user struct {
	id           uuid.UUID
	passwordHash string
	operator     bool
	disabled     bool
}

// ValidEmail accepts plain ASCII addresses. With other characters, upper and lower case would not be the
// same everywhere, and one address could look like another.
func ValidEmail(s string) bool {
	if len(s) > 254 || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s
}

// findUserByEmail returns the zero user if there is none.
func findUserByEmail(ctx context.Context, tx store.Tx, email string) (user, error) {
	return scanUser(tx.QueryRow(ctx, `
		select id, password_hash, is_operator, disabled_at is not null from public.users where lower(email) = lower($1)`, email))
}

func findUserByID(ctx context.Context, tx store.Tx, id uuid.UUID) (user, error) {
	return scanUser(tx.QueryRow(ctx, `
		select id, password_hash, is_operator, disabled_at is not null from public.users where id = $1`, id))
}

func scanUser(row pgx.Row) (u user, err error) {
	err = row.Scan(&u.id, &u.passwordHash, &u.operator, &u.disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return user{}, nil
	}
	if err != nil {
		return user{}, fmt.Errorf("look up user: %w", err)
	}
	return u, nil
}

// lockUser keeps the user from being changed until the transaction ends. It reports false if the password
// is no longer the one in u or the user has been disabled.
func lockUser(ctx context.Context, tx store.Tx, u user) (bool, error) {
	var hash string
	var disabled bool
	if err := tx.QueryRow(ctx, `
		select password_hash, disabled_at is not null from public.users where id = $1 for share`, u.id).Scan(&hash, &disabled); err != nil {
		return false, fmt.Errorf("lock user: %w", err)
	}
	return hash == u.passwordHash && !disabled, nil
}

// NewUser is a user to be created.
type NewUser struct {
	Email, DisplayName, PasswordHash string
	Operator, MustChangePassword     bool
	// CreatedBy and CreatedInOrg say which admin creates the user, and where. Both are Nil in the setup.
	CreatedBy, CreatedInOrg uuid.UUID
}

// CreateUser reports false if the address is taken.
func CreateUser(ctx context.Context, tx store.Tx, u NewUser, now time.Time) (id uuid.UUID, created bool, err error) {
	id = uuid.NewV7()
	tag, err := tx.Exec(ctx, `
		insert into public.users (id, email, display_name, password_hash, is_operator, must_change_password, created_at,
			created_by, created_in_org_id)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		on conflict ((lower(email))) do nothing`,
		id, u.Email, u.DisplayName, u.PasswordHash, u.Operator, u.MustChangePassword, now,
		orNull(u.CreatedBy), orNull(u.CreatedInOrg))
	if err != nil {
		return uuid.UUID{}, false, fmt.Errorf("create user: %w", err)
	}
	return id, tag.RowsAffected() == 1, nil
}

// Account is what someone who wants to add an existing account to an organisation must know about it.
type Account struct {
	ID                uuid.UUID
	TemporaryPassword bool // Whoever created the account still knows its password.
	CreatedAt         time.Time
	// CreatedBy is the admin who created the account, with their address and the name of the organisation they did
	// it in. All three are empty for the account that the setup made.
	CreatedBy                 uuid.UUID
	CreatorEmail, CreatorsOrg string
}

// FindAccount returns the zero Account if nobody has the address.
func FindAccount(ctx context.Context, tx store.Tx, email string) (Account, error) {
	var a Account
	var createdBy *uuid.UUID
	err := tx.QueryRow(ctx, `
		select u.id, u.must_change_password, u.created_at, u.created_by, coalesce(c.email, ''), coalesce(o.name, '')
		from public.users u
		left join public.users c on c.id = u.created_by
		left join public.organizations o on o.id = u.created_in_org_id
		where lower(u.email) = lower($1)`, email).
		Scan(&a.ID, &a.TemporaryPassword, &a.CreatedAt, &createdBy, &a.CreatorEmail, &a.CreatorsOrg)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, nil
	}
	if err != nil {
		return Account{}, fmt.Errorf("look up account: %w", err)
	}
	if createdBy != nil {
		a.CreatedBy = *createdBy
	}
	return a, nil
}

// updatePassword reports false if the user's hash is no longer the one in u or the user has been disabled.
func updatePassword(ctx context.Context, tx store.Tx, u user, hash string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		update public.users set password_hash = $2, must_change_password = false
		where id = $1 and password_hash = $3 and disabled_at is null`, u.id, hash, u.passwordHash)
	if err != nil {
		return false, fmt.Errorf("change password: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func setTemporaryPassword(ctx context.Context, tx store.Tx, userID uuid.UUID, hash string) error {
	if _, err := tx.Exec(ctx, `
		update public.users set password_hash = $2, must_change_password = true where id = $1`, userID, hash); err != nil {
		return fmt.Errorf("set temporary password: %w", err)
	}
	return nil
}

// Membership is an organisation the user can act in, and their role there.
type Membership struct {
	ID   uuid.UUID `json:"id"`
	Slug string    `json:"slug"`
	Name string    `json:"name"`
	Role Role      `json:"role"`
}

func membershipsOf(ctx context.Context, tx store.Tx, userID uuid.UUID) ([]Membership, error) {
	rows, err := tx.Query(ctx, `select org_id, slug, name, role from public.user_memberships($1)`, userID)
	if err != nil {
		return nil, fmt.Errorf("look up memberships: %w", err)
	}
	memberships, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (m Membership, err error) {
		err = row.Scan(&m.ID, &m.Slug, &m.Name, &m.Role)
		return m, err
	})
	if err != nil {
		return nil, fmt.Errorf("look up memberships: %w", err)
	}
	return memberships, nil
}

// lockMembership keeps the membership from being changed until the transaction ends. It reports false if the
// user is not an active member.
func lockMembership(ctx context.Context, tx store.Tx, orgID, userID uuid.UUID) (bool, error) {
	var role Role
	err := tx.QueryRow(ctx, `
		select role from public.memberships where org_id = $1 and user_id = $2 and disabled_at is null for share`,
		orgID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock membership: %w", err)
	}
	return true, nil
}

type session struct {
	id                 uuid.UUID
	userID             uuid.UUID
	csrfSecret         []byte
	expiresAt          time.Time
	email, displayName string
	operator           bool
	mustChangePassword bool
	orgID              uuid.UUID
	role               Role // Empty if the user is not an active member of orgID.
}

// findSession returns the live session with this token and records that it was used. The role is read
// anew for every request, so a change applies at once.
func (s *Service) findSession(ctx context.Context, tokenHash []byte) (session, error) {
	var sess session
	err := s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		now := s.clk.Now()
		var lastSeen time.Time
		var orgID *uuid.UUID
		var role *Role
		err := tx.QueryRow(ctx, `
			select s.id, s.user_id, s.csrf_secret, s.last_seen_at, s.expires_at,
			       u.email, u.display_name, u.is_operator, u.must_change_password, m.org_id, m.role
			from public.sessions s
			join public.users u on u.id = s.user_id
			left join lateral public.user_memberships(s.user_id) m on m.org_id = s.active_org_id
			where s.token_hash = $1 and s.expires_at > $2 and s.last_seen_at > $3 and u.disabled_at is null`,
			tokenHash, now, now.Add(-s.idle),
		).Scan(&sess.id, &sess.userID, &sess.csrfSecret, &lastSeen, &sess.expiresAt,
			&sess.email, &sess.displayName, &sess.operator, &sess.mustChangePassword, &orgID, &role)
		if errors.Is(err, pgx.ErrNoRows) {
			return errUnauthenticated
		}
		if err != nil {
			return fmt.Errorf("look up session: %w", err)
		}
		if orgID != nil && role != nil {
			sess.orgID, sess.role = *orgID, *role
		}
		if now.Sub(lastSeen) < min(touchInterval, s.idle/10) {
			return nil
		}
		if _, err := tx.Exec(ctx, `
			update public.sessions set last_seen_at = $2 where id = $1 and last_seen_at < $2`, sess.id, now); err != nil {
			return fmt.Errorf("record use of session: %w", err)
		}
		return nil
	})
	return sess, err
}

func insertSession(ctx context.Context, tx store.Tx, tokenHash []byte, userID, orgID uuid.UUID, now, expires time.Time) error {
	if _, err := tx.Exec(ctx, `
		insert into public.sessions (id, token_hash, user_id, active_org_id, csrf_secret, created_at, last_seen_at, expires_at)
		values ($1, $2, $3, $4, $5, $6, $6, $7)`,
		uuid.NewV7(), tokenHash, userID, orNull(orgID), randomBytes(), now, expires); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func setActiveOrganization(ctx context.Context, tx store.Tx, sessionID, orgID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `update public.sessions set active_org_id = $2 where id = $1`, sessionID, orgID); err != nil {
		return fmt.Errorf("switch organisation: %w", err)
	}
	return nil
}

func deleteSession(ctx context.Context, tx store.Tx, id uuid.UUID) error {
	if _, err := tx.Exec(ctx, `delete from public.sessions where id = $1`, id); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// deleteSessionsOf reports whether the user had any.
func deleteSessionsOf(ctx context.Context, tx store.Tx, userID uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `delete from public.sessions where user_id = $1`, userID)
	if err != nil {
		return false, fmt.Errorf("revoke sessions: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// deleteSessionsIn reports whether the user had any that are active in the organisation.
func deleteSessionsIn(ctx context.Context, tx store.Tx, orgID, userID uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `delete from public.sessions where user_id = $1 and active_org_id = $2`, userID, orgID)
	if err != nil {
		return false, fmt.Errorf("revoke sessions in the organisation: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// deleteStaleSessions removes sessions of any user that have reached their end, and the one with this token.
func deleteStaleSessions(ctx context.Context, tx store.Tx, now time.Time, tokenHash []byte) error {
	if _, err := tx.Exec(ctx, `delete from public.sessions where expires_at <= $1 or token_hash = $2`, now, tokenHash); err != nil {
		return fmt.Errorf("delete old sessions: %w", err)
	}
	return nil
}

type foundKey struct {
	id, orgID uuid.UUID
	role      Role
}

// findAPIKey returns the active key with this secret and records that it was used.
func (s *Service) findAPIKey(ctx context.Context, secretHash []byte) (foundKey, error) {
	var key foundKey
	var lastUsed *time.Time
	if err := s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		err := tx.QueryRow(ctx, `select id, org_id, role, last_used_at from public.api_key_by_hash($1)`, secretHash).
			Scan(&key.id, &key.orgID, &key.role, &lastUsed)
		if errors.Is(err, pgx.ErrNoRows) {
			return errUnauthenticated
		}
		if err != nil {
			return fmt.Errorf("look up API key: %w", err)
		}
		return nil
	}); err != nil {
		return foundKey{}, err
	}
	now := s.clk.Now()
	if lastUsed != nil && now.Sub(*lastUsed) < touchInterval {
		return key, nil
	}
	if err := s.st.TenantTx(ctx, key.orgID, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `
			update public.api_keys set last_used_at = $3
			where org_id = $1 and id = $2 and (last_used_at is null or last_used_at < $3)`, key.orgID, key.id, now)
		return err
	}); err != nil {
		return foundKey{}, fmt.Errorf("record use of API key: %w", err)
	}
	return key, nil
}

// listAPIKeys returns the newest keys first, and one more than the page holds if there are more.
func listAPIKeys(ctx context.Context, tx store.Tx, orgID uuid.UUID, page httpx.Page) ([]apiKeyBody, error) {
	var afterTime *time.Time
	var afterID *uuid.UUID
	if page.After != nil {
		afterTime, afterID = &page.After.Time, &page.After.ID
	}
	rows, err := tx.Query(ctx, `
		select k.id, k.name, k.prefix, k.role, k.created_by, u.email, k.created_at, k.last_used_at, k.revoked_at
		from public.api_keys k
		join public.users u on u.id = k.created_by
		where k.org_id = $1 and ($2::timestamptz is null or (k.created_at, k.id) < ($2, $3::uuid))
		order by k.created_at desc, k.id desc
		limit $4`, orgID, afterTime, afterID, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list API keys: %w", err)
	}
	keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (k apiKeyBody, err error) {
		err = row.Scan(&k.ID, &k.Name, &k.Prefix, &k.Role, &k.CreatedBy.UserID, &k.CreatedBy.Email, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt)
		k.CreatedAt, k.LastUsedAt, k.RevokedAt = k.CreatedAt.UTC(), UTC(k.LastUsedAt), UTC(k.RevokedAt)
		return k, err
	})
	if err != nil {
		return nil, fmt.Errorf("list API keys: %w", err)
	}
	return keys, nil
}

func insertAPIKey(ctx context.Context, tx store.Tx, orgID uuid.UUID, key apiKeyBody, secretHash []byte) error {
	if _, err := tx.Exec(ctx, `
		insert into public.api_keys (id, org_id, name, secret_hash, prefix, role, created_by, created_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8)`,
		key.ID, orgID, key.Name, secretHash, key.Prefix, string(key.Role), key.CreatedBy.UserID, key.CreatedAt); err != nil {
		return fmt.Errorf("create API key: %w", err)
	}
	return nil
}

// revokeAPIKey reports whether the key was active. It returns pgx.ErrNoRows, wrapped, if there is no such key.
func revokeAPIKey(ctx context.Context, tx store.Tx, orgID, id uuid.UUID, now time.Time) (name, prefix string, revoked bool, err error) {
	var active bool
	if err := tx.QueryRow(ctx, `
		select name, prefix, revoked_at is null from public.api_keys where org_id = $1 and id = $2 for update`,
		orgID, id).Scan(&name, &prefix, &active); err != nil {
		return "", "", false, fmt.Errorf("look up API key: %w", err)
	}
	if !active {
		return name, prefix, false, nil
	}
	if _, err := tx.Exec(ctx, `update public.api_keys set revoked_at = $3 where org_id = $1 and id = $2`, orgID, id, now); err != nil {
		return "", "", false, fmt.Errorf("revoke API key: %w", err)
	}
	return name, prefix, true, nil
}

// UTC converts an optional time that the database driver returned in the local zone.
func UTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	return new(t.UTC())
}
