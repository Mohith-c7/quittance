package netguard

import (
	"crypto/x509"
	"slices"
	"testing"

	"golang.org/x/crypto/x509roots/fallback/bundle"
)

// trusts reports whether a root certificate is in the pool, whatever its constraints and dates.
func trusts(pool *x509.CertPool, root *x509.Certificate) bool {
	with := pool.Clone()
	with.AddCert(root)
	return with.Equal(pool)
}

func bundled(t *testing.T) []*x509.Certificate {
	t.Helper()
	var out []*x509.Certificate
	for root := range bundle.Roots() {
		c, err := x509.ParseCertificate(root.Certificate)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	if len(out) < 50 {
		t.Fatalf("only %d bundled roots", len(out))
	}
	return out
}

// Windows installs public roots on demand, so the pool must not depend on which of them are there yet.
func TestWindowsRootsIncludePublicRootsThatAreNotInstalled(t *testing.T) {
	pool, err := systemRoots()
	if err != nil {
		t.Fatal(err)
	}
	installed, err := readStore("ROOT")
	if err != nil {
		t.Fatal(err)
	}
	disallowed, err := readStore("Disallowed")
	if err != nil {
		t.Fatal(err)
	}
	missing := 0
	for _, c := range bundled(t) {
		if !slices.ContainsFunc(installed, c.Equal) {
			missing++
		}
		if !slices.ContainsFunc(disallowed, c.Equal) && !trusts(pool, c) {
			t.Errorf("%s is not trusted", c.Subject)
		}
	}
	t.Logf("%d bundled roots are not in the store of this machine", missing)
	for _, c := range installed {
		if !slices.ContainsFunc(disallowed, c.Equal) && !trusts(pool, c) {
			t.Errorf("installed root %s is not trusted", c.Subject)
		}
	}
}

func TestWindowsRootsLeaveOutDisallowedOnes(t *testing.T) {
	all := bundled(t)
	pool, err := buildRoots(all[:2], all[1:3]) // One root is both installed and disallowed.
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false, false, true} {
		if got := trusts(pool, all[i]); got != want {
			t.Errorf("root %d (%s): trusted = %v, want %v", i, all[i].Subject, got, want)
		}
	}
}
