package store

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/clock"
)

//go:embed migrations/*.sql
var embeddedMigrations embed.FS

// migrationLockKey identifies the advisory lock that lets only one migration run happen at a time. The
// value is arbitrary ("quittanc" in ASCII) but must never change.
const migrationLockKey int64 = 0x7175697474616e63

type migration struct {
	version  int
	name     string
	sql      string
	checksum string
}

type appliedMigration struct {
	version  int
	name     string
	checksum string
}

var migrationName = regexp.MustCompile(`^([0-9]{4})_([a-z0-9_]+)\.sql$`)

// loadMigrations reads migrations/NNNN_name.sql and requires the numbers to be 1, 2, 3, ... without gaps.
func loadMigrations(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, "migrations") // Sorted by name.
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	var out []migration
	for _, e := range entries {
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration file %q is not named NNNN_name.sql", e.Name())
		}
		version, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, fmt.Errorf("migration file %q: %w", e.Name(), err)
		}
		if version != len(out)+1 {
			return nil, fmt.Errorf("migration file %q: expected number %04d", e.Name(), len(out)+1)
		}
		body, err := fs.ReadFile(fsys, "migrations/"+e.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", e.Name(), err)
		}
		sum := sha256.Sum256(body)
		out = append(out, migration{version: version, name: m[2], sql: string(body), checksum: hex.EncodeToString(sum[:])})
	}
	return out, nil
}

// pendingMigrations compares what the database has with what this binary contains. Any difference other
// than missing newer migrations is an error: it means that a migration was edited after it was applied,
// or that the database belongs to a newer release.
func pendingMigrations(all []migration, applied []appliedMigration) ([]migration, error) {
	for i, a := range applied {
		switch {
		case i >= len(all):
			return nil, fmt.Errorf("database has migration %04d_%s, which this version of quittance does not know", a.version, a.name)
		case a.version != all[i].version || a.name != all[i].name:
			return nil, fmt.Errorf("database has migration %04d_%s where %04d_%s is expected", a.version, a.name, all[i].version, all[i].name)
		case a.checksum != all[i].checksum:
			return nil, fmt.Errorf("migration %04d_%s was changed after it was applied", a.version, a.name)
		}
	}
	return all[len(applied):], nil
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func readApplied(ctx context.Context, q querier) ([]appliedMigration, error) {
	rows, err := q.Query(ctx, `select version, name, checksum from public.schema_migrations order by version`)
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	applied, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (a appliedMigration, err error) {
		err = row.Scan(&a.version, &a.name, &a.checksum)
		return a, err
	})
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	return applied, nil
}

// Migrate brings the database up to date. ownerURL must connect as the role that owns the schema. Each
// migration runs in its own transaction together with its schema_migrations row, so a failure leaves the
// database at the last complete one.
func Migrate(ctx context.Context, ownerURL string, clk clock.Clock, logger *slog.Logger) error {
	return migrateFS(ctx, ownerURL, embeddedMigrations, clk, logger)
}

func migrateFS(ctx context.Context, ownerURL string, fsys fs.FS, clk clock.Clock, logger *slog.Logger) (err error) {
	all, err := loadMigrations(fsys)
	if err != nil {
		return err
	}
	cfg, err := pgx.ParseConfig(ownerURL)
	if err != nil {
		return errInvalidURL
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer func() {
		// Closing the session also releases the advisory lock. It must happen even if ctx is cancelled.
		if closeErr := conn.Close(context.WithoutCancel(ctx)); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close database connection: %w", closeErr))
		}
	}()

	if _, err := conn.Exec(ctx, `select pg_advisory_lock($1)`, migrationLockKey); err != nil {
		return fmt.Errorf("take migration lock: %w", err)
	}
	if _, err := conn.Exec(ctx, `
		create table if not exists public.schema_migrations (
			version    integer     primary key,
			name       text        not null,
			checksum   text        not null,
			applied_at timestamptz not null
		)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	applied, err := readApplied(ctx, conn)
	if err != nil {
		return err
	}
	pending, err := pendingMigrations(all, applied)
	if err != nil {
		return err
	}
	for _, m := range pending {
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			// Without arguments pgx uses the simple protocol, which allows several statements.
			if _, err := tx.Exec(ctx, m.sql); err != nil {
				return err
			}
			_, err := tx.Exec(ctx,
				`insert into public.schema_migrations (version, name, checksum, applied_at) values ($1, $2, $3, $4)`,
				m.version, m.name, m.checksum, clk.Now())
			return err
		})
		if err != nil {
			return fmt.Errorf("apply migration %04d_%s: %w", m.version, m.name, err)
		}
		logger.InfoContext(ctx, "applied migration", "version", m.version, "name", m.name)
	}
	logger.InfoContext(ctx, "database schema is up to date", "version", len(all), "applied", len(pending))
	return nil
}

// CheckMigrations returns an error unless the database schema is exactly the one this binary expects.
func (s *Store) CheckMigrations(ctx context.Context) error {
	all, err := loadMigrations(embeddedMigrations)
	if err != nil {
		return err
	}
	applied, err := readApplied(ctx, s.pool)
	if err != nil {
		return err
	}
	pending, err := pendingMigrations(all, applied)
	if err != nil {
		return err
	}
	if len(pending) > 0 {
		return fmt.Errorf("%d migrations have not been applied; run `quittance migrate`", len(pending))
	}
	return nil
}
