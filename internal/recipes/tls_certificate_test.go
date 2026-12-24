package recipes_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

const day = 24 * time.Hour

var allDefects = []recipes.CertificateDefect{
	recipes.DefectExpired, recipes.DefectNameMismatch, recipes.DefectNotYetValid, recipes.DefectUntrustedChain,
}

func certParams(port uint16, defects []recipes.CertificateDefect, control ...uint16) string {
	if control == nil {
		control = []uint16{}
	}
	return canonical(map[string]any{"port": port, "defects": defects, "controlPorts": control})
}

// tlsServer completes handshakes and notes what clients send.
type tlsServer struct {
	addr        netip.AddrPort
	mu          sync.Mutex
	names       []string
	received    []byte
	clientCerts int
}

func serveTLS(n *fakenet.Network, addr netip.AddrPort, cfg *tls.Config) *tlsServer {
	s := &tlsServer{}
	s.addr = n.TCP(addr, func(c net.Conn) {
		conn := tls.Server(c, cfg)
		if conn.Handshake() != nil {
			return
		}
		data, _ := io.ReadAll(conn) // Until the client closes.
		state := conn.ConnectionState()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.names = append(s.names, state.ServerName)
		s.received = append(s.received, data...)
		s.clientCerts += len(state.PeerCertificates)
	})
	return s
}

func sha(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func certFacts(t *testing.T, res recipes.Result) *recipes.CertificateFacts {
	t.Helper()
	if len(res.Facts.PerAddress) != 1 || res.Facts.PerAddress[0].Certificate == nil {
		t.Fatalf("no certificate facts: %s", canonical(res))
	}
	return res.Facts.PerAddress[0].Certificate
}

var defectReasons = map[recipes.CertificateDefect]recipes.Reason{
	recipes.DefectExpired:        "certificate_expired",
	recipes.DefectNameMismatch:   "certificate_name_mismatch",
	recipes.DefectNotYetValid:    "certificate_not_yet_valid",
	recipes.DefectUntrustedChain: "certificate_untrusted",
}

// Each defect alone and with the others, each of them watched, not watched, and all watched.
func TestCertificateDefects(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Second)
	const (
		expired, mismatch  = recipes.DefectExpired, recipes.DefectNameMismatch
		notYet, untrusted  = recipes.DefectNotYetValid, recipes.DefectUntrustedChain
		trustedCA, otherCA = false, true
	)
	past := func(c *x509.Certificate) { c.NotBefore, c.NotAfter = now.Add(-60*day), now.Add(-30*day) }
	future := func(c *x509.Certificate) { c.NotBefore, c.NotAfter = now.Add(30*day), now.Add(60*day) }
	wrongName := func(c *x509.Certificate) { c.DNSNames = []string{"other.example.com"} }
	type serve = func(*fakenet.Network) (*tls.Config, *x509.Certificate)
	leaf := func(other bool, changes ...func(*x509.Certificate)) serve {
		return func(n *fakenet.Network) (*tls.Config, *x509.Certificate) {
			template := &x509.Certificate{DNSNames: []string{target}}
			for _, change := range changes {
				change(template)
			}
			if other {
				return n.UntrustedCA().Issue(template)
			}
			return n.CA().Issue(template)
		}
	}
	below := func(sendIntermediate bool, change func(*x509.Certificate), leafChanges ...func(*x509.Certificate)) serve {
		return func(n *fakenet.Network) (*tls.Config, *x509.Certificate) {
			template := &x509.Certificate{DNSNames: []string{target}}
			for _, c := range leafChanges {
				c(template)
			}
			ca := n.CA().Intermediate(change)
			if !sendIntermediate {
				return ca.Issue(template)
			}
			return ca.Issue(template, ca.Certificate())
		}
	}
	type defects = []recipes.CertificateDefect
	for _, tt := range []struct {
		name       string
		serve      serve
		defects    defects
		selfSigned bool
		sent       int
	}{
		{"valid", leaf(trustedCA), defects{}, false, 1},
		{"expired", leaf(trustedCA, past), defects{expired}, false, 1},
		{"wrong name", leaf(trustedCA, wrongName), defects{mismatch}, false, 1},
		{"not yet valid", leaf(trustedCA, future), defects{notYet}, false, 1},
		{"unknown authority", leaf(otherCA), defects{untrusted}, false, 1},
		{"expired, wrong name", leaf(trustedCA, past, wrongName), defects{expired, mismatch}, false, 1},
		{"expired, unknown authority", leaf(otherCA, past), defects{expired, untrusted}, false, 1},
		{"wrong name, not yet valid", leaf(trustedCA, future, wrongName), defects{mismatch, notYet}, false, 1},
		{"wrong name, unknown authority", leaf(otherCA, wrongName), defects{mismatch, untrusted}, false, 1},
		{"not yet valid, unknown authority", leaf(otherCA, future), defects{notYet, untrusted}, false, 1},
		// There is no time at which such a certificate is valid, so no chain can be acceptable either.
		{"ends before it begins", leaf(trustedCA, func(c *x509.Certificate) {
			c.NotBefore, c.NotAfter = now.Add(30*day), now.Add(-30*day)
		}), defects{expired, notYet, untrusted}, false, 1},
		{"self-signed", func(n *fakenet.Network) (*tls.Config, *x509.Certificate) {
			return n.SelfSigned(&x509.Certificate{DNSNames: []string{target}})
		}, defects{untrusted}, true, 1},
		{"self-signed and trusted by this machine", func(n *fakenet.Network) (*tls.Config, *x509.Certificate) {
			cfg, cert := n.SelfSigned(&x509.Certificate{DNSNames: []string{target}})
			n.CAs().AddCert(cert)
			return cfg, cert
		}, defects{}, true, 1},
		{"intermediate sent", below(true, nil), defects{}, false, 2},
		{"intermediate not sent", below(false, nil), defects{untrusted}, false, 1},
		{"intermediate expired", below(true, past), defects{untrusted}, false, 2},
		// The chain was good while the leaf was, so only the leaf's own date is wrong.
		{"leaf and later intermediate expired", below(true, func(c *x509.Certificate) { c.NotAfter = now.Add(-10 * day) }, past),
			defects{expired}, false, 2},
		{"name only as common name", leaf(trustedCA, func(c *x509.Certificate) {
			c.DNSNames, c.Subject = nil, pkix.Name{CommonName: target}
		}), defects{mismatch}, false, 1},
		{"wildcard for one label", leaf(trustedCA, func(c *x509.Certificate) { c.DNSNames = []string{"*.example.com"} }), defects{}, false, 1},
		{"wildcard for two labels", leaf(trustedCA, func(c *x509.Certificate) { c.DNSNames = []string{"*.com"} }), defects{mismatch}, false, 1},
		{"not meant for servers", leaf(trustedCA, func(c *x509.Certificate) {
			c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}), defects{untrusted}, false, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().SetHost(target, "127.0.0.2")
			cfg, cert := tt.serve(n)
			srv := serveTLS(n, fakenet.Any(2), cfg)
			env := n.Env(fakenet.EnvOptions{Clock: clock.NewFake(now)})
			for _, watched := range append([]defects{allDefects}, defects{expired}, defects{mismatch}, defects{notYet}, defects{untrusted}) {
				outcome, reason := recipes.NotExposed, recipes.ReasonCertificateValid
				if len(tt.defects) > 0 {
					reason = recipes.ReasonWatchedDefectAbsent
				}
				for _, d := range slices.Backward(tt.defects) {
					if slices.Contains(watched, d) {
						outcome, reason = recipes.Exposed, defectReasons[d]
					}
				}
				res := run(t, env, "tls.certificate", certParams(srv.addr.Port(), watched))
				want(t, res, outcome, reason)
				f := certFacts(t, res)
				if !slices.Equal(f.Defects, tt.defects) || len(f.UncertainDefects) != 0 || f.SelfSigned != tt.selfSigned || f.SentCertificates != tt.sent {
					t.Errorf("facts: %s", canonical(f))
				}
				root := ""
				if !slices.Contains(tt.defects, untrusted) {
					root = sha(n.CA().Certificate().Raw)
					if tt.selfSigned {
						root = sha(cert.Raw)
					}
				}
				if f.RootSHA256 != root || f.LeafSHA256 != sha(cert.Raw) {
					t.Errorf("root %q, want %q; leaf %q", f.RootSHA256, root, f.LeafSHA256)
				}
			}
		})
	}
}

// Section 5.3: what is decided within 5 minutes of a boundary depends on the clock and decides nothing.
func TestCertificateBoundaries(t *testing.T) {
	t.Parallel()
	const margin = 5 * time.Minute
	boundary := time.Now().UTC().Truncate(time.Second)
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	ends := func(c *x509.Certificate) { c.NotBefore, c.NotAfter = boundary.Add(-30*day), boundary }
	begins := func(c *x509.Certificate) { c.NotBefore, c.NotAfter = boundary, boundary.Add(30*day) }
	long := func() *x509.Certificate {
		return &x509.Certificate{DNSNames: []string{target}, NotBefore: boundary.Add(-60 * day), NotAfter: boundary.Add(60 * day)}
	}
	own := func(change func(*x509.Certificate)) *tls.Config {
		template := long()
		change(template)
		cfg, _ := n.CA().Issue(template)
		return cfg
	}
	intermediate := func(change func(*x509.Certificate)) *tls.Config {
		ca := n.CA().Intermediate(change)
		cfg, _ := ca.Issue(long(), ca.Certificate())
		return cfg
	}
	servers := map[string]*tlsServer{
		"leaf ends":           serveTLS(n, fakenet.Any(2), own(ends)),
		"leaf begins":         serveTLS(n, fakenet.Any(2), own(begins)),
		"intermediate ends":   serveTLS(n, fakenet.Any(2), intermediate(ends)),
		"intermediate begins": serveTLS(n, fakenet.Any(2), intermediate(begins)),
	}
	fake := clock.NewFake(boundary)
	env := n.Env(fakenet.EnvOptions{Clock: fake})

	for _, tt := range []struct {
		server string
		defect recipes.CertificateDefect
		// The first offsets at which the result is uncertain and at which it is certain again. A certificate is
		// valid at the very instants notBefore and notAfter.
		uncertain, certain time.Duration
		badBefore          bool // whether the defect is there before the boundary, or after it
	}{
		{"leaf ends", recipes.DefectExpired, -margin + 1, margin + 1, false},
		{"leaf begins", recipes.DefectNotYetValid, -margin, margin, true},
		{"intermediate ends", recipes.DefectUntrustedChain, -margin + 1, margin + 1, false},
		{"intermediate begins", recipes.DefectUntrustedChain, -margin, margin, true},
	} {
		for _, offset := range []time.Duration{
			-day, tt.uncertain - 1, tt.uncertain, tt.uncertain + 1, 0, tt.certain - 1, tt.certain, tt.certain + 1, day,
		} {
			fake.Set(boundary.Add(offset))
			outcome, reason := recipes.NotExposed, recipes.ReasonCertificateValid
			certain, uncertain := "[]", "[]"
			switch {
			case offset >= tt.uncertain && offset < tt.certain:
				outcome, reason = recipes.Inconclusive, recipes.ReasonValidityBoundary
				uncertain = canonical([]recipes.CertificateDefect{tt.defect})
			case tt.badBefore == (offset < 0):
				outcome, reason = recipes.Exposed, defectReasons[tt.defect]
				certain = canonical([]recipes.CertificateDefect{tt.defect})
			}
			port := servers[tt.server].addr.Port()
			res := run(t, env, "tls.certificate", certParams(port, []recipes.CertificateDefect{tt.defect}))
			if res.Outcome != outcome || res.OutcomeReason != reason {
				t.Errorf("%s, %s after the boundary: %s (%s), want %s (%s)", tt.server, offset, res.Outcome, res.OutcomeReason, outcome, reason)
			}
			f := certFacts(t, res)
			if canonical(f.Defects) != certain || canonical(f.UncertainDefects) != uncertain {
				t.Errorf("%s, %s after the boundary: %s", tt.server, offset, canonical(f))
			}
			if (f.RootSHA256 != "") != (tt.defect != recipes.DefectUntrustedChain || outcome == recipes.NotExposed) {
				t.Errorf("%s, %s after the boundary: root %q", tt.server, offset, f.RootSHA256)
			}
			if !f.JudgedAt.Equal(boundary.Add(offset)) {
				t.Errorf("judged at %s", f.JudgedAt)
			}

			// An uncertain defect that is not watched does not get in the way, but it shows.
			res = run(t, env, "tls.certificate", certParams(port, []recipes.CertificateDefect{recipes.DefectNameMismatch}))
			reason = recipes.ReasonCertificateValid
			if outcome != recipes.NotExposed {
				reason = recipes.ReasonWatchedDefectAbsent
			}
			want(t, res, recipes.NotExposed, reason)
		}
	}
}

// A watched defect that is certain decides, although another one is uncertain.
func TestCertainDefectOutweighsAnUncertainOne(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Second)
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	// It lasts four minutes, so both of its dates are too close.
	cfg, _ := n.CA().Issue(&x509.Certificate{
		DNSNames: []string{"other.example.com"}, NotBefore: now.Add(-2 * time.Minute), NotAfter: now.Add(2 * time.Minute),
	})
	port := serveTLS(n, fakenet.Any(2), cfg).addr.Port()
	env := n.Env(fakenet.EnvOptions{Clock: clock.NewFake(now)})
	res := run(t, env, "tls.certificate", certParams(port, allDefects))
	want(t, res, recipes.Exposed, recipes.ReasonCertificateNameMismatch)
	if got := canonical(certFacts(t, res).UncertainDefects); got != `["expired","not_yet_valid"]` {
		t.Errorf("uncertain: %s", got)
	}
	res = run(t, env, "tls.certificate", certParams(port, []recipes.CertificateDefect{recipes.DefectNotYetValid}))
	want(t, res, recipes.Inconclusive, recipes.ReasonValidityBoundary)
}

// Whatever the error of the clock within the tolerance is, a determination agrees with the true time. An error
// beyond it cannot be noticed here, but the reading is recorded, so that the server can refuse it.
func TestWrongClock(t *testing.T) {
	t.Parallel()
	boundary := time.Now().UTC().Truncate(time.Second)
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	cfg, _ := n.CA().Issue(&x509.Certificate{DNSNames: []string{target}, NotBefore: boundary.Add(-30 * day), NotAfter: boundary})
	port := serveTLS(n, fakenet.Any(2), cfg).addr.Port()
	fake := clock.NewFake(boundary)
	env := n.Env(fakenet.EnvOptions{Clock: fake})
	params := certParams(port, []recipes.CertificateDefect{recipes.DefectExpired})
	determined := 0
	for _, truth := range []time.Duration{-12 * time.Minute, -6 * time.Minute, -time.Second, 0, time.Second, 6 * time.Minute, 12 * time.Minute} {
		for _, wrong := range []time.Duration{-5 * time.Minute, -time.Minute, 0, time.Minute, 5 * time.Minute} {
			fake.Set(boundary.Add(truth + wrong))
			res := run(t, env, "tls.certificate", params)
			if res.Outcome == recipes.Inconclusive {
				continue
			}
			determined++
			if (res.Outcome == recipes.Exposed) != (truth > 0) {
				t.Errorf("%s after the end, clock wrong by %s: %s", truth, wrong, res.Outcome)
			}
		}
	}
	if determined == 0 {
		t.Error("nothing was ever determined")
	}

	ahead := boundary.Add(10 * day)
	fake.Set(ahead)
	res := run(t, env, "tls.certificate", params)
	want(t, res, recipes.Exposed, recipes.ReasonCertificateExpired)
	if f := certFacts(t, res); !f.JudgedAt.Equal(ahead) || !res.StartedAt.Equal(ahead) || !res.FinishedAt.Equal(ahead) || !f.NotAfter.Equal(boundary) {
		t.Errorf("the reading of the clock is not recorded: %s", canonical(res))
	}
}

func TestCertificateConnectionOutcomes(t *testing.T) {
	t.Parallel()
	at := fakenet.On(2, servicePort)
	const control = 444
	withCert := func(change func(*tls.Config)) func(*fakenet.Network) uint16 {
		return func(n *fakenet.Network) uint16 {
			cfg, _ := n.Certificate(target)
			change(cfg)
			return serveTLS(n, fakenet.Any(2), cfg).addr.Port()
		}
	}
	for _, tt := range []struct {
		name    string
		script  func(*fakenet.Network) (port uint16)
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{"refused", func(n *fakenet.Network) uint16 { return n.Refuse(at).Port() }, recipes.NotExposed, recipes.ReasonConnectionRefused},
		{"timeout, path control succeeds", func(n *fakenet.Network) uint16 {
			n.Refuse(fakenet.On(2, control))
			return n.Drop(at).Port()
		}, recipes.NotExposed, recipes.ReasonFiltered},
		{"timeout, path control fails", func(n *fakenet.Network) uint16 {
			n.Drop(fakenet.On(2, control))
			return n.Drop(at).Port()
		}, recipes.Inconclusive, recipes.ReasonHostUnreachable},
		{"unreachable", func(n *fakenet.Network) uint16 { return n.Unreachable(at).Port() }, recipes.Inconclusive, recipes.ReasonHostUnreachable},
		{"local error", func(n *fakenet.Network) uint16 { return n.Fail(at, syscall.EMFILE).Port() }, recipes.Inconclusive, recipes.ReasonVantageError},
		{"plain HTTP", func(n *fakenet.Network) uint16 { return n.HTTP(fakenet.Any(2), fakenet.HTTPReply{}).Addr().Port() },
			recipes.Inconclusive, recipes.ReasonTLSError},
		// The connection was accepted, so the port is not filtered, whatever the control ports say.
		{"handshake hangs", func(n *fakenet.Network) uint16 {
			n.Refuse(fakenet.On(2, control))
			return n.Accept(fakenet.Any(2)).Port()
		}, recipes.Inconclusive, recipes.ReasonTLSError},
		{"connection closed at once", func(n *fakenet.Network) uint16 { return n.TCP(fakenet.Any(2), func(net.Conn) {}).Port() },
			recipes.Inconclusive, recipes.ReasonTLSError},
		{"client certificate demanded, TLS 1.2", withCert(func(c *tls.Config) {
			c.ClientAuth, c.MaxVersion = tls.RequireAnyClientCert, tls.VersionTLS12
		}), recipes.Inconclusive, recipes.ReasonTLSError},
		{"name refused", withCert(func(c *tls.Config) {
			c.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) { return nil, errors.New("unknown name") }
		}), recipes.Inconclusive, recipes.ReasonTLSError},
		{"TLS 1.0", withCert(func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS10, tls.VersionTLS10 }),
			recipes.NotExposed, recipes.ReasonCertificateValid},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().SetHost(target, "127.0.0.2")
			port := tt.script(n)
			timeouts := fakenet.DefaultTimeouts
			if tt.name == "handshake hangs" {
				timeouts.TLSHandshake = 300 * time.Millisecond
			}
			res := run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "tls.certificate", certParams(port, allDefects, control))
			want(t, res, tt.outcome, tt.reason)
			if n.Dialled(fakenet.On(2, port)) != 1 {
				t.Errorf("%d attempts", n.Dialled(fakenet.On(2, port)))
			}
			if a := res.Facts.PerAddress; len(a) != 1 || (a[0].Certificate != nil) != (tt.name == "TLS 1.0") {
				t.Errorf("facts: %s", canonical(res.Facts))
			}
		})
	}
}

// If the job ends, nothing was learnt about the server.
func TestInterruptedCertificateJob(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	silent := n.Accept(fakenet.Any(2))
	n.Drop(fakenet.On(2, servicePort))
	timeouts := fakenet.DefaultTimeouts
	timeouts.Connect, timeouts.TLSHandshake, timeouts.Job = 10*time.Second, 10*time.Second, 300*time.Millisecond
	env := n.Env(fakenet.EnvOptions{Timeouts: timeouts})
	for name, port := range map[string]uint16{"while connecting": servicePort, "during the handshake": silent.Port()} {
		t.Run(name, func(t *testing.T) {
			want(t, run(t, env, "tls.certificate", certParams(port, allDefects)), recipes.Inconclusive, recipes.ReasonVantageError)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cancelling := n.TCP(fakenet.Any(2), func(c net.Conn) {
		_, _ = c.Read(make([]byte, 1)) // The handshake has begun.
		cancel()
		_, _ = io.Copy(io.Discard, c)
	})
	res, err := lookup(t, "tls.certificate").Run(ctx, n.Env(fakenet.EnvOptions{}), target, []byte(certParams(cancelling.Port(), allDefects)))
	if err != nil {
		t.Fatal(err)
	}
	want(t, res, recipes.Inconclusive, recipes.ReasonVantageError)
}

// The rows of section 1.1 come before those of the recipe.
func TestCertificateResolutionStep(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		script  func(*fakenet.DNSServer)
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{"all denied", func(r *fakenet.DNSServer) { r.SetHost(target, "10.0.0.1", "169.254.169.254", "::1", "64:ff9b::7f00:1") },
			recipes.NotExposed, recipes.ReasonNonPublicAddress},
		{"NXDOMAIN", func(*fakenet.DNSServer) {}, recipes.NotExposed, recipes.ReasonNameNotFound},
		{"no address", func(r *fakenet.DNSServer) { r.Set(target, dns.TypeTXT, fakenet.Records(`TXT "x"`)) },
			recipes.NotExposed, recipes.ReasonNoAddress},
		{"SERVFAIL", func(r *fakenet.DNSServer) { r.SetAll(fakenet.ServFail()) }, recipes.Inconclusive, recipes.ReasonResolverFailure},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			tt.script(n.Resolver())
			want(t, run(t, n.Env(fakenet.EnvOptions{}), "tls.certificate", certParams(servicePort, allDefects)), tt.outcome, tt.reason)
			if got := n.Contacted(); !slices.Equal(got, []netip.AddrPort{n.Resolver().Addr()}) {
				t.Errorf("contacted %v", got)
			}
		})
	}
}

func TestCertificateSeveralAddresses(t *testing.T) {
	t.Parallel()
	v6 := netip.AddrPortFrom(netip.IPv6Loopback(), servicePort)
	at := func(host byte) netip.AddrPort { return fakenet.On(host, servicePort) }
	good := func(n *fakenet.Network, addr netip.AddrPort) {
		cfg, _ := n.Certificate(target)
		n.Forward(addr, serveTLS(n, fakenet.Any(9), cfg).addr)
	}
	bad := func(n *fakenet.Network, addr netip.AddrPort) {
		cfg, _ := n.Certificate("other.example.com")
		n.Forward(addr, serveTLS(n, fakenet.Any(9), cfg).addr)
	}
	broken := func(n *fakenet.Network, addr netip.AddrPort) {
		n.Forward(addr, n.TCP(fakenet.Any(9), func(net.Conn) {}))
	}
	refused := func(n *fakenet.Network, addr netip.AddrPort) { n.Refuse(addr) }
	unreachable := func(n *fakenet.Network, addr netip.AddrPort) { n.Unreachable(addr) }
	type host = func(*fakenet.Network, netip.AddrPort)
	for _, tt := range []struct {
		name    string
		hosts   map[netip.AddrPort]host
		noIPv6  bool
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{"one exposed among several", map[netip.AddrPort]host{at(2): good, at(3): broken, at(4): bad}, false,
			recipes.Exposed, recipes.ReasonCertificateNameMismatch},
		{"all clean", map[netip.AddrPort]host{at(2): good, at(3): refused}, false, recipes.NotExposed, recipes.ReasonCertificateValid},
		{"mixed with inconclusive", map[netip.AddrPort]host{at(2): good, at(3): broken}, false, recipes.Inconclusive, recipes.ReasonTLSError},
		{"only IPv6 is exposed", map[netip.AddrPort]host{at(2): good, v6: bad}, false,
			recipes.Exposed, recipes.ReasonCertificateNameMismatch},
		{"both families clean", map[netip.AddrPort]host{at(2): good, v6: good}, false, recipes.NotExposed, recipes.ReasonCertificateValid},
		{"no IPv6 here", map[netip.AddrPort]host{at(2): good, v6: unreachable}, true,
			recipes.Inconclusive, recipes.ReasonAddressFamilyUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			if tt.noIPv6 {
				n.WithoutIPv6()
			}
			var names []string
			for addr, h := range tt.hosts {
				h(n, addr)
				names = append(names, addr.Addr().String())
			}
			n.Resolver().SetHost(target, names...)
			res := run(t, n.Env(fakenet.EnvOptions{}), "tls.certificate", certParams(servicePort, allDefects))
			want(t, res, tt.outcome, tt.reason)
			if len(res.Facts.PerAddress) != len(tt.hosts) {
				t.Errorf("facts: %s", canonical(res.Facts))
			}
			for addr := range tt.hosts {
				if n.Dialled(addr) != 1 {
					t.Errorf("%s was dialled %d times", addr, n.Dialled(addr))
				}
			}
		})
	}
}

// The reason of the run must not call the certificate valid if one of the addresses serves one with another defect,
// whatever the order of the addresses.
func TestCertificateUnwatchedDefectAtOneAddress(t *testing.T) {
	t.Parallel()
	for _, hosts := range [][2]byte{{2, 3}, {3, 2}} {
		n := fakenet.New(t)
		good, _ := n.Certificate(target)
		bad, _ := n.Certificate("other.example.com")
		n.Forward(fakenet.On(hosts[0], servicePort), serveTLS(n, fakenet.Any(9), good).addr)
		n.Forward(fakenet.On(hosts[1], servicePort), serveTLS(n, fakenet.Any(9), bad).addr)
		n.Refuse(fakenet.On(1, servicePort))
		n.Resolver().SetHost(target, "127.0.0.1", "127.0.0.2", "127.0.0.3")
		res := run(t, n.Env(fakenet.EnvOptions{}), "tls.certificate", certParams(servicePort, []recipes.CertificateDefect{recipes.DefectExpired}))
		want(t, res, recipes.NotExposed, recipes.ReasonWatchedDefectAbsent)
	}
}

func TestCertificateFacts(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	cfg, cert := n.UntrustedCA().Issue(&x509.Certificate{DNSNames: []string{target}, NotBefore: now.Add(-day), NotAfter: now.Add(2 * time.Minute)})
	cfg.MaxVersion = tls.VersionTLS12
	port := serveTLS(n, fakenet.Any(2), cfg).addr.Port()
	res := run(t, n.Env(fakenet.EnvOptions{Clock: clock.NewFake(now)}), "tls.certificate", certParams(port, allDefects))
	wantFacts := `{"addresses":["127.0.0.2"],"perAddress":[{"address":"127.0.0.2","outcome":"exposed","reason":"certificate_untrusted",` +
		`"certificate":{"judgedAt":"2026-12-24T10:00:00Z","tlsVersion":"TLS 1.2","leafSha256":"` + sha(cert.Raw) + `",` +
		`"notBefore":"2026-12-23T10:00:00Z","notAfter":"2026-12-24T10:02:00Z","selfSigned":false,"sentCertificates":1,` +
		`"defects":["untrusted_chain"],"uncertainDefects":["expired"]}}]}`
	if got := canonical(res.Facts); got != wantFacts {
		t.Errorf("got  %s\nwant %s", got, wantFacts)
	}
}

// Nothing but the resolver and the target is contacted, whatever hosts the certificate names, and the target gets
// a handshake and nothing else.
func TestCertificateContactsOnlyTheTarget(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	n.Resolver().SetHost("ca.example.net", "127.0.0.7")
	other := n.HTTP(fakenet.Any(7), fakenet.HTTPReply{})
	urls := []string{"http://" + other.Addr().String() + "/ca.der", "http://ca.example.net:" + canonical(other.Addr().Port()) + "/"}
	ca := n.CA().Intermediate(nil)
	cfg, _ := ca.Issue(&x509.Certificate{ // Without the intermediate, which its URL would give.
		DNSNames: []string{target}, IssuingCertificateURL: urls, OCSPServer: urls, CRLDistributionPoints: urls,
	})
	cfg.ClientAuth = tls.RequestClientCert
	srv := serveTLS(n, fakenet.Any(2), cfg)
	res := run(t, n.Env(fakenet.EnvOptions{}), "tls.certificate", certParams(srv.addr.Port(), allDefects))
	want(t, res, recipes.Exposed, recipes.ReasonCertificateUntrusted)

	contacted := []netip.AddrPort{n.Resolver().Addr(), srv.addr}
	slices.SortFunc(contacted, netip.AddrPort.Compare)
	if got := n.Contacted(); !slices.Equal(got, contacted) {
		t.Errorf("contacted %v, want %v", got, contacted)
	}
	if len(other.Requests()) != 0 {
		t.Error("a host named in the certificate got a request")
	}
	for _, q := range n.Resolver().Queries() {
		if q.Name != target {
			t.Errorf("query for %s", q.Name)
		}
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		srv.mu.Lock()
		names, received, certs := srv.names, srv.received, srv.clientCerts
		srv.mu.Unlock()
		if len(names) == 0 && time.Now().Before(deadline) {
			continue // The server has not seen the end of the connection yet.
		}
		if !slices.Equal(names, []string{target}) || len(received) != 0 || certs != 0 {
			t.Errorf("SNI %q, %d bytes, %d client certificates", names, len(received), certs)
		}
		return
	}
}

// Text in a certificate is chosen by its maker and must appear nowhere.
func TestCertificateSecretHygiene(t *testing.T) {
	const canary = "canary-9b1f"
	var logged bytes.Buffer
	defer func(w io.Writer, l *slog.Logger) { log.SetOutput(w); slog.SetDefault(l) }(log.Writer(), slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(&logged)

	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	template := &x509.Certificate{
		Subject:  pkix.Name{CommonName: canary, Organization: []string{canary}},
		DNSNames: []string{canary + ".example.com"}, EmailAddresses: []string{canary + "@example.com"},
		IssuingCertificateURL: []string{"http://" + canary + ".example.com/"},
	}
	named := func(c *x509.Certificate) { c.Subject.CommonName = canary }
	ca := n.CA().Intermediate(named)
	chained, _ := ca.Issue(template, ca.Certificate())
	unchained, _ := ca.Issue(template)
	selfSigned, _ := n.SelfSigned(template)
	refusing, _ := n.SelfSigned(template)
	refusing.ClientAuth, refusing.MaxVersion = tls.RequireAnyClientCert, tls.VersionTLS12
	ports := map[string]uint16{"not TLS": n.Raw(fakenet.Any(2), canary).Port()}
	for name, cfg := range map[string]*tls.Config{"chained": chained, "unchained": unchained, "self-signed": selfSigned, "refusing": refusing} {
		ports[name] = serveTLS(n, fakenet.Any(2), cfg).addr.Port()
	}
	env := n.Env(fakenet.EnvOptions{})
	for name, port := range ports {
		res := run(t, env, "tls.certificate", certParams(port, allDefects))
		slog.Info("result", "result", res) // What a careless caller would log.
		if text := canonical(res); strings.Contains(text, canary) {
			t.Errorf("%s: %s", name, text)
		}
	}
	log.SetOutput(io.Discard)
	slog.SetDefault(slog.New(slog.DiscardHandler))
	if strings.Contains(logged.String(), canary) {
		t.Errorf("log: %s", logged.String())
	}
	if !strings.Contains(logged.String(), "certificate_name_mismatch") {
		t.Error("the log was not captured")
	}
}

func TestCertificateParameters(t *testing.T) {
	const all = `["expired","name_mismatch","not_yet_valid","untrusted_chain"]`
	for _, tt := range []struct{ name, params, canonical string }{ // An empty canonical form means rejected.
		{"defaults", `{"defects":["expired"]}`, `{"port":443,"defects":["expired"],"controlPorts":[80]}`},
		{"order and space", ` { "controlPorts": [443, 22, 80], "defects": ["untrusted_chain","not_yet_valid","name_mismatch","expired"], "port": 8443 } `,
			`{"port":8443,"defects":` + all + `,"controlPorts":[22,80,443]}`},
		{"no control ports", `{"port":1,"defects":["untrusted_chain"],"controlPorts":[]}`, `{"port":1,"defects":["untrusted_chain"],"controlPorts":[]}`},
		{"no defects", `{"port":443}`, ""},
		{"empty list", `{"defects":[]}`, ""},
		{"unknown defect", `{"defects":["revoked"]}`, ""},
		{"unknown defect among known ones", `{"defects":["expired","self_signed"]}`, ""},
		{"defect in another case", `{"defects":["Expired"]}`, ""},
		{"empty name", `{"defects":[""]}`, ""},
		{"defect twice", `{"defects":["expired","name_mismatch","expired"]}`, ""},
		{"defect as text", `{"defects":"expired"}`, ""},
		{"defect as number", `{"defects":[1]}`, ""},
		{"null", `{"defects":null}`, ""},
		{"null in the list", `{"defects":["expired",null]}`, ""},
		{"port 0", `{"port":0,"defects":["expired"]}`, ""},
		{"port too high", `{"port":65536,"defects":["expired"]}`, ""},
		{"port as text", `{"port":"443","defects":["expired"]}`, ""},
		{"port null", `{"port":null,"defects":["expired"]}`, ""},
		{"five control ports", `{"defects":["expired"],"controlPorts":[1,2,3,4,5]}`, ""},
		{"control port 0", `{"defects":["expired"],"controlPorts":[0]}`, ""},
		{"control port too high", `{"defects":["expired"],"controlPorts":[65536]}`, ""},
		{"control port twice", `{"defects":["expired"],"controlPorts":[80,80]}`, ""},
		{"unknown member", `{"defects":["expired"],"serverName":"x"}`, ""},
		{"member in another case", `{"Defects":["expired"]}`, ""},
		{"member twice", `{"defects":["expired"],"defects":["expired"]}`, ""},
		{"not an object", `["expired"]`, ""},
		{"not JSON", `expired`, ""},
		{"empty", ``, ""},
		{"too long", `{"defects":["expired"]` + strings.Repeat(" ", 5000) + `}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) { checkParams(t, "tls.certificate", tt.params, tt.canonical) })
	}
	checkTargets(t, "tls.certificate", `{"defects":["expired"]}`)
}

// checkParams tests one set of parameters. An empty canonical form means that they must be rejected before
// anything is sent, which the nil environment shows.
func checkParams(t *testing.T, id, params, canonicalForm string) {
	t.Helper()
	recipe := lookup(t, id)
	got, err := recipe.CanonicalParams([]byte(params))
	if canonicalForm == "" {
		var paramErr *recipes.ParamError
		if !errors.As(err, &paramErr) {
			t.Fatalf("accepted as %s, err = %v", got, err)
		}
		if _, err := recipe.Run(t.Context(), nil, target, []byte(params)); !errors.As(err, &paramErr) {
			t.Errorf("Run: %v", err)
		}
		return
	}
	if err != nil || string(got) != canonicalForm {
		t.Fatalf("got  %s, %v\nwant %s", got, err, canonicalForm)
	}
	if again, err := recipe.CanonicalParams(got); err != nil || !bytes.Equal(again, got) {
		t.Errorf("the canonical form changes: %s, %v", again, err)
	}
}

func checkTargets(t *testing.T, id, params string) {
	t.Helper()
	for _, bad := range []string{"", "8.8.8.8", "::1", "127.1", "0x7f.0.0.1", "Example.com", "example.com.", "example.com:80", "a/b", "*.example.com"} {
		var paramErr *recipes.ParamError
		if _, err := lookup(t, id).Run(t.Context(), nil, bad, []byte(params)); !errors.As(err, &paramErr) {
			t.Errorf("target %q: %v", bad, err)
		}
	}
}
