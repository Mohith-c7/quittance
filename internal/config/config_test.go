package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"
)

const validURL = "postgres://app:s3cr3t-pw@db.internal:5432/quittance"

func env(kv map[string]string) Getenv { return func(k string) string { return kv[k] } }

func TestLoadServerDefaults(t *testing.T) {
	got, err := LoadServer(env(map[string]string{DatabaseURLVar: validURL}))
	if err != nil {
		t.Fatal(err)
	}
	want := Server{
		Common:      Common{Environment: Production, LogLevel: slog.LevelInfo},
		ListenAddr:  "127.0.0.1:8080",
		DatabaseURL: validURL,
		Access:      Access{SessionIdleTimeout: 30 * time.Minute, SessionAbsoluteTimeout: 12 * time.Hour},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLoadServerExplicit(t *testing.T) {
	got, err := LoadServer(env(map[string]string{
		DatabaseURLVar: validURL, EnvVar: "development", ListenAddrVar: ":9000", LogLevelVar: "DEBUG",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Environment != Development || got.ListenAddr != ":9000" || got.LogLevel != slog.LevelDebug {
		t.Errorf("got %+v", got)
	}
}

func TestLoadServerReportsEveryProblem(t *testing.T) {
	_, err := LoadServer(env(map[string]string{EnvVar: "staging", ListenAddrVar: "nonsense", LogLevelVar: "loud"}))
	if err == nil {
		t.Fatal("want an error")
	}
	for _, name := range []string{EnvVar, ListenAddrVar, LogLevelVar, DatabaseURLVar} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not mention %s: %v", name, err)
		}
	}
}

func TestLoadListenAddrRejects(t *testing.T) {
	for _, addr := range []string{"localhost", "127.0.0.1:http", ":65536", ":-1", "::1:80"} {
		if _, err := LoadListenAddr(env(map[string]string{ListenAddrVar: addr})); err == nil {
			t.Errorf("%q was accepted", addr)
		}
	}
}

func TestDatabaseURLErrorsDoNotLeakTheValue(t *testing.T) {
	tests := map[string]string{
		"wrong scheme":   "mysql://app:s3cr3t-pw@db/quittance",
		"no role":        "postgres://db/quittance?password=s3cr3t-pw",
		"no database":    "postgres://app:s3cr3t-pw@db",
		"bad port":       "postgres://app:s3cr3t-pw@db:port/quittance",
		"bad escape":     "postgres://app:s3cr3t-pw%zz@db/quittance",
		"keyword format": "host=db user=app password=s3cr3t-pw dbname=quittance",
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := LoadMigrate(env(map[string]string{MigrateDatabaseURLVar: value}))
			if err == nil {
				t.Fatal("want an error")
			}
			if !strings.Contains(err.Error(), MigrateDatabaseURLVar) {
				t.Errorf("error does not name the variable: %v", err)
			}
			if strings.Contains(err.Error(), "s3cr3t") {
				t.Errorf("error leaks the password: %v", err)
			}
		})
	}
}

func TestLoadAccess(t *testing.T) {
	got, err := LoadAccess(env(map[string]string{
		SessionIdleTimeoutVar: "5m", SessionAbsoluteTimeoutVar: "1h",
		TrustedProxiesVar: "10.1.2.3/8, 192.0.2.7,2001:db8::/32", SetupTokenVar: strings.Repeat("s3cr3t-", 6),
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Access{
		SessionIdleTimeout: 5 * time.Minute, SessionAbsoluteTimeout: time.Hour,
		TrustedProxies: []netip.Prefix{
			netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.0.2.7/32"), netip.MustParsePrefix("2001:db8::/32"),
		},
		SetupToken: Secret(strings.Repeat("s3cr3t-", 6)),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLoadAccessRejects(t *testing.T) {
	for _, tt := range []struct{ name, value, mention string }{
		{SessionIdleTimeoutVar, "30", SessionIdleTimeoutVar},
		{SessionIdleTimeoutVar, "59s", SessionIdleTimeoutVar},
		{SessionIdleTimeoutVar, "-1h", SessionIdleTimeoutVar},
		{SessionIdleTimeoutVar, "13h", SessionAbsoluteTimeoutVar}, // Longer than the default absolute timeout.
		{SessionAbsoluteTimeoutVar, "0", SessionAbsoluteTimeoutVar},
		{SessionAbsoluteTimeoutVar, "721h", SessionAbsoluteTimeoutVar},
		{TrustedProxiesVar, "0.0.0.0/0", TrustedProxiesVar},
		{TrustedProxiesVar, "10.0.0.0/8,::/0", TrustedProxiesVar},
		{TrustedProxiesVar, "::ffff:10.0.0.0/104", TrustedProxiesVar},
		{TrustedProxiesVar, "10.0.0.0/8,", TrustedProxiesVar},
		{TrustedProxiesVar, "proxy.internal", TrustedProxiesVar},
		{SetupTokenVar, "s3cr3t-too-short", SetupTokenVar},
	} {
		_, err := LoadAccess(env(map[string]string{tt.name: tt.value}))
		if err == nil || !strings.Contains(err.Error(), tt.mention) {
			t.Errorf("%s=%q: err = %v", tt.name, tt.value, err)
		}
		if err != nil && strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("error leaks the setup token: %v", err)
		}
	}
}

func TestMigrateDoesNotFallBackToTheRuntimeURL(t *testing.T) {
	_, err := LoadMigrate(env(map[string]string{DatabaseURLVar: validURL}))
	if err == nil || !strings.Contains(err.Error(), MigrateDatabaseURLVar+" is required") {
		t.Errorf("err = %v", err)
	}
}

func TestSecretIsRedactedEverywhere(t *testing.T) {
	cfg := Server{DatabaseURL: validURL}
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("x", "url", cfg.DatabaseURL, "cfg", cfg)
	slog.New(slog.NewTextHandler(&logged, nil)).Info("x", "url", cfg.DatabaseURL, "cfg", cfg)
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	outputs := []string{
		logged.String(), string(encoded),
		fmt.Sprint(cfg), fmt.Sprintf("%v %+v %#v %s %q", cfg, cfg, cfg, cfg.DatabaseURL, cfg.DatabaseURL),
		fmt.Sprintf("%x", cfg.DatabaseURL),
	}
	for _, out := range outputs {
		if strings.Contains(out, "s3cr3t") || strings.Contains(out, fmt.Sprintf("%x", "s3cr3t")) {
			t.Errorf("secret leaked: %s", out)
		}
	}
	if cfg.DatabaseURL.Reveal() != validURL {
		t.Error("Reveal does not return the value")
	}
}
