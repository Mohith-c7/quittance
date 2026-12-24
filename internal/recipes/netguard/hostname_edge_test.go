package netguard

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Spellings of an address that the resolver of some systems accepts, and characters that UTS #46 maps to others. None
// may become a host name other than the one that was meant.
func TestNormaliseHostnameEdges(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		in, want string
		err      error
	}{
		{"127.1", "", ErrInvalidHost},
		{"0177.0.0.1", "", ErrInvalidHost},
		{"0x7f000001", "", ErrInvalidHost},
		{"0X7F000001", "", ErrInvalidHost},
		{"017700000001", "", ErrInvalidHost},
		{"1.2.3.4.5", "", ErrInvalidHost},
		{"a.example.0x1", "", ErrInvalidHost},
		{"\u2460\u2461.0.2.1", "", ErrIPAddress}, // circled digits
		{"192\u30020\uff0e2\uff611", "", ErrIPAddress},
		{"192.0.2.\u00b9", "", ErrIPAddress}, // superscript one
		{"::", "", ErrIPAddress},
		{"::ffff:7f00:1", "", ErrIPAddress},
		{"64:ff9b::192.0.2.1", "", ErrIPAddress},

		{"www\u00ad.example.com", "www.example.com", nil}, // soft hyphen
		{"www\u200b.example.com", "www.example.com", nil}, // zero width space
		{"\u212a.example.com", "k.example.com", nil},      // Kelvin sign
		{"\u2120.example.com", "sm.example.com", nil},
		{"\u0430pple.example.com", "xn--pple-43d.example.com", nil}, // a Cyrillic letter stays another letter

		{"a\uff20b.example.com", "", ErrInvalidHost}, // full-width @
		{"a\uff1a80.example.com", "", ErrInvalidHost},
		{"a\uff05b.example.com", "", ErrInvalidHost},
		{"a\uff3cb.example.com", "", ErrInvalidHost},
		{"a\u2024b.example.com", "", ErrInvalidHost},
		{"a\u2100b.example.com", "", ErrInvalidHost}, // maps to a/c
		{"www.example.com\n", "", ErrInvalidHost},
		{"www\t.example.com", "", ErrInvalidHost},
		{"\u202ewww.example.com", "", ErrInvalidHost},
	} {
		got, err := NormaliseHostname(tt.in)
		if got != tt.want || !errors.Is(err, tt.err) {
			t.Errorf("NormaliseHostname(%q) = %q, %v, want %q, %v", tt.in, got, err, tt.want, tt.err)
		}
	}
}

// Characters that UTS #46 maps to many others must not get a name past the length check that bounds the time of the
// conversion: U+FDFA alone becomes 18 characters, so 63 of them are a label of 1134. The reference is the most
// expensive kind of name that the check is meant to let through.
func TestNormaliseHostnameBoundsExpandedLength(t *testing.T) {
	name := func(char func(i int) rune) string {
		var b strings.Builder
		for range 3 {
			for i := range 63 {
				b.WriteRune(char(i))
			}
			b.WriteByte('.')
		}
		return b.String() + "example.com"
	}
	ordinary := name(func(i int) rune { return rune(0x4e00 + 100*i) })
	expanding := name(func(i int) rune {
		if i < 20 {
			return rune(0x4e00 + 100*i)
		}
		return '\ufdfa'
	})
	if a, b := len([]rune(ordinary)), len([]rune(expanding)); a != b {
		t.Fatalf("%d and %d characters", a, b)
	}
	batch := func(s string, n int) time.Duration {
		start := time.Now()
		for range n {
			if _, err := NormaliseHostname(s); err == nil {
				t.Fatal("accepted")
			}
		}
		return time.Since(start)
	}
	// The clock of Windows can stand still for 16 ms, so a batch takes several times as long.
	n := 40
	for batch(ordinary, n) < 80*time.Millisecond {
		n *= 2
	}
	// The fastest batch, because other programs run too.
	fastest := func(s string) time.Duration {
		best := time.Hour
		for range 10 {
			best = min(best, batch(s, n))
		}
		return best / time.Duration(n)
	}
	reference, got := fastest(ordinary), fastest(expanding)
	t.Logf("ordinary %s, expanding %s", reference, got)
	// Two to three times as long is usual, because the mapping itself has more to do. This is about something that grows out of
	// proportion; TestLongNamesAreNotEncoded checks, without a clock, that the length check comes before the encoding.
	if got > 10*reference {
		t.Errorf("a name of the same length takes %s instead of %s", got, reference)
	}
}
