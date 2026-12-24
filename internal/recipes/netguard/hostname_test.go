package netguard

import (
	"errors"
	"strings"
	"testing"
)

func TestNormaliseHostname(t *testing.T) {
	t.Parallel()
	label63 := strings.Repeat("a", 63)
	for _, tt := range []struct {
		in, want string
		err      error
	}{
		{"www.example.com", "www.example.com", nil},
		{"WWW.Example.COM", "www.example.com", nil},
		{"www.example.com.", "www.example.com", nil},
		{"www.example.com\u3002", "www.example.com", nil},
		{"b\u00fccher.example", "xn--bcher-kva.example", nil},
		{"B\u00dcCHER.example", "xn--bcher-kva.example", nil},
		{"bu\u0308cher.example", "xn--bcher-kva.example", nil},
		{"XN--BCHER-KVA.example", "xn--bcher-kva.example", nil},
		{"stra\u00dfe.example", "xn--strae-oqa.example", nil},
		{"\uff45xample.com", "example.com", nil},
		{"_dmarc.my_app.example.com", "_dmarc.my_app.example.com", nil},
		{"r3---sn-apo3qvuoxuxbt-j5pe.example.com", "r3---sn-apo3qvuoxuxbt-j5pe.example.com", nil},
		{label63 + ".example", label63 + ".example", nil},

		{"192.0.2.1", "", ErrIPAddress},
		{"192.0.2.1.", "", ErrIPAddress},
		{"\uff11\uff19\uff12.0.2.1", "", ErrIPAddress},
		{"2001:db8::1", "", ErrIPAddress},
		{"fe80::1%eth0", "", ErrIPAddress},

		{"", "", ErrInvalidHost},
		{".", "", ErrInvalidHost},
		{"example.com..", "", ErrInvalidHost},
		{"www..example.com", "", ErrInvalidHost},
		{".example.com", "", ErrInvalidHost},
		{"-a.example.com", "", ErrInvalidHost},
		{"a-.example.com", "", ErrInvalidHost},
		{"*.example.com", "", ErrInvalidHost},
		{"a b.example.com", "", ErrInvalidHost},
		{"a\x00.example.com", "", ErrInvalidHost},
		{"a\uff0fb.example.com", "", ErrInvalidHost}, // the full-width solidus maps to a slash
		{"a%2eexample.com", "", ErrInvalidHost},
		{"[2001:db8::1]", "", ErrInvalidHost},
		{"xn--a.example", "", ErrInvalidHost},    // decodes to a control character
		{"xn--example-.com", "", ErrInvalidHost}, // hides an ASCII label
		{"a\ufffd.example.com", "", ErrInvalidHost},
		{"\xff.example.com", "", ErrInvalidHost},
		{"0x7f.1", "", ErrInvalidHost},
		{"2130706433", "", ErrInvalidHost},
		{label63 + "a.example", "", ErrInvalidHost},
		{strings.Repeat("\u00fc", 64) + ".example", "", ErrInvalidHost},
		{strings.Repeat("\u00fc", 58) + ".example", "", ErrInvalidHost}, // 64 characters as an A-label
		{strings.Repeat("\u00fc", 57) + "\u3002example", "xn--td" + strings.Repeat("a", 57) + ".example", nil},
		{strings.Repeat("\u3316", 11) + ".example", "", ErrInvalidHost}, // each maps to 6 characters
		{"\ufb03.example", "ffi.example", nil},
		{strings.Repeat("\ufb03", 21) + ".example", strings.Repeat("ffi", 21) + ".example", nil},
		{strings.Repeat("\ufb03", 22) + ".example", "", ErrInvalidHost},
		{strings.Repeat("a.", 126) + "ab", "", ErrInvalidHost}, // 254 characters
	} {
		got, err := NormaliseHostname(tt.in)
		if got != tt.want || !errors.Is(err, tt.err) {
			t.Errorf("NormaliseHostname(%q) = %q, %v, want %q, %v", tt.in, got, err, tt.want, tt.err)
		}
	}
}

// The time of the conversion grows with the square of the length of a label, so length is checked before it.
func TestNormaliseHostnameChecksLengthFirst(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		strings.Repeat("\u4e00", 63):                             true,
		strings.Repeat("\u4e00", 64):                             false,
		strings.Repeat("\u4e00.", 127):                           true,
		strings.Repeat("\u4e00.", 127) + "a":                     false,
		strings.Repeat(strings.Repeat("\u4e00", 60)+"\uff0e", 4): true,
	} {
		if got := plausibleLength(name); got != want {
			t.Errorf("%d characters: %v, want %v", len([]rune(name)), got, want)
		}
	}
}

// Some characters become many in the mapping. The length after it is what the encoding costs.
func TestMappingCanLengthenNames(t *testing.T) {
	t.Parallel()
	var mixed strings.Builder
	for i := range 26 {
		mixed.WriteRune(rune(0x4e00 + 37*i))
	}
	mixed.WriteString(strings.Repeat("\ufdfa", 36))
	for _, label := range []string{strings.Repeat("\ufdfa", 60), strings.Repeat("\u3316", 60), mixed.String()} {
		name := strings.Repeat(label+".", 4)
		if !plausibleLength(name) {
			t.Fatalf("%.12q: refused before the mapping, so this tests nothing", name)
		}
		mapped, err := lookupProfile.ToUnicode(name)
		if err == nil && plausibleLength(mapped) {
			t.Errorf("%.12q: %d characters are encoded", name, len([]rune(mapped)))
		}
		if got, err := NormaliseHostname(name); got != "" || err != ErrInvalidHost {
			t.Errorf("%.12q: %q, %v", name, got, err)
		}
	}
}

// The encoding must not even start for a name that is too long, before or after the mapping. Without the second check
// those of U+FB03 and U+3316 would reach it.
func TestLongNamesAreNotEncoded(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		label   string
		encoded bool
	}{
		{"www", true},
		{strings.Repeat("\u4e00", 63), true},
		{strings.Repeat("\ufb03", 21), true}, // 63 characters after the mapping
		{strings.Repeat("\u4e00", 64), false},
		{strings.Repeat("\ufb03", 22), false}, // 66 after the mapping
		{strings.Repeat("\u3316", 60), false},
		{strings.Repeat("\ufdfa", 60), false},
	} {
		calls := 0
		_, err := normaliseHostname(tt.label+".example", func(s string) (string, error) {
			calls++
			return lookupProfile.ToASCII(s)
		})
		if (calls > 0) != tt.encoded || (!tt.encoded && err != ErrInvalidHost) {
			t.Errorf("%.12q, %d characters: encoded %d times, %v", tt.label, len([]rune(tt.label)), calls, err)
		}
	}
}

func FuzzNormaliseHostname(f *testing.F) {
	for _, s := range []string{
		"www.example.com", "WWW.Example.com.", "b\u00fccher.example", "XN--BCHER-KVA.example", "xn--a", "192.0.2.1",
		"\uff11\uff19\uff12\u30020.2.1", "2001:db8::1", "_x.example", "a\u00adb.example", "\u05d0.example", "0x7f.1", "..", "\xff",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		name, err := NormaliseHostname(s)
		if err != nil {
			if name != "" || (err != ErrInvalidHost && err != ErrIPAddress) {
				t.Fatalf("%q, %v", name, err)
			}
			return
		}
		if !ValidHostname(name) {
			t.Fatalf("%q is not in normal form", name)
		}
		if again, err := NormaliseHostname(name); err != nil || again != name {
			t.Fatalf("%q becomes %q, %v the second time", name, again, err)
		}
	})
}
