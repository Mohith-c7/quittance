package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestLoadVantage(t *testing.T) {
	valid := func(change map[string]string) Getenv {
		all := map[string]string{
			VantageServerURLVar: "https://quittance.example.com/", VantageStateFileVar: "/var/lib/quittance/vantage.json",
			VantageEnrolmentTokenVar: "qtv_canary", DNSResolversVar: "192.0.2.53", VantageControlAddrVar: "control.example.com:443",
		}
		for name, value := range change {
			all[name] = value
		}
		return env(all)
	}
	cfg, err := LoadVantage(valid(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ServerURL.String() != "https://quittance.example.com" || cfg.StateFile != "/var/lib/quittance/vantage.json" || cfg.EnrolmentToken.Reveal() != "qtv_canary" ||
		cfg.Environment != Production || len(cfg.Checks.DNSResolvers) != 1 || cfg.Checks.VantageControlAddr != "control.example.com:443" {
		t.Errorf("configuration = %+v", cfg)
	}
	if printed := fmt.Sprintf("%v %+v %#v", cfg, cfg, cfg); strings.Contains(printed, "canary") {
		t.Errorf("printing the configuration shows the token: %s", printed)
	}
	for value, ok := range map[string]bool{
		"https://quittance.example.com:8443": true, "http://127.0.0.1:8080": true, "http://[::1]:8080": true,
		"": false, "quittance.example.com": false, "ftp://quittance.example.com": false, "https://": false,
		"https://quittance.example.com/api": false, "https://quittance.example.com?x=canary": false, "https://quittance.example.com#x": false,
		"https://user:canary@quittance.example.com": false, "https://canary\n.example.com": false,
	} {
		_, err := LoadVantage(valid(map[string]string{VantageServerURLVar: value}))
		if (err == nil) != ok {
			t.Errorf("%q: err = %v, want valid = %v", value, err, ok)
		}
		if err != nil && strings.Contains(err.Error(), "canary") {
			t.Errorf("the error shows the value: %v", err)
		}
	}
	// Every problem at once, and nothing but the token may be missing.
	_, err = LoadVantage(env(nil))
	for _, name := range []string{VantageServerURLVar, VantageStateFileVar, DNSResolversVar} {
		if err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("err = %v, want one about %s", err, name)
		}
	}
	if _, err := LoadVantage(valid(map[string]string{VantageEnrolmentTokenVar: ""})); err != nil {
		t.Errorf("without a token: %v", err)
	}
}
