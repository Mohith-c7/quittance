package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"syscall"
	"testing"
	"time"
)

func newTestGuard(t *testing.T, h HooksForTest) *Guard {
	t.Helper()
	resolver, err := NewResolver([]netip.AddrPort{netip.MustParseAddrPort("8.8.8.8:53")})
	if err != nil {
		t.Fatal(err)
	}
	guard, err := New(Strict(), resolver)
	if err != nil {
		t.Fatal(err)
	}
	return guard.WithHooksForTest(h)
}

func dialFailureOf(t *testing.T, g *Guard, addr string) DialFailure {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := g.DialTCP(ctx, netip.MustParseAddrPort(addr))
	if err == nil {
		_ = conn.Close()
		t.Fatalf("connected to %s", addr)
	}
	var dialErr *DialError
	if !errors.As(err, &dialErr) {
		t.Fatalf("%s: %v", addr, err)
	}
	return dialErr.Failure
}

// The error codes are those of the operating system the test runs on.
func TestMissingFamilyIsToldFromUnreachable(t *testing.T) {
	const v6, v4 = "[2606:4700::1]:443", "8.8.8.8:443"
	unreachable, noAddress, noFamily := unreachableErrnos[0], noFamilyErrnos[0], noFamilyErrnos[1]
	public := netip.MustParseAddr("2606:4700::2")
	noRoute := func(errno error) func(netip.AddrPort) (netip.Addr, error) {
		return func(netip.AddrPort) (netip.Addr, error) { return netip.Addr{}, os.NewSyscallError("connect", errno) }
	}
	onlyFor := func(addr string) func(netip.AddrPort) (netip.Addr, error) {
		return func(dst netip.AddrPort) (netip.Addr, error) {
			if dst.Addr() == netip.MustParseAddr(addr) {
				return public, nil
			}
			return netip.Addr{}, unreachable
		}
	}
	from := func(source string) func(netip.AddrPort) (netip.Addr, error) {
		return func(netip.AddrPort) (netip.Addr, error) { return netip.MustParseAddr(source), nil }
	}
	for _, tt := range []struct {
		name, addr string
		dial       error
		route      func(netip.AddrPort) (netip.Addr, error)
		want       DialFailure
	}{
		{"no IPv6 route", v6, unreachable, noRoute(unreachable), DialNoFamily},
		{"no IPv6 route, host unreachable", v6, unreachableErrnos[1], noRoute(unreachableErrnos[1]), DialNoFamily},
		{"no IPv6 address", v6, noAddress, noRoute(noAddress), DialNoFamily},
		{"IPv6 is switched off", v6, noFamily, noRoute(noFamily), DialNoFamily},
		{"only a link-local IPv6 address", v6, context.DeadlineExceeded, from("fe80::1%eth0"), DialNoFamily},
		{"no IPv4 route", v4, unreachable, noRoute(unreachable), DialNoFamily},
		{"a self-assigned IPv4 address without a route", v4, unreachableErrnos[1], noRoute(unreachableErrnos[1]), DialNoFamily},

		{"a router says unreachable", v6, unreachable, from("2606:4700::2"), DialUnreachable},
		{"a router says unreachable, IPv4", v4, unreachable, from("192.168.1.2"), DialUnreachable},
		{"no answer", v6, context.DeadlineExceeded, from("2606:4700::2"), DialTimeout},
		// Behind NAT such an address reaches the internet, so the timeout is one of the target.
		{"no answer, link-local IPv4 address with a route", v4, context.DeadlineExceeded, from("169.254.7.7"), DialTimeout},
		{"a route to the internet but not to the address", v6, unreachable, onlyFor("2001:7fd::1"), DialUnreachable},
		{"a route to the address only", v6, unreachable, onlyFor("2606:4700::1"), DialUnreachable},
		{"no free port", v6, noAddress, from("2606:4700::2"), DialOther},
		{"the system does not say", v6, unreachable, noRoute(syscall.EMFILE), DialUnreachable},
		{"refused", v6, refusedErrnos[0], noRoute(unreachable), DialRefused},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newTestGuard(t, HooksForTest{
				Dial: func(context.Context, string, string) (net.Conn, error) {
					return nil, &net.OpError{Op: "dial", Net: "tcp", Err: tt.dial}
				},
				Route: tt.route,
			})
			if got := dialFailureOf(t, g, tt.addr); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestRoutedFamilies(t *testing.T) {
	const v4, linkLocal4, v6, linkLocal6 = "192.168.1.2", "169.254.7.7", "2606:4700::2", "fe80::1%eth0"
	for _, tt := range []struct {
		name             string
		source4, source6 string
		err4, err6       error
		want             Families
		unknown          bool
	}{
		{"both", v4, v6, nil, nil, Families{true, true}, false},
		{"IPv4 only", v4, v6, nil, unreachableErrnos[0], Families{IPv4: true}, false},
		{"IPv6 only", v4, v6, noFamilyErrnos[0], nil, Families{IPv6: true}, false},
		{"none", v4, v6, unreachableErrnos[0], unreachableErrnos[0], Families{}, false},
		{"the system does not say", v4, v6, nil, syscall.EMFILE, Families{IPv4: true}, true},
		{"link-local addresses", linkLocal4, linkLocal6, nil, nil, Families{IPv4: true}, false},
	} {
		g := newTestGuard(t, HooksForTest{Route: func(dst netip.AddrPort) (netip.Addr, error) {
			if dst.Addr().Is4() {
				return netip.MustParseAddr(tt.source4), tt.err4
			}
			return netip.MustParseAddr(tt.source6), tt.err6
		}})
		if got, err := g.RoutedFamilies(); got != tt.want || (err != nil) != tt.unknown {
			t.Errorf("%s: %+v, %v", tt.name, got, err)
		}
	}
}

// The addresses that stand for the internet must be public, or a private network would pass for it.
func TestRouteProbesArePublic(t *testing.T) {
	for _, addr := range append(append([]netip.Addr{}, internetIPv4...), internetIPv6...) {
		if _, err := Strict().checkAddr(addr); err != nil {
			t.Error(err)
		}
	}
}

func TestSystemRouteSendsNothing(t *testing.T) {
	listener, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	source, err := systemRoute(netip.MustParseAddrPort(listener.LocalAddr().String()))
	if err != nil || !source.IsLoopback() {
		t.Fatalf("source %s, %v", source, err)
	}
	if err := listener.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if n, from, err := listener.ReadFrom(make([]byte, 1)); err == nil {
		t.Errorf("%d bytes from %s", n, from)
	}
}

// On a machine without a family, the real errors of its operating system must lead to DialNoFamily. The
// attempt leaves the machine only if RoutedFamilies is wrong.
func TestMissingFamilyOnThisMachine(t *testing.T) {
	g := newTestGuard(t, HooksForTest{})
	families, err := g.RoutedFamilies()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", families)
	for addr, routed := range map[netip.Addr]bool{internetIPv4[0]: families.IPv4, internetIPv6[0]: families.IPv6} {
		if routed {
			continue
		}
		if got := dialFailureOf(t, g, netip.AddrPortFrom(addr, 53).String()); got != DialNoFamily {
			t.Errorf("%s: %s", addr, got)
		}
	}
}
