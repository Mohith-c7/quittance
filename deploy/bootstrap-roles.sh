#!/usr/bin/env bash
# Creates the roles and the database that docs/deployment/database.md describes, and sets the passwords of
# the two login roles. Running it again changes nothing except the passwords. The bootstrap service of
# compose.yaml runs it.
#
# Environment: PGHOST, PGUSER, PGPASSWORD (and other libpq variables) connect as a superuser;
# OWNER_PASSWORD and APP_PASSWORD are the new passwords of quittance_owner and quittance_app.

set -euo pipefail

for name in OWNER_PASSWORD APP_PASSWORD; do
  # Compose puts the passwords into connection URLs and cannot percent-encode them.
  if [[ ! "${!name:-}" =~ ^[A-Za-z0-9._~-]+$ ]]; then
    echo "bootstrap: ${name} is empty or has characters other than A-Z a-z 0-9 . _ ~ - (value not shown)" >&2
    exit 1
  fi
done
if [ "${OWNER_PASSWORD}" = "${APP_PASSWORD}" ]; then
  echo "bootstrap: the owner and the runtime role must not have the same password" >&2
  exit 1
fi
# The server knows the password of the runtime role. If it were also the superuser's, whoever takes over the
# server could log in as superuser, to whom row-level security does not apply.
if [ "${OWNER_PASSWORD}" = "${PGPASSWORD:-}" ] || [ "${APP_PASSWORD}" = "${PGPASSWORD:-}" ]; then
  echo "bootstrap: the superuser must not have the same password as the owner or the runtime role" >&2
  exit 1
fi

# The passwords reach psql through the environment, because other users of the machine can see arguments.
psql --no-psqlrc --quiet --set=ON_ERROR_STOP=1 --dbname=postgres <<'SQL'
\getenv owner_password OWNER_PASSWORD
\getenv app_password APP_PASSWORD

-- Keep the statements that contain passwords out of the server log, even if they fail.
set log_statement = 'none';
set log_min_duration_statement = -1;
set log_min_error_statement = 'panic';

select format('create role %I', name)
from unnest(array['quittance_runtime', 'quittance_owner', 'quittance_app']) as name
where not exists (select from pg_catalog.pg_roles where rolname = name)
\gexec

alter role quittance_runtime nologin nosuperuser nobypassrls nocreatedb nocreaterole noreplication;
alter role quittance_owner login nosuperuser nobypassrls nocreatedb nocreaterole noreplication
  password :'owner_password';
alter role quittance_app login nosuperuser nobypassrls nocreatedb nocreaterole noreplication
  password :'app_password';

select 'grant quittance_runtime to quittance_app'
where not pg_has_role('quittance_app', 'quittance_runtime', 'member')
\gexec

select 'create database quittance owner quittance_owner'
where not exists (select from pg_catalog.pg_database where datname = 'quittance')
\gexec

revoke all on database quittance from public;
grant connect on database quittance to quittance_runtime;
SQL

echo "bootstrap: roles and database are ready"
