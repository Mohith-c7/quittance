package internal_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/testutil"
)

// The gate runs checks at the same time, so these tests run scripts/check.sh itself, with programs in the place of go,
// gofmt, pnpm and bash that only record that they ran. $FAILS names the call that fails.
func TestGate(t *testing.T) {
	const program = `call="${0##*/} $*"
echo "begin ${call}" >> "${CALLS}"
case "${call}" in
"go list ./...") printf 'example/%s\n' cmd/quittance internal internal/store ;;
"go test -list . ./cmd/quittance") printf 'Test%s\n' Same ReadinessFollowsTheDatabase RunCommandLine ServerStartFailures; echo "ok example" ;;
"go test -tags dev -list . ./cmd/quittance")
  printf 'Test%s\n' Same ReadinessFollowsTheDatabase RunCommandLine OnlyWithTheTag
  if [ "${RENAMED}" != yes ]; then echo TestServerStartFailures; fi ;;
"pnpm run build") mkdir -p dist; echo page > dist/index.html ;;
"go test -timeout 25m ./cmd/quittance" | "go test -p 1 "* | "pnpm run typecheck")
  sleep 1
  # However slow the machine is, these are still running when the script handles the interrupt. The script says so with
  # the file "stop". Without it they end after some minutes, and the test fails because the lanes went on.
  tries=0
  while [ "${INTERRUPT}" = yes ] && [ "${tries}" -lt 1200 ] && ! ls "${CALLS%/*}"/.cache/check/run-*/stop > /dev/null 2>&1; do
    sleep 0.1
    tries=$((tries + 1))
  done ;;
esac
code=0
if [ "${call}" = "${FAILS}" ]; then
  echo "output of the failure"
  code=3
fi
echo "end ${call}" >> "${CALLS}"
exit "${code}"
`
	const (
		commandTests = "go test -timeout 25m ./cmd/quittance"
		devTests     = "go test -timeout 25m -tags dev ./cmd/quittance -run ^(TestOnlyWithTheTag|TestReadinessFollowsTheDatabase|TestRunCommandLine|TestServerStartFailures)$"
		otherTests   = "go test -p 1 -timeout 25m example/internal example/internal/store"
		gallery      = "pnpm run test:gallery"
		journey      = "bash scripts/e2e.sh"
	)
	everything := []string{
		"gofmt -l cmd docs internal pkg web/embed.go", "pnpm install --frozen-lockfile", "pnpm run gen:api:check", "pnpm run build",
		"go vet ./...", "go vet -tags dev ./...", "go build ./...", "go build -tags dev ./...",
		commandTests, devTests, otherTests, "pnpm run typecheck", "pnpm run lint", "pnpm run test --maxWorkers=5",
		"pnpm exec playwright install --only-shell chromium", gallery, journey,
	}
	for _, tt := range []struct {
		name  string
		env   []string
		stage string   // The one that is reported as failed, or empty.
		not   []string // Calls that must not happen any more.
	}{
		{name: "everything passes"},
		{name: "everything passes in sequence", env: []string{"CHECK_SEQUENTIAL=1"}},
		{name: "vet", env: []string{"FAILS=go vet ./..."}, stage: "Go: vet", not: []string{commandTests, otherTests, journey}},
		{name: "command", env: []string{"FAILS=" + commandTests}, stage: "Go: tests of the command, with the new web build", not: []string{devTests}},
		{name: "renamed test", env: []string{"RENAMED=yes"}, stage: "Go: tests of the command with the dev tag", not: []string{devTests}},
		{name: "other packages", env: []string{"FAILS=" + otherTests}, stage: "Go: tests of the other packages"},
		{name: "gallery", env: []string{"FAILS=" + gallery}, stage: "Web: component gallery in a browser", not: []string{journey}},
		{name: "journey", env: []string{"FAILS=" + journey}, stage: "End to end: the journey in a browser"},
		{name: "first lane in sequence", env: []string{"CHECK_SEQUENTIAL=1", "FAILS=" + commandTests},
			stage: "Go: tests of the command, with the new web build", not: []string{otherTests, "pnpm run typecheck", journey}},
		{name: "interrupted", env: []string{"INTERRUPT=yes"}, stage: "interrupted", not: []string{devTests, "pnpm run lint", journey}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, bin := t.TempDir(), t.TempDir()
			for _, script := range []string{"check.sh", "env.sh"} {
				write(t, filepath.Join(root, "scripts", script), readFile(t, "../scripts/"+script), 0o755)
			}
			write(t, filepath.Join(root, "web", "embed.go"), "package web\n", 0o644)
			for _, name := range []string{"go", "gofmt", "pnpm", "bash"} {
				write(t, filepath.Join(bin, name), "#!/bin/sh\n"+program, 0o755)
			}
			calls := filepath.Join(root, "calls")
			write(t, calls, "", 0o644)

			// The interrupt comes while the first stage of each lane is running. It goes to every program in the group of
			// the script, as from the keyboard or the timeout command.
			const run = `if [ "${INTERRUPT:-}" != yes ]; then exec "${REAL_BASH}" scripts/check.sh; fi
set -m
"${REAL_BASH}" scripts/check.sh &
until grep -q "begin go test" "${CALLS}"; do sleep 0.1; done
kill -TERM -- -$!
code=0
wait $! || code=$?
exit "${code}"
`
			bash := testutil.BashPath(t)
			cmd := exec.CommandContext(t.Context(), bash, "-c", run)
			cmd.Dir = root
			cmd.Env = append(envWithout("CHECK_", "FAILS=", "PATH=", "Path="),
				"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "CALLS="+filepath.ToSlash(calls), "REAL_BASH="+filepath.ToSlash(bash))
			cmd.Env = append(cmd.Env, tt.env...)
			b, err := cmd.CombinedOutput()
			out := string(b)

			made := readFile(t, calls)
			ran := func(call string) bool { return strings.Contains(made, "\nbegin "+call+"\n") }
			made = "\n" + made
			if (err == nil) != (tt.stage == "") {
				t.Errorf("err = %v", err)
			}
			if tt.stage == "" {
				for _, call := range everything {
					if n := strings.Count(made, "\nbegin "+call+"\n"); n != 1 {
						t.Errorf("%q ran %d times, want once", call, n)
					}
				}
				if !strings.Contains(out, "All checks passed") {
					t.Error("the script does not say that all checks passed")
				}
			} else if !strings.Contains(out, "\nFAILED: "+tt.stage+" (exit code ") || strings.Contains(out, "All checks passed") {
				t.Errorf("the script does not report %q as failed", tt.stage)
			}
			if strings.HasPrefix(strings.Join(tt.env, " "), "FAILS=") && !strings.Contains(out, "output of the failure") {
				t.Error("the output of the failed check is missing")
			}
			for _, call := range tt.not {
				if ran(call) {
					t.Errorf("%q ran after the failure", call)
				}
			}
			// Whatever began has also ended before the script did.
			if begun, ended := strings.Count(made, "\nbegin "), strings.Count(made, "\nend "); begun != ended {
				t.Errorf("%d calls began and %d ended", begun, ended)
			}
			if left, _ := filepath.Glob(filepath.Join(root, ".cache", "check", "*")); len(left) != 0 {
				t.Errorf("left behind: %q", left)
			}
			if t.Failed() {
				t.Logf("calls:\n%s\noutput:\n%s", made, out)
			}
		})
	}
}

func write(t *testing.T, name, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}
