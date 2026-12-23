#!/usr/bin/env bash
# Source this file before running Go, pnpm or Playwright commands:
#
#   . scripts/env.sh
#
# The development machine has very little free space on C:, where these tools keep their caches by
# default. This points every cache at .cache/ inside the repository (ignored by Git) without changing
# any global tool configuration.

_repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
_cache="${_repo_root}/.cache"

mkdir -p "${_cache}/go/mod" "${_cache}/go/build" "${_cache}/go/tmp" \
         "${_cache}/embedded-postgres" "${_cache}/playwright"

# Go wants native paths on Windows; cygpath exists under Git Bash and is absent elsewhere.
_native() {
  if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s' "$1"; fi
}

export GOMODCACHE="$(_native "${_cache}/go/mod")"
export GOCACHE="$(_native "${_cache}/go/build")"
export GOTMPDIR="$(_native "${_cache}/go/tmp")"

# Where the embedded PostgreSQL used by tests and `quittance dev` keeps its downloaded binaries.
export QUITTANCE_PG_CACHE_DIR="$(_native "${_cache}/embedded-postgres")"

export PLAYWRIGHT_BROWSERS_PATH="$(_native "${_cache}/playwright")"

# Keep parallelism modest: 16 GB of RAM shared with everything else on the machine.
export GOMAXPROCS="${GOMAXPROCS:-6}"

unset _repo_root _cache
unset -f _native
