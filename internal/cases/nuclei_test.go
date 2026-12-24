package cases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

var ownDomains = []string{"example.com", "shop.example.com", "xn--bcher-kva.example"}

// newMapper returns the mapper of a server that does not offer tls.certificate, the only recipe that may be missing.
func newMapper(t testing.TB) *Mapper {
	t.Helper()
	return mapperWith(t, slices.DeleteFunc(recipes.All(), func(r recipes.Recipe) bool { return r.ID() == "tls.certificate" })...)
}

// newFullMapper returns the mapper of this version.
func newFullMapper(t testing.TB) *Mapper {
	t.Helper()
	return mapperWith(t, recipes.All()...)
}

func mapperWith(t testing.TB, offered ...recipes.Recipe) *Mapper {
	t.Helper()
	registry, err := recipes.NewRegistry(offered...)
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewMapper(registry)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// line returns a valid result with changes. A nil value removes the member.
func line(changes map[string]any) string {
	result := map[string]any{
		"template-id": "git-config", "info": map[string]any{"name": "Git", "severity": "medium"}, "type": "http",
		"host": "www.example.com", "url": "https://www.example.com", "matched-at": "https://www.example.com/.git/config",
		"timestamp": "2026-12-24T04:41:12Z", "matcher-status": true,
	}
	for k, v := range changes {
		result[k] = v
		if v == nil {
			delete(result, k)
		}
	}
	b, err := json.Marshal(result)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func read(t *testing.T, content string) *Upload {
	t.Helper()
	u, err := ReadNuclei(t.Context(), strings.NewReader(content), ownDomains)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestReadNuclei(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile("testdata/nuclei.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, string(content))
	want := &Upload{
		SHA256: evidence.DigestOf(content),
		Accepted: []AcceptedLine{
			{1, Finding{
				Source: "nuclei", SourceRuleID: "git-config", Title: "Git Configuration - Detect", Severity: evidence.SeverityMedium,
				Target:     Target{"www.example.com", "example.com"},
				MatchedAt:  Location{Scheme: "https", Host: "www.example.com", Port: 443, Path: "/.git/config"},
				ObservedAt: time.Date(2026, 12, 24, 4, 41, 12, 123456789, time.UTC), Type: "http",
			}},
			{2, Finding{
				Source: "nuclei", SourceRuleID: "ssh-detect", Title: "SSH Service - Detect", Severity: evidence.SeverityInfo,
				Target:     Target{"bastion.example.com", "example.com"},
				MatchedAt:  Location{Host: "bastion.example.com", Port: 22},
				ObservedAt: time.Date(2026, 12, 24, 4, 41, 13, 0, time.UTC), Type: "tcp",
			}},
			{3, Finding{
				Source: "nuclei", SourceRuleID: "ssl-issuer", Title: "Detect SSL Certificate Issuer", Severity: evidence.SeverityInfo,
				Target:     Target{"www.example.com", "example.com"},
				MatchedAt:  Location{Host: "www.example.com", Port: 443},
				ObservedAt: time.Date(2026, 12, 24, 4, 41, 14, 0, time.UTC), Type: "ssl",
			}},
		},
		Rejected: []RejectedLine{{4, ReasonNotAMatch}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// Every reason of section 3, in one file: a bad line has no effect on the others.
func TestRejectionReasons(t *testing.T) {
	t.Parallel()
	matched := func(at string) string { return line(map[string]any{"matched-at": at}) }
	tests := []struct {
		reason Reason // empty: accepted
		line   string
	}{
		{"", line(nil)},
		{ReasonInvalidJSON, `{"template-id":`},
		{ReasonInvalidJSON, `not JSON`},
		{ReasonInvalidJSON, `null`},
		{ReasonInvalidJSON, `[` + line(nil) + `]`},
		{ReasonInvalidJSON, line(nil) + line(nil)},
		{ReasonInvalidJSON, line(map[string]any{"matched-at": 1})},
		{ReasonInvalidJSON, line(map[string]any{"info": "x"})},
		{ReasonInvalidJSON, `{"matched-at":"a.example.com","matched-at":"b.example.com"}`},
		{ReasonInvalidJSON, "{\"matched-at\":\"a.example.com\",\"response\":\"\xff\"}"},
		{ReasonNotAMatch, line(map[string]any{"matcher-status": false})},
		{ReasonNotAMatch, line(map[string]any{"matcher-status": false, "matched-at": nil})},
		{"", line(map[string]any{"matcher-status": nil})},
		{ReasonMissingTarget, `{}`},
		{ReasonMissingTarget, line(map[string]any{"matched-at": nil, "host": nil, "url": nil})},
		{ReasonMissingTarget, matched("  ")},
		{ReasonInvalidHostname, matched("https://-/x")},
		{ReasonInvalidHostname, matched("/etc/passwd")},
		{ReasonIPTargetNotSupported, matched("https://192.0.2.1/x")},
		{ReasonOutsideDomains, matched("https://example.org/x")},
		{ReasonLineTooLong, line(map[string]any{"response": strings.Repeat("a", MaxUploadLineBytes)})},
		{"", line(map[string]any{"matched-at": nil})},
		{"", line(map[string]any{"matched-at": nil, "host": nil})},
		{"", line(nil)},
	}
	var lines []string
	seen := map[Reason]bool{ReasonHostnameQuotaExceeded: true} // TestLimitHostnames
	for _, tt := range tests {
		lines = append(lines, tt.line)
		seen[tt.reason] = true
	}
	for _, reason := range Reasons() {
		if !seen[reason] {
			t.Errorf("no line is rejected with %s", reason)
		}
	}
	u := read(t, strings.Join(lines, "\n"))
	got := map[int]Reason{}
	for _, a := range u.Accepted {
		got[a.Line] = ""
	}
	for _, r := range u.Rejected {
		got[r.Line] = r.Reason
	}
	if len(u.Accepted)+len(u.Rejected) != len(tests) {
		t.Errorf("%d accepted and %d rejected of %d lines", len(u.Accepted), len(u.Rejected), len(tests))
	}
	for i, tt := range tests {
		if reason, ok := got[i+1]; !ok || reason != tt.reason {
			t.Errorf("line %d: %q, want %q: %.100s", i+1, reason, tt.reason, tt.line)
		}
	}
}

func TestLimitHostnames(t *testing.T) {
	t.Parallel()
	at := func(host string) string { return line(map[string]any{"matched-at": host}) }
	content := strings.Join([]string{
		at("a.example.com"), at("known.example.com"), at("b.example.com"), at("a.example.com"), at("c.example.com"), "x", at("b.example.com"),
	}, "\n")
	known := func(hostname string) bool { return hostname == "known.example.com" }
	for _, tt := range []struct {
		allowed  int
		accepted []int
		rejected []RejectedLine
	}{
		{3, []int{1, 2, 3, 4, 5, 7}, []RejectedLine{{6, ReasonInvalidJSON}}},
		{1, []int{1, 2, 4}, []RejectedLine{{3, ReasonHostnameQuotaExceeded}, {5, ReasonHostnameQuotaExceeded}, {6, ReasonInvalidJSON}, {7, ReasonHostnameQuotaExceeded}}},
		{0, []int{2}, []RejectedLine{{1, ReasonHostnameQuotaExceeded}, {3, ReasonHostnameQuotaExceeded}, {4, ReasonHostnameQuotaExceeded},
			{5, ReasonHostnameQuotaExceeded}, {6, ReasonInvalidJSON}, {7, ReasonHostnameQuotaExceeded}}},
	} {
		u := read(t, content)
		u.LimitHostnames(known, tt.allowed)
		var accepted []int
		for _, a := range u.Accepted {
			accepted = append(accepted, a.Line)
		}
		if !slices.Equal(accepted, tt.accepted) || !slices.Equal(u.Rejected, tt.rejected) {
			t.Errorf("%d allowed: accepted %v, rejected %v", tt.allowed, accepted, u.Rejected)
		}
	}
}

func TestUploadLimits(t *testing.T) {
	t.Parallel()
	valid := line(nil)
	fill := func(size int) string { return valid[:len(valid)-1] + strings.Repeat(" ", size-len(valid)) + "}" }
	blank := func(size int) string { // lines of the longest size, and the rest
		full := strings.Repeat(" ", MaxUploadLineBytes-1) + "\n"
		return strings.Repeat(full, size/len(full)) + strings.Repeat(" ", size%len(full))
	}
	for _, tt := range []struct {
		name, content      string
		accepted, rejected int
		err                error
	}{
		{"empty file", "", 0, 0, nil},
		{"blank lines", "\n \r\n\n" + valid + "\r\n\n", 1, 0, nil},
		{"longest line", fill(MaxUploadLineBytes) + "\n" + valid, 2, 0, nil},
		{"longest line at the end", valid + "\n" + fill(MaxUploadLineBytes), 2, 0, nil},
		{"line one byte too long", fill(MaxUploadLineBytes+1) + "\n" + valid, 1, 1, nil},
		{"line one byte too long at the end", valid + "\n" + fill(MaxUploadLineBytes+1), 1, 1, nil},
		{"very long line", valid + "\n" + fill(5*MaxUploadLineBytes+7) + "\n" + valid + "\n", 2, 1, nil},
		{"most lines", strings.Repeat("{}\n", MaxUploadLines), 0, MaxUploadLines, nil},
		{"one line too many", strings.Repeat("{}\n", MaxUploadLines) + "x", 0, 0, ErrUploadTooManyLines},
		{"blank lines count", strings.Repeat("\n", MaxUploadLines+1), 0, 0, ErrUploadTooManyLines},
		{"largest file", valid + "\n" + blank(MaxUploadBytes-len(valid)-1), 1, 0, nil},
		{"one byte too large", valid + "\n" + blank(MaxUploadBytes-len(valid)), 0, 0, ErrUploadTooLarge},
		{"one line that is too large", strings.Repeat("a", MaxUploadBytes+1), 0, 0, ErrUploadTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, err := ReadNuclei(t.Context(), strings.NewReader(tt.content), ownDomains)
			if !errors.Is(err, tt.err) || (u == nil) != (tt.err != nil) {
				t.Fatalf("%v, %v", u, err)
			}
			if u == nil {
				return
			}
			if len(u.Accepted) != tt.accepted || len(u.Rejected) != tt.rejected {
				t.Errorf("%d accepted, %d rejected", len(u.Accepted), len(u.Rejected))
			}
			if u.SHA256 != evidence.DigestOf([]byte(tt.content)) {
				t.Error("wrong digest")
			}
			for _, r := range u.Rejected {
				if tt.name != "most lines" && r.Reason != ReasonLineTooLong {
					t.Errorf("rejected with %s", r.Reason)
				}
			}
		})
	}
}

// An endless upload ends at the limit.
func TestReadNucleiStopsAtTheLimit(t *testing.T) {
	t.Parallel()
	var read int
	endless := readerFunc(func(p []byte) (int, error) {
		read += len(p)
		return copy(p, bytes.Repeat([]byte("a"), len(p))), nil
	})
	if _, err := ReadNuclei(t.Context(), endless, ownDomains); !errors.Is(err, ErrUploadTooLarge) {
		t.Fatal(err)
	}
	if read > MaxUploadBytes+1 {
		t.Errorf("read %d bytes", read)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestReadNucleiPassesReadErrorsOn(t *testing.T) {
	t.Parallel()
	broken := errors.New("connection lost")
	u, err := ReadNuclei(t.Context(), io.MultiReader(strings.NewReader(line(nil)+"\n"), iotest.ErrReader(broken)), ownDomains)
	if u != nil || !errors.Is(err, broken) {
		t.Errorf("%v, %v", u, err)
	}
}

// A file that is not wanted any more costs no more than the line that is being read.
func TestReadNucleiStopsWithTheContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	var pieces int
	in := readerFunc(func(p []byte) (int, error) {
		if pieces++; pieces == 3 {
			cancel()
		}
		return copy(p, "{}\n"), nil
	})
	if u, err := ReadNuclei(ctx, in, ownDomains); u != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("%+v, %v", u, err)
	}
	if pieces > 4 {
		t.Errorf("%d more reads", pieces-3)
	}
}

// Windows tools put a byte order mark at the start of a file. It is part of the file, not of the first line.
func TestByteOrderMark(t *testing.T) {
	t.Parallel()
	const mark = "\ufeff"
	valid := line(nil)
	longest := valid[:len(valid)-1] + strings.Repeat(" ", MaxUploadLineBytes-len(valid)) + "}"
	for _, tt := range []struct {
		name, content string
		accepted      []int
		rejected      []RejectedLine
	}{
		{"before the first line", mark + valid + "\r\n" + valid, []int{1, 2}, nil},
		{"before a line of the longest size", mark + longest + "\n" + valid, []int{1, 2}, nil},
		{"before a blank line", mark + "\n" + valid, []int{2}, nil},
		{"alone", mark, nil, nil},
		{"incomplete", mark[:2], nil, []RejectedLine{{1, ReasonInvalidJSON}}},
		{"twice", mark + mark + valid, nil, []RejectedLine{{1, ReasonInvalidJSON}}},
		{"before another line", valid + "\n" + mark + valid, []int{1}, []RejectedLine{{2, ReasonInvalidJSON}}},
	} {
		u := read(t, tt.content)
		var accepted []int
		for _, a := range u.Accepted {
			accepted = append(accepted, a.Line)
		}
		if !slices.Equal(accepted, tt.accepted) || !slices.Equal(u.Rejected, tt.rejected) {
			t.Errorf("%s: accepted %v, rejected %v", tt.name, accepted, u.Rejected)
		}
		if u.SHA256 != evidence.DigestOf([]byte(tt.content)) {
			t.Errorf("%s: the digest is not that of the file", tt.name)
		}
	}
	blank := strings.Repeat(strings.Repeat(" ", 1023)+"\n", MaxUploadBytes/1024)
	if _, err := ReadNuclei(t.Context(), strings.NewReader(mark+blank[:MaxUploadBytes-len(mark)]), ownDomains); err != nil {
		t.Errorf("largest file: %v", err)
	}
	if _, err := ReadNuclei(t.Context(), strings.NewReader(mark+blank[:MaxUploadBytes-len(mark)+1]), ownDomains); !errors.Is(err, ErrUploadTooLarge) {
		t.Errorf("the mark does not count: %v", err)
	}
	broken := errors.New("connection lost")
	if u, err := ReadNuclei(t.Context(), io.MultiReader(strings.NewReader(mark[:1]), iotest.ErrReader(broken)), ownDomains); u != nil || !errors.Is(err, broken) {
		t.Errorf("%v, %v", u, err)
	}
}

func TestFindingFieldsAreNormalised(t *testing.T) {
	t.Parallel()
	accept := func(changes map[string]any) Finding {
		u := read(t, line(changes))
		if len(u.Accepted) != 1 {
			t.Fatalf("%v: %+v", changes, u.Rejected)
		}
		return u.Accepted[0].Finding
	}
	info := func(name, severity any) map[string]any {
		return map[string]any{"info": map[string]any{"name": name, "severity": severity}}
	}
	if got := accept(info(strings.Repeat("\u00e9", 201), "high")).Title; got != strings.Repeat("\u00e9", 200) {
		t.Errorf("title of %d characters", len([]rune(got)))
	}
	if got := accept(info(" a\x00b\nc\x1b ", "high")).Title; got != "a b c" {
		t.Errorf("title %q", got)
	}
	// What reorders text on the screen or cannot be seen goes; joiners, which some scripts need, stay.
	deceptive := "Git\u202egnp.exe\u200b\u2028next\u2029\u2066a\u2069\u200e\u200f\u061c\u2060\u00ad\ufeff b\u200cc\u200dd"
	f := accept(map[string]any{"template-id": deceptive, "type": deceptive, "info": map[string]any{"name": deceptive}})
	for _, got := range []string{f.Title, f.SourceRuleID, f.Type} {
		if want := "Gitgnp.exe next a b\u200cc\u200dd"; got != want {
			t.Errorf("text %q, want %q", got, want)
		}
	}
	for in, want := range map[string]evidence.Severity{
		"critical": evidence.SeverityCritical, "HIGH": evidence.SeverityHigh, " medium ": evidence.SeverityMedium,
		"low": evidence.SeverityLow, "info": evidence.SeverityInfo, "unknown": evidence.SeverityInfo, "": evidence.SeverityInfo, "severe": evidence.SeverityInfo,
	} {
		if got := accept(info("x", in)).Severity; got != want {
			t.Errorf("severity %q becomes %q", in, got)
		}
	}
	for _, in := range []any{nil, "", "yesterday", "2026-12-24", "0000-01-01T00:00:00Z", "9999-12-31T23:59:59-01:00"} {
		if got := accept(map[string]any{"timestamp": in}).ObservedAt; !got.IsZero() {
			t.Errorf("timestamp %v becomes %s", in, got)
		}
	}
	// The host that was scanned is a target, but not a place where something matched.
	if f := accept(map[string]any{"matched-at": nil}); f.Target.Hostname != "www.example.com" || !f.MatchedAt.IsZero() {
		t.Errorf("%+v", f)
	}
}

// Nothing that section 2 discards may survive, whether the line is accepted or not. What the database, the ledger
// and the log are given comes from these values.
func TestCanaryDoesNotSurvive(t *testing.T) {
	const canary = "CANARY-7f3a"
	var logged bytes.Buffer
	oldLog, oldSlog := log.Writer(), slog.Default()
	log.SetOutput(&logged)
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { log.SetOutput(oldLog); slog.SetDefault(oldSlog) })

	discarded := map[string]any{
		"request": canary, "response": canary, "curl-command": canary, "extracted-results": []string{canary},
		"interaction": map[string]any{"raw-request": canary}, "meta": map[string]any{"password": canary, canary: 1},
		"matcher-name": canary, "extractor-name": canary, "ip": canary, "path": canary, "template": canary, "template-url": canary,
		"template-path": canary, "template-encoded": canary, "issue_trackers": map[string]any{canary: map[string]any{"id": canary}},
		"req_url_pattern": canary, "fuzzing_method": canary, "fuzzing_parameter": canary, "fuzzing_position": canary,
		"analyzer_details": canary, "error": canary, "port": canary, "scheme": canary, "host": canary, "url": canary, "unknown": canary,
		"info": map[string]any{"name": "Git", "severity": canary, "description": canary, "author": []string{canary},
			"reference": []string{canary}, "metadata": map[string]any{canary: canary}},
		"timestamp":  canary,
		"matched-at": "https://" + canary + ":" + canary + "@www.example.com/.git/config?token=" + canary + "#" + canary,
	}
	with := func(changes map[string]any) string {
		all := map[string]any{}
		for _, m := range []map[string]any{discarded, changes} {
			for k, v := range m {
				all[k] = v
			}
		}
		return line(all)
	}
	content := strings.Join([]string{
		with(nil),
		with(map[string]any{"matched-at": "www.example.com:22", "type": "tcp"}),
		with(map[string]any{"matched-at": "https://www.example.com/app;jsessionid=" + canary + "/x%3Bsid=" + canary + "/.git/config;" + canary}),
		canary,
		`{"` + canary + `":`,
		`{"matched-at":["` + canary + `"]}`,
		`{"` + canary + `":1,"` + canary + `":1}`,
		with(map[string]any{"matcher-status": false}),
		with(map[string]any{"matched-at": canary + "://www.example.com"}),
		with(map[string]any{"matched-at": "https://" + canary + ".example.org/"}),
		with(map[string]any{"matched-at": "https://www.example.com:" + canary}),
		with(map[string]any{"matched-at": "https://[" + canary + "]/"}),
		with(map[string]any{"response": strings.Repeat(canary, MaxUploadLineBytes/len(canary)+1)}),
	}, "\n")
	u := read(t, content)
	if len(u.Accepted) != 3 || len(u.Rejected) != 10 {
		t.Fatalf("%d accepted, %d rejected", len(u.Accepted), len(u.Rejected))
	}

	var kept bytes.Buffer
	keep := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&kept, "%#v\n%+v\n%s\n", v, v, b)
	}
	keep(u)
	for _, a := range u.Accepted {
		mapping, err := newMapper(t).Nuclei(a.Finding)
		if err != nil {
			t.Fatal(err)
		}
		keep(mapping)
		keep(a.Finding.MatchedAt.String())
		keep(string(mapping.Params))
	}
	_, err := ReadNuclei(t.Context(), strings.NewReader(content+strings.Repeat("\n"+canary, MaxUploadLines)), ownDomains)
	if !errors.Is(err, ErrUploadTooManyLines) {
		t.Fatal(err)
	}
	fmt.Fprintf(&kept, "%v %#v", err, err)

	if s := kept.String(); strings.Contains(strings.ToLower(s), strings.ToLower(canary)) {
		t.Errorf("the canary survived: %s", s)
	}
	if logged.Len() > 0 {
		t.Errorf("something was logged: %s", &logged)
	}
	if !strings.Contains(kept.String(), "/.git/config") {
		t.Error("the check looked at nothing")
	}
}

func FuzzReadNuclei(f *testing.F) {
	content, err := os.ReadFile("testdata/nuclei.jsonl")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(content)
	for _, s := range []string{
		"", "\ufeff", "\ufeff{}\n{}", "\n\r\n", "{}", "null", "[]", `{"matched-at":"www.example.com"}` + "\n" + `{"host":"www.example.com:22","type":"tcp"}`,
		line(map[string]any{"matched-at": "https://a:b@WWW.EXAMPLE.COM.:8443/.env\x00?x#y"}),
		line(map[string]any{"matched-at": `https://www.example.com\@example.org/`}),
		line(map[string]any{"matched-at": "https://[2001:db8::1]:443/"}),
		"{\"matched-at\":\"\xff.example.com\"}",
	} {
		f.Add([]byte(s))
	}
	mapper := newMapper(f)
	f.Fuzz(func(t *testing.T, content []byte) {
		u, err := ReadNuclei(t.Context(), bytes.NewReader(content), ownDomains)
		if err != nil {
			if !errors.Is(err, ErrUploadTooLarge) && !errors.Is(err, ErrUploadTooManyLines) {
				t.Fatal(err)
			}
			return
		}
		// Every line that is not blank has exactly one result.
		lines, results := bytes.Split(bytes.TrimPrefix(content, []byte("\ufeff")), []byte("\n")), map[int]bool{}
		for _, r := range u.Rejected {
			results[r.Line] = true
			if !slices.Contains(Reasons(), r.Reason) {
				t.Fatalf("reason %q", r.Reason)
			}
		}
		for _, a := range u.Accepted {
			results[a.Line] = true
			checkAccepted(t, mapper, a.Finding)
		}
		if len(results) != len(u.Accepted)+len(u.Rejected) {
			t.Fatal("a line has two results")
		}
		for i, l := range lines {
			if results[i+1] != (len(bytes.TrimSpace(l)) > 0) {
				t.Fatalf("line %d: result %v", i+1, results[i+1])
			}
		}
	})
}

// checkAccepted checks what holds for every accepted finding.
func checkAccepted(t *testing.T, mapper *Mapper, f Finding) {
	t.Helper()
	if err := evidence.CheckHostname(f.Target.Hostname); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ownDomains, f.Target.Domain) || !strings.HasSuffix("."+f.Target.Hostname, "."+f.Target.Domain) {
		t.Fatalf("%q is not under %q", f.Target.Hostname, f.Target.Domain)
	}
	for _, s := range []string{f.Title, f.SourceRuleID, f.Type, f.MatchedAt.String()} {
		if strings.ContainsAny(s, "\x00\n\r") {
			t.Fatalf("control character in %q", s)
		}
	}
	mapping, err := mapper.Nuclei(f)
	if err != nil {
		t.Fatal(err)
	}
	if mapping.Verifiable() != (len(mapping.Params) > 0) || mapping.Verifiable() != (mapping.Recipe.ID != "") {
		t.Fatalf("%+v", mapping)
	}
}
