package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

// runWith runs a subcommand as main does. The timeout only ends a server that should not have started.
func runWith(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out, errOut bytes.Buffer
	code = run(ctx, args, func(name string) string { return env[name] }, &out, &errOut)
	if ctx.Err() != nil {
		t.Errorf("%q did not end by itself", args)
	}
	return code, out.String(), errOut.String()
}

func TestServerStartFailures(t *testing.T) {
	db := testutil.NewDB(t)
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	wrongPassword, err := url.Parse(db.RuntimeURL)
	if err != nil {
		t.Fatal("invalid URL")
	}
	wrongPassword.User = url.UserPassword(wrongPassword.User.Username(), "canary-password")

	for _, tt := range []struct{ name, url, addr, want string }{
		{"address in use", db.RuntimeURL, busy.Addr().String(), "listen"},
		{"database refuses connections", "postgres://app:canary-password@127.0.0.1:1/quittance", "127.0.0.1:0", "reach database"},
		{"wrong password", wrongPassword.String(), "127.0.0.1:0", "reach database"},
		{"superuser", db.AdminURL, "127.0.0.1:0", "refusing to start"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runWith(t, map[string]string{
				config.DatabaseURLVar: tt.url, config.ListenAddrVar: tt.addr, config.MasterKeyVar: testutil.MasterKey('m'),
			}, "server")
			if code != exitFailure || !strings.Contains(stderr, tt.want) {
				t.Errorf("code %d, stderr %q; want code %d and %q", code, stderr, exitFailure, tt.want)
			}
			if out := stdout + stderr; strings.Contains(out, "canary") || strings.Contains(out, "postgres://") || strings.Contains(out, "server started") {
				t.Errorf("output = %s", out)
			}
		})
	}
}

// The documented upgrade path: the server may start first and becomes ready once `migrate` has run.
func TestServerBecomesReadyAfterMigrateWithoutRestart(t *testing.T) {
	db := testutil.NewEmptyDB(t)
	s := startServer(t, db.RuntimeURL)
	wantReadiness(t, s, 503, `{"status":"not_ready","checks":{"database":"ok","migrations":"failed","role":"not_checked"}}`)
	for range 2 { // The second run has nothing to do.
		if code, _, stderr := runWith(t, map[string]string{config.MigrateDatabaseURLVar: db.OwnerURL}, "migrate"); code != 0 {
			t.Fatalf("migrate: code %d, %s", code, stderr)
		}
	}
	wantReadiness(t, s, 200, `{"status":"ready","checks":{"database":"ok","migrations":"ok","role":"ok"}}`)
}

func TestConcurrentReadinessRequests(t *testing.T) {
	db := testutil.NewDB(t)
	s := startServer(t, db.RuntimeURL)
	var wg sync.WaitGroup
	for range 60 {
		wg.Go(func() {
			res, err := http.Get(s.url + "/readyz")
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			if body, _ := io.ReadAll(res.Body); res.StatusCode != 200 {
				t.Errorf("/readyz = %d %s", res.StatusCode, body)
			}
		})
	}
	wg.Wait()
}

func TestOversizedBodyIsRejectedByTheServer(t *testing.T) {
	db := testutil.NewDB(t)
	s := startServer(t, db.RuntimeURL)
	for size, want := range map[int]int{1 << 20: http.StatusMethodNotAllowed, 1<<20 + 1: http.StatusRequestEntityTooLarge} {
		req, err := http.NewRequest(http.MethodPost, s.url+"/api/v1/meta", bytes.NewReader(make([]byte, size)))
		if err != nil {
			t.Fatal(err)
		}
		// Wait for the answer before sending the body, or the refusal can be lost in a connection reset.
		req.Header.Set("Expect", "100-continue")
		client := &http.Client{Transport: &http.Transport{ExpectContinueTimeout: 10 * time.Second}}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		client.CloseIdleConnections()
		if res.StatusCode != want {
			t.Errorf("%d bytes: status = %d, want %d", size, res.StatusCode, want)
		}
	}
}

func TestProductionServerSendsHSTS(t *testing.T) {
	db := testutil.NewDB(t)
	s := startServer(t, db.RuntimeURL) // QUITTANCE_ENV is unset, which means production.
	res, err := http.Get(s.url + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := res.Header.Get("Strict-Transport-Security"); !strings.Contains(got, "max-age=") {
		t.Errorf("Strict-Transport-Security = %q", got)
	}
}

func TestProductionWarnsAboutUnprotectedDatabaseConnections(t *testing.T) {
	const warning = "the connection to the database can be unencrypted"
	const remote = "postgres://app:canary-password@db.invalid/quittance" // RFC 6761: never resolves.
	for _, tt := range []struct {
		command, variable, environment string
		want                           bool
	}{
		{"server", config.DatabaseURLVar, "", true},
		{"migrate", config.MigrateDatabaseURLVar, "production", true},
		{"server", config.DatabaseURLVar, "development", false},
	} {
		code, stdout, _ := runWith(t, map[string]string{
			tt.variable: remote, config.EnvVar: tt.environment, config.MasterKeyVar: testutil.MasterKey('m'),
		}, tt.command)
		if code != exitFailure || strings.Contains(stdout, warning) != tt.want || strings.Contains(stdout, "canary") {
			t.Errorf("%s in %q: code %d, output %q, want a warning = %v", tt.command, tt.environment, code, stdout, tt.want)
		}
	}
}
