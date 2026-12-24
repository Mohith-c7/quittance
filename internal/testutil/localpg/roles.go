package localpg

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Roles are the two login roles. The SQL below is the same as the bootstrap SQL that
// docs/deployment/database.md gives to operators.
type Roles struct {
	Owner, OwnerPassword string
	App, AppPassword     string
}

// SQLSTATE codes for a role that exists; the second one occurs when two sessions create it at once.
const (
	duplicateObject = "42710"
	uniqueViolation = "23505"
)

// Prepare creates the roles and, unless it exists, the database. adminURL must connect as a superuser.
func Prepare(ctx context.Context, adminURL string, r Roles, database string) (err error) {
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return errors.New("the administrator database URL is not valid (value not shown)")
	}
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect as administrator: %w", err)
	}
	defer func() { err = errors.Join(err, admin.Close(ctx)) }()

	if err := ensureRoles(ctx, admin, r); err != nil {
		return err
	}
	var exists bool
	if err := admin.QueryRow(ctx, `select exists (select from pg_database where datname = $1)`, database).Scan(&exists); err != nil {
		return fmt.Errorf("look up database %s: %w", database, err)
	}
	if exists {
		return nil
	}
	return CreateDatabase(ctx, admin, database, r.Owner, "")
}

// ensureRoles creates the group role and both login roles, or resets the attributes and passwords of
// login roles that exist.
func ensureRoles(ctx context.Context, admin *pgx.Conn, r Roles) error {
	const attributes = "nosuperuser nobypassrls nocreatedb nocreaterole noreplication"
	if err := createRole(ctx, admin, "quittance_runtime", "nologin "+attributes); err != nil {
		return err
	}
	for _, login := range []struct{ name, password string }{
		{r.Owner, r.OwnerPassword},
		{r.App, r.AppPassword},
	} {
		if err := createRole(ctx, admin, login.name, "login "+attributes); err != nil {
			return err
		}
		// Utility statements take no parameters, so PostgreSQL itself quotes the values.
		var stmt string
		if err := admin.QueryRow(ctx, `select format('alter role %I login `+attributes+` password %L', $1::text, $2::text)`,
			login.name, login.password).Scan(&stmt); err != nil {
			return fmt.Errorf("prepare role %s: %w", login.name, err)
		}
		if _, err := admin.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("configure role %s: %w", login.name, err)
		}
	}
	if _, err := admin.Exec(ctx, "grant quittance_runtime to "+quote(r.App)); err != nil {
		return fmt.Errorf("grant quittance_runtime to %s: %w", r.App, err)
	}
	return nil
}

func createRole(ctx context.Context, admin *pgx.Conn, name, attributes string) error {
	_, err := admin.Exec(ctx, "create role "+quote(name)+" "+attributes)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == duplicateObject || pgErr.Code == uniqueViolation) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("create role %s: %w", name, err)
	}
	return nil
}

// CreateDatabase creates a database owned by owner that only the owner and the runtime role can connect
// to. It copies template unless that is empty.
func CreateDatabase(ctx context.Context, admin *pgx.Conn, name, owner, template string) error {
	stmt := "create database " + quote(name) + " owner " + quote(owner)
	if template != "" {
		stmt += " template " + quote(template)
	}
	for _, sql := range []string{
		stmt,
		// By default everyone may connect and create temporary tables.
		"revoke all on database " + quote(name) + " from public",
		"grant connect on database " + quote(name) + " to quittance_runtime",
	} {
		if _, err := admin.Exec(ctx, sql); err != nil {
			return fmt.Errorf("create database %s: %w", name, err)
		}
	}
	return nil
}

// URL returns adminURL with another role and database.
func URL(adminURL, role, password, database string) (string, error) {
	u, err := url.Parse(adminURL)
	if err != nil {
		return "", errors.New("the administrator database URL is not a valid URL (value not shown)")
	}
	u.User = url.UserPassword(role, password)
	u.Path, u.RawPath = "/"+database, ""
	return u.String(), nil
}

func quote(identifier string) string { return pgx.Identifier{identifier}.Sanitize() }
