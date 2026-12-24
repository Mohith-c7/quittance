package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

// The container workflow proves with scripts/stack-journey.sh that an installation can be set up, keeps its data and
// lets a lost password be reset. This runs the script against the real server without containers: a mistake in it
// shows here, and not only in CI, and it must also notice when something is wrong.
func TestStackJourney(t *testing.T) {
	db := testutil.NewDB(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(t.TempDir(), "state")
	serverLog := filepath.Join(t.TempDir(), "server.log")
	// The two commands with which the script reaches into the stack.
	path := testutil.FakeProgram(t, "docker", `case "$*" in
"compose logs --no-color --no-log-prefix server") cat "${SERVER_LOG}" ;;
"compose exec -T server /quittance reset-password "*) `+asCommandVar+`=1 exec "${SELF}" reset-password "$7" ;;
*) echo "unexpected: docker $*" >&2; exit 99 ;;
esac
`)
	run := func(s *runningServer, databaseURL string, args ...string) (stdout, stderr string, err error) {
		t.Helper()
		if err := os.WriteFile(serverLog, []byte(s.logs.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), testutil.BashPath(t), append([]string{"../../scripts/stack-journey.sh"}, args...)...)
		cmd.Env = append(os.Environ(), path, "BASE_URL="+s.url, "STATE_DIR="+filepath.ToSlash(state),
			"SERVER_LOG="+filepath.ToSlash(serverLog), "SELF="+filepath.ToSlash(self),
			"GITHUB_ACTIONS=", config.DatabaseURLVar+"="+databaseURL, config.EnvVar+"=")
		var out, errs strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errs
		err = cmd.Run()
		return strings.TrimSpace(out.String()), errs.String(), err
	}
	succeeds := func(s *runningServer, want string, args ...string) {
		t.Helper()
		if out, errs, err := run(s, db.RuntimeURL, args...); err != nil || !strings.Contains(out, want) {
			t.Fatalf("%q: %v, output %q, want %q\n%s", args, err, out, want, errs)
		}
	}
	fails := func(s *runningServer, want string, args ...string) {
		t.Helper()
		if out, errs, err := run(s, db.RuntimeURL, args...); err == nil || !strings.Contains(errs, want) {
			t.Fatalf("%q: %v, output %q, want a failure with %q\n%s", args, err, out, want, errs)
		}
	}

	first := startServer(t, db.RuntimeURL)
	fails(first, "first-run has not been completed", "again")
	fails(first, "client-address <address>", "client-address")
	succeeds(first, "has been set up", "first-run")
	fails(first, "the installation is not new", "first-run")
	// Without a trusted proxy the header counts for nothing.
	succeeds(first, "127.0.0.1", "client-address", "203.0.113.7")
	if err := first.stop(); err != nil {
		t.Fatal(err)
	}

	second := startServerWith(t, map[string]string{
		config.DatabaseURLVar: db.RuntimeURL, config.TrustedProxiesVar: "127.0.0.1", config.MasterKeyVar: testutil.MasterKey('m'),
	})
	succeeds(second, "are still there", "again")
	succeeds(second, "203.0.113.7", "client-address", "203.0.113.7")
	succeeds(second, "has been reset", "reset-password")
	succeeds(second, "are still there", "again")

	// A volume that did not survive gives a server that works but knows nothing.
	empty := startServer(t, testutil.NewDB(t).RuntimeURL)
	fails(empty, "wants to be set up again", "again")
}
