#!/usr/bin/env bash
# Checks the container files and the workflows without a Docker daemon. Run it from any directory:
#
#   bash scripts/lint-deploy.sh
#
# Needs the docker command with its compose plugin (the engine need not run), Go, and network access the first
# time. It proves that the files are well formed and agree with each other, not that the image builds or the
# stack runs: .github/workflows/container.yml does that, and checks the Dockerfile with BuildKit.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/env.sh
. "${root}/scripts/env.sh"
cd "${root}"

fail() {
  echo "FAILED: $*" >&2
  exit 1
}

secrets=(QUITTANCE_DB_SUPERUSER_PASSWORD QUITTANCE_DB_OWNER_PASSWORD QUITTANCE_DB_APP_PASSWORD QUITTANCE_MASTER_KEY)
unset "${secrets[@]}"
env_file="$(mktemp)"
trap 'rm -f "${env_file}"' EXIT

# Reads $env_file only, so the result does not depend on a deploy/.env that may exist.
compose_config() {
  docker compose --env-file "${env_file}" --file deploy/compose.yaml config --quiet
}

echo "=== compose.yaml: valid with all secrets set ==="
printf '%s=placeholder\n' "${secrets[@]}" > "${env_file}"
compose_config

echo "=== compose.yaml: refused while a secret is missing ==="
for missing in "${secrets[@]}"; do
  printf '%s=placeholder\n' "${secrets[@]}" | grep -v "^${missing}=" > "${env_file}"
  if output="$(compose_config 2>&1)"; then
    fail "compose.yaml is accepted without ${missing}"
  fi
  grep -q "required variable ${missing} is missing a value" <<< "${output}" ||
    fail "without ${missing} the message is: ${output}"
done

echo "=== compose.vantage.yaml: needs the address of the server and no secret of it ==="
vantage_config() {
  docker compose --env-file "${env_file}" --file deploy/compose.vantage.yaml config --quiet
}
unset QUITTANCE_VANTAGE_SERVER_URL
echo "QUITTANCE_VANTAGE_SERVER_URL=https://quittance.example.com" > "${env_file}"
vantage_config
: > "${env_file}"
if output="$(vantage_config 2>&1)"; then
  fail "compose.vantage.yaml is accepted without the address of the server"
fi
grep -q "required variable QUITTANCE_VANTAGE_SERVER_URL is missing a value" <<< "${output}" || fail "the message is: ${output}"

# Default passwords, unpinned images and actions, published ports, credentials and restrictions of each service.
echo "=== rules for the deployment files (internal/deploy_test.go) ==="
go test -count=1 ./internal

echo "=== versions agree ==="
go_version="$(sed -n 's/^go //p' go.mod)"
grep -q "^FROM golang:${go_version}-" Dockerfile || fail "Dockerfile does not use Go ${go_version} as go.mod does"
node_version="$(sed -n 's/^ *node-version: //p' .github/workflows/ci.yml)"
grep -q "^FROM node:${node_version}-" Dockerfile || fail "Dockerfile does not use Node.js ${node_version} as ci.yml does"

echo "=== scripts of the stack ==="
bash -n deploy/bootstrap-roles.sh
bash -n scripts/stack-journey.sh

echo "=== workflows ==="
go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12

printf '\nAll deployment files passed.\n'
