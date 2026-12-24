//go:build dev

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/testutil/localpg"
)

func TestDevStartsMigratesServesAndKeepsItsData(t *testing.T) {
	cacheDir, err := localpg.Dir()
	if err != nil {
		t.Fatal(err)
	}
	// Not the developer's own database, and on the drive of the cache.
	if err := os.MkdirAll(filepath.Join(cacheDir, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	devDir, err := os.MkdirTemp(filepath.Join(cacheDir, "work"), "dev-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(devDir); err != nil {
			t.Error(err)
		}
	})
	getenv := func(name string) string {
		return map[string]string{
			config.ListenAddrVar: "127.0.0.1:0",
			// The development server must use its own database whatever the environment says.
			config.DatabaseURLVar:  "postgres://app@127.0.0.1:1/other",
			config.DNSResolversVar: noResolver.DNSResolvers[0].String(),
		}[name]
	}

	// The second start must open the database of the first with the stored password, and its ledger with the stored key.
	masterKey := ""
	var builtIn []string
	for _, start := range []struct{ name, migrated string }{
		{"first start", `"msg":"applied migration"`},
		{"second start", `"applied":0`},
	} {
		// The first start on a machine downloads PostgreSQL.
		s := startCommand(t, 5*time.Minute, func(ctx context.Context, stdout io.Writer) error {
			return runDev(ctx, getenv, stdout, cacheDir, devDir)
		})
		wantReadiness(t, s, 200, `{"status":"ready","checks":{"database":"ok","migrations":"ok","role":"ok"}}`)
		b, err := os.ReadFile(filepath.Join(devDir, "master-key"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := secrets.ParseMasterKey(string(b)); err != nil {
			t.Error(err)
		}
		if masterKey == "" {
			masterKey = strings.TrimSpace(string(b))
			setUpDevelopmentServer(t, s)
		} else if strings.TrimSpace(string(b)) != masterKey {
			t.Error("the second start has made another master key")
		}
		builtIn = append(builtIn, wantBuiltInVantage(t, s))
		if status, body := get(t, s.url+"/"); status != 200 && !strings.Contains(body, "web_app_not_built") {
			t.Errorf("%s: / = %d %s", start.name, status, body)
		}
		if err := s.stop(); err != nil {
			t.Errorf("%s: stop: %v", start.name, err)
		}
		logs := s.logs.String()
		if !strings.Contains(logs, start.migrated) {
			t.Errorf("%s: logs lack %s:\n%s", start.name, start.migrated, logs)
		}
		// The database must outlive the server that uses it.
		server, database := strings.Index(logs, `"msg":"server stopped"`), strings.Index(logs, `"msg":"embedded PostgreSQL stopped"`)
		if server < 0 || database < server {
			t.Errorf("%s: wrong shutdown order:\n%s", start.name, logs)
		}
		if strings.Contains(logs, masterKey) {
			t.Errorf("%s: logs contain the master key", start.name)
		}
		if strings.Contains(logs, "postgres://") || strings.Contains(logs, "postgresql://") {
			t.Errorf("%s: logs contain a database URL:\n%s", start.name, logs)
		}
	}
	if len(builtIn) != 2 || builtIn[0] != builtIn[1] {
		t.Errorf("the vantage point inside the server is not the same after a restart: %q", builtIn)
	}
}

// wantBuiltInVantage waits until the vantage point inside the server reports, and returns its id.
func wantBuiltInVantage(t *testing.T, s *runningServer) string {
	t.Helper()
	a := &app{t: t, doc: loadContract(t), url: s.url, logs: s.logs}
	admin := a.signIn(adminEmail, adminPassword)
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		r := admin.do("GET", "/api/v1/vantages", nil).want(200, "")
		if v := byName(r)["core"]; v != nil && v["state"] == "reporting" && v["class"] == "built_in" && r.at("quorum.available") == 1.0 {
			return v["id"].(string)
		}
	}
	t.Fatalf("the vantage point inside the server does not report:\n%s", s.logs)
	return ""
}

// setUpDevelopmentServer creates the first organisation, with its ledger, with the token from the log.
func setUpDevelopmentServer(t *testing.T, s *runningServer) {
	t.Helper()
	body := setupBody()
	for line := range strings.Lines(s.logs.String()) {
		var rec struct {
			Token string `json:"setup_token"`
		}
		if json.Unmarshal([]byte(line), &rec) == nil && rec.Token != "" {
			body["setupToken"] = rec.Token
		}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(s.url+"/api/v1/setup", "application/json", strings.NewReader(string(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Errorf("setup = %d", res.StatusCode)
	}
}
