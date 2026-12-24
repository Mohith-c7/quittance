//go:build dev

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/config"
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
			config.DatabaseURLVar: "postgres://app@127.0.0.1:1/other",
		}[name]
	}

	// The second start must open the database of the first with the stored password.
	for _, start := range []struct{ name, migrated string }{
		{"first start", `"msg":"applied migration"`},
		{"second start", `"applied":0`},
	} {
		// The first start on a machine downloads PostgreSQL.
		s := startCommand(t, 5*time.Minute, func(ctx context.Context, stdout io.Writer) error {
			return runDev(ctx, getenv, stdout, cacheDir, devDir)
		})
		wantReadiness(t, s, 200, `{"status":"ready","checks":{"database":"ok","migrations":"ok","role":"ok"}}`)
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
		if strings.Contains(logs, "postgres://") || strings.Contains(logs, "postgresql://") {
			t.Errorf("%s: logs contain a database URL:\n%s", start.name, logs)
		}
	}
}
