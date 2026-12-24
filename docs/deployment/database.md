# Database setup

Quittance needs PostgreSQL 16 and two login roles. Tenant isolation relies on row-level security, which
PostgreSQL does not apply to superusers or to roles with `BYPASSRLS`, so the server must never connect with
a powerful role.

| Role | Kind | Used by | Purpose |
|---|---|---|---|
| `quittance_owner` | login | `quittance migrate` (`QUITTANCE_MIGRATE_DATABASE_URL`) | Owns the database and every table |
| `quittance_app` | login | `quittance server` (`QUITTANCE_DATABASE_URL`) | Reads and writes data; owns nothing |
| `quittance_runtime` | group, cannot log in | Migrations | Receives the privileges the server needs |

You may choose other names for the two login roles. The name `quittance_runtime` is fixed because the
migrations grant privileges to it; the server's login role gets them by being a member.

**Use one PostgreSQL cluster (server instance) per installation.** Roles belong to the cluster, not to a
database, so two installations on one cluster, for example staging and production, would share
`quittance_runtime`. The server role of each could then connect to the database of the other and read every
organisation's data there. Different names for the login roles do not prevent this.

## 1. Create the roles and the database

Run this once in `psql` as a superuser. `\password` asks for each password without showing it or storing it
in the shell history.

```sql
create role quittance_runtime nologin nosuperuser nobypassrls nocreatedb nocreaterole noreplication;
create role quittance_owner login nosuperuser nobypassrls nocreatedb nocreaterole noreplication;
create role quittance_app login nosuperuser nobypassrls nocreatedb nocreaterole noreplication;
grant quittance_runtime to quittance_app;

\password quittance_owner
\password quittance_app

create database quittance owner quittance_owner;
revoke all on database quittance from public;
grant connect on database quittance to quittance_runtime;
```

Never grant `quittance_owner` to `quittance_app`: the server refuses to start with a role that can become
the owner.

## 2. Apply the migrations

```sh
QUITTANCE_MIGRATE_DATABASE_URL='postgres://quittance_owner:...@db.example:5432/quittance?sslmode=verify-full' \
  quittance migrate
```

- Run it before starting a new version of the server. Running it again changes nothing.
- Migrations only go forward. Back up the database first; to undo an upgrade, restore the backup.
- `pg_dump` must run as a superuser or a role with `BYPASSRLS`. Row-level security applies to `quittance_owner` as well,
  so a dump by that role fails.
- Only one run works at a time; others wait for it.
- Each migration is applied completely or not at all.
- `schema_migrations` stores a SHA-256 checksum of each applied file. The command fails if an applied
  migration differs from the one in the binary, or if the database was migrated by a newer version.
- The server does not need the owner's credentials. Do not put them in its environment.

## 3. Start the server

The server also needs the master key, which encrypts the private keys of the ledgers in this database. Make it once,
before the first start, and keep a copy apart from the database backups; `docs/operations/runbook.md` says why.

```sh
sudo install -d -m 700 /etc/quittance
sudo sh -c 'umask 077; set -C; openssl rand -base64 32 > /etc/quittance/master-key'
```

`set -C` keeps the second command from replacing a key that is there. The user that runs the server must be able to read
the file.

```sh
QUITTANCE_MASTER_KEY_FILE=/etc/quittance/master-key \
QUITTANCE_DATABASE_URL='postgres://quittance_app:...@db.example:5432/quittance?sslmode=verify-full' \
  quittance server
```

At start the server examines its role and refuses to run if the role, or any role it could switch to:

- is a superuser,
- has `BYPASSRLS` or `REPLICATION`,
- is a member of `pg_read_server_files`, `pg_write_server_files` or `pg_execute_server_program`, which reach
  around the permission checks of the database, or
- owns the application schema (`public`), the database, or a table in that schema.

It then opens the ledger key of every organisation with the master key, and refuses to run if it cannot. An organisation
that was created by a version without ledgers gets its ledger at this point. If the migrations are applied only after the
start, the server does this before it becomes ready, and stops if the key is wrong.

`GET /readyz` repeats the check of the role, and also verifies that the database answers and that exactly the expected
migrations are applied and the ledgers are prepared. It returns `503` with the name of the failed check; the reason is in the log.

## First-run setup

While there is no organisation the server logs a one-time token at every start (`setup_token`), or uses
`QUITTANCE_SETUP_TOKEN`. `POST /api/v1/setup` with the token creates the first organisation and its admin, who is
also the operator of the installation. This works once.

## Reset a lost password

An admin cannot reset passwords, because a person's account may also belong to other organisations. Run this on the
host, with the environment of the server:

```sh
quittance reset-password person@example.com
```

It prints a new temporary password, which must be replaced at the first sign-in, and ends all sessions of the person. The
audit log of the organisation that the person signs in to shows `user.password_reset`. This is also the way
back in for the only admin, and for someone whose temporary password was lost before they used it.

## Tasks that have no endpoint

Run these as a superuser; row-level security hides the rows from `quittance_owner`.

Lock a person out of the whole installation. An admin can only disable them in one organisation, which leaves their
sessions in others alone. This ends all sessions at once, and the API keys that the person created stop working in
every organisation.

```sql
update users set disabled_at = now() where lower(email) = lower('person@example.com');
delete from sessions where user_id = (select id from users where lower(email) = lower('person@example.com'));
```

Free an address that belongs to an account of somebody else. Any admin can create an account for an address, and nobody
proves that it is theirs. This locks that account and gives it another address, so that a new one can be created:

```sql
update users set email = 'freed-' || id || '@invalid', disabled_at = now() where lower(email) = lower('person@example.com');
delete from sessions where user_id in (select id from users where disabled_at is not null);
```

Read the audit events that belong to no organisation, such as failed sign-ins for unknown addresses and wrong setup tokens:

```sql
select occurred_at, action, details, client_ip from audit_events where org_id is null order by occurred_at desc;
```

## Privileges of the server's role

The migrations grant `quittance_runtime` only what the server uses, for some tables per column. It cannot change who is
an operator, delete users or organisations, or change or delete audit events. `audit_events` also has triggers that
reject UPDATE, DELETE and TRUNCATE by any role, so that nobody changes it by mistake; its owner could remove them.

The same holds for `ledger_entries` and `ledger_checkpoints`. A new ledger entry must also have the next number and the right
hash. A row of `signing_keys` can be changed once, when the key is retired. Restore a dump as described in
`docs/deployment/self-hosting.md`: `pg_restore` creates the triggers after it has loaded the rows. A restore of data only
into existing tables would run into them.

## Connection URLs

Use the `postgres://` form and percent-encode special characters in the password. When the database is on
another machine set `sslmode=verify-full`; without `sslmode` the driver falls back to an unencrypted
connection if the server offers no TLS. In production both commands log a warning if the connection to another
machine can be unencrypted or if the certificate is not verified. `pool_max_conns` limits the number of connections of the server.
The server and the migration command never print these URLs.

## Development and tests

`quittance dev` and the tests create the same roles in an embedded PostgreSQL 16 that needs no installation.

- `quittance dev` exists only in binaries built with the `dev` tag:
  `. scripts/env.sh && go run -tags dev ./cmd/quittance dev`. Stop it with Ctrl+C. Its data stays in
  `.cache/embedded-postgres/dev`, or in `QUITTANCE_DEV_DIR`; delete that directory to start afresh. The master key of the
  development data is there too, in `master-key`. It is made at the first start.
- The first start downloads PostgreSQL from the GitHub releases of `theseus-rs/postgresql-binaries` and
  verifies the SHA-256 checksum that the embedded-postgres Go module contains. It also compiles the small
  supervisor program of that module, so the `go` command must be available and the working directory must be
  inside the repository.
- Tests start one temporary server per package and give every test its own database. To use an existing
  server instead, set `QUITTANCE_TEST_ADMIN_DATABASE_URL` to a superuser URL. The tests then create
  databases and login roles with random names and remove them again; the group role `quittance_runtime`
  stays. Do not point this at a production server.
- If a test run is killed, its temporary directory in `.cache/embedded-postgres/work` may remain. It can be
  deleted when no test is running.
