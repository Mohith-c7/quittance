package cases

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

func nucleiFinding(t *testing.T, kind, template, matchedAt string) Finding {
	t.Helper()
	target, location, reason := NormaliseTarget(matchedAt, ownDomains)
	if reason != "" {
		t.Fatalf("%q: %s", matchedAt, reason)
	}
	return Finding{Source: SourceNuclei, Type: kind, SourceRuleID: template, Target: target, MatchedAt: location}
}

const gitParams = `{"scheme":"https","port":443,"path":"/.git/config","expectStatus":[200],` +
	`"matcher":{"id":"git-config","kind":"regex","pattern":"\\[(core|credentials)\\]"},"controlPorts":[80]}`

func TestMapNuclei(t *testing.T) {
	t.Parallel()
	mapper := newFullMapper(t)
	path := func(scheme string, port int, path, matcher, kind, pattern, control string) string {
		return fmt.Sprintf(`{"scheme":%q,"port":%d,"path":%q,"expectStatus":[200],"matcher":{"id":%q,"kind":%q,"pattern":%q},"controlPorts":%s}`,
			scheme, port, path, matcher, kind, pattern, control)
	}
	const env = `(?mi)^(APP_(NAME|ENV|KEY|DEBUG|URL|PASSWORD)|DB_(HOST|PASSWORD|DATABASE))=`
	const status = `Apache Server (Status|Information)`
	const at = "https://www.example.com"
	for _, tt := range []struct {
		kind, template, matchedAt string
		recipe, params            string
		cause                     Cause
	}{
		{"tcp", "mysql-detect", "www.example.com:3306", "tcp.port_open", `{"port":3306,"controlPorts":[80,443]}`, ""},
		{"tcp", "rdp-detection", "www.example.com:443", "tcp.port_open", `{"port":443,"controlPorts":[80]}`, ""},
		{"tcp", "mysql-detect", "www.example.com", "", "", CauseNoPort},
		// An open port says nothing about what these claim.
		{"tcp", "exposed-redis", "www.example.com:6379", "", "", CauseNoMapping},
		{"tcp", "exposed-redis", "www.example.com", "", "", CauseNoMapping},
		{"tcp", "unauth-psql", "www.example.com:5432", "", "", CauseNoMapping},
		{"tcp", "pgsql-detect", "www.example.com:5432", "", "", CauseNoMapping},
		{"tcp", "nfs-v3-exposed", "www.example.com:2049", "", "", CauseNoMapping},
		{"tcp", "openssh-detect", "www.example.com:22", "", "", CauseNoMapping},
		{"tcp", "x", "www.example.com:443", "", "", CauseNoMapping},
		{"tcp", "", "www.example.com:443", "", "", CauseNoMapping},
		{"tcp", "MySQL-Detect", "www.example.com:3306", "", "", CauseNoMapping},
		{"http", "mysql-detect", at, "", "", CauseNoMapping},

		{"http", "git-config", at + "/.git/config", "http.path_exposed", gitParams, ""},
		{"http", "git-config", "http://www.example.com:8080/app/.git/config", "http.path_exposed",
			path("http", 8080, "/app/.git/config", "git-config", "regex", `\[(core|credentials)\]`, "[80,443]"), ""},
		{"http", "git-config", at + "/x.git/config", "", "", CausePathMismatch},
		{"http", "git-config", at + "/.git/config/", "", "", CausePathMismatch},
		{"http", "git-config", at, "", "", CausePathMismatch},
		{"http", "git-config", "www.example.com:443", "", "", CausePathMismatch},

		{"http", "laravel-env", at + "/.env", "http.path_exposed", path("https", 443, "/.env", "dotenv", "regex", env, "[80]"), ""},
		{"http", "laravel-env", at + "/api/.env.prod", "http.path_exposed", path("https", 443, "/api/.env.prod", "dotenv", "regex", env, "[80]"), ""},
		{"http", "laravel-env", at + "/.env/x", "", "", CausePathMismatch},

		{"http", "phpinfo-files", at + "/info.php", "http.path_exposed", path("https", 443, "/info.php", "phpinfo", "regex", "PHP Version", "[80]"), ""},
		{"http", "phpinfo-files", at + "/_profiler/phpinfo", "", "", CausePathMismatch},
		{"http", "phpinfo-files", at + "/?phpinfo=1", "", "", CausePathMismatch},
		{"http", "phpinfo-files", at + "/l.php?act=phpinfo", "", "", CauseQueryRequired},

		{"http", "apache-server-status", at + "/server-status", "http.path_exposed", path("https", 443, "/server-status", "apache-server-status", "regex", status, "[80]"), ""},
		{"http", "apache-server-status", at + "/server-info", "http.path_exposed", path("https", 443, "/server-info", "apache-server-status", "regex", status, "[80]"), ""},
		{"http", "apache-server-status", at + "/x/server-info", "", "", CausePathMismatch},

		{"http", "ds-store-file", at + "/.DS_Store", "http.path_exposed", path("https", 443, "/.DS_Store", "ds-store", "regex", "Bud1|DSDB", "[80]"), ""},
		{"http", "ds-store-file", at + "/.ds_store", "", "", CausePathMismatch},

		{"http", "git-config", at + "/app;jsessionid=1/.git/config", "", "", CauseParametersRequired},
		{"http", "git-config", at + "/.git/config%3Bx", "", "", CauseParametersRequired},
		{"http", "git-config", at + "/" + strings.Repeat("a", 3000) + "/.git/config", "", "", CausePathTooLong},
		{"http", "x", at + "/" + strings.Repeat("a", 3000), "", "", CauseNoMapping},
		{"tcp", "mysql-detect", at + "/a;b?c", "tcp.port_open", `{"port":443,"controlPorts":[80]}`, ""},

		{"http", "git-config-nginxoffbyslash", at + "/.git/config", "", "", CauseNoMapping},
		{"http", "", at + "/.git/config", "", "", CauseNoMapping},
		{"ssl", "ssl-issuer", "www.example.com:443", "", "", CauseNoMapping},
		{"ssl", "expired-ssl", "www.example.com:8443", "tls.certificate", `{"port":8443,"defects":["expired"],"controlPorts":[80,443]}`, ""},
		{"ssl", "mismatched-ssl-certificate", "www.example.com:443", "tls.certificate", `{"port":443,"defects":["name_mismatch"],"controlPorts":[80]}`, ""},
		{"ssl", "self-signed-ssl", "www.example.com:443", "tls.certificate", `{"port":443,"defects":["untrusted_chain"],"controlPorts":[80]}`, ""},
		{"ssl", "untrusted-root-certificate", "www.example.com:443", "tls.certificate", `{"port":443,"defects":["untrusted_chain"],"controlPorts":[80]}`, ""},
		{"ssl", "expired-ssl", "www.example.com", "", "", CauseNoPort},
		{"tcp", "expired-ssl", "www.example.com:443", "", "", CauseNoMapping},
		{"ssl", "revoked-ssl-certificate", "www.example.com:443", "", "", CauseNoMapping},
		{"ssl", "kubernetes-fake-certificate", "www.example.com:443", "", "", CauseNoMapping},
		{"ssl", "traefik-default-certificate", "www.example.com:443", "", "", CauseNoMapping},
		{"ssl", "deprecated-tls", "www.example.com:443", "", "", CauseNoMapping},
		{"ssl", "tls-version", "www.example.com:443", "", "", CauseNoMapping},
		{"ssl", "weak-cipher-suites", "www.example.com:443", "", "", CauseNoMapping},
		{"ssl", "insecure-cipher-suite-detect", "www.example.com:443", "", "", CauseNoMapping},

		{"dns", "detect-dangling-cname", "www.example.com", "dns.dangling_cname", `{}`, ""},
		{"dns", "elasticbeanstalk-takeover", "www.example.com.", "dns.dangling_cname", `{}`, ""},
		{"dns", "azure-takeover-detection", "www.example.com", "dns.dangling_cname", `{}`, ""},
		{"http", "detect-dangling-cname", at, "", "", CauseNoMapping},
		{"dns", "servfail-refused-hosts", "www.example.com", "", "", CauseNoMapping},
		{"dns", "gcloud-dns-dangling-records", "www.example.com", "", "", CauseNoMapping},
		{"http", "aws-bucket-takeover", at, "", "", CauseNoMapping},
		{"http", "github-takeover", at, "", "", CauseNoMapping},
		{"javascript", "git-config", at + "/.git/config", "", "", CauseNoMapping},
		{"", "git-config", at + "/.git/config", "", "", CauseNoMapping},

		{"http", "git-config", at + "/a/../.git/config", "", "", CauseRecipe},
		{"http", "git-config", at + "/%00/.git/config", "", "", CauseRecipe},
		{"http", "git-config", at + "/%zz/.git/config", "", "", CauseRecipe},
		{"http", "git-config", at + "/" + strings.Repeat("a", 512) + "/.git/config", "", "", CauseRecipe},
	} {
		got, err := mapper.Nuclei(nucleiFinding(t, tt.kind, tt.template, tt.matchedAt))
		if err != nil {
			t.Fatal(err)
		}
		want := evidence.Recipe{ID: tt.recipe}
		if tt.recipe != "" {
			want.Version = 1
		}
		if got.Version != 1 || got.Recipe != want || string(got.Params) != tt.params || got.Cause != tt.cause ||
			got.Verifiable() != (tt.cause == "") || (got.Detail != "") != (tt.cause == CauseRecipe) {
			t.Errorf("%s %s %.80s: %+v (%s)", tt.kind, tt.template, tt.matchedAt, got, got.Params)
		}
	}
}

// A finding that the recipe refuses keeps its place among the others of the file.
func TestRefusedMappingDoesNotAffectOtherLines(t *testing.T) {
	t.Parallel()
	u := read(t, line(nil)+"\n"+line(map[string]any{"matched-at": "https://www.example.com/a/../.git/config"})+"\n"+line(nil))
	var causes []Cause
	for _, a := range u.Accepted {
		m, err := newMapper(t).Nuclei(a.Finding)
		if err != nil {
			t.Fatal(err)
		}
		causes = append(causes, m.Cause)
	}
	if !slices.Equal(causes, []Cause{"", CauseRecipe, ""}) || len(u.Rejected) != 0 {
		t.Errorf("causes %q, rejected %v", causes, u.Rejected)
	}
}

func TestMapManual(t *testing.T) {
	t.Parallel()
	mapper := newFullMapper(t)
	const allDefects = `"defects":["expired","name_mismatch","not_yet_valid","untrusted_chain"]`
	git := HTTPPath{Scheme: "https", Path: "/.git/config"}
	for _, tt := range []struct {
		name   string
		do     func() (Mapping, error)
		recipe string
		params string
		cause  Cause
		detail string
	}{
		{"port", func() (Mapping, error) { return mapper.Port(5432) }, "tcp.port_open", `{"port":5432,"controlPorts":[80,443]}`, "", ""},
		{"port 0", func() (Mapping, error) { return mapper.Port(0) }, "", "", CauseRecipe, "port: must be between 1 and 65535"},
		{"port 65536", func() (Mapping, error) { return mapper.Port(65536) }, "", "", CauseRecipe, "port: must be between 1 and 65535"},
		{"named matcher", func() (Mapping, error) { return mapper.PathWithMatcher(git, "git-config") }, "http.path_exposed", gitParams, "", ""},
		{"unknown matcher", func() (Mapping, error) { return mapper.PathWithMatcher(git, "custom") }, "", "", CauseMatcher, ""},
		{"custom pattern", func() (Mapping, error) {
			return mapper.PathContaining(HTTPPath{"http", 8080, "/a<b>"}, `Index of "/"`)
		}, "http.path_exposed", `{"scheme":"http","port":8080,"path":"/a<b>","expectStatus":[200],` +
			`"matcher":{"id":"custom","kind":"contains","pattern":"Index of \"/\""},"controlPorts":[80,443]}`, "", ""},
		{"empty pattern", func() (Mapping, error) { return mapper.PathContaining(git, "") }, "", "", CauseRecipe, "matcher.pattern: must have 1 to 256 bytes"},
		{"query", func() (Mapping, error) { return mapper.PathContaining(HTTPPath{"https", 0, "/a?b"}, "x") }, "", "", CauseRecipe,
			"path: must not contain ? or #, encoded or not"},
		{"invalid UTF-8 in the path", func() (Mapping, error) { return mapper.PathContaining(HTTPPath{"https", 0, "/a\xff"}, "x") }, "", "", CauseRecipe,
			"path: must be valid UTF-8"},
		{"invalid UTF-8 in the pattern", func() (Mapping, error) { return mapper.PathContaining(git, "x\xff") }, "", "", CauseRecipe,
			"matcher.pattern: must be valid UTF-8"},
		{"invalid UTF-8 in the scheme", func() (Mapping, error) { return mapper.PathContaining(HTTPPath{"https\xff", 0, "/a"}, "x") }, "", "", CauseRecipe,
			"scheme: must be https or http"},
		{"scheme", func() (Mapping, error) { return mapper.PathContaining(HTTPPath{"ftp", 0, "/a"}, "x") }, "", "", CauseRecipe, "scheme: must be https or http"},
		{"certificate", func() (Mapping, error) {
			return mapper.Certificate(8443, recipes.DefectUntrustedChain, recipes.DefectNotYetValid, recipes.DefectNameMismatch, recipes.DefectExpired)
		}, "tls.certificate", `{"port":8443,` + allDefects + `,"controlPorts":[80,443]}`, "", ""},
		{"certificate without a defect", func() (Mapping, error) { return mapper.Certificate(443) }, "", "", CauseRecipe, "defects: must name at least one defect"},
		{"certificate with an unknown defect", func() (Mapping, error) { return mapper.Certificate(443, "revoked") }, "", "", CauseRecipe,
			"defects: must be expired, name_mismatch, not_yet_valid or untrusted_chain"},
		{"certificate on port 0", func() (Mapping, error) { return mapper.Certificate(0, recipes.DefectExpired) }, "", "", CauseRecipe, "port: must be between 1 and 65535"},
		{"alias", mapper.DanglingAlias, "dns.dangling_cname", `{}`, "", ""},
		{"declared", func() (Mapping, error) { return Unverifiable(), nil }, "", "", CauseDeclared, ""},
	} {
		got, err := tt.do()
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 1 || got.Recipe.ID != tt.recipe || string(got.Params) != tt.params || got.Cause != tt.cause || got.Detail != tt.detail {
			t.Errorf("%s: %+v (%s)", tt.name, got, got.Params)
		}
	}
	if got := NamedMatchers(); !slices.Equal(got, []string{"git-config", "dotenv", "phpinfo", "apache-server-status", "ds-store"}) {
		t.Errorf("named matchers %q", got)
	}
}

func TestNewManualFinding(t *testing.T) {
	t.Parallel()
	got, reason := NewManualFinding("https://WWW.example.com/login", " Open\nredirect ", "HIGH", ownDomains)
	want := Finding{Source: "manual", Title: "Open redirect", Severity: evidence.SeverityHigh, Target: Target{"www.example.com", "example.com"},
		MatchedAt: Location{Scheme: "https", Host: "www.example.com", Port: 443, Path: "/login"}}
	if got != want || reason != "" {
		t.Errorf("%+v, %q", got, reason)
	}
	// Nothing that the analyst entered is lost without a trace, and nothing is made up.
	for target, want := range map[string]Location{
		"www.example.com":      {},
		"www.example.com:8443": {Host: "www.example.com", Port: 8443},
		"https://u:p@www.example.com:8443/login;s=1?next=x": {Scheme: "https", Host: "www.example.com", Port: 8443, Path: "/login",
			QueryRemoved: true, ParametersRemoved: true},
	} {
		if got, reason := NewManualFinding(target, "x", evidence.SeverityLow, ownDomains); reason != "" || got.MatchedAt != want {
			t.Errorf("%q: %+v, %q", target, got.MatchedAt, reason)
		}
	}
	for target, want := range map[string]Reason{
		"": ReasonMissingTarget, "a b": ReasonInvalidHostname, "192.0.2.1": ReasonIPTargetNotSupported, "example.org": ReasonOutsideDomains,
	} {
		if got, reason := NewManualFinding(target, "x", evidence.SeverityLow, ownDomains); reason != want || got != (Finding{}) {
			t.Errorf("%q: %+v, %q, want %q", target, got, reason, want)
		}
	}
}

func TestNewMapperNeedsTheRecipes(t *testing.T) {
	t.Parallel()
	registry, err := recipes.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewMapper(registry); err == nil {
		t.Error("no error for a registry without recipes")
	}
	// Only the certificate check may be missing. A missing one of the others is a defect of the program.
	all := append(recipes.All(), recipes.TLSCertificateForTest())
	for i, recipe := range all {
		registry, err := recipes.NewRegistry(slices.Delete(slices.Clone(all), i, i+1)...)
		if err != nil {
			t.Fatal(err)
		}
		optional := slices.Contains([]string{"tls.certificate", "ownership.dns_txt"}, recipe.ID())
		if _, err := NewMapper(registry); (err == nil) != optional {
			t.Errorf("without %s: %v", recipe.ID(), err)
		}
	}
}

// finding-mapping.md, section 4.2: a finding whose recipe is not offered is unverifiable with its own cause. The same
// finding becomes checkable when the recipe is offered, under the same mapping version, as another case.
func TestRecipeThatIsNotOffered(t *testing.T) {
	t.Parallel()
	org := evidencetest.ID("org")
	before, after := newMapper(t), newFullMapper(t)
	f := nucleiFinding(t, "ssl", "expired-ssl", "www.example.com:443")
	first, err := before.Nuclei(f)
	if err != nil || first.Cause != CauseNotOffered || first.Detail != "tls.certificate version 1" || first.Verifiable() ||
		first.Recipe != (evidence.Recipe{}) || first.Params != nil {
		t.Fatalf("%+v, %v", first, err)
	}
	if effect, err := Open(first); err != nil || effect.Run != "" || effect.Steps[0].To != evidence.StateUnverifiable {
		t.Errorf("%+v, %v", effect, err)
	}
	second, err := after.Nuclei(f)
	if err != nil || !second.Verifiable() || second.Version != first.Version {
		t.Fatalf("%+v, %v", second, err)
	}
	if Fingerprint(org, f, first) == Fingerprint(org, f, second) {
		t.Error("the finding would join the unverifiable case, which has no recipe")
	}

	if m, err := before.Certificate(443, recipes.DefectExpired); err != nil || m.Cause != CauseNotOffered {
		t.Errorf("manual finding: %+v, %v", m, err)
	}
	// What has no row, or no port, does not get better by offering the recipe, and says so.
	for matchedAt, want := range map[string]struct {
		template string
		cause    Cause
	}{"www.example.com:443": {"ssl-issuer", CauseNoMapping}, "www.example.com": {"expired-ssl", CauseNoPort}} {
		if m, err := before.Nuclei(nucleiFinding(t, "ssl", want.template, matchedAt)); err != nil || m.Cause != want.cause {
			t.Errorf("%s: %+v, %v", want.template, m, err)
		}
	}
	// The recipes that are offered do not depend on it.
	if m, err := before.Nuclei(nucleiFinding(t, "dns", "detect-dangling-cname", "www.example.com")); err != nil || !m.Verifiable() {
		t.Errorf("%+v, %v", m, err)
	}
}

// The table in the specification and the code name the same templates.
func TestReachabilityTemplatesAreThoseOfTheSpecification(t *testing.T) {
	t.Parallel()
	doc, err := os.ReadFile("../../docs/architecture/finding-mapping.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(doc), "\n### 4.7 ")
	section, _, foundEnd := strings.Cut(section, "\nNot in the table")
	if !found || !foundEnd {
		t.Fatal("the table of section 4.7 was not found")
	}
	var listed []string
	for _, row := range regexp.MustCompile("(?m)^\\| `([a-z0-9-]+)` \\|").FindAllStringSubmatch(section, -1) {
		listed = append(listed, row[1])
	}
	if !slices.Equal(listed, reachabilityTemplates) {
		t.Errorf("the specification lists %q, the code %q", listed, reachabilityTemplates)
	}
}

// A finding about an alias that leads to an existing name is never dismissed: the check cannot tell a repair from a
// takeover. The case stays new, and an attestation is then possible.
func TestAliasToAnExistingNameStaysNew(t *testing.T) {
	t.Parallel()
	network := fakenet.New(t)
	for qtype, address := range map[uint16]string{dns.TypeA: "A 198.51.100.7", dns.TypeAAAA: "AAAA 2001:db8::7"} {
		network.Resolver().Set("www.example.com", qtype, fakenet.Records("CNAME gone.example.org.", "gone.example.org. 60 IN "+address))
	}
	f := nucleiFinding(t, "dns", "detect-dangling-cname", "www.example.com")
	mapping, err := newMapper(t).Nuclei(f)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := recipes.NewRegistry(recipes.All()...)
	if err != nil {
		t.Fatal(err)
	}
	recipe, ok := registry.Lookup(mapping.Recipe.ID, mapping.Recipe.Version)
	if !ok {
		t.Fatal("the recipe does not exist")
	}
	result, err := recipe.Run(t.Context(), network.Env(fakenet.EnvOptions{}), f.Target.Hostname, mapping.Params)
	if err != nil {
		t.Fatal(err)
	}
	if result.OutcomeReason != recipes.ReasonAliasTargetExists {
		t.Fatalf("%s, %s", result.Outcome, result.OutcomeReason)
	}
	outcome := evidence.Outcome(result.Outcome)
	if state := rules.StateAfterReproduction(outcome); state != evidence.StateNew {
		t.Errorf("the case becomes %s", state)
	}
	if err := rules.CheckAttestation(evidence.StateNew, []evidence.Outcome{outcome}); err != nil {
		t.Error(err)
	}
}

// Each named matcher, from the line of nuclei to the outcome of the recipe against a server that has the exposure
// and one that has something else at the same path.
func TestNamedMatchersAgainstBodies(t *testing.T) {
	t.Parallel()
	bodies := map[string]struct{ template, path, exposed, clean string }{
		"git-config": {"git-config", "/.git/config", "[core]\n\trepositoryformatversion = 0\n", "<html><body>core credentials</body></html>"},
		"dotenv":     {"laravel-env", "/.env", "# settings\r\napp_name=Shop\r\n", "MY_APP_NAME=Shop\nAPP_NAME: x\n"},
		"phpinfo": {"phpinfo-files", "/phpinfo.php", `<h1 class="p">PHP Version 8.3.1</h1>`,
			"<?php echo 'php version'; ?>"},
		"apache-server-status": {"apache-server-status", "/server-status", "<title>Apache Status</title><h1>Apache Server Status for www.example.com</h1>",
			"<h1>Server Status: all systems operational</h1>"},
		"ds-store": {"ds-store-file", "/.DS_Store", "\x00\x00\x00\x01Bud1\x00\x00\x10\x00", "\x00\x00\x00\x01bud1\x00"},
	}
	if len(bodies) != len(NamedMatchers()) {
		t.Errorf("%d fixtures for %d matchers", len(bodies), len(NamedMatchers()))
	}
	registry, err := recipes.NewRegistry(recipes.All()...)
	if err != nil {
		t.Fatal(err)
	}
	type run struct {
		id, body string
		want     recipes.Outcome
	}
	runs := []run{{"ds-store", "\x00\x01DSDB\xff\x00", recipes.Exposed}} // the other half of the template's condition
	for _, id := range NamedMatchers() {
		runs = append(runs, run{id, bodies[id].exposed, recipes.Exposed}, run{id, bodies[id].clean, recipes.NotExposed})
	}
	for _, r := range runs {
		id, want, body, fixture := r.id, r.want, r.body, bodies[r.id]
		t.Run(id+" "+string(want), func(t *testing.T) {
			t.Parallel()
			network := fakenet.New(t)
			server := network.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 200, Body: body})
			network.Resolver().SetHost("www.example.com", "127.0.0.2")
			u := read(t, line(map[string]any{
				"template-id": fixture.template, "matched-at": fmt.Sprintf("http://www.example.com:%d%s", server.Addr().Port(), fixture.path),
			}))
			mapping, err := newMapper(t).Nuclei(u.Accepted[0].Finding)
			if err != nil || !mapping.Verifiable() {
				t.Fatalf("%+v, %v", mapping, err)
			}
			recipe, ok := registry.Lookup(mapping.Recipe.ID, mapping.Recipe.Version)
			if !ok {
				t.Fatal("the recipe does not exist")
			}
			result, err := recipe.Run(t.Context(), network.Env(fakenet.EnvOptions{}), u.Accepted[0].Finding.Target.Hostname, mapping.Params)
			if err != nil {
				t.Fatal(err)
			}
			if result.Outcome != want || len(server.Requests()) != 1 {
				t.Errorf("%s, %s after %d requests", result.Outcome, result.OutcomeReason, len(server.Requests()))
			}
			for _, address := range result.Facts.PerAddress {
				if address.HTTP == nil || address.HTTP.Body == nil || address.HTTP.Body.MatcherID != id {
					t.Errorf("decided without the matcher: %+v", address)
				}
			}
		})
	}
}
