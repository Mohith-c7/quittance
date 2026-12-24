package cases

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// Reason says why a finding was rejected. The list is closed, and a reason never contains anything from the finding.
type Reason string

const (
	ReasonInvalidJSON   Reason = "invalid_json"
	ReasonNotAMatch     Reason = "not_a_match"
	ReasonMissingTarget Reason = "missing_target"
	// ReasonInvalidHostname also covers a target that has another form than a host name, host:port or an http or
	// https URL, and a port that does not exist.
	ReasonInvalidHostname       Reason = "invalid_hostname"
	ReasonIPTargetNotSupported  Reason = "ip_target_not_supported"
	ReasonOutsideDomains        Reason = "outside_organisation_domains"
	ReasonHostnameQuotaExceeded Reason = "hostname_quota_exceeded"
	ReasonLineTooLong           Reason = "line_too_long"
)

// Reasons lists every reason.
func Reasons() []Reason {
	return []Reason{ReasonInvalidJSON, ReasonNotAMatch, ReasonMissingTarget, ReasonInvalidHostname,
		ReasonIPTargetNotSupported, ReasonOutsideDomains, ReasonHostnameQuotaExceeded, ReasonLineTooLong}
}

// Target is a host name of the organisation.
type Target struct {
	Hostname string // A-labels, lowercase, no trailing dot
	Domain   string // the domain of the organisation that the host name is under
}

// maxPathLength bounds the stored path of a location, in bytes. No recipe accepts a path of this length.
const maxPathLength = 2048

// Location is where a source matched, reduced to what is kept: no user information, path parameters, query or
// fragment. If one of the last three members is true, the path is not what the source requested and must not be
// checked in its place.
type Location struct {
	Scheme string // "http", "https", or empty for host:port and a bare host name
	Host   string
	Port   int    // the default port of the scheme if the URL has none; 0 if there is neither
	Path   string // empty without a scheme, otherwise at least "/"
	// QueryRemoved reports that there was a query.
	QueryRemoved bool
	// ParametersRemoved reports that a segment of the path had parameters, as in "/app;jsessionid=1/x".
	ParametersRemoved bool
	// PathTruncated reports that the path was longer than what is stored.
	PathTruncated bool
}

// IsZero reports whether there is no location.
func (l Location) IsZero() bool { return l == Location{} }

// String returns the location as a URL, as host:port or as a host name. A default port is left out of a URL.
func (l Location) String() string {
	host := l.Host
	if l.Port != 0 && l.Port != defaultPorts[l.Scheme] {
		host = net.JoinHostPort(l.Host, strconv.Itoa(l.Port))
	}
	if l.Scheme == "" {
		return host
	}
	return l.Scheme + "://" + host + l.Path
}

var defaultPorts = map[string]int{"http": 80, "https": 443}

// NormaliseTarget accepts a host name, host:port, or an http or https URL whose host is under one of domains, which
// are the organisation's domains in normal form. The reason is empty if the target is accepted.
func NormaliseTarget(s string, domains []string) (Target, Location, Reason) {
	location, reason := parseLocation(s)
	if reason != "" {
		return Target{}, Location{}, reason
	}
	target, reason := ownedTarget(location.Host, domains)
	if reason != "" {
		return Target{}, Location{}, reason
	}
	return target, location, ""
}

func parseLocation(s string) (Location, Reason) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Location{}, ReasonMissingTarget
	}
	var l Location
	authority := s
	scheme, rest, isURL := strings.Cut(s, "://")
	if isURL {
		l.Scheme = strings.ToLower(scheme)
		if defaultPorts[l.Scheme] == 0 {
			return Location{}, ReasonInvalidHostname
		}
		end := strings.IndexAny(rest, `/?#\`)
		if end < 0 {
			end = len(rest)
		} else if rest[end] == '\\' {
			// Browsers read it as a slash and other software as a part of the user information, so it is open
			// which host was meant.
			return Location{}, ReasonInvalidHostname
		}
		authority = rest[:end]
		authority = authority[strings.LastIndexByte(authority, '@')+1:]
		path, _, _ := strings.Cut(rest[end:], "#")
		path, _, l.QueryRemoved = strings.Cut(path, "?")
		path, l.ParametersRemoved = cutPathParameters(path)
		l.Path, l.PathTruncated = cleanPath(path)
	}

	host, port, ok := splitAuthority(authority)
	if !ok {
		return Location{}, ReasonInvalidHostname
	}
	var err error
	switch l.Host, err = netguard.NormaliseHostname(host); {
	case errors.Is(err, netguard.ErrIPAddress):
		return Location{}, ReasonIPTargetNotSupported
	case err != nil:
		return Location{}, ReasonInvalidHostname
	}
	switch {
	case port == "":
		l.Port = defaultPorts[l.Scheme]
	case port == ":" && isURL: // "https://host:/" means the default port.
		l.Port = defaultPorts[l.Scheme]
	default:
		n, err := strconv.ParseUint(port[1:], 10, 16)
		if err != nil || n == 0 {
			return Location{}, ReasonInvalidHostname
		}
		l.Port = int(n)
	}
	return l, ""
}

// splitAuthority separates the port, which it returns with its colon.
func splitAuthority(s string) (host, port string, ok bool) {
	if strings.HasPrefix(s, "[") {
		host, port, ok = strings.Cut(s[1:], "]")
		if _, err := netip.ParseAddr(host); err != nil {
			return "", "", false // Only an IPv6 address may be in brackets.
		}
		return host, port, ok && (port == "" || port[0] == ':')
	}
	if strings.Count(s, ":") != 1 {
		return s, "", true // An IPv6 address without brackets, or not a host name.
	}
	i := strings.IndexByte(s, ':')
	return s[:i], s[i:], true
}

// cutPathParameters removes everything from a semicolon to the end of its segment, and reports whether there was
// any. Servlet containers put session ids there. An encoded semicolon counts too: some software encodes the whole
// path once more.
func cutPathParameters(path string) (string, bool) {
	segments, found := strings.Split(path, "/"), false
	for i, segment := range segments {
		for _, semicolon := range []string{";", "%3b", "%3B"} {
			name, _, cut := strings.Cut(segment, semicolon)
			segment, found = name, found || cut
		}
		segments[i] = segment
	}
	return strings.Join(segments, "/"), found
}

// cleanPath percent-encodes what cannot be stored or would be displayed as something else, which is control and
// invisible characters, invalid UTF-8, and white space at the end. Everything else stays as the source wrote it. A
// path that is too long is cut.
func cleanPath(path string) (clean string, truncated bool) {
	if path == "" {
		return "/", false
	}
	end := len(strings.TrimRightFunc(path, unicode.IsSpace))
	var b strings.Builder
	for i := 0; i < len(path); {
		r, size := utf8.DecodeRuneInString(path[i:])
		piece := path[i : i+size]
		if i >= end || unicode.IsControl(r) || isInvisible(r) || (r == utf8.RuneError && size == 1) {
			encoded := make([]byte, 0, 3*size)
			for _, c := range []byte(piece) {
				encoded = fmt.Appendf(encoded, "%%%02X", c)
			}
			piece = string(encoded)
		}
		if b.Len()+len(piece) > maxPathLength {
			return strings.TrimRightFunc(b.String(), unicode.IsSpace), true
		}
		b.WriteString(piece)
		i += size
	}
	return b.String(), false
}

// isInvisible reports whether a character changes how the text around it is displayed, or makes two texts differ
// that look the same. The joiners U+200C and U+200D are not among them, because some scripts need them.
func isInvisible(r rune) bool {
	switch r {
	case '\u00ad', '\u200b', '\u2060', '\ufeff': // soft hyphen, zero width space, word joiner, byte order mark
		return true
	}
	return unicode.Is(unicode.Bidi_Control, r)
}

// ownedTarget finds the longest domain that is hostname or a parent of it.
func ownedTarget(hostname string, domains []string) (Target, Reason) {
	target := Target{Hostname: hostname}
	for _, domain := range domains {
		if domain != "" && len(domain) > len(target.Domain) && (hostname == domain || strings.HasSuffix(hostname, "."+domain)) {
			target.Domain = domain
		}
	}
	if target.Domain == "" {
		return Target{}, ReasonOutsideDomains
	}
	return target, ""
}
