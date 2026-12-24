// Package store owns the database: the connection pool, the only two ways to run a transaction, the
// migrations, and the checks that the server runs with a safely restricted role.
package store

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Tx is what code inside a transaction may do. It offers no commit or rollback: the transaction helpers
// decide that from the returned error. Conn on the returned rows is nil, because the connection would offer
// both. SQL text can still end the transaction or change the session, so code must not do that; the next
// transaction on the connection sets its own organisation context either way.
type Tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store gives access to the database as the runtime role.
type Store struct {
	pool *pgxpool.Pool
}

// defaultMaxConns is how many connections a server opens at most, if the URL does not say pool_max_conns. The default of pgx is
// the number of processors, which can be 4. A few long transactions would then hold up everybody.
const defaultMaxConns = 20

const maxConnsParameter = "pool_max_conns"

// Open connects to the database and verifies that it answers.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errInvalidURL
	}
	// pgxpool removes its own parameters from what it returns.
	if plain, err := pgconn.ParseConfig(databaseURL); err != nil {
		return nil, errInvalidURL
	} else if _, chosen := plain.RuntimeParams[maxConnsParameter]; !chosen {
		cfg.MaxConns = defaultMaxConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}
	s := &Store{pool: pool}
	if err := s.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// errInvalidURL replaces pgx's parse error, which quotes the URL and masks passwords only on a
// best-effort basis.
var errInvalidURL = errors.New("the database URL is not valid (value not shown)")

// TransportWarning says what is wrong with the protection of the connection to a database on another
// machine, or returns "" if the server's certificate is verified. It examines the configuration that pgx
// derives from the URL, because defaults and PG* environment variables count as well. An invalid URL gives
// no warning: opening it fails.
func TransportWarning(databaseURL string) string {
	cfg, err := pgconn.ParseConfig(databaseURL)
	if err != nil {
		return ""
	}
	warning := ""
	check := func(host string, port uint16, t *tls.Config) {
		network, _ := pgconn.NetworkAddress(host, port)
		if network == "unix" || host == "localhost" || net.ParseIP(host).IsLoopback() {
			return
		}
		switch {
		case t == nil:
			warning = "the connection to the database can be unencrypted; set sslmode=verify-full in its URL"
		case t.InsecureSkipVerify && t.VerifyPeerCertificate == nil && warning == "":
			warning = "the certificate of the database server is not verified; set sslmode=verify-full in its URL"
		}
	}
	check(cfg.Host, cfg.Port, cfg.TLSConfig)
	for _, f := range cfg.Fallbacks {
		check(f.Host, f.Port, f.TLSConfig)
	}
	return warning
}

// readCommitted is the isolation level of every transaction, whatever the default of the database, the role or the URL
// is. ledger.Lock relies on it: a statement after the lock must see what the previous holder committed.
var readCommitted = pgx.TxOptions{IsoLevel: pgx.ReadCommitted}

// Close waits for transactions in progress to finish and closes all connections.
func (s *Store) Close() { s.pool.Close() }

// Ping verifies that the database answers.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.pool.Ping(ctx); err != nil {
		return fmt.Errorf("reach database: %w", err)
	}
	return nil
}

// TenantTx runs fn in a transaction that can see and change only the rows of one organisation. It commits
// if fn returns nil and rolls back otherwise. The row-level-security context is local to the transaction,
// so it cannot leak to the next user of a pooled connection.
func (s *Store) TenantTx(ctx context.Context, orgID uuid.UUID, fn func(context.Context, Tx) error) error {
	if orgID == uuid.Nil() {
		return errors.New("tenant transaction needs an organisation id")
	}
	return pgx.BeginTxFunc(ctx, s.pool, readCommitted, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.org_id', $1, true)`, orgID.String()); err != nil {
			return fmt.Errorf("set organisation context: %w", err)
		}
		return fn(ctx, narrowTx{tx})
	})
}

// SystemTx runs fn in a transaction without an organisation. It reaches only global tables: row-level
// security hides every row of the tenant tables. The empty context is set explicitly, so that a value left
// in the session by an earlier user of the connection has no effect.
func (s *Store) SystemTx(ctx context.Context, fn func(context.Context, Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, readCommitted, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.org_id', '', true)`); err != nil {
			return fmt.Errorf("clear organisation context: %w", err)
		}
		return fn(ctx, narrowTx{tx})
	})
}

// narrowTx hides the other methods of pgx.Tx even from a type assertion.
type narrowTx struct{ tx pgx.Tx }

func (n narrowTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return n.tx.Exec(ctx, sql, args...)
}

func (n narrowTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	rows, err := n.tx.Query(ctx, sql, args...)
	return narrowRows{rows}, err
}

func (n narrowTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return n.tx.QueryRow(ctx, sql, args...)
}

// narrowRows withholds the connection, through which a caller could commit or change the session.
type narrowRows struct{ pgx.Rows }

// Conn returns nil, as the pgx.Rows interface allows.
func (narrowRows) Conn() *pgx.Conn { return nil }
