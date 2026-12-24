package netguard

import (
	"errors"
	"net/netip"
	"strings"

	"golang.org/x/net/idna"
)

// ErrIPAddress is returned for an IP address where a host name is needed.
var ErrIPAddress = errors.New("netguard: an IP address, not a host name")

// lookupProfile is the lookup processing of UTS #46 with the settings of browsers: underscores, and hyphens in the
// third and fourth place, are in use. ValidHostname decides afterwards which characters may stay.
var lookupProfile = idna.New(idna.MapForLookup(), idna.BidiRule(), idna.StrictDomainName(false), idna.CheckHyphens(false))

// NormaliseHostname turns a host name as people and tools write it into the form that ValidHostname accepts:
// A-labels, lowercase, without the trailing dot. The error is ErrInvalidHost or ErrIPAddress and never contains
// the input.
func NormaliseHostname(s string) (string, error) { return normaliseHostname(s, lookupProfile.ToASCII) }

// normaliseHostname takes the conversion to A-labels as a parameter so that a test can see which names reach it. The
// conversion would refuse a name that is too long in the end, so the result alone does not show that the length was
// checked before the time was spent.
func normaliseHostname(s string, toASCII func(string) (string, error)) (string, error) {
	if !plausibleLength(s) {
		return "", ErrInvalidHost
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return "", ErrIPAddress
	}
	// The mapping can lengthen a name: U+FDFA alone becomes 18 characters. It runs without the encoding first, so
	// that the length is known before the expensive step.
	mapped, err := lookupProfile.ToUnicode(s)
	if err != nil || !plausibleLength(mapped) {
		return "", ErrInvalidHost
	}
	name, err := toASCII(s)
	if err != nil {
		return "", ErrInvalidHost
	}
	// After the conversion, which also maps other full stops and digits to those of ASCII.
	name = strings.TrimSuffix(name, ".")
	if _, err := netip.ParseAddr(name); err == nil {
		return "", ErrIPAddress
	}
	if !ValidHostname(name) {
		return "", ErrInvalidHost
	}
	return name, nil
}

// plausibleLength refuses names that are too long in characters to have an ASCII form that fits. The time to compute
// that form grows with the square of the length of a label. The mapping before it can also shorten a name, by dropping
// invisible characters and composing accents; one that fits only because of that is refused too.
func plausibleLength(s string) bool {
	total, label := 0, 0
	for _, r := range s {
		total++
		label++
		switch r {
		case '.', '\u3002', '\uff0e', '\uff61': // the full stops of UTS #46
			label = 0
		}
		if label > 63 || total > 254 {
			return false
		}
	}
	return true
}
