package netguard

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
)

type dialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// ErrNoDeadline is returned for an operation whose context has no deadline: nothing here may wait for ever.
var ErrNoDeadline = errors.New("netguard: the context has no deadline")

// ErrInvalidHost is returned for a host that is neither an IP address in canonical text form nor a
// normalised host name. Forms such as 127.1 or 0x7f.0.0.1 end here; they are never interpreted.
var ErrInvalidHost = errors.New("netguard: not a valid host name")

// Guard opens connections to destinations that its policy permits.
type Guard struct {
	policy   Policy
	resolver *Resolver
	dial     dialFunc
	route    routeFunc
	roots    *x509.CertPool
	// nameServerPort is 53 except in tests.
	nameServerPort uint16
}

// New returns a guard. It fails if the machine has no trusted root certificates, because every statement
// about certificate chains would then be wrong.
func New(policy Policy, resolver *Resolver) (*Guard, error) {
	if resolver == nil {
		return nil, errors.New("netguard: a resolver is required")
	}
	roots, err := systemRoots()
	if err != nil {
		return nil, fmt.Errorf("netguard: load root certificates: %w", err)
	}
	return &Guard{
		policy: policy, resolver: resolver, dial: new(net.Dialer).DialContext, route: systemRoute, roots: roots, nameServerPort: 53,
	}, nil
}

// Policy returns the policy the guard enforces.
func (g *Guard) Policy() Policy { return g.policy }

// Resolver returns the configured resolver.
func (g *Guard) Resolver() *Resolver { return g.resolver }

// DialTCP connects to an address after judging it. The caller need not have judged it before. A failure to
// connect is a *DialError.
func (g *Guard) DialTCP(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
	return g.dialChecked(ctx, "tcp", addr)
}

func (g *Guard) dialChecked(ctx context.Context, network string, addr netip.AddrPort) (net.Conn, error) {
	if _, ok := ctx.Deadline(); !ok {
		return nil, ErrNoDeadline
	}
	dst, err := g.policy.check(addr)
	if err != nil {
		return nil, &DialError{Addr: addr, Failure: DialDenied, Err: err}
	}
	conn, err := g.dial(ctx, network, dst.String())
	if err != nil {
		failure := classifyDial(err)
		// An error alone does not tell a missing route here from one further away: a router's "unreachable"
		// arrives as the same code. Only a refusal proves that packets came and went.
		if failure != DialRefused && g.familyUnavailable(dst.Addr()) {
			failure = DialNoFamily
		}
		return nil, &DialError{Addr: dst, Failure: failure, Err: err}
	}
	return conn, nil
}

// QueryAuthority asks a name server directly, without requesting recursion. The address is judged like any
// other destination, because it comes from the DNS.
func (g *Guard) QueryAuthority(ctx context.Context, server netip.Addr, name string, t RecordType) (Answer, error) {
	ex := exchanger{dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		dst, err := netip.ParseAddrPort(address)
		if err != nil {
			return nil, err
		}
		return g.dialChecked(ctx, network, dst)
	}, timeout: g.resolver.ex.timeout}
	return ex.query(ctx, netip.AddrPortFrom(server, g.nameServerPort), name, t, false)
}

// ResolveStatus is the result of resolving a name to addresses.
type ResolveStatus int

const (
	ResolveFailed       ResolveStatus = iota // no resolver gave a conclusive answer
	ResolveFound                             // the name has addresses, allowed or denied
	ResolveNameNotFound                      // NXDOMAIN
	ResolveNoAddress                         // the name exists without A or AAAA records
)

// Resolution is what the DNS said about a name and what the policy says about its addresses.
type Resolution struct {
	Status ResolveStatus
	// Resolver is the one that answered; the zero value if none did.
	Resolver netip.AddrPort
	Allowed  []netip.Addr
	Denied   []netip.Addr
	// Incomplete is set when only one of the two address families could be looked up, so that the name
	// may have addresses that are not listed.
	Incomplete bool
	// Err explains a failed or incomplete resolution.
	Err error
}

// Resolve looks up the A and AAAA records of a name and judges each address. An IP address in canonical
// text form is judged without a lookup. The error reports misuse; the outcome of the lookup, including its
// failure, is in the Resolution.
func (g *Guard) Resolve(ctx context.Context, host string) (Resolution, error) {
	if _, ok := ctx.Deadline(); !ok {
		return Resolution{}, ErrNoDeadline
	}
	res := Resolution{}
	if addr, err := netip.ParseAddr(host); err == nil {
		res.Status = ResolveFound
		res.Allowed, res.Denied = g.Judge([]netip.Addr{addr})
		return res, nil
	}
	if !ValidHostname(host) {
		return Resolution{}, ErrInvalidHost
	}

	type lookup struct {
		answer Answer
		err    error
	}
	v6 := make(chan lookup, 1)
	go func() {
		a, err := g.resolver.Query(ctx, host, TypeAAAA)
		v6 <- lookup{a, err}
	}()
	a, err := g.resolver.Query(ctx, host, TypeA)
	results := []lookup{{a, err}, <-v6}

	var noAddress, nameNotFound bool
	var addrs []netip.Addr
	for _, r := range results {
		if r.err != nil {
			res.Incomplete = true
			res.Err = errors.Join(res.Err, r.err)
			continue
		}
		if !res.Resolver.IsValid() {
			res.Resolver = r.answer.Server
		}
		noAddress = noAddress || r.answer.Status == StatusNoData
		nameNotFound = nameNotFound || r.answer.Status == StatusNXDomain
		addrs = append(addrs, r.answer.Addrs...)
	}
	res.Allowed, res.Denied = g.Judge(addrs)
	switch {
	case len(addrs) > 0:
		// Also if the other lookup said NXDOMAIN, as some broken servers do: an address is there to check.
		res.Status = ResolveFound
	case nameNotFound:
		// NXDOMAIN is about the name, whatever type was asked for.
		res.Status, res.Incomplete = ResolveNameNotFound, false
	case noAddress && !res.Incomplete:
		res.Status = ResolveNoAddress
	default:
		res.Status = ResolveFailed
	}
	return res, nil
}

// Judge separates the addresses that the policy permits on some port from the others. Each destination is listed
// once: an IPv4-mapped AAAA record is the same destination as the A record.
func (g *Guard) Judge(addrs []netip.Addr) (allowed, denied []netip.Addr) {
	seen := map[netip.Addr]bool{}
	for _, addr := range addrs {
		key := addr.Unmap()
		if seen[key] {
			continue
		}
		seen[key] = true
		if ok, err := g.policy.checkAddr(addr); err == nil {
			allowed = append(allowed, ok)
		} else {
			denied = append(denied, addr)
		}
	}
	return allowed, denied
}

// ValidHostname reports whether s is a DNS name in normal form: lowercase A-labels without a trailing dot.
// Underscores are accepted because names in the DNS use them. A name whose last label is a number is
// refused, since other software reads it as an IPv4 address.
func ValidHostname(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	labels := strings.Split(s, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range []byte(label) {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
				return false
			}
		}
	}
	last := labels[len(labels)-1]
	if hex, ok := strings.CutPrefix(last, "0x"); ok && strings.Trim(hex, "0123456789abcdef") == "" {
		return false
	}
	return strings.Trim(last, "0123456789") != ""
}
