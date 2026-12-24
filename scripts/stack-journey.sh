#!/usr/bin/env bash
# Uses a running installation as its operator would: the setup with the token from the log, signing in, and
# looking whether everything is still there later. .github/workflows/container.yml runs it against the compose
# stack; TestStackJourney in cmd/quittance runs it against the server without containers.
#
#   stack-journey.sh first-run                 set up a new installation, sign in, create an API key
#   stack-journey.sh again                     after a restart or a restore: all of that must still work
#   stack-journey.sh client-address <address>  sign in with this X-Forwarded-For, print the address in the audit log
#   stack-journey.sh reset-password            reset the password with the command and replace the temporary one
#
# Needs curl, openssl and docker, and to run in the directory of compose.yaml. BASE_URL is the address of the
# server. STATE_DIR is a directory of its own, where the calls keep the throwaway credentials for each other.

set -euo pipefail

base_url="${BASE_URL:?}"
state="${STATE_DIR:?}"
email="operator@example.com"
umask 077
mkdir -p "${state}"

fail() {
  echo "FAILED: $*" >&2
  exit 1
}

# Keeps a value out of the log of GitHub Actions, which reads such lines from the standard error too.
mask() {
  if [ "${GITHUB_ACTIONS:-}" = true ]; then echo "::add-mask::$1" >&2; fi
}

# request <expected status> <method> <path> [options of curl]. The answer is in ${state}/body and ${state}/headers.
request() {
  local want="$1" method="$2" path="$3" status
  shift 3
  status="$(curl --silent --show-error --max-time 30 --request "${method}" --dump-header "${state}/headers" \
    --output "${state}/body" --write-out '%{http_code}' "$@" "${base_url}${path}")"
  # The body of an error is a problem document, which contains no secret.
  if [ "${status}" != "${want}" ]; then
    if [ "${status}" -ge 400 ]; then cat "${state}/body" >&2; fi
    fail "${method} ${path} answered ${status}, want ${want}"
  fi
}

# send <expected status> <method> <path> <JSON> [options of curl]. The JSON does not become an argument of curl.
send() {
  local want="$1" method="$2" path="$3" json="$4"
  shift 4
  request "${want}" "${method}" "${path}" --header "Content-Type: application/json" --data @- "$@" <<< "${json}"
}

# value <member> prints a string of the answer.
value() { sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p" "${state}/body"; }

expect() { grep --quiet --fixed-strings "$1" "${state}/body" || fail "$2"; }

setup() {
  send "$1" POST /api/v1/setup "{\"setupToken\":\"$2\",\"organizationName\":\"Example\",\"organizationSlug\":\"example\",\"email\":\"${email}\",\"displayName\":\"Operator\",\"password\":\"${password}\"}"
}

# sign_in <expected status> <password> [options of curl]. The cookie is sent by hand, because curl keeps a Secure
# cookie to itself over plain HTTP, as it should.
sign_in() {
  local want="$1" json="{\"email\":\"${email}\",\"password\":\"$2\"}"
  shift 2
  send "${want}" POST /api/v1/session "${json}" "$@"
  if [ "${want}" = 200 ]; then keep_session; fi
}

keep_session() {
  cookie="$(sed -n 's/^set-cookie: \(__Host-quittance_session=[^;]*\);.*/\1/Ip' "${state}/headers")"
  csrf="$(value csrfToken)"
  if [ -z "${cookie}" ] || [ -z "${csrf}" ]; then fail "the answer starts no session"; fi
  mask "${cookie#*=}"
  mask "${csrf}"
}

signed_in() { set -- "$@" --header "Cookie: ${cookie}" --header "X-CSRF-Token: ${csrf}"; "$@"; }

save() { printf '%s\n' "${password}" "${cookie}" "${csrf}" "${key}" > "${state}/credentials"; }

load() {
  { read -r password && read -r cookie && read -r csrf && read -r key; } < "${state}/credentials" ||
    fail "first-run has not been completed"
}

case "${1:-} $#" in
"first-run 1")
  password="$(openssl rand -hex 16)"
  mask "${password}"
  request 200 GET /api/v1/setup/status
  expect '"setupNeeded":true' "the installation is not new"
  # The command of docs/deployment/self-hosting.md.
  token="$(docker compose logs --no-color --no-log-prefix server | sed -n 's/.*"setup_token":"\([^"]*\)".*/\1/p' | tail -n 1)"
  if [ -z "${token}" ]; then fail "the log contains no setup token"; fi
  mask "${token}"
  setup 403 "not-the-token-of-this-installation"
  setup 201 "${token}"
  setup 409 "${token}"
  sign_in 200 "${password}"
  signed_in send 201 POST /api/v1/api-keys '{"name":"journey","role":"admin"}'
  key="$(value secret)"
  mask "${key}"
  save
  echo "The installation has been set up, and its operator is signed in."
  ;;
"again 1")
  load
  request 200 GET /api/v1/setup/status
  expect '"setupNeeded":false' "the server wants to be set up again"
  signed_in request 200 GET /api/v1/session
  expect "\"email\":\"${email}\"" "the session belongs to somebody else"
  request 200 GET "/api/v1/audit-events?action=setup.completed" --header "Authorization: Bearer ${key}"
  expect '"slug":"example"' "the audit log has lost the setup"
  sign_in 200 "${password}"
  expect '"slug":"example"' "the organisation is gone"
  save
  echo "The organisation, the account, the session, the API key and the audit log are still there."
  ;;
"client-address 2")
  load
  sign_in 200 "${password}" --header "X-Forwarded-For: $2"
  signed_in request 200 GET "/api/v1/audit-events?action=session.signed_in&limit=1"
  save
  value clientIp
  ;;
"reset-password 1")
  load
  temporary="$(docker compose exec -T server /quittance reset-password "${email}" | sed -n 's/^Temporary password: \(.*\)$/\1/p')"
  if [ -z "${temporary}" ]; then fail "the command printed no password"; fi
  mask "${temporary}"
  signed_in request 401 GET /api/v1/session
  sign_in 401 "${password}"
  sign_in 200 "${temporary}"
  expect '"mustChangePassword":true' "the temporary password need not be replaced"
  signed_in request 403 GET /api/v1/members
  password="$(openssl rand -hex 16)"
  mask "${password}"
  signed_in send 200 PUT /api/v1/account/password "{\"currentPassword\":\"${temporary}\",\"newPassword\":\"${password}\"}"
  keep_session
  signed_in request 200 GET /api/v1/members
  save
  echo "The password has been reset and the temporary one replaced."
  ;;
*)
  sed -n '2,/^$/s/^# \{0,1\}//p' "${BASH_SOURCE[0]}" >&2
  exit 2
  ;;
esac
