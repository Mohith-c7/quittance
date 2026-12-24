package cases

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
)

// Files that are damaged, hostile or written by other tools. Every line that is not blank has one result, and only
// the damaged line is lost.
func TestReadNucleiHostileLines(t *testing.T) {
	t.Parallel()
	valid := line(nil)
	nested := func(depth int) string {
		return `{"matched-at":"www.example.com","meta":` + strings.Repeat("[", depth) + strings.Repeat("]", depth) + `}`
	}
	var members strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&members, `"m%d":0,`, i)
	}
	for _, tt := range []struct {
		name, line string
		reason     Reason
	}{
		{"byte order mark", "\ufeff" + valid, ReasonInvalidJSON},
		{"NUL before the object", "\x00" + valid, ReasonInvalidJSON},
		{"carriage return in the middle", valid + "\r" + valid, ReasonInvalidJSON},
		{"deep nesting in a discarded member", nested(5000), ""},
		{"nesting without end", nested(MaxUploadLineBytes/2 - 100), ReasonInvalidJSON},
		{"many discarded members", `{` + members.String() + `"matched-at":"www.example.com"}`, ""},
		{"many members, one of them twice", `{` + members.String() + `"m1":0,"matched-at":"www.example.com"}`, ReasonInvalidJSON},
		{"the same name written with an escape", `{"matched-at":"www.example.com","matched-\u0061t":"example.org"}`, ReasonInvalidJSON},
		{"a kept name written with an escape", `{"matched-\u0061t":"www.example.com"}`, ""},
		{"a discarded name twice", `{"matched-at":"www.example.com","x":{"a":1,"a":2}}`, ReasonInvalidJSON},
		{"names in another case", `{"Matched-At":"www.example.com","HOST":"www.example.com"}`, ReasonMissingTarget},
		{"underscores for hyphens", `{"matched_at":"www.example.com"}`, ReasonMissingTarget},
		{"half a surrogate pair", `{"matched-at":"www.example.com","info":{"name":"\ud800"}}`, ReasonInvalidJSON},
		{"null for every member", `{"matched-at":null,"host":null,"url":null,"info":null,"type":null}`, ReasonMissingTarget},
		{"null for the info", `{"matched-at":"www.example.com","info":null}`, ""},
		{"text for the status", `{"matched-at":"www.example.com","matcher-status":"false"}`, ReasonInvalidJSON},
		{"a match of a template that did not match", `{"matched-at":"www.example.com","matcher-status":false}`, ReasonNotAMatch},
		{"a target that is not text", `{"matched-at":{"host":"www.example.com"}}`, ReasonInvalidJSON},
		{"only white space of Unicode around", "\u00a0" + valid, ReasonInvalidJSON},
		{"a comment", valid + " // x", ReasonInvalidJSON},
	} {
		u := read(t, valid+"\r\n"+tt.line+"\n"+valid)
		var got Reason
		switch {
		case len(u.Accepted)+len(u.Rejected) != 3:
			t.Errorf("%s: %d accepted, %v", tt.name, len(u.Accepted), u.Rejected)
			continue
		case len(u.Rejected) == 1 && u.Rejected[0].Line == 2:
			got = u.Rejected[0].Reason
		case len(u.Rejected) > 0:
			t.Errorf("%s: other lines are rejected: %v", tt.name, u.Rejected)
			continue
		}
		if got != tt.reason {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.reason)
		}
	}
}

// What the caller's reader returns at a time makes no difference.
func TestReadNucleiInSmallPieces(t *testing.T) {
	t.Parallel()
	long := line(map[string]any{"response": strings.Repeat("a", MaxUploadLineBytes)})
	content := line(nil) + "\n\n" + long + "\n" + line(map[string]any{"matcher-status": false}) + "\r\n" + line(map[string]any{"matched-at": "b.example.com:22"})
	want := read(t, content)
	if len(want.Accepted) != 2 || len(want.Rejected) != 2 {
		t.Fatalf("%+v", want)
	}
	for name, got := range map[string]func() (*Upload, error){
		"one byte": func() (*Upload, error) {
			return ReadNuclei(t.Context(), iotest.OneByteReader(strings.NewReader(content)), ownDomains)
		},
		"half": func() (*Upload, error) {
			return ReadNuclei(t.Context(), iotest.HalfReader(strings.NewReader(content)), ownDomains)
		},
		"end with data": func() (*Upload, error) {
			return ReadNuclei(t.Context(), iotest.DataErrReader(strings.NewReader(content)), ownDomains)
		},
		"from the string": func() (*Upload, error) { return ReadNuclei(t.Context(), strings.NewReader(content), ownDomains) },
	} {
		if u, err := got(); err != nil || !reflect.DeepEqual(u, want) {
			t.Errorf("%s: %+v, %v", name, u, err)
		}
	}
	// A reader that fails after a complete last line loses the file: nobody knows what was missing.
	broken := errors.New("connection lost")
	if u, err := ReadNuclei(t.Context(), iotest.DataErrReader(&failing{strings.NewReader(content), broken}), ownDomains); u != nil || !errors.Is(err, broken) {
		t.Errorf("%v, %v", u, err)
	}
}

type failing struct {
	r   *strings.Reader
	err error
}

func (f *failing) Read(p []byte) (int, error) {
	if f.r.Len() == 0 {
		return 0, f.err
	}
	return f.r.Read(p)
}

// The line limit does not count the empty text after the last line feed, and applies whatever the lines contain.
func TestLineLimitBoundary(t *testing.T) {
	t.Parallel()
	valid := line(nil) + "\n"
	for _, tt := range []struct {
		name, content string
		err           error
	}{
		{"last line with a line feed", strings.Repeat("\n", MaxUploadLines-1) + valid, nil},
		{"last line without a line feed", strings.Repeat("\n", MaxUploadLines-1) + strings.TrimSpace(valid), nil},
		{"one blank line more", strings.Repeat("\n", MaxUploadLines-1) + valid + "\n", ErrUploadTooManyLines},
		{"one space more", strings.Repeat("\n", MaxUploadLines-1) + valid + " ", ErrUploadTooManyLines},
		{"a valid line more", strings.Repeat("\n", MaxUploadLines) + valid, ErrUploadTooManyLines},
	} {
		u, err := ReadNuclei(t.Context(), strings.NewReader(tt.content), ownDomains)
		if !errors.Is(err, tt.err) || (err == nil && (len(u.Accepted) != 1 || u.Accepted[0].Line != MaxUploadLines)) {
			t.Errorf("%s: %+v, %v", tt.name, u, err)
		}
	}
}

// Targets that are written to look like a host of the organisation, and secrets in every part of a URL that is not
// kept.
func TestDeceptiveTargets(t *testing.T) {
	t.Parallel()
	const secret = "s3cret"
	for in, want := range map[string]Reason{
		"https://www.example.com:s3cret@example.org/":     ReasonOutsideDomains,
		"https://www.example.com%2f@example.org/":         ReasonOutsideDomains,
		"https://example.org/https://www.example.com/":    ReasonOutsideDomains,
		"https://example.org?@www.example.com/":           ReasonOutsideDomains,
		"https://example.org#@www.example.com/":           ReasonOutsideDomains,
		"https://example.org\uff0fwww.example.com/":       ReasonInvalidHostname,
		"https://example.org\uff03.example.com/":          ReasonInvalidHostname,
		"https://www.example.com\u2028.example.org/":      ReasonInvalidHostname,
		"https://www.example.com\x00.example.org/":        ReasonInvalidHostname,
		"https://www.example.com%00.example.org/":         ReasonInvalidHostname,
		"https://www.exam\tple.com/":                      ReasonInvalidHostname,
		"https://www.example.com\n/":                      ReasonInvalidHostname,
		"https://user:s3cret/x@www.example.com/":          ReasonInvalidHostname,
		"https://[::ffff:192.0.2.1]/":                     ReasonIPTargetNotSupported,
		"https://[fe80::1%25eth0]/":                       ReasonIPTargetNotSupported,
		"https://[v1.x]/":                                 ReasonInvalidHostname,
		"https://\uff11\uff19\uff12.0.2.1/":               ReasonIPTargetNotSupported,
		"https://0x7f.1/":                                 ReasonInvalidHostname,
		"https://www.example.com:-1/":                     ReasonInvalidHostname,
		"https://www.example.com:\uff18\uff10/":           ReasonInvalidHostname,
		"https://www.example.com: 80/":                    ReasonInvalidHostname,
		"https://www.example.com:18446744073709551696/":   ReasonInvalidHostname,
		"https:/www.example.com/":                         ReasonInvalidHostname,
		"https:\\\\www.example.com/":                      ReasonInvalidHostname,
		"javascript://www.example.com/":                   ReasonInvalidHostname,
		"https://example.com.evil.example/":               ReasonOutsideDomains,
		"evil-example.com":                                ReasonOutsideDomains,
		"evil\u3002example\u3002org":                      ReasonOutsideDomains,
		"https://www.example.com../":                      ReasonInvalidHostname,
		"https://ex\u0430mple.com/" /* Cyrillic a */ :     ReasonOutsideDomains,
		"https://" + strings.Repeat("a.", 200) + "x.com/": ReasonInvalidHostname,
	} {
		if target, location, reason := NormaliseTarget(in, ownDomains); reason != want || target != (Target{}) || !location.IsZero() {
			t.Errorf("%q: %+v, %+v, %q, want %q", in, target, location, reason, want)
		}
	}
	for _, in := range []string{
		"https://s3cret@www.example.com/a", "https://s3cret:s3cret@www.example.com/a", "https://x@s3cret@www.example.com:443/a",
		"https://www.example.com/a?s3cret", "https://www.example.com/a?x=1?s3cret#s3cret", "https://www.example.com/a#s3cret?s3cret",
		"HTTPS://s3cret%40x:@WWW\u3002example\uff0ecom./a?#s3cret",
	} {
		target, location, reason := NormaliseTarget(in, ownDomains)
		if reason != "" || target.Hostname != "www.example.com" || location.String() != "https://www.example.com/a" {
			t.Errorf("%q: %+v, %s, %q", in, target, location, reason)
		}
		if strings.Contains(fmt.Sprintf("%#v %#v", target, location), secret) {
			t.Errorf("%q: the secret survived in %#v", in, location)
		}
	}
}

// Every mapping can be recorded in the ledger as it is, and the recipe gives the same bytes again: the parameters of
// the observations are compared with those of the case.
func TestParametersAreStable(t *testing.T) {
	t.Parallel()
	mapper := newMapper(t)
	for _, path := range []string{
		"/.git/config", "/a b/.git/config", `/a"b\c/.git/config`, "/<&>/.git/config", "/\u00fc\u2028\U0001f600/.git/config",
		"/%7Euser/.git/config", "/%E2%80%A8/.git/config", "/" + strings.Repeat("&", 499) + "/.git/config",
	} {
		_, location, reason := NormaliseTarget("https://www.example.com"+path, ownDomains)
		if reason != "" {
			t.Errorf("%q: %s", path, reason)
			continue
		}
		m, err := mapper.Nuclei(Finding{Type: "http", SourceRuleID: "git-config", MatchedAt: location})
		if err != nil || !m.Verifiable() {
			t.Errorf("%.60q: %+v, %v", path, m, err)
			continue
		}
		var params struct{ Path string }
		if err := json.Unmarshal(m.Params, &params); err != nil || params.Path != path {
			t.Errorf("%.60q is checked as %.60q, %v", path, params.Path, err)
		}
		if again, err := mapper.path.CanonicalParams(m.Params); err != nil || string(again) != string(m.Params) {
			t.Errorf("%s becomes %s, %v", m.Params, again, err)
		}
		entry := &evidence.CaseEvent{
			Hostname: "www.example.com", CaseID: evidencetest.ID("case"), Fingerprint: evidence.DigestOf([]byte("case")),
			Event: evidence.CaseCreated, To: evidence.StateNew, Source: SourceNuclei, Severity: evidence.SeverityLow,
			Recipe: &m.Recipe, Params: jsontext.Value(m.Params),
			EntryHeader: evidence.EntryHeader{
				Ledger:     evidence.Position{OrgID: evidencetest.ID("org"), Seq: 2, PrevEntryHash: evidence.DigestOf([]byte("previous"))},
				RecordedAt: evidence.At(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)), Actor: evidencetest.User("analyst"),
			},
		}
		if err := entry.Validate(); err != nil {
			t.Errorf("%.60q: %v", path, err)
		}
	}
}

// The recipe allows a path of 512 bytes and a pattern of 256. Which characters they are must not matter.
func TestLargestManualCheckIsAccepted(t *testing.T) {
	t.Parallel()
	mapper := newMapper(t)
	for _, c := range []string{"a", "é", "<", "&"} {
		path := HTTPPath{Scheme: "https", Path: "/" + strings.Repeat(c, 510/len(c))}
		m, err := mapper.PathContaining(path, strings.Repeat(c, 256/len(c)))
		if err != nil || !m.Verifiable() {
			t.Errorf("%q: %s %s, %v", c, m.Cause, m.Detail, err)
		}
	}
}

func TestPortBoundaries(t *testing.T) {
	t.Parallel()
	mapper := newMapper(t)
	for port, ok := range map[int]bool{-1: false, 0: false, 1: true, 80: true, 65535: true, 65536: false} {
		if m, err := mapper.Port(port); err != nil || m.Verifiable() != ok {
			t.Errorf("port %d: %+v, %v", port, m, err)
		}
	}
	for _, port := range []int{1, 65535} {
		u := read(t, line(map[string]any{"type": "tcp", "template-id": "mysql-detect", "matched-at": fmt.Sprintf("www.example.com:%d", port)}))
		if m, err := mapper.Nuclei(u.Accepted[0].Finding); err != nil || !strings.HasPrefix(string(m.Params), fmt.Sprintf(`{"port":%d,`, port)) {
			t.Errorf("port %d: %s, %v", port, m.Params, err)
		}
	}
}

// Titles are cut at 200 characters, and the fingerprint is that of the stored title.
func TestLongTitles(t *testing.T) {
	t.Parallel()
	org, err := evidence.ParseID(testOrg)
	if err != nil {
		t.Fatal(err)
	}
	finding := func(title string) Finding {
		return read(t, line(map[string]any{"type": "ssl", "info": map[string]any{"name": title}})).Accepted[0].Finding
	}
	prefix := strings.Repeat("\U0001f600", 199)
	for in, want := range map[string]string{
		prefix + "ab": prefix + "a", prefix + " b": prefix, prefix + "a": prefix + "a", "\x00\x01 ": "", " \u00a0x\u2003": "x",
	} {
		if got := finding(in).Title; got != want {
			t.Errorf("%d characters become %d", len([]rune(in)), len([]rune(got)))
		}
	}
	a, b := finding(prefix+"a"), finding(prefix+"abc")
	if Fingerprint(org, a, Unverifiable()) != Fingerprint(org, b, Unverifiable()) {
		t.Error("the part of a title that is not stored changes the fingerprint")
	}
}

// No two different checks and no two different claims share a fingerprint, and a claim never has that of a check.
func TestFingerprintsDoNotCollide(t *testing.T) {
	t.Parallel()
	mapper := newFullMapper(t)
	org, other := evidencetest.ID("org"), evidencetest.ID("other")
	seen := map[evidence.Digest]string{}
	for _, id := range []evidence.ID{org, other} {
		for _, host := range []string{"example.com", "www.example.com", "shop.example.com"} {
			for _, kind := range []string{"tcp", "http", "ssl", "dns"} {
				for _, template := range []string{"git-config", "phpinfo-files", "mysql-detect", "expired-ssl", "detect-dangling-cname", "x"} {
					for _, port := range []string{"80", "443", "8443"} {
						f := nucleiFinding(t, kind, template, "https://"+host+":"+port+"/.git/config")
						f.Title = kind // so that claims differ where the document says they may
						m, err := mapper.Nuclei(f)
						if err != nil {
							t.Fatal(err)
						}
						what := fmt.Sprint(id, host, m.Recipe, string(m.Params))
						if !m.Verifiable() {
							what = fmt.Sprint(id, host, template, kind, port)
						}
						digest := Fingerprint(id, f, m)
						if before, ok := seen[digest]; ok && before != what {
							t.Errorf("%s has the fingerprint of %s", what, before)
						}
						seen[digest] = what
					}
				}
			}
		}
	}
	distinct := map[string]bool{}
	for _, what := range seen {
		distinct[what] = true
	}
	if len(distinct) != len(seen) {
		t.Errorf("%d fingerprints for %d things", len(seen), len(distinct))
	}
}

func TestLimitHostnamesEdges(t *testing.T) {
	t.Parallel()
	never := func(string) bool { return false }
	(&Upload{}).LimitHostnames(never, 0)
	u := read(t, line(nil))
	u.LimitHostnames(never, -1) // more host names than the quota, which can have been lowered
	if len(u.Accepted) != 0 || !slices.Equal(u.Rejected, []RejectedLine{{1, ReasonHostnameQuotaExceeded}}) {
		t.Errorf("%+v", u)
	}
}

// One mapper and one list of domains serve all requests.
func TestConcurrentIntake(t *testing.T) {
	t.Parallel()
	mapper, content := newMapper(t), line(nil)+"\n"+line(map[string]any{"type": "tcp", "template-id": "telnet-detect", "matched-at": "b\u00fccher.example:22"})+"\nx"
	want := read(t, content)
	domains := slices.Clone(ownDomains)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 50 {
				u, err := ReadNuclei(t.Context(), strings.NewReader(content), domains)
				if err != nil || !reflect.DeepEqual(u, want) {
					t.Errorf("%+v, %v", u, err)
					return
				}
				for i, params := range []string{gitParams, `{"port":22,"controlPorts":[80,443]}`} {
					if m, err := mapper.Nuclei(u.Accepted[i].Finding); err != nil || string(m.Params) != params {
						t.Errorf("%s, %v", m.Params, err)
						return
					}
				}
			}
		})
	}
	wg.Wait()
	if !slices.Equal(domains, ownDomains) {
		t.Errorf("the domains were changed: %q", domains)
	}
}

// A pattern that is not valid UTF-8 cannot stand in the parameters. Checking for another one instead would let a
// check that looks for the wrong thing report that the exposure is gone.
func TestInvalidTextIsNotReplaced(t *testing.T) {
	t.Parallel()
	mapper := newMapper(t)
	for name, do := range map[string]func() (Mapping, error){
		"pattern": func() (Mapping, error) { return mapper.PathContaining(HTTPPath{Scheme: "https", Path: "/x"}, "a\xffb") },
		"path":    func() (Mapping, error) { return mapper.PathContaining(HTTPPath{Scheme: "https", Path: "/x\xff"}, "ab") },
	} {
		if m, err := do(); err == nil && m.Verifiable() {
			t.Errorf("%s: the check is %s", name, m.Params)
		}
	}
}
