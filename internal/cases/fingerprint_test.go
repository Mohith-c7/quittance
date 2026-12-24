package cases

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

const testOrg = "0192f0c1-2d3e-7a4b-8c5d-6e7f80910a1b"

// The vectors were computed by testdata/fingerprints.py, which shares nothing with this package.
func TestFingerprintVectors(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile("testdata/fingerprints.json")
	if err != nil {
		t.Fatal(err)
	}
	type common struct{ Name, Org, Hostname, SHA256 string }
	var vectors struct {
		Mapped []struct {
			common
			Recipe  string
			Version int
			Params  string
		}
		Unverifiable []struct {
			common
			Source, Rule, Title string
			Port                int
		}
	}
	if err := json.Unmarshal(content, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors.Mapped) < 8 || len(vectors.Unverifiable) < 8 {
		t.Fatalf("%d and %d vectors", len(vectors.Mapped), len(vectors.Unverifiable))
	}
	// All vectors differ, among them pairs that differ only in where a boundary between two fields falls.
	seen := map[evidence.Digest]string{}
	check := func(v common, m Mapping, f Finding) {
		t.Helper()
		org, err := evidence.ParseID(v.Org)
		if err != nil {
			t.Fatal(err)
		}
		f.Target.Hostname = v.Hostname
		got := Fingerprint(org, f, m)
		if got.String() != v.SHA256 {
			t.Errorf("%s: %s, want %s", v.Name, got, v.SHA256)
		}
		if other, ok := seen[got]; ok {
			t.Errorf("%s has the fingerprint of %s", v.Name, other)
		}
		seen[got] = v.Name
	}
	for _, v := range vectors.Mapped {
		check(v.common, Mapping{Recipe: evidence.Recipe{ID: v.Recipe, Version: v.Version}, Params: []byte(v.Params)}, Finding{})
	}
	for _, v := range vectors.Unverifiable {
		check(v.common, Unverifiable(), Finding{Source: v.Source, SourceRuleID: v.Rule, Title: v.Title, MatchedAt: Location{Port: v.Port}})
	}
}

// From the line of nuclei to the fingerprint: what may differ between two reports of the same thing, and what not.
func TestFingerprintOfFindings(t *testing.T) {
	t.Parallel()
	mapper := newMapper(t)
	org, err := evidence.ParseID(testOrg)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := func(changes map[string]any) evidence.Digest {
		u := read(t, line(changes))
		if len(u.Accepted) != 1 {
			t.Fatalf("%v: %v", changes, u.Rejected)
		}
		m, err := mapper.Nuclei(u.Accepted[0].Finding)
		if err != nil {
			t.Fatal(err)
		}
		return Fingerprint(org, u.Accepted[0].Finding, m)
	}
	info := func(name string) map[string]any { return map[string]any{"name": name, "severity": "low"} }

	git := fingerprint(nil)
	const wantGit = "32ac646296b219d7d5b2f71cfe5a8238676eb38fbef8f5b5686f3acb26871fd4" // "git config" in fingerprints.json
	if git.String() != wantGit {
		t.Errorf("git-config: %s, want %s", git, wantGit)
	}
	for name, same := range map[string]map[string]any{
		"spelling of the target": {"matched-at": "HTTPS://WWW.Example.com.:443/.git/config"},
		"title, severity, time":  {"info": info("Other"), "timestamp": nil},
	} {
		if fingerprint(same) != git {
			t.Errorf("%s changes the fingerprint", name)
		}
	}
	manual, err := mapper.PathWithMatcher(HTTPPath{Scheme: "https", Path: "/.git/config"}, "git-config")
	if err != nil {
		t.Fatal(err)
	}
	entered, _ := NewManualFinding("www.example.com", "Git repository", "low", ownDomains)
	if Fingerprint(org, entered, manual) != git {
		t.Error("a manual finding with the same check has another fingerprint")
	}

	ssl := map[string]any{"type": "ssl", "template-id": "ssl-issuer", "matched-at": "www.example.com:443", "info": info("SSL Issuer")}
	with := func(k string, v any) map[string]any {
		changed := map[string]any{}
		for key, value := range ssl {
			changed[key] = value
		}
		changed[k] = v
		return changed
	}
	unverifiable := fingerprint(ssl)
	for _, title := range []string{"ssl issuer", " SSL \t ISSUER\n"} {
		if fingerprint(with("info", info(title))) != unverifiable {
			t.Errorf("title %q changes the fingerprint", title)
		}
	}
	for k, v := range map[string]any{"info": info("SSL-Issuer"), "template-id": "ssl-issuer2", "matched-at": "example.com:443"} {
		if fingerprint(with(k, v)) == unverifiable {
			t.Errorf("another %s has the same fingerprint", k)
		}
	}
	// Another port is another service. Paths are not told apart: one weakness is often reported for many.
	if fingerprint(with("matched-at", "www.example.com:8443")) == unverifiable {
		t.Error("another port has the same fingerprint")
	}
	if fingerprint(with("matched-at", "https://www.example.com/a")) != unverifiable {
		t.Error("another path on the same port changes the fingerprint")
	}
	// The same for what an analyst enters. A bare host name has no port, and a URL has that of its scheme.
	declared := func(target string) evidence.Digest {
		t.Helper()
		f, reason := NewManualFinding(target, "Weak password policy", "low", ownDomains)
		if reason != "" {
			t.Fatalf("%q: %s", target, reason)
		}
		return Fingerprint(org, f, Unverifiable())
	}
	bare, url := declared("www.example.com"), declared("https://www.example.com")
	if bare == url {
		t.Error("a host name and a URL with a port have the same fingerprint")
	}
	if declared("www.example.com:443") != url || declared("https://www.example.com/login") != url {
		t.Error("the scheme or the path changes the fingerprint of an unverifiable finding")
	}
	for name, other := range map[string]map[string]any{
		"host": {"matched-at": "https://example.com/.git/config"}, "scheme": {"matched-at": "http://www.example.com:443/.git/config"},
		"port": {"matched-at": "https://www.example.com:8443/.git/config"}, "path": {"matched-at": "https://www.example.com/a/.git/config"},
	} {
		if fingerprint(other) == git {
			t.Errorf("another %s has the same fingerprint", name)
		}
	}
}
