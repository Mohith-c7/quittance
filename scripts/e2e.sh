#!/usr/bin/env bash
# The end-to-end journey in a real browser (Chromium) against a real server with an empty database, and every
# screen in every condition, for which the page comes from that server and the answers are invented. Builds what
# it tests, and stops and removes everything it started, also after a failure:
#
#   bash scripts/e2e.sh
#
# Arguments go to Playwright, to run a part while working on it: bash scripts/e2e.sh journey
#
# With --lab as the first argument it runs the closure loop instead, from an empty installation to a pack that is verified
# offline, against `quittance dev` with its lab (web/e2e/lab). Nothing in it is invented. It takes about five minutes, so it
# is a suite of its own:
#
#   bash scripts/e2e.sh --lab
#
# By default the server is `quittance dev` with an embedded PostgreSQL. If QUITTANCE_E2E_ADMIN_DATABASE_URL is
# the superuser URL of an empty PostgreSQL 16 cluster, the production binary runs against that instead, with
# roles made as docs/deployment/database.md describes. That needs psql, and leaves the roles and the database.
#
# QUITTANCE_E2E_WEB_BUILT=1 says that web/dist is up to date, as it is when scripts/check.sh calls this.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/env.sh
. "${root}/scripts/env.sh"
cd "${root}"

suite="e2e"
if [ "${1:-}" = "--lab" ]; then
  suite="e2e/lab"
  shift
  # The lab is a part of `quittance dev` only.
  unset QUITTANCE_E2E_ADMIN_DATABASE_URL
  export QUITTANCE_DEV_LAB_DOMAIN="lab.test"
fi

native() { if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s' "$1"; fi; }

mkdir -p "${root}/.cache/e2e"
work="$(mktemp -d "${root}/.cache/e2e/run-XXXXXX")"
log="${work}/server.log"
server_pid=""
: >"${log}"

# Whether the process with this id of the operating system exists.
running() {
  if command -v tasklist >/dev/null 2>&1; then
    MSYS2_ARG_CONV_EXCL='*' tasklist /NH /FI "PID eq $1" | grep -q " $1 "
  else
    kill -0 "$1" 2>/dev/null
  fi
}

stop() {
  local code=$? database_pid
  trap - EXIT INT TERM
  database_pid="$(head -n 1 "${work}/dev/data/postmaster.pid" 2>/dev/null | tr -d '\r' || true)"
  if [ -n "${server_pid}" ]; then
    kill "${server_pid}" 2>/dev/null || true
    wait "${server_pid}" 2>/dev/null || true
  fi
  # Windows ends the server without letting it stop its database; the supervisor of the database does that when
  # it notices.
  if [ -n "${database_pid}" ]; then
    for _ in $(seq 60); do
      running "${database_pid}" || break
      sleep 0.5
    done
    if running "${database_pid}"; then
      echo "The embedded PostgreSQL (process ${database_pid}) is still running." >&2
      code=1
    fi
  fi
  if [ "${code}" -ne 0 ] && [ -s "${log}" ]; then
    echo "--- end of the server log" >&2
    # The token is of no use any more, but a log is no place for secrets.
    tail -n 40 "${log}" | sed 's/"setup_token":"[^"]*"/"setup_token":"[redacted]"/' >&2
  fi
  # Windows may need a moment to release the files.
  for _ in $(seq 20); do
    rm -rf "${work}" 2>/dev/null && break
    sleep 0.5
  done
  if [ -e "${work}" ]; then
    echo "Could not remove ${work}." >&2
    code=1
  fi
  exit "${code}"
}
trap stop EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

if [ "${QUITTANCE_E2E_WEB_BUILT:-}" != 1 ]; then
  (cd web && pnpm run build)
fi

binary="${work}/quittance$(go env GOEXE)"
export QUITTANCE_LISTEN_ADDR="127.0.0.1:0"
export QUITTANCE_LOG_LEVEL="info"
# For the vantage point inside the server. It asks them only if the journey checks a domain.
export QUITTANCE_DNS_RESOLVERS="${QUITTANCE_DNS_RESOLVERS:-1.1.1.1,8.8.8.8}"
unset QUITTANCE_SETUP_TOKEN QUITTANCE_TRUSTED_PROXIES QUITTANCE_MASTER_KEY QUITTANCE_MASTER_KEY_FILE

if [ -n "${QUITTANCE_E2E_ADMIN_DATABASE_URL:-}" ]; then
  echo "Server: production binary with the given PostgreSQL"
  go build -o "$(native "${binary}")" ./cmd/quittance
  owner_password="$(openssl rand -hex 24)"
  app_password="$(openssl rand -hex 24)"
  # The URL comes last: psql on Windows ignores options after it.
  psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 "${QUITTANCE_E2E_ADMIN_DATABASE_URL}" <<SQL
create role quittance_runtime nologin nosuperuser nobypassrls nocreatedb nocreaterole noreplication;
create role quittance_owner login nosuperuser nobypassrls nocreatedb nocreaterole noreplication password '${owner_password}';
create role quittance_app login nosuperuser nobypassrls nocreatedb nocreaterole noreplication password '${app_password}';
grant quittance_runtime to quittance_app;
create database quittance owner quittance_owner;
revoke all on database quittance from public;
grant connect on database quittance to quittance_runtime;
SQL
  database_url() {
    node -e 'const u = new URL(process.argv[1]); [, , u.username, u.password] = process.argv; u.pathname = "/quittance"; console.log(u.href)' \
      "${QUITTANCE_E2E_ADMIN_DATABASE_URL}" "$1" "$2"
  }
  export QUITTANCE_ENV="production"
  QUITTANCE_MIGRATE_DATABASE_URL="$(database_url quittance_owner "${owner_password}")" "${binary}" migrate >"${work}/migrate.log"
  QUITTANCE_DATABASE_URL="$(database_url quittance_app "${app_password}")" QUITTANCE_MASTER_KEY="$(openssl rand -base64 32)" "${binary}" server >"${log}" 2>&1 &
  server_pid=$!
  cookie="__Host-quittance_session"
else
  echo "Server: quittance dev with an embedded PostgreSQL"
  go build -tags dev -o "$(native "${binary}")" ./cmd/quittance
  QUITTANCE_DEV_DIR="$(native "${work}/dev")" "${binary}" dev >"${log}" 2>&1 &
  server_pid=$!
  cookie="quittance_session"
fi

# The first start of the embedded PostgreSQL on a machine downloads it.
for _ in $(seq 600); do
  grep -q '"msg":"server started"' "${log}" && break
  if ! kill -0 "${server_pid}" 2>/dev/null; then
    echo "The server has stopped." >&2
    exit 1
  fi
  sleep 0.5
done
value() { sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p" "${log}" | tail -n 1; }
address="$(value addr)"
token="$(value setup_token)"
if [ -z "${address}" ] || [ -z "${token}" ]; then
  echo "The server did not start, or did not log a setup token." >&2
  exit 1
fi

cd web
# Does nothing if this version of the browser is there already.
pnpm exec playwright install --only-shell chromium
QUITTANCE_E2E_URL="http://${address}" QUITTANCE_E2E_SETUP_TOKEN="${token}" QUITTANCE_E2E_COOKIE="${cookie}" \
  QUITTANCE_E2E_PROGRAM="$(native "${binary}")" QUITTANCE_E2E_ZONE="$(native "${work}/dev/lab.zone")" \
  pnpm exec playwright test --config "${suite}" "$@"
