package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

// asCommandVar makes the test binary behave as the quittance command, for scripts that run it.
const asCommandVar = "QUITTANCE_TEST_AS_COMMAND"

func TestMain(m *testing.M) {
	if name := os.Getenv(processVar); name != "" {
		if err := runTestProcess(name); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(exitFailure)
		}
		os.Exit(0)
	}
	if os.Getenv(asCommandVar) != "" {
		main()
	}
	testutil.Main(m)
}

// syncBuffer is a log destination that can be read while the server writes to it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type runningServer struct {
	url  string
	logs *syncBuffer
	stop func() error
}

// noResolver is where nothing answers, for servers whose vantage point has nothing to look up.
var noResolver = config.Checks{DNSResolvers: []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:9")}}

// withResolver returns the environment, with noResolver if it does not name a resolver itself.
func withResolver(env map[string]string) config.Getenv {
	return func(name string) string {
		if v, ok := env[name]; ok || name != config.DNSResolversVar {
			return v
		}
		return noResolver.DNSResolvers[0].String()
	}
}

// startServer runs the real `server` command on a random port.
func startServer(t *testing.T, databaseURL string) *runningServer {
	t.Helper()
	return startServerWith(t, map[string]string{config.DatabaseURLVar: databaseURL, config.MasterKeyVar: testutil.MasterKey('m')})
}

func startServerWith(t *testing.T, env map[string]string) *runningServer {
	t.Helper()
	getenv := func(name string) string {
		if name == config.ListenAddrVar {
			return "127.0.0.1:0"
		}
		return withResolver(env)(name)
	}
	return startCommand(t, 30*time.Second, func(ctx context.Context, stdout io.Writer) error {
		return serverCommand(ctx, getenv, stdout)
	})
}

// startCommand runs a command that serves HTTP and waits until its log says that it does.
func startCommand(t *testing.T, timeout time.Duration, run func(context.Context, io.Writer) error) *runningServer {
	t.Helper()
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, logs) }()
	stop := sync.OnceValue(func() error { cancel(); return <-done })
	t.Cleanup(func() { _ = stop() })

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			done <- err
			t.Fatalf("server exited during start: %v\n%s", err, logs)
		case <-time.After(10 * time.Millisecond):
		}
		for line := range strings.Lines(logs.String()) {
			var rec struct{ Msg, Addr string }
			if json.Unmarshal([]byte(line), &rec) == nil && rec.Msg == "server started" {
				return &runningServer{url: "http://" + rec.Addr, logs: logs, stop: stop}
			}
		}
	}
	t.Fatalf("server did not start:\n%s", logs)
	return nil
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

func TestServerRefusesPrivilegedRoles(t *testing.T) {
	db := testutil.NewDB(t)
	for name, url := range map[string]string{"superuser": db.AdminURL, "owner of the tables": db.OwnerURL} {
		t.Run(name, func(t *testing.T) {
			// If the server started after all, the timeout would stop it and the error would be nil.
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cfg := config.Server{ListenAddr: "127.0.0.1:0", DatabaseURL: config.Secret(url)}
			err := runServer(ctx, cfg, slog.New(slog.DiscardHandler), false)
			var privileged *store.PrivilegedRoleError
			if !errors.As(err, &privileged) || !strings.Contains(err.Error(), "refusing to start") {
				t.Errorf("err = %v, want a refusal", err)
			}
		})
	}
}

func TestServerRunsAndShutsDown(t *testing.T) {
	db := testutil.NewDB(t)
	s := startServer(t, db.RuntimeURL)
	for _, path := range []string{"/healthz", "/readyz", "/api/v1/meta"} {
		if status, body := get(t, s.url+path); status != 200 {
			t.Errorf("%s = %d %s", path, status, body)
		}
	}
	if err := s.stop(); err != nil {
		t.Errorf("shutdown: %v", err)
	}
	if _, err := net.DialTimeout("tcp", strings.TrimPrefix(s.url, "http://"), time.Second); err == nil {
		t.Error("the port is still open after shutdown")
	}
	if strings.Contains(s.logs.String(), "postgres://") || strings.Contains(s.logs.String(), "postgresql://") {
		t.Errorf("logs contain the database URL:\n%s", s.logs)
	}
}

func TestReadinessFollowsTheDatabase(t *testing.T) {
	db := testutil.NewDB(t)
	s := startServer(t, db.RuntimeURL)

	db.Exec(t, `create table keep as table schema_migrations; delete from schema_migrations`)
	wantReadiness(t, s, 503, `{"status":"not_ready","checks":{"database":"ok","migrations":"failed","role":"not_checked"}}`)
	db.Exec(t, `insert into schema_migrations table keep; drop table keep`)
	wantReadiness(t, s, 200, `{"status":"ready","checks":{"database":"ok","migrations":"ok","role":"ok"}}`)

	// A role that becomes privileged while the server runs.
	db.ExecAdmin(t, `create table stray (); alter table stray owner to `+roleOf(t, db))
	wantReadiness(t, s, 503, `{"status":"not_ready","checks":{"database":"ok","migrations":"ok","role":"failed"}}`)
	db.ExecAdmin(t, `drop table stray`)

	db.ExecAdmin(t, `revoke connect on database `+databaseOf(t, db)+` from quittance_runtime`)
	db.ExecAdmin(t, `select pg_terminate_backend(pid) from pg_stat_activity where datname = current_database() and pid <> pg_backend_pid()`)
	wantReadiness(t, s, 503, `{"status":"not_ready","checks":{"database":"failed","migrations":"not_checked","role":"not_checked"}}`)
	if status, _ := get(t, s.url+"/healthz"); status != 200 {
		t.Errorf("/healthz = %d while the database is unreachable", status)
	}
}

func wantReadiness(t *testing.T, s *runningServer, status int, body string) {
	t.Helper()
	gotStatus, gotBody := get(t, s.url+"/readyz")
	if gotStatus != status || strings.TrimSpace(gotBody) != body {
		t.Errorf("/readyz = %d %s, want %d %s", gotStatus, gotBody, status, body)
	}
}

func queryString(t *testing.T, db *testutil.DB, sql string) string {
	t.Helper()
	var s string
	if err := db.Pool.QueryRow(context.Background(), sql).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func roleOf(t *testing.T, db *testutil.DB) string {
	return queryString(t, db, `select current_user::text`)
}

func databaseOf(t *testing.T, db *testutil.DB) string {
	return queryString(t, db, `select current_database()::text`)
}

func TestShutdownWaitsForRequestsInProgress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, ln, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(entered)
			<-release
			_, _ = io.WriteString(w, "finished")
		}), slog.New(slog.DiscardHandler))
	}()
	type result struct {
		body string
		err  error
	}
	response := make(chan result, 1)
	go func() {
		res, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			response <- result{err: err}
			return
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		response <- result{string(b), err}
	}()
	<-entered
	cancel()
	select {
	case err := <-done:
		t.Fatalf("server stopped during a request: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if r := <-response; r.err != nil || r.body != "finished" {
		t.Errorf("response = %+v", r)
	}
	if err := <-done; err != nil {
		t.Errorf("serve: %v", err)
	}
}

func TestRunCommandLine(t *testing.T) {
	const goldenPack, goldenKey = "../../pkg/verifier/testdata/golden-pack.json", "../../pkg/verifier/testdata/golden-key.txt"
	none := func(string) string { return "" }
	tests := []struct {
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{[]string{"version"}, 0, "quittance ", ""},
		{[]string{"help"}, 0, "Usage:", ""},
		{nil, exitUsage, "", "Usage:"},
		{[]string{"nope"}, exitUsage, "", "Usage:"},
		{[]string{"version", "extra"}, exitUsage, "", "Usage:"},
		{[]string{"server"}, exitFailure, "", config.DatabaseURLVar + " is required"},
		{[]string{"server"}, exitFailure, "", config.MasterKeyVar + " or " + config.MasterKeyFileVar + " is required"},
		{[]string{"server"}, exitFailure, "", config.DNSResolversVar + " is required"},
		{[]string{"vantage"}, exitFailure, "", config.VantageServerURLVar + " is required"},
		{[]string{"vantage"}, exitFailure, "", config.VantageStateFileVar + " is required"},
		{[]string{"vantage"}, exitFailure, "", config.DNSResolversVar + " is required"},
		{[]string{"key"}, exitUsage, "", "key <organisation>"},
		{[]string{"key", "first"}, exitFailure, "", config.DatabaseURLVar + " is required"},
		{[]string{"verify"}, exitUsage, "", "Usage: quittance verify"},
		{[]string{"verify", goldenPack, "--trusted-key", goldenKey}, 0, "VERIFIED\n", ""},
		{[]string{"verify", goldenPack, "--trusted-key", strings.Repeat("0", 64)}, exitFailure, "VERIFICATION FAILED", ""},
		{[]string{"verify", goldenPack}, 3, "SELF-CONSISTENT ONLY", ""},
		{[]string{"migrate"}, exitFailure, "", config.MigrateDatabaseURLVar + " is required"},
	}
	for _, tt := range tests {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), tt.args, none, &stdout, &stderr)
		if code != tt.code || !strings.Contains(stdout.String(), tt.stdout) || !strings.Contains(stderr.String(), tt.stderr) {
			t.Errorf("%q: code %d, stdout %q, stderr %q", tt.args, code, &stdout, &stderr)
		}
	}
}

func TestMigrateCommand(t *testing.T) {
	db := testutil.NewEmptyDB(t)
	getenv := func(name string) string {
		return map[string]string{config.MigrateDatabaseURLVar: db.OwnerURL}[name]
	}
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"migrate"}, getenv, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d: %s", code, &stderr)
	}
	s := startServer(t, db.RuntimeURL)
	wantReadiness(t, s, 200, `{"status":"ready","checks":{"database":"ok","migrations":"ok","role":"ok"}}`)
}
