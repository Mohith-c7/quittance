#!/usr/bin/env bash
# The full local gate. Run it from any directory:
#
#   bash scripts/check.sh
#
# After formatting, vet and the builds it runs three lanes at the same time: the Go tests of the command, those of all
# other packages, and the checks of the web application with the journey in a browser. At most two database servers for
# tests and that of the journey run at once. Each lane writes to its own log, which is printed in one piece when the lane
# ends.
#
# After the first failure, or when it is interrupted, the script starts nothing more, waits for what is running and
# exits with an error, so that no server or browser is left behind.
#
# With little free memory, or with CHECK_SEQUENTIAL=1, the lanes run one after the other.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/env.sh
. "${root}/scripts/env.sh"
cd "${root}"

mkdir -p "${root}/.cache/check"
# The code of a lane that has ended early because of a failure elsewhere.
not_finished=75
work="$(mktemp -d "${root}/.cache/check/run-XXXXXX")"
stage="start"
declare -A lane_pid=()
trap 'finish $?' EXIT
trap 'interrupt 130' INT
trap 'interrupt 143' TERM

finish() {
  set +e
  # Whatever ended the script, no lane is left behind.
  if [ "${#lane_pid[@]}" -gt 0 ]; then
    touch "${work}/stop"
    wait_for_lanes
  fi
  rm -rf "${work}"
  if [ "$1" -ne 0 ]; then printf '\nFAILED: %s (exit code %s)\n' "${stage}" "$1" >&2; fi
}

# stage <name> <command...> runs one check. It ends the script, or the lane it is in, if the check fails.
stage() {
  if [ -e "${work}/stop" ]; then
    printf '\n=== %s: not run ===\n' "$1"
    exit "${not_finished}"
  fi
  stage="$1"
  shift
  printf '\n=== %s ===\n' "${stage}"
  local begin="${SECONDS}"
  "$@"
  printf -- '--- %s s\n' "$((SECONDS - begin))"
}

# --- Checks ------------------------------------------------------------------------------------------------

check_formatting() {
  local unformatted
  unformatted="$(gofmt -l cmd docs internal pkg web/*.go)"
  if [ -n "${unformatted}" ]; then
    printf 'Run gofmt -w on:\n%s\n' "${unformatted}" >&2
    return 1
  fi
}

in_web() { (cd web && pnpm "$@"); }

check_api_types() {
  in_web run gen:api:check || { echo "Run \`pnpm gen:api\` in web/." >&2; return 1; }
}

build_web() {
  in_web run build
  # Without this file TestEmbeddedWebApp would check a binary without the web application.
  test -s web/dist/index.html
}

test_other_packages() {
  local packages
  packages="$(go list ./... | grep -v '/cmd/quittance$')"
  # shellcheck disable=SC2086 # One argument for each package.
  go test -p 1 -timeout 25m ${packages}
}

# Tests of the command that exist without the dev tag too and can only fail with it if the files behind the tag are
# wrong: they use the list of commands or the check of the database role. TestDevTagChangesOnlyWhatTheGateTests in
# internal guards this list.
tests_changed_by_dev_tag="TestReadinessFollowsTheDatabase TestRunCommandLine TestServerStartFailures"

# All other tests would run the same code again, so only what the tag adds or changes is run. The lists of tests come
# from the binaries, so a new test behind the tag is included by itself.
test_dev_tag() {
  local plain dev added name pattern
  plain="$(go test -list . ./cmd/quittance | grep -E '^(Test|Example|Fuzz)' | sort)"
  dev="$(go test -tags dev -list . ./cmd/quittance | grep -E '^(Test|Example|Fuzz)' | sort)"
  added="$(comm -13 <(echo "${plain}") <(echo "${dev}"))"
  if [ -z "${added}" ]; then
    echo "The dev tag adds no test." >&2
    return 1
  fi
  for name in ${tests_changed_by_dev_tag}; do
    if ! grep -qx "${name}" <<< "${dev}"; then
      echo "There is no ${name}. Has it been renamed?" >&2
      return 1
    fi
  done
  # shellcheck disable=SC2086 # One word for each test.
  pattern="$(printf '%s\n' ${added} ${tests_changed_by_dev_tag} | paste -s -d '|')"
  echo "With the tag: ${pattern//|/, }"
  go test -timeout 25m -tags dev ./cmd/quittance -run "^(${pattern})\$"
}

test_gallery() {
  # Does nothing if this version of the browser is there already.
  in_web exec playwright install --only-shell chromium
  in_web run test:gallery
}

# --- Lanes -------------------------------------------------------------------------------------------------

lane_command() {
  # They take longer than the 10 minutes that Go allows a package by default.
  stage "Go: tests of the command, with the new web build" go test -timeout 25m ./cmd/quittance
  stage "Go: tests of the command with the dev tag" test_dev_tag
}

lane_packages() {
  stage "Go: tests of the other packages" test_other_packages
}

lane_web() {
  stage "Web: typecheck" in_web run typecheck
  stage "Web: lint" in_web run lint
  # One of them makes the production build and looks into it. It writes no files, so it does not disturb the compiler in
  # the other lanes. More workers make it no faster and take memory from the other lanes.
  stage "Web: unit tests" in_web run test --maxWorkers=5
  # Its build goes to .cache/gallery, which no other lane reads.
  stage "Web: component gallery in a browser" test_gallery
  # The web application has been built, and another build would disturb the compiler in the other lanes.
  QUITTANCE_E2E_WEB_BUILT=1 stage "End to end: the journey in a browser" bash scripts/e2e.sh
}

lanes=(command packages web)
failed=""
interrupted=0

start_lane() {
  local lane="$1"
  printf 'Started: %s\n' "${lane}"
  # An interrupt that comes before the process id is known must find the lane too.
  lane_pid[${lane}]="starting"
  # Job control gives the lane a process group of its own, so an interrupt reaches this script only.
  set -m
  (
    trap - INT TERM
    trap 'code=$?; echo "${stage}" > "${work}/${lane}.stage"; echo "${code}" > "${work}/${lane}.code"' EXIT
    "lane_${lane}"
  ) > "${work}/${lane}.log" 2>&1 < /dev/null &
  lane_pid[${lane}]=$!
  set +m
}

# Prints a lane that has ended and remembers the first failure.
end_lane() {
  local code result
  wait "${lane_pid[$1]}" 2>/dev/null || true
  unset "lane_pid[$1]"
  # A lane that was killed leaves no code.
  code="$(cat "${work}/$1.code" 2>/dev/null || echo 1)"
  case "${code}" in
  0) result="passed" ;;
  "${not_finished}") result="not finished" ;;
  *) result="FAILED" ;;
  esac
  printf '\n################ Lane %s: %s ################\n' "$1" "${result}"
  cat "${work}/$1.log"
  if [ "${code}" != 0 ] && [ -z "${failed}" ]; then
    failed="$(cat "${work}/$1.stage" 2>/dev/null || echo "lane $1")"
    touch "${work}/stop"
    if [ "${#lane_pid[@]}" -gt 0 ]; then
      printf '\nFAILED: %s. Waiting for the stages that are running: %s\n' "${failed}" "${!lane_pid[*]}" >&2
    fi
  fi
}

wait_for_lanes() {
  local name
  while [ "${#lane_pid[@]}" -gt 0 ]; do
    for name in "${!lane_pid[@]}"; do
      if [ -s "${work}/${name}.code" ] || ! kill -0 "${lane_pid[${name}]}" 2>/dev/null; then end_lane "${name}"; fi
    done
    # An interrupt can end this program too, which must not end the script before the lanes.
    sleep 0.3 || true
  done
}

interrupt() {
  if [ "${interrupted}" -eq 0 ] && [ "${#lane_pid[@]}" -gt 0 ]; then
    interrupted="$1"
    failed="interrupted"
    touch "${work}/stop"
    printf '\nInterrupted. Waiting for the stages that are running, at most a few minutes: %s\n' "${!lane_pid[*]}" >&2
    return 0 # Without the number it would be the status of the program that the interrupt has ended.
  fi
  if [ "${interrupted}" -eq 0 ]; then stage="interrupted"; exit "$1"; fi
}

# Git Bash reports as MemFree what Linux calls MemAvailable.
free_memory_mib() {
  awk '$1 == "MemAvailable:" { a = $2 } $1 == "MemFree:" { f = $2 } END { print int((a ? a : f) / 1024) }' /proc/meminfo 2>/dev/null || echo 0
}
needed_memory_mib=3072

# --- The gate ----------------------------------------------------------------------------------------------

stage "Go: formatting" check_formatting
stage "Web: install dependencies" in_web install --frozen-lockfile
stage "Web: API types match docs/api/openapi.yaml" check_api_types
# Before anything is compiled, because the Go binary embeds it.
stage "Web: build" build_web
stage "Go: vet" go vet ./...
stage "Go: vet with the dev tag" go vet -tags dev ./...
stage "Go: build" go build ./...
stage "Go: build with the dev tag" go build -tags dev ./...

free="$(free_memory_mib)"
if [ "${CHECK_SEQUENTIAL:-0}" = 1 ] || [ "${free}" -lt "${needed_memory_mib}" ]; then
  printf '\nThe lanes run one after the other (%s MiB of memory are free).\n' "${free}"
  for name in "${lanes[@]}"; do
    if [ -e "${work}/stop" ]; then break; fi
    start_lane "${name}"
    wait_for_lanes
  done
else
  printf '\nThe lanes run at the same time (%s MiB of memory are free).\n' "${free}"
  for name in "${lanes[@]}"; do start_lane "${name}"; done
  wait_for_lanes
fi

if [ -n "${failed}" ]; then
  stage="${failed}"
  exit "$((interrupted > 0 ? interrupted : 1))"
fi
printf '\nAll checks passed in %s s.\n' "${SECONDS}"
