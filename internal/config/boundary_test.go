package config

import (
	"strings"
	"testing"
)

func TestListenAddrBoundaries(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:0": true, ":65535": true, "[::1]:8080": true, "localhost:1": true,
		"127.0.0.1:": false, ":": false, ":65536": false, ":+80": false, ":0x50": false, ":8 0": false, " ": false, "8080": false,
	} {
		_, err := LoadListenAddr(env(map[string]string{ListenAddrVar: addr}))
		if (err == nil) != ok {
			t.Errorf("%q: err = %v, want valid = %v", addr, err, ok)
		}
	}
}

// A misspelt environment must be an error: silently falling back could disable HSTS or relax checks.
func TestEnvironmentIsMatchedExactly(t *testing.T) {
	for _, v := range []string{"Production", "PRODUCTION", " production", "prod", "dev", "Development", "production\n"} {
		if _, err := LoadCommon(env(map[string]string{EnvVar: v})); err == nil {
			t.Errorf("%q was accepted", v)
		}
	}
}

func TestDatabaseURLBoundaries(t *testing.T) {
	for value, ok := range map[string]bool{
		"postgresql://app@db/quittance":                       true,
		"postgres://app:p%40ss%2Fw%3A@db/quittance":           true,
		"postgres://app@[::1]:5432/quittance?sslmode=disable": true,
		"postgres://app@db/":                                  false,
		"postgres://app@db//":                                 false,
		"postgres://:s3cr3t@db/quittance":                     false,
		"//app:s3cr3t@db/quittance":                           false,
		" postgres://app:s3cr3t@db/quittance":                 false,
		"postgres://app:s3cr3t@db/quittance\n":                false,
	} {
		_, err := LoadMigrate(env(map[string]string{MigrateDatabaseURLVar: value}))
		if (err == nil) != ok {
			t.Errorf("%q: err = %v, want valid = %v", value, err, ok)
		}
		if err != nil && strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("error leaks the password: %v", err)
		}
	}
}
