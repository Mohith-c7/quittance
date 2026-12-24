#!/usr/bin/env bash
# The full local gate. Stops at the first failure. Run it from any directory:
#
#   bash scripts/check.sh

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/env.sh
. "${root}/scripts/env.sh"

section="start"
trap 'code=$?; if [ "${code}" -ne 0 ]; then printf "\nFAILED: %s (exit code %s)\n" "${section}" "${code}" >&2; fi' EXIT

section() {
  section="$1"
  printf '\n=== %s ===\n' "${section}"
}

cd "${root}"

section "Go: formatting"
unformatted="$(gofmt -l cmd internal web/*.go)"
if [ -n "${unformatted}" ]; then
  printf 'Run gofmt -w on:\n%s\n' "${unformatted}" >&2
  exit 1
fi

section "Go: vet"
go vet ./...
go vet -tags dev ./...

section "Go: build"
go build ./...

section "Go: build with the dev tag"
go build -tags dev ./...

section "Go: tests"
go test -p 1 ./...

section "Go: tests of the command with the dev tag"
go test -tags dev ./cmd/quittance

cd "${root}/web"

section "Web: install dependencies"
pnpm install --frozen-lockfile

section "Web: API types match docs/api/openapi.yaml"
pnpm run gen:api:check || { echo "Run \`pnpm gen:api\` in web/." >&2; exit 1; }

section "Web: typecheck"
pnpm run typecheck

section "Web: lint"
pnpm run lint

section "Web: unit tests"
pnpm run test

section "Web: build"
pnpm run build

section "Web: component gallery in a browser"
# Does nothing if this version of the browser is there already.
pnpm exec playwright install --only-shell chromium
pnpm run test:gallery

cd "${root}"

section "Go: the binary serves the new web build"
go build ./...
go test ./cmd/quittance -run '^TestEmbeddedWebApp$'

section "End to end: the journey in a browser"
bash scripts/e2e.sh

printf '\nAll checks passed.\n'
