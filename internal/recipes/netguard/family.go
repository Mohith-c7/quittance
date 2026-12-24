package netguard

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"syscall"
)

// Families says for which address families this machine has a route to the internet.
type Families struct{ IPv4, IPv6 bool }

// Addresses that stand for the internet when the operating system is asked for a route: the DNS root servers
// a and k. Nothing is sent to them.
var (
	internetIPv4 = []netip.Addr{netip.MustParseAddr("198.41.0.4"), netip.MustParseAddr("193.0.14.129")}
	internetIPv6 = []netip.Addr{netip.MustParseAddr("2001:503:ba3e::2:30"), netip.MustParseAddr("2001:7fd::1")}
)

// routeFunc returns the source address the operating system would use for packets to dst, or its error.
type routeFunc func(dst netip.AddrPort) (netip.Addr, error)

// systemRoute connects a UDP socket. That makes the operating system choose a route and a source address and
// sends nothing.
func systemRoute(dst netip.AddrPort) (netip.Addr, error) {
	conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(dst))
	if err != nil {
		return netip.Addr{}, err
	}
	defer func() { _ = conn.Close() }() // Nothing was written.
	source, err := netip.ParseAddrPort(conn.LocalAddr().String())
	return source.Addr().Unmap(), err
}

// RoutedFamilies reports the address families for which the machine has a route to the internet, without
// sending a packet. A route is no proof that packets arrive. The error means that the operating system did
// not say; the family is then reported as not routed.
func (g *Guard) RoutedFamilies() (Families, error) {
	v4, err4 := g.routed(internetIPv4)
	v6, err6 := g.routed(internetIPv6)
	return Families{IPv4: v4, IPv6: v6}, errors.Join(err4, err6)
}

// familyUnavailable reports whether the machine certainly has no usable route for the family of dst. It asks
// about dst itself too: if there is a route to it, the family is not what is missing.
func (g *Guard) familyUnavailable(dst netip.Addr) bool {
	internet := internetIPv6
	if dst.Is4() {
		internet = internetIPv4
	}
	ok, err := g.routed(slices.Concat([]netip.Addr{dst}, internet))
	return !ok && err == nil
}

// routed reports whether there is a usable route to one of the addresses. The error is set if there is none
// but the operating system failed for another reason than the lack of a route.
func (g *Guard) routed(dsts []netip.Addr) (bool, error) {
	var unknown error
	for _, dst := range dsts {
		source, err := g.route(netip.AddrPortFrom(dst, 53)) // Any port; none is contacted.
		switch {
		case err == nil && !(source.Is6() && source.IsLinkLocalUnicast()):
			return true, nil
		case err == nil:
			// A machine without a global IPv6 address may still have a route. Routers do not forward packets from
			// its link-local address, so the route is of no use. IPv4 differs: some platforms give a workload
			// nothing but an address in 169.254.0.0/16 and translate it, so there the route decides.
		case !isNoRoute(err):
			unknown = errors.Join(unknown, err)
		}
	}
	return false, unknown
}

// isNoRoute reports whether the error says that there is no route, no source address or no such family.
func isNoRoute(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && (slices.Contains(unreachableErrnos, errno) || slices.Contains(noFamilyErrnos, errno))
}
