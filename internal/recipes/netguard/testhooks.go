package netguard

import (
	"context"
	"crypto/x509"
	"net"
	"net/netip"
	"slices"
	"time"
)

// Tests need to reach fake targets on loopback. Go has no way to offer that to test code of other packages
// only, so these functions carry the suffix ForTest and TestSourceWalk fails if any code outside test files
// and internal/testutil uses such a name. No configuration leads here.

// AllowForTest adds exact destinations to a policy. Tests use it as fakenet.StrictWithAllow.
func AllowForTest(p Policy, addrs ...netip.AddrPort) Policy {
	p.exact = append(slices.Clone(p.exact), addrs...)
	return p
}

// HooksForTest replaces parts of a guard. Zero members keep the production value.
type HooksForTest struct {
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// Route returns the source address for packets to dst, or the error of the operating system.
	Route          func(dst netip.AddrPort) (netip.Addr, error)
	DNSTimeout     time.Duration
	NameServerPort uint16
	Roots          *x509.CertPool
}

// WithHooksForTest returns a copy of the guard, and of its resolver, with the replacements. Every
// destination is still judged by the policy.
func (g *Guard) WithHooksForTest(h HooksForTest) *Guard {
	guard, resolver := *g, *g.resolver
	guard.resolver = &resolver
	if h.Dial != nil {
		guard.dial, resolver.ex.dial = h.Dial, h.Dial
	}
	if h.Route != nil {
		guard.route = h.Route
	}
	if h.DNSTimeout != 0 {
		resolver.ex.timeout = h.DNSTimeout
	}
	if h.NameServerPort != 0 {
		guard.nameServerPort = h.NameServerPort
	}
	if h.Roots != nil {
		guard.roots = h.Roots
	}
	return &guard
}
