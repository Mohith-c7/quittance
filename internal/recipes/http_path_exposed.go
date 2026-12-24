package recipes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

const (
	maxPathBytes    = 512
	maxPatternBytes = 256
	maxExpectStatus = 5
	maxBodyBytes    = 1 << 20
	maxHeaderFact   = 200
	// maxRegexProgram bounds the compiled pattern. RE2 matching is linear in the body times the program, but
	// patterns of the same size differ in cost, and accepted ones have taken about 6 seconds for 1 MiB (ADR
	// 0006). The limit only keeps the usual cost low; what bounds a match is that it stops with the context
	// of the job (contextRuneReader). The largest pattern of finding-mapping.md has 71.
	maxRegexProgram = 100
	// matchCheckInterval is the number of characters matched between two looks at the context.
	matchCheckInterval = 1024
)

var matcherID = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)

// httpPathExposedV1 observes whether a path returns a kind of content without authentication (recipes.md,
// section 4).
type httpPathExposedV1 struct{}

type httpPathExposedParams struct {
	Scheme       string      `json:"scheme"`
	Port         int         `json:"port"`
	Path         string      `json:"path"`
	ExpectStatus []int       `json:"expectStatus"`
	Matcher      httpMatcher `json:"matcher"`
	ControlPorts []int       `json:"controlPorts"`

	re *regexp.Regexp // nil if the matcher is of the kind "contains"
}

type httpMatcher struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
}

func (httpPathExposedV1) ID() string   { return "http.path_exposed" }
func (httpPathExposedV1) Version() int { return 1 }

func (httpPathExposedV1) Reasons() []Reason {
	return append(addressReasons(), ReasonContentMatched, ReasonMarkerAbsent, ReasonAccessDenied, ReasonNotFound, ReasonRedirect,
		ReasonStatusMismatch, ReasonRateLimited, ReasonServerError, ReasonTLSError, ReasonProtocolError)
}

func (httpPathExposedV1) parse(data []byte) (httpPathExposedParams, error) {
	var raw struct {
		Scheme       string       `json:"scheme"`
		Port         *int         `json:"port"`
		Path         string       `json:"path"`
		ExpectStatus []int        `json:"expectStatus"`
		Matcher      *httpMatcher `json:"matcher"`
		ControlPorts *[]int       `json:"controlPorts"`
	}
	fail := func(field, problem string) (httpPathExposedParams, error) {
		return httpPathExposedParams{}, &ParamError{field, problem}
	}
	if err := decodeStrict(data, &raw); err != nil {
		return httpPathExposedParams{}, err
	}
	p := httpPathExposedParams{Scheme: raw.Scheme, Path: raw.Path, ExpectStatus: raw.ExpectStatus}
	switch raw.Scheme {
	case "https":
		p.Port = 443
	case "http":
		p.Port = 80
	default:
		return fail("scheme", "must be https or http")
	}
	if raw.Port != nil {
		p.Port = *raw.Port
	}
	if err := checkPort("port", p.Port); err != nil {
		return httpPathExposedParams{}, err
	}
	if problem := checkPath(p.Path); problem != "" {
		return fail("path", problem)
	}

	if n := len(p.ExpectStatus); n < 1 || n > maxExpectStatus {
		return fail("expectStatus", fmt.Sprintf("must have 1 to %d codes", maxExpectStatus))
	}
	slices.Sort(p.ExpectStatus)
	for i, code := range p.ExpectStatus {
		if code < 200 || code > 299 {
			return fail("expectStatus", "codes must be between 200 and 299")
		}
		if i > 0 && code == p.ExpectStatus[i-1] {
			return fail("expectStatus", "a code is listed twice")
		}
	}

	if raw.Matcher == nil {
		return fail("matcher", "is required")
	}
	p.Matcher = *raw.Matcher
	if !matcherID.MatchString(p.Matcher.ID) {
		return fail("matcher.id", "must be 1 to 64 lowercase letters, digits, dots, hyphens or underscores")
	}
	if n := len(p.Matcher.Pattern); n < 1 || n > maxPatternBytes {
		return fail("matcher.pattern", fmt.Sprintf("must have 1 to %d bytes", maxPatternBytes))
	}
	switch p.Matcher.Kind {
	case "contains":
	case "regex":
		re, err := compilePattern(p.Matcher.Pattern)
		if err != nil {
			return fail("matcher.pattern", err.Error())
		}
		p.re = re
	default:
		return fail("matcher.kind", "must be contains or regex")
	}

	var err error
	p.ControlPorts, err = normaliseControlPorts(raw.ControlPorts, p.Port)
	return p, err
}

func compilePattern(pattern string) (*regexp.Regexp, error) {
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, errors.New("is not a valid RE2 regular expression")
	}
	prog, err := syntax.Compile(parsed.Simplify())
	if err != nil {
		return nil, errors.New("is not a valid RE2 regular expression")
	}
	if len(prog.Inst) > maxRegexProgram {
		return nil, errors.New("is too complex")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, errors.New("is not a valid RE2 regular expression")
	}
	if re.MatchString("") {
		// It would match every body, which leaves the status code alone to decide.
		return nil, errors.New("matches empty content")
	}
	return re, nil
}

// checkPath returns what is wrong with a path. The rules hold after percent-decoding, once or repeatedly:
// %2e%2e is a parent segment for a server just as .. is, and %252e%252e for a server behind a proxy that
// decodes too.
func checkPath(path string) string {
	switch {
	case !strings.HasPrefix(path, "/"):
		return "must start with /"
	case len(path) > maxPathBytes:
		return fmt.Sprintf("must have at most %d bytes", maxPathBytes)
	}
	if _, err := url.PathUnescape(path); err != nil {
		return "has an invalid percent-encoding"
	}
	for {
		if problem := checkDecodedPath(path); problem != "" {
			return problem
		}
		next := decodeEscapes(path)
		if next == path {
			return "" // Nothing is left that a server could decode.
		}
		path = next // Shorter each time.
	}
}

// decodeEscapes decodes the valid percent-encodings once and leaves everything else as it is. Decoding can
// give a percent sign that begins no encoding, as in /100%25; it must not keep the rest from being judged.
func decodeEscapes(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if c, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(c))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func checkDecodedPath(path string) string {
	if strings.ContainsAny(path, "?#") {
		return "must not contain ? or #, encoded or not"
	}
	if strings.ContainsFunc(path, unicode.IsControl) {
		return "must not contain control characters"
	}
	for segment := range strings.FieldsFuncSeq(path, func(r rune) bool { return r == '/' || r == '\\' }) {
		// Some servers remove a path parameter first and then read "..;x" as a parent segment.
		if name, _, _ := strings.Cut(segment, ";"); name == ".." {
			return "must not contain a .. segment"
		}
	}
	return ""
}

// escapePath percent-encodes the bytes that cannot stand in a request line and leaves existing encodings
// alone, so that the server receives the path as the parameters state it.
func escapePath(path string) string {
	var b strings.Builder
	for _, c := range []byte(path) {
		if c <= ' ' || c >= 0x7f || strings.IndexByte("\"<>\\^`{|}", c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func (r httpPathExposedV1) CanonicalParams(params []byte) ([]byte, error) {
	p, err := r.parse(params)
	if err != nil {
		return nil, err
	}
	return encodeCanonical(p)
}

func (r httpPathExposedV1) Run(ctx context.Context, env *Env, target string, params []byte) (Result, error) {
	p, err := r.parse(params)
	if err != nil {
		return Result{}, err
	}
	if err := checkTarget("target", target); err != nil {
		return Result{}, err
	}
	return env.run(ctx, func(ctx context.Context, res *Result) {
		env.checkAddresses(ctx, res, target, p.Port, p.ControlPorts, func(ctx context.Context, addr netip.AddrPort) probeResult {
			return probeHTTP(ctx, env, target, p, addr)
		})
	}), nil
}

func probeHTTP(ctx context.Context, env *Env, target string, p httpPathExposedParams, addr netip.AddrPort) probeResult {
	resp, err := env.get(ctx, addr, target, p.Scheme, p.Path, maxBodyBytes)
	if err != nil {
		return classifyHTTPError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }() // Nothing depends on the rest of the body.

	facts := httpFacts(resp)
	outcome, reason, decided := classifyStatus(resp.StatusCode, p.ExpectStatus)
	if !decided {
		outcome, reason, facts.Body = env.matchBody(ctx, resp, p)
	}
	return probeResult{outcome: outcome, reason: reason, http: facts}
}

// get sends the one request of section 4 to one address. The caller closes the body.
func (e *Env) get(ctx context.Context, addr netip.AddrPort, target, scheme, path string, maxBody int64) (*http.Response, error) {
	client, err := e.guard.HTTPClient(addr, target, netguard.Limits{
		ConnectTimeout:        e.timeouts.Connect,
		TLSHandshakeTimeout:   e.timeouts.TLSHandshake,
		ResponseHeaderTimeout: e.timeouts.ResponseHeader,
		MaxResponseBytes:      maxBody,
		MaxDecompressedBytes:  maxBody,
	}, netguard.ObserveCertificate)
	if err != nil {
		return nil, err
	}
	req, err := e.newRequest(ctx, target, scheme, path, addr.Port())
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

// httpFacts returns the facts that need no look at the body.
func httpFacts(resp *http.Response) *HTTPFacts {
	facts := &HTTPFacts{
		Status:        resp.StatusCode,
		ContentType:   headerFact(resp.Header.Get("Content-Type")),
		ContentLength: headerFact(resp.Header.Get("Content-Length")),
		Server:        headerFact(resp.Header.Get("Server")),
		TLS:           tlsFacts(resp.TLS),
	}
	if resp.StatusCode >= 300 && resp.StatusCode <= 399 {
		// Only http and https have a host to record; anything else is text chosen by the server.
		loc, err := resp.Location()
		if err == nil && (loc.Scheme == "http" || loc.Scheme == "https") {
			facts.LocationScheme, facts.LocationHost = loc.Scheme, headerFact(loc.Host)
		}
	}
	return facts
}

func (e *Env) newRequest(ctx context.Context, target, scheme, path string, port uint16) (*http.Request, error) {
	decoded, err := url.PathUnescape(path)
	if err != nil {
		return nil, err
	}
	u := &url.URL{Scheme: scheme, Host: target, Path: decoded, RawPath: escapePath(path)}
	if (scheme == "https" && port != 443) || (scheme == "http" && port != 80) {
		u.Host = net.JoinHostPort(target, strconv.Itoa(int(port)))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", e.userAgent)
	req.Header.Set("Accept", "*/*")
	return req, nil
}

func classifyHTTPError(ctx context.Context, err error) probeResult {
	var tlsErr *netguard.TLSError
	if errors.As(err, &tlsErr) {
		return probeResult{outcome: Inconclusive, reason: ReasonTLSError}
	}
	switch dialFailure(err) {
	case netguard.DialRefused:
		return probeResult{outcome: NotExposed, reason: ReasonConnectionRefused}
	case netguard.DialUnreachable:
		return probeResult{outcome: Inconclusive, reason: ReasonHostUnreachable}
	case netguard.DialNoFamily:
		return probeResult{outcome: Inconclusive, reason: ReasonAddressFamilyUnavailable}
	case netguard.DialTimeout:
		if ctx.Err() == nil {
			return probeResult{connectTimedOut: true}
		}
	}
	return probeResult{outcome: Inconclusive, reason: ReasonProtocolError}
}

// classifyStatus applies the rows of the outcome table that need only the status. decided is false if the
// body has to be matched.
func classifyStatus(code int, expect []int) (outcome Outcome, reason Reason, decided bool) {
	switch {
	case slices.Contains(expect, code):
		return "", "", false
	case code == 401 || code == 403:
		return NotExposed, ReasonAccessDenied, true
	case code == 404 || code == 410:
		return NotExposed, ReasonNotFound, true
	case code == 429:
		return Inconclusive, ReasonRateLimited, true
	case code >= 300 && code <= 399:
		return NotExposed, ReasonRedirect, true
	case code >= 200 && code <= 499:
		return NotExposed, ReasonStatusMismatch, true
	case code >= 500 && code <= 599:
		return Inconclusive, ReasonServerError, true
	}
	return Inconclusive, ReasonProtocolError, true
}

// matchBody reads at most 1 MiB and matches it in memory. The body goes no further than this function.
func (e *Env) matchBody(ctx context.Context, resp *http.Response, p httpPathExposedParams) (Outcome, Reason, *BodyFacts) {
	body, err := io.ReadAll(resp.Body)
	truncated := errors.Is(err, netguard.ErrResponseTooLarge)
	if err != nil && !truncated {
		return Inconclusive, ReasonProtocolError, nil
	}
	var matched bool
	if p.re == nil {
		matched = bytes.Contains(body, []byte(p.Matcher.Pattern))
	} else if matched, err = e.matchRegexp(ctx, p.re, body); err != nil {
		return Inconclusive, ReasonProtocolError, nil // The job ran out of time.
	}
	facts := &BodyFacts{
		Length: len(body), SHA256: hexSHA256(body), Truncated: truncated,
		MatcherID: p.Matcher.ID, Matched: matched,
	}
	switch {
	case facts.Matched:
		return Exposed, ReasonContentMatched, facts
	case truncated, len(netguard.ContentCodings(resp.Header)) > 0:
		// The marker may be in the part, or under the encoding, that was not read.
		return Inconclusive, ReasonProtocolError, facts
	}
	return NotExposed, ReasonMarkerAbsent, facts
}

// matchRegexp matches within the time of the job. The slots leave part of the machine to other work,
// whatever the patterns and the bodies are.
func (e *Env) matchRegexp(ctx context.Context, re *regexp.Regexp, body []byte) (bool, error) {
	select {
	case e.matchSlots <- struct{}{}:
		defer func() { <-e.matchSlots }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	r := &contextRuneReader{ctx: ctx, r: bytes.NewReader(body)}
	matched := re.MatchReader(r)
	// The end that an interruption feigns can itself satisfy a pattern, so a match does not count either.
	return matched && r.err == nil, r.err
}

// contextRuneReader ends the text when the context is done, which is the only way to interrupt a match.
type contextRuneReader struct {
	ctx   context.Context
	r     *bytes.Reader
	count int
	err   error // why the text ended early
}

func (r *contextRuneReader) ReadRune() (rune, int, error) {
	if r.err == nil && r.count%matchCheckInterval == 0 {
		r.err = r.ctx.Err()
	}
	if r.err != nil {
		return 0, 0, r.err
	}
	r.count++
	return r.r.ReadRune()
}

// headerFact keeps a printable, valid prefix of a header value.
func headerFact(v string) string {
	v = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, v)
	if len(v) > maxHeaderFact {
		v = v[:maxHeaderFact]
		for !utf8.ValidString(v) {
			v = v[:len(v)-1]
		}
	}
	return v
}
