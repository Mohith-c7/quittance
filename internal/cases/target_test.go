package cases

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

func TestNormaliseTarget(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		in       string
		location string // the location as text
		port     int
		hostname string
		domain   string
	}{
		{"www.example.com", "www.example.com", 0, "www.example.com", "example.com"},
		{" WWW.Example.COM. ", "www.example.com", 0, "www.example.com", "example.com"},
		{"example.com:8080", "example.com:8080", 8080, "example.com", "example.com"},
		{"a.shop.example.com:22", "a.shop.example.com:22", 22, "a.shop.example.com", "shop.example.com"},
		{"shop.example.com", "shop.example.com", 0, "shop.example.com", "shop.example.com"},
		{"workshop.example.com", "workshop.example.com", 0, "workshop.example.com", "example.com"},
		{"B\u00dcCHER.example", "xn--bcher-kva.example", 0, "xn--bcher-kva.example", "xn--bcher-kva.example"},
		{"HTTPS://Example.com", "https://example.com/", 443, "example.com", "example.com"},
		{"http://example.com:80/A/b", "http://example.com/A/b", 80, "example.com", "example.com"},
		{"https://example.com:0443/", "https://example.com/", 443, "example.com", "example.com"},
		{"https://example.com:/x", "https://example.com/x", 443, "example.com", "example.com"},
		{"https://example.com:80/x", "https://example.com:80/x", 80, "example.com", "example.com"},
		{"https://example.com.:8443/x?token=1#f", "https://example.com:8443/x", 8443, "example.com", "example.com"},
		{"https://example.com?u=https://example.org/", "https://example.com/", 443, "example.com", "example.com"},
		{"https://user:p@ss@example.com/x", "https://example.com/x", 443, "example.com", "example.com"},
		{"https://example.org@example.com/@example.org", "https://example.com/@example.org", 443, "example.com", "example.com"},
		{"https://example.com/%zz/%2e", "https://example.com/%zz/%2e", 443, "example.com", "example.com"},
		{"https://example.com/a ?x", "https://example.com/a%20", 443, "example.com", "example.com"},
		{"https://example.com/a \u00a0#f", "https://example.com/a%20%C2%A0", 443, "example.com", "example.com"},
		{"https://example.com/a b", "https://example.com/a b", 443, "example.com", "example.com"},
		{"https://example.com/\u202ea\u200bb\u200c", "https://example.com/%E2%80%AEa%E2%80%8Bb\u200c", 443, "example.com", "example.com"},
		{"https://example.com/a\xffb\ufffd", "https://example.com/a%FFb\ufffd", 443, "example.com", "example.com"},
		{"https://example.com/a\x00b\u0085c", "https://example.com/a%00b%C2%85c", 443, "example.com", "example.com"},
	} {
		target, location, reason := NormaliseTarget(tt.in, ownDomains)
		if reason != "" || target != (Target{tt.hostname, tt.domain}) || location.Host != tt.hostname ||
			location.Port != tt.port || location.String() != tt.location {
			t.Errorf("%q: %+v, %+v, %q", tt.in, target, location, reason)
		}
		if location.QueryRemoved != strings.Contains(tt.in, "?") {
			t.Errorf("%q: QueryRemoved is %v", tt.in, location.QueryRemoved)
		}
	}
}

// Servlet containers put session ids into path parameters.
func TestPathParametersAreRemoved(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"/app;jsessionid=SECRET/.git/config": "/app/.git/config",
		"/a;x=SECRET;y=SECRET/b;SECRET?q":    "/a/b",
		"/;SECRET":                           "/",
		"/a%3Bjsessionid=SECRET/b":           "/a/b",
		"/a%3bjsessionid=SECRET;SECRET":      "/a",
		"/a ;SECRET":                         "/a%20",
		"/a?b;c":                             "/a",
		"/a&b=c,d":                           "/a&b=c,d",
	} {
		_, location, reason := NormaliseTarget("https://example.com"+in, ownDomains)
		path, _, _ := strings.Cut(in, "?")
		if reason != "" || location.Path != want || location.ParametersRemoved != (strings.Contains(path, ";") || strings.Contains(strings.ToLower(path), "%3b")) {
			t.Errorf("%q: %+v, %q", in, location, reason)
		}
	}
}

func TestLongPathsAreCut(t *testing.T) {
	t.Parallel()
	a := func(n int) string { return strings.Repeat("a", n) }
	for _, tt := range []struct {
		path, want string
		truncated  bool
	}{
		{"/" + a(maxPathLength-1), "/" + a(maxPathLength-1), false},
		{"/" + a(maxPathLength), "/" + a(maxPathLength-1), true},
		{"/" + strings.Repeat("\x7f", 60_000), "/" + strings.Repeat("%7F", (maxPathLength-1)/3), true}, // the encoding counts
		{"/" + a(maxPathLength-2) + "\u00fc", "/" + a(maxPathLength-2), true},                          // no half characters
		{"/" + a(maxPathLength-3) + "  b", "/" + a(maxPathLength-3), true},                             // no white space at the end
		{"/" + a(maxPathLength-2) + " ?x", "/" + a(maxPathLength-2), true},
	} {
		_, location, reason := NormaliseTarget("https://example.com"+tt.path, ownDomains)
		if reason != "" || location.Path != tt.want || location.PathTruncated != tt.truncated {
			t.Errorf("%d bytes: %d bytes, cut %v, %q", len(tt.path), len(location.Path), location.PathTruncated, reason)
		}
	}
}

func TestNormaliseTargetRejects(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]Reason{
		"": ReasonMissingTarget, " \t": ReasonMissingTarget,

		"https://": ReasonInvalidHostname, "https:///x": ReasonInvalidHostname, ":443": ReasonInvalidHostname,
		"example.com/x": ReasonInvalidHostname, "user@example.com": ReasonInvalidHostname, "a b.example.com": ReasonInvalidHostname,
		"example.com:": ReasonInvalidHostname, "example.com:0": ReasonInvalidHostname, "example.com:65536": ReasonInvalidHostname,
		"example.com:+80": ReasonInvalidHostname, "example.com:ssh": ReasonInvalidHostname, "example.com:1:2": ReasonInvalidHostname,
		"https://example.com:99999/": ReasonInvalidHostname, "[example.com]:80": ReasonInvalidHostname, "[::1": ReasonInvalidHostname, "[::1]80": ReasonInvalidHostname,
		"wss://example.com/": ReasonInvalidHostname, "ftp://example.com/": ReasonInvalidHostname, "://example.com": ReasonInvalidHostname,
		`https://example.org\@example.com/`: ReasonInvalidHostname, `https://example.com\x`: ReasonInvalidHostname,
		"https://%65xample.com/": ReasonInvalidHostname, "2130706433": ReasonInvalidHostname,

		"192.0.2.1": ReasonIPTargetNotSupported, "192.0.2.1:443": ReasonIPTargetNotSupported, "https://192.0.2.1./": ReasonIPTargetNotSupported,
		"2001:db8::1": ReasonIPTargetNotSupported, "[2001:db8::1]": ReasonIPTargetNotSupported, "[2001:db8::1]:443": ReasonIPTargetNotSupported,
		"https://u@[2001:db8::1]:8443/x": ReasonIPTargetNotSupported, "::ffff:192.0.2.1": ReasonIPTargetNotSupported,

		"example.org": ReasonOutsideDomains, "notexample.com": ReasonOutsideDomains, "example.com.example.org": ReasonOutsideDomains,
		"com": ReasonOutsideDomains, "https://example.com@example.org/": ReasonOutsideDomains,
	} {
		if target, location, reason := NormaliseTarget(in, ownDomains); reason != want || target != (Target{}) || !location.IsZero() {
			t.Errorf("%q: %+v, %+v, %q, want %q", in, target, location, reason, want)
		}
	}
	for _, domains := range [][]string{nil, {""}} {
		if _, _, reason := NormaliseTarget("example.com", domains); reason != ReasonOutsideDomains {
			t.Errorf("domains %q: %q", domains, reason)
		}
	}
}

func FuzzNormaliseTarget(f *testing.F) {
	for _, s := range []string{
		"www.example.com", "example.com:22", "HTTPS://u:p@Example.com.:8443/a/../b?q#f", "[2001:db8::1]:443", "192.0.2.1",
		`https://example.org\@example.com/`, "https://example.com:/\x00\u0085%zz", "b\u00fccher.example", "://", "https://?", "a:b:c",
		"https://example.com/a ?x", "https://www.example.com/a #f", "https://example.com/a;b=c /d%3Be", "https://example.com/\u202e\xff\u2028",
		"https://example.com/" + strings.Repeat("a ", maxPathLength),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		target, location, reason := NormaliseTarget(s, ownDomains)
		if reason != "" {
			if !slices.Contains(Reasons(), reason) || target != (Target{}) || !location.IsZero() {
				t.Fatalf("%+v, %+v, %q", target, location, reason)
			}
			return
		}
		if err := evidence.CheckHostname(target.Hostname); err != nil || location.Host != target.Hostname {
			t.Fatalf("%+v, %+v, %v", target, location, err)
		}
		if location.Port < 0 || location.Port > 65535 || (location.Scheme != "" && (location.Port == 0 || location.Path[0] != '/')) {
			t.Fatalf("%+v", location)
		}
		// The text form means the same place.
		if len(location.Path) > maxPathLength || !utf8.ValidString(location.Path) || strings.ContainsFunc(location.Path, isInvisible) {
			t.Fatalf("path %q", location.Path)
		}
		location.QueryRemoved, location.ParametersRemoved, location.PathTruncated = false, false, false
		again, reparsed, reason := NormaliseTarget(location.String(), ownDomains)
		if reason != "" || again != target || reparsed != location {
			t.Fatalf("%q becomes %+v, %+v, %q", location.String(), again, reparsed, reason)
		}
	})
}
