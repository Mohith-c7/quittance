package recipes

import (
	"testing"
	"time"
)

func TestHostTail(t *testing.T) {
	for name, want := range map[string]string{
		"www.example.com": "www.example.com", `a\.b.example.com`: "example.com", `x.a\ b.example.com`: "example.com",
		`a\007b.example.com`: "example.com", `a\\.example.com`: "example.com", `a\\\.b.example.com`: "example.com",
		`a\.b.c\.d.com`: "com", `example.c\.om`: "", `a\`: "", `a\0`: "", "": "",
	} {
		if got := hostTail(name); got != want {
			t.Errorf("hostTail(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestRegistrableDomain(t *testing.T) {
	for name, want := range map[string][2]string{ // The zero value stands for "none".
		"www.example.com": {"example.com", "com"}, "example.com": {"example.com", "com"}, "a.b.example.co.uk": {"example.co.uk", "co.uk"},
		"x.github.io": {"github.io", "io"}, "github.io": {"github.io", "io"},
		"b.s3.dualstack.us-east-1.amazonaws.com": {"amazonaws.com", "com"}, "dualstack.us-east-1.amazonaws.com": {"amazonaws.com", "com"},
		"shop.azurewebsites.net": {"azurewebsites.net", "net"},
		"a.b.kawasaki.jp":        {"a.b.kawasaki.jp", "b.kawasaki.jp"}, "x.city.kawasaki.jp": {"city.kawasaki.jp", "kawasaki.jp"},
		"www.ck": {"www.ck", "ck"}, "a.www.ck": {"www.ck", "ck"}, "a.shop.co.ck": {"shop.co.ck", "co.ck"}, "co.ck": {}, "ck": {},
		"com": {}, "co.uk": {}, "db.internal": {}, "printer.local": {}, "localhost": {}, "": {},
	} {
		domain, suffix, ok := registrableDomain(name)
		if domain != want[0] || ok && suffix != want[1] || ok != (want[0] != "") {
			t.Errorf("registrableDomain(%q) = %q, %q, %v, want %q", name, domain, suffix, ok, want)
		}
	}
}

// Certificates may state dates that JSON cannot express.
func TestRecordableTime(t *testing.T) {
	east, west := time.FixedZone("", 3600), time.FixedZone("", -3600)
	for _, tt := range []struct{ in, want time.Time }{
		{time.Date(2026, 1, 2, 3, 4, 5, 0, east), time.Date(2026, 1, 2, 2, 4, 5, 0, time.UTC)},
		{time.Date(0, 1, 1, 0, 0, 0, 0, east), time.Time{}},
		{time.Date(9999, 12, 31, 23, 59, 59, 0, west), time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)},
		{time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC), time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)},
	} {
		got := recordableTime(tt.in)
		if _, err := got.MarshalJSON(); err != nil || !got.Equal(tt.want) || got.Location() != time.UTC {
			t.Errorf("recordableTime(%s) = %s, want %s; %v", tt.in, got, tt.want, err)
		}
	}
}
