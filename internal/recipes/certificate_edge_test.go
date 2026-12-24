package recipes_test

import (
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

// Section 5.1 and 5.2: what fits a name and what a chain is, in less usual certificates.
func TestCertificateUnusualContents(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Second)
	type defects = []recipes.CertificateDefect
	const mismatch, untrusted = recipes.DefectNameMismatch, recipes.DefectUntrustedChain
	names := func(names ...string) *x509.Certificate { return &x509.Certificate{DNSNames: names} }
	direct := func(template *x509.Certificate) func(*fakenet.Network) *tls.Config {
		return func(n *fakenet.Network) *tls.Config { cfg, _ := n.CA().Issue(template); return cfg }
	}
	for _, tt := range []struct {
		name    string
		target  string
		serve   func(*fakenet.Network) *tls.Config
		defects defects
	}{
		{"name in upper case", target, direct(names("WWW.Example.COM")), nil},
		{"right name among many", target, direct(names("a.example.org", "b.example.org", target)), nil},
		{"part of a label as wildcard", target, direct(names("w*.example.com")), defects{mismatch}},
		{"wildcard in the middle", target, direct(names("www.*.com")), defects{mismatch}},
		{"wildcard does not cover the domain itself", "example.com", direct(names("*.example.com")), defects{mismatch}},
		{"wildcard does not cover deeper names", "a.www.example.com", direct(names("*.example.com")), defects{mismatch}},
		{"only the address of the server", target, direct(&x509.Certificate{IPAddresses: []net.IP{net.IPv4(127, 0, 0, 2)}}), defects{mismatch}},
		{"no names at all", target, direct(&x509.Certificate{}), defects{mismatch}},
		{"name with an underscore", "_svc.example.com", direct(names("_svc.example.com")), nil},
		{"internationalised name", "xn--bcher-kva.example.com", direct(names("xn--bcher-kva.example.com")), nil},
		{"unknown critical extension", target, direct(&x509.Certificate{DNSNames: []string{target}, ExtraExtensions: []pkix.Extension{
			{Id: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 99999, 1}, Critical: true, Value: []byte{5, 0}},
		}}), defects{untrusted}},
		{"authority may not sign for this domain", target, func(n *fakenet.Network) *tls.Config {
			ca := n.CA().Intermediate(func(c *x509.Certificate) {
				c.PermittedDNSDomains, c.PermittedDNSDomainsCritical = []string{"example.org"}, true
			})
			cfg, _ := ca.Issue(names(target), ca.Certificate())
			return cfg
		}, defects{untrusted}},
		{"signed by a certificate that is no authority", target, func(n *fakenet.Network) *tls.Config {
			ca := n.CA().Intermediate(func(c *x509.Certificate) { c.IsCA, c.KeyUsage = false, x509.KeyUsageDigitalSignature })
			cfg, _ := ca.Issue(names(target), ca.Certificate())
			return cfg
		}, defects{untrusted}},
		{"intermediates out of order, with the root and a stranger", target, func(n *fakenet.Network) *tls.Config {
			outer := n.CA().Intermediate(func(c *x509.Certificate) { c.Subject.CommonName = "outer" })
			inner := outer.Intermediate(func(c *x509.Certificate) { c.Subject.CommonName = "inner" })
			cfg, _ := inner.Issue(names(target), n.CA().Certificate(), n.UntrustedCA().Certificate(), outer.Certificate(), inner.Certificate())
			return cfg
		}, nil},
		{"untrusted root sent along", target, func(n *fakenet.Network) *tls.Config {
			ca := n.UntrustedCA()
			cfg, _ := ca.Issue(names(target), ca.Certificate())
			return cfg
		}, defects{untrusted}},
		{"valid for ever", target, direct(&x509.Certificate{DNSNames: []string{target}, NotAfter: time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)}), nil},
		{"valid since 1950", target, direct(&x509.Certificate{DNSNames: []string{target}, NotBefore: time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC)}), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().SetHost(tt.target, "127.0.0.2")
			srv := serveTLS(n, fakenet.Any(2), tt.serve(n))
			res, err := lookup(t, "tls.certificate").Run(t.Context(), n.Env(fakenet.EnvOptions{Clock: clock.NewFake(now)}),
				tt.target, []byte(certParams(srv.addr.Port(), allDefects)))
			if err != nil {
				t.Fatal(err)
			}
			if len(tt.defects) == 0 {
				want(t, res, recipes.NotExposed, recipes.ReasonCertificateValid)
			} else {
				want(t, res, recipes.Exposed, defectReasons[tt.defects[0]])
			}
			if f := certFacts(t, res); !slices.Equal(f.Defects, tt.defects) && len(f.Defects)+len(tt.defects) > 0 || len(f.UncertainDefects) != 0 {
				t.Errorf("facts: %s", canonical(f))
			}
		})
	}
}

// Under TLS 1.3 the handshake is complete for the client before the server refuses it for lack of a certificate,
// so the server's own certificate can be judged.
func TestCertificateOfServerThatWantsAClientCertificate(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	cfg, _ := n.Certificate("other.example.com")
	cfg.ClientAuth, cfg.MinVersion = tls.RequireAnyClientCert, tls.VersionTLS13
	srv := serveTLS(n, fakenet.Any(2), cfg)
	res := run(t, n.Env(fakenet.EnvOptions{}), "tls.certificate", certParams(srv.addr.Port(), allDefects))
	want(t, res, recipes.Exposed, recipes.ReasonCertificateNameMismatch)
	if f := certFacts(t, res); f.TLSVersion != "TLS 1.3" {
		t.Errorf("facts: %s", canonical(f))
	}
}

// A server with several names must be asked for the target's certificate, not get away with its default one.
func TestCertificateIsTheOneForTheTarget(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	bad, _ := n.SelfSigned(&x509.Certificate{DNSNames: []string{target}})
	cfg, _ := n.Certificate("default.example.net")
	cfg.GetCertificate = func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if hello.ServerName == target {
			return &bad.Certificates[0], nil
		}
		return nil, nil
	}
	srv := serveTLS(n, fakenet.Any(2), cfg)
	res := run(t, n.Env(fakenet.EnvOptions{}), "tls.certificate", certParams(srv.addr.Port(), allDefects))
	want(t, res, recipes.Exposed, recipes.ReasonCertificateUntrusted)
	if !certFacts(t, res).SelfSigned {
		t.Error("not the certificate for the target")
	}
}

// Servers that keep the handshake alive a byte at a time, or that send as many certificates as they can, are
// bounded.
func TestCertificateHostileServers(t *testing.T) {
	t.Parallel()
	t.Run("slow handshake", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		n.Resolver().SetHost(target, "127.0.0.2")
		addr := n.TCP(fakenet.Any(2), func(c net.Conn) {
			go func() { _, _ = io.Copy(io.Discard, c) }()
			_, _ = c.Write([]byte{22, 3, 3, 0x3f, 0xff}) // A record of 16 KiB begins.
			for {
				if _, err := c.Write([]byte{0}); err != nil {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
		timeouts := fakenet.DefaultTimeouts
		timeouts.TLSHandshake = 500 * time.Millisecond
		start := time.Now()
		want(t, run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "tls.certificate", certParams(addr.Port(), allDefects)),
			recipes.Inconclusive, recipes.ReasonTLSError)
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("took %s", took)
		}
	})
	t.Run("many certificates of one name", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		n.Resolver().SetHost(target, "127.0.0.2")
		// Each of them could have signed each of the others, which makes a search for a chain expensive.
		var chain []*x509.Certificate
		ca := n.UntrustedCA()
		for range 150 {
			ca = ca.Intermediate(nil)
			chain = append(chain, ca.Certificate())
		}
		cfg, _ := ca.Issue(&x509.Certificate{DNSNames: []string{target}}, chain...)
		srv := serveTLS(n, fakenet.Any(2), cfg)
		start := time.Now()
		res := run(t, n.Env(fakenet.EnvOptions{}), "tls.certificate", certParams(srv.addr.Port(), allDefects))
		want(t, res, recipes.Exposed, recipes.ReasonCertificateUntrusted)
		if got := certFacts(t, res).SentCertificates; got != 151 {
			t.Errorf("%d certificates", got)
		}
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("took %s", took)
		}
	})
}

// Addresses that serve different certificates: each has its own facts, and an address where the clock decides
// nothing keeps the whole from counting as fixed.
func TestCertificateDiffersByAddress(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Second)
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2", "127.0.0.3")
	serve := func(host byte, end time.Time) {
		cfg, _ := n.CA().Issue(&x509.Certificate{DNSNames: []string{target}, NotBefore: now.Add(-day), NotAfter: end})
		n.Forward(fakenet.On(host, servicePort), serveTLS(n, fakenet.Any(9), cfg).addr)
	}
	serve(2, now.Add(day))
	serve(3, now.Add(time.Minute))
	fake := clock.NewFake(now)
	env := n.Env(fakenet.EnvOptions{Clock: fake})
	params := certParams(servicePort, []recipes.CertificateDefect{recipes.DefectExpired})
	res := run(t, env, "tls.certificate", params)
	want(t, res, recipes.Inconclusive, recipes.ReasonValidityBoundary)
	if a := res.Facts.PerAddress; len(a) != 2 || a[0].Outcome != recipes.NotExposed || a[1].Outcome != recipes.Inconclusive ||
		a[0].Certificate.LeafSHA256 == a[1].Certificate.LeafSHA256 {
		t.Errorf("facts: %s", canonical(res.Facts))
	}
	fake.Set(now.Add(time.Hour))
	want(t, run(t, env, "tls.certificate", params), recipes.Exposed, recipes.ReasonCertificateExpired)
}

// 17 addresses: a clean result for 16 of them is not a clean result for the name.
func TestCertificateTooManyAddresses(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	cfg, _ := n.Certificate(target)
	good := serveTLS(n, fakenet.Any(9), cfg).addr
	var names []string
	for i := range 17 {
		addr := n.Forward(fakenet.On(byte(10+i), servicePort), good)
		names = append(names, addr.Addr().String())
	}
	n.Resolver().SetHost(target, names...)
	res := run(t, n.Env(fakenet.EnvOptions{}), "tls.certificate", certParams(servicePort, allDefects))
	want(t, res, recipes.Inconclusive, recipes.ReasonTooManyAddresses)
	if res.Facts.UncheckedAddresses != 1 || len(res.Facts.PerAddress) != 16 {
		t.Errorf("facts: %s", canonical(res.Facts))
	}
}

// One environment serves many jobs at once.
func TestCertificateJobsAtTheSameTime(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	good, _ := n.Certificate("*.example.com")
	bad, _ := n.SelfSigned(&x509.Certificate{DNSNames: []string{"*.example.com"}})
	servers := []netip.AddrPort{serveTLS(n, fakenet.Any(2), good).addr, serveTLS(n, fakenet.Any(2), bad).addr}
	const jobs = 32
	name := func(i int) string { return fmt.Sprintf("job%d.example.com", i) }
	for i := range jobs {
		n.Resolver().SetHost(name(i), "127.0.0.2")
	}
	env, recipe := n.Env(fakenet.EnvOptions{}), lookup(t, "tls.certificate")
	var wg sync.WaitGroup
	for i := range jobs {
		wg.Go(func() {
			res, err := recipe.Run(t.Context(), env, name(i), []byte(certParams(servers[i%2].Port(), allDefects)))
			switch {
			case err != nil:
				t.Error(err)
			case i%2 == 0:
				want(t, res, recipes.NotExposed, recipes.ReasonCertificateValid)
			default:
				want(t, res, recipes.Exposed, recipes.ReasonCertificateUntrusted)
			}
		})
	}
	wg.Wait()
}
