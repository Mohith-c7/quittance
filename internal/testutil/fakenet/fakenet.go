// Package fakenet provides fake DNS servers, TCP ports and HTTP(S) servers on loopback, and a guard that
// reaches them and nothing else. A test builds the servers it needs and then asks for a guard or an
// environment for recipes:
//
//	n := fakenet.New(t)
//	n.Resolver().Set("www.example.com", dns.TypeA, fakenet.Records("A 127.0.0.2"))
//	web := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 200, Body: "hello"})
//	env := n.Env(fakenet.EnvOptions{})
//
// Every server gets an address of its own in 127.0.0.0/8 (Any(2) is a free port of 127.0.0.2), so a name can
// have several addresses that behave differently on the same port. Connections pass a real netguard with
// the strict policy plus StrictWithAllow; the network fails the test if anything is dialled outside
// loopback. Only test files may import this package.
package fakenet

import (
	"context"
	"crypto/x509"
	"errors"
	"maps"
	"net"
	"net/netip"
	"os"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// StrictWithAllow is the strict policy with an explicit list of exact destinations.
func StrictWithAllow(addrs ...netip.AddrPort) netguard.Policy {
	return netguard.AllowForTest(netguard.Strict(), addrs...)
}

// Any returns 127.0.0.host with port 0, which stands for a free port.
func Any(host byte) netip.AddrPort { return On(host, 0) }

// On returns a port of 127.0.0.host.
func On(host byte, port uint16) netip.AddrPort {
	return netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, host}), port)
}

// Network is the set of fakes that belong to one test.
type Network struct {
	t         testing.TB
	ca        *Authority
	roots     *x509.CertPool
	mu        sync.Mutex
	allowed   []netip.AddrPort
	behaviour map[netip.AddrPort]dialBehaviour
	dialled   map[netip.AddrPort]int
	contacted map[netip.AddrPort]bool // over UDP too
	resolver  *DNSServer
	nsPort    uint16
	noIPv6    bool
}

// dialBehaviour is the result of a TCP connection attempt that no listener on loopback can produce.
type dialBehaviour struct {
	drop bool
	err  error
	to   netip.AddrPort // where the connection really goes
}

// New returns an empty network. Its servers stop when the test ends.
func New(t testing.TB) *Network {
	t.Helper()
	n := &Network{
		t: t, ca: newAuthority(t, "fakenet CA"), roots: x509.NewCertPool(),
		behaviour: map[netip.AddrPort]dialBehaviour{}, dialled: map[netip.AddrPort]int{}, contacted: map[netip.AddrPort]bool{},
	}
	n.roots.AddCert(n.ca.cert)
	return n
}

// allow registers a destination that the guard may reach.
func (n *Network) allow(addr netip.AddrPort) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.allowed = append(n.allowed, addr)
}

func (n *Network) script(addr netip.AddrPort, b dialBehaviour) netip.AddrPort {
	if addr.Port() == 0 {
		n.t.Fatalf("fakenet: %s needs a port", addr)
	}
	n.allow(addr)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.behaviour[addr] = b
	return addr
}

// Drop makes connection attempts to addr hang, as a firewall that discards packets does.
func (n *Network) Drop(addr netip.AddrPort) netip.AddrPort {
	return n.script(addr, dialBehaviour{drop: true})
}

// Refuse makes connection attempts to addr fail at once with the error of the operating system for a refused
// connection. A closed port gives the same error, but only after two seconds on Windows; ClosedPort is one.
func (n *Network) Refuse(addr netip.AddrPort) netip.AddrPort { return n.Fail(addr, errRefused) }

// Unreachable makes connection attempts to addr fail because there is no route to the network.
func (n *Network) Unreachable(addr netip.AddrPort) netip.AddrPort {
	return n.Fail(addr, errNetworkUnreachable)
}

// Forward makes connection attempts to addr arrive at a server of this network. A recipe with a fixed port, such
// as 80, can then be tested without the right to listen on it, and one with IPv6 on a machine that has none.
func (n *Network) Forward(addr, server netip.AddrPort) netip.AddrPort {
	return n.script(addr, dialBehaviour{to: server})
}

// WithoutIPv6 makes the machine one that has no route for IPv6. It does not change connection attempts: script
// those that such a machine would fail with Unreachable.
func (n *Network) WithoutIPv6() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.noIPv6 = true
}

// route is what the guard asks instead of the operating system. By default there is a route to everything,
// whatever the machine that runs the test has.
func (n *Network) route(dst netip.AddrPort) (netip.Addr, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case dst.Addr().Is4():
		return netip.AddrFrom4([4]byte{127, 0, 0, 1}), nil
	case n.noIPv6:
		return netip.Addr{}, os.NewSyscallError("connect", errNetworkUnreachable)
	}
	return netip.IPv6Loopback(), nil
}

// Fail makes connection attempts to addr fail with a system error.
func (n *Network) Fail(addr netip.AddrPort, errno syscall.Errno) netip.AddrPort {
	return n.script(addr, dialBehaviour{err: errno})
}

// ClosedPort returns a port that had a listener a moment ago, so that the operating system refuses
// connections to it.
func (n *Network) ClosedPort(host byte) netip.AddrPort {
	n.t.Helper()
	ln := n.listen(Any(host))
	addr := addrPort(ln.Addr())
	if err := ln.Close(); err != nil {
		n.t.Fatal(err)
	}
	n.allow(addr)
	return addr
}

// Dialled returns how many TCP connections to addr were attempted.
func (n *Network) Dialled(addr netip.AddrPort) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.dialled[addr]
}

// Contacted returns every address that the guard connected to or tried to, over TCP and UDP, in ascending order.
// Nothing can be sent past it: package netguard has a test that no other code opens connections.
func (n *Network) Contacted() []netip.AddrPort {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.SortedFunc(maps.Keys(n.contacted), netip.AddrPort.Compare)
}

// dial is what the guard uses instead of a net.Dialer, after its policy has permitted the destination.
func (n *Network) dial(ctx context.Context, network, address string) (net.Conn, error) {
	addr, err := netip.ParseAddrPort(address)
	if err != nil {
		n.t.Errorf("fakenet: the guard dialled %q, which is not an address", address)
		return nil, err
	}
	if !addr.Addr().IsLoopback() {
		n.t.Errorf("fakenet: connection to %s, which is not on loopback", addr)
		return nil, errors.New("fakenet: not on loopback")
	}
	var behaviour dialBehaviour
	n.mu.Lock()
	n.contacted[addr] = true
	if network == "tcp" {
		n.dialled[addr]++
		behaviour = n.behaviour[addr]
	}
	n.mu.Unlock()
	switch {
	case behaviour.drop:
		<-ctx.Done()
		return nil, &net.OpError{Op: "dial", Net: network, Addr: net.TCPAddrFromAddrPort(addr), Err: ctx.Err()}
	case behaviour.err != nil:
		return nil, &net.OpError{Op: "dial", Net: network, Addr: net.TCPAddrFromAddrPort(addr),
			Err: os.NewSyscallError("connect", behaviour.err)}
	case behaviour.to.IsValid():
		address = behaviour.to.String()
	}
	if network == "tcp" {
		// Only Drop is for steps that run out of time. A server on loopback answers, but a busy machine may let it wait longer
		// than the short timeouts of a test, which would then blame the target.
		var cancel context.CancelFunc
		ctx, cancel = patiently(ctx)
		defer cancel()
	}
	return new(net.Dialer).DialContext(ctx, network, address)
}

// patiently returns a context that is cancelled with ctx but ignores its deadline, for at most connectPatience.
func patiently(ctx context.Context) (context.Context, context.CancelFunc) {
	if errors.Is(ctx.Err(), context.Canceled) {
		return context.WithCancel(ctx) // AfterFunc would cancel it only a moment later.
	}
	patient, cancel := context.WithTimeout(context.WithoutCancel(ctx), connectPatience)
	stop := context.AfterFunc(ctx, func() {
		if errors.Is(ctx.Err(), context.Canceled) {
			cancel()
		}
	})
	return patient, func() { stop(); cancel() }
}

func (n *Network) listen(addr netip.AddrPort) net.Listener {
	n.t.Helper()
	ln, err := net.Listen("tcp", addr.String())
	if err != nil {
		n.t.Fatalf("fakenet: %v", err)
	}
	return ln
}

func addrPort(a net.Addr) netip.AddrPort {
	addr := netip.MustParseAddrPort(a.String())
	return netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port())
}

// CAs returns the pool with the authority that signs the certificates of the HTTPS servers.
func (n *Network) CAs() *x509.CertPool { return n.roots }

const (
	// DefaultDNSTimeout is that of production. Loopback answers at once, but a busy machine may not run the
	// server for some hundred milliseconds, and a shorter timeout then turns its answer into a failure. A query
	// to a silent server takes two of these.
	DefaultDNSTimeout = 2 * time.Second

	// connectPatience bounds a connection attempt to a server of the network, whatever the timeouts of the test are.
	connectPatience = 15 * time.Second
)

// DefaultTimeouts are the timeouts of recipes in tests. Connect is short, because many tests let it run out with Drop; attempts
// that reach a server are not subject to it. The others are as long as in production: a busy machine may need
// seconds for a handshake. A test that lets one of them run out sets it.
var DefaultTimeouts = recipes.Timeouts{
	Connect: 400 * time.Millisecond, TLSHandshake: 10 * time.Second, ResponseHeader: 10 * time.Second, Job: 45 * time.Second,
}

// Guard returns a guard that may reach what the network contains now, through the resolvers given or, without
// any, through Resolver.
func (n *Network) Guard(resolvers ...netip.AddrPort) *netguard.Guard {
	n.t.Helper()
	return n.GuardWith(netguard.Strict(), DefaultDNSTimeout, resolvers...)
}

// GuardWith returns a guard with another policy, to which the destinations in the network are added.
func (n *Network) GuardWith(policy netguard.Policy, dnsTimeout time.Duration, resolvers ...netip.AddrPort) *netguard.Guard {
	n.t.Helper()
	if len(resolvers) == 0 {
		resolvers = []netip.AddrPort{n.Resolver().Addr()}
	}
	resolver, err := netguard.NewResolver(resolvers)
	if err != nil {
		n.t.Fatal(err)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	guard, err := netguard.New(netguard.AllowForTest(policy, n.allowed...), resolver)
	if err != nil {
		n.t.Fatal(err)
	}
	return guard.WithHooksForTest(netguard.HooksForTest{
		Dial: n.dial, Route: n.route, DNSTimeout: dnsTimeout, NameServerPort: n.nsPort, Roots: n.roots,
	})
}

// EnvOptions changes the environment that Env returns. Zero members have usable defaults.
type EnvOptions struct {
	Guard           *netguard.Guard
	ControlEndpoint string
	Clock           clock.Clock
	Timeouts        recipes.Timeouts
}

// Env returns an environment for recipes in this network.
func (n *Network) Env(o EnvOptions) *recipes.Env {
	n.t.Helper()
	if o.Guard == nil {
		o.Guard = n.Guard()
	}
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	if o.Timeouts == (recipes.Timeouts{}) {
		o.Timeouts = DefaultTimeouts
	}
	env, err := recipes.NewEnv(recipes.EnvConfig{
		Guard: o.Guard, ControlEndpoint: o.ControlEndpoint, Version: "v0.0.0-test", Clock: o.Clock,
	})
	if err != nil {
		n.t.Fatal(err)
	}
	return env.WithTimeoutsForTest(o.Timeouts)
}
