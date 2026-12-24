package netguard_test

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

func TestObserveTLS(t *testing.T) {
	n := fakenet.New(t)
	expired, leaf := n.CA().Issue(&x509.Certificate{
		DNSNames: []string{"other.example.com"}, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour),
	})
	names := make(chan string, 1)
	expired.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		names <- hello.ServerName
		return nil, nil
	}
	bad := n.HTTPS(fakenet.Any(2), expired, fakenet.HTTPReply{})
	plain := n.Raw(fakenet.Any(2), "canary")
	silent := n.Accept(fakenet.Any(2))
	dropped, refused := n.Drop(fakenet.On(3, 443)), n.Refuse(fakenet.On(4, 443))
	g := n.Guard()
	const second = time.Second

	state, err := g.ObserveTLS(deadline(t, 10*second), bad.Addr(), "www.example.com", second, 5*second)
	if err != nil || len(state.PeerCertificates) != 1 || !state.PeerCertificates[0].Equal(leaf) || state.VerifiedChains != nil {
		t.Errorf("a certificate that is not valid: %+v, %v", state, err)
	}
	if name := <-names; name != "www.example.com" || len(bad.Requests()) != 0 {
		t.Errorf("SNI %q, %d requests", name, len(bad.Requests()))
	}

	for name, addr := range map[string]netip.AddrPort{"not TLS": plain, "no answer": silent} {
		_, err := g.ObserveTLS(deadline(t, 10*second), addr, "www.example.com", second, 300*time.Millisecond)
		var tlsErr *netguard.TLSError
		if !errors.As(err, &tlsErr) || strings.Contains(err.Error(), "canary") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for addr, failure := range map[netip.AddrPort]netguard.DialFailure{
		dropped: netguard.DialTimeout, refused: netguard.DialRefused,
		netip.MustParseAddrPort("10.0.0.1:443"): netguard.DialDenied, netip.MustParseAddrPort("[::ffff:169.254.169.254]:443"): netguard.DialDenied,
		// Allowed are exact destinations, not the whole address.
		fakenet.On(2, 1): netguard.DialDenied,
	} {
		_, err := g.ObserveTLS(deadline(t, 10*second), addr, "www.example.com", 300*time.Millisecond, second)
		var dialErr *netguard.DialError
		if !errors.As(err, &dialErr) || dialErr.Failure != failure {
			t.Errorf("%s: %v, want %s", addr, err, failure)
		}
	}
	if _, err := g.ObserveTLS(t.Context(), bad.Addr(), "www.example.com", 0, second); err == nil {
		t.Error("no connect timeout was accepted")
	}
	if _, err := g.ObserveTLS(t.Context(), bad.Addr(), "www.example.com", second, 0); err == nil {
		t.Error("no handshake timeout was accepted")
	}
}

func TestVerifyChainAt(t *testing.T) {
	n := fakenet.New(t)
	now := time.Now()
	template := &x509.Certificate{DNSNames: []string{"www.example.com"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	ca := n.CA().Intermediate(nil)
	_, direct := n.CA().Issue(template)
	_, below := ca.Issue(template)
	_, foreign := n.UntrustedCA().Issue(template)
	_, client := n.CA().Issue(&x509.Certificate{ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	g := n.Guard()
	for _, tt := range []struct {
		name  string
		certs []*x509.Certificate
		at    time.Time
		ok    bool
	}{
		{"direct", []*x509.Certificate{direct}, now, true},
		{"with intermediate", []*x509.Certificate{below, ca.Certificate()}, now, true},
		{"with others in between", []*x509.Certificate{below, foreign, ca.Certificate()}, now, true},
		{"without intermediate", []*x509.Certificate{below}, now, false},
		{"other authority", []*x509.Certificate{foreign}, now, false},
		{"for clients", []*x509.Certificate{client}, now, false},
		{"too early", []*x509.Certificate{direct}, now.Add(-2 * time.Hour), false},
		{"too late", []*x509.Certificate{direct}, now.Add(2 * time.Hour), false},
		{"at no time", []*x509.Certificate{direct}, time.Time{}, false},
		{"nothing", nil, now, false},
	} {
		root, ok := g.VerifyChainAt(tt.certs, tt.at)
		if ok != tt.ok || (root != nil) != ok || ok && !root.Equal(n.CA().Certificate()) {
			t.Errorf("%s: %v, %v", tt.name, root != nil, ok)
		}
	}
	if got := n.Contacted(); len(got) != 0 {
		t.Errorf("contacted %v", got)
	}
}

// Of several possible roots the choice must not depend on the order in which Go finds them.
func TestVerifyChainAtChoosesOneRoot(t *testing.T) {
	n := fakenet.New(t)
	// The intermediate is trusted itself, so the chain can end in it or in the authority above.
	ca := n.CA().Intermediate(nil)
	n.CAs().AddCert(ca.Certificate())
	_, leaf := ca.Issue(&x509.Certificate{DNSNames: []string{"www.example.com"}})
	want := n.CA().Certificate()
	if string(sum(ca.Certificate())) < string(sum(want)) {
		want = ca.Certificate()
	}
	for range 5 {
		root, ok := n.Guard().VerifyChainAt([]*x509.Certificate{leaf, ca.Certificate()}, time.Now())
		if !ok || !root.Equal(want) {
			t.Fatalf("%v, %v", root, ok)
		}
	}
}

func sum(c *x509.Certificate) []byte {
	s := sha256.Sum256(c.Raw)
	return s[:]
}
