// Package netguard is the only door from the product to a network destination that data can choose. It
// resolves names itself, judges every address against an explicit deny table, and dials the address it
// judged, never the name. docs/architecture/netguard.md is the specification.
package netguard

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
)

type policyKind uint8

const (
	kindStrict policyKind = iota
	kindDevelopment
	kindConnector
)

// connectorPort is the only port a connector may use unless the operator's allow-list names another.
const connectorPort = 443

// Policy decides which addresses may be contacted. The zero value is Strict.
type Policy struct {
	kind       policyKind
	exceptions []AllowedNet
	// exact is set only by AllowForTest.
	exact []netip.AddrPort
}

// AllowedNet is an entry of the operator's connector allow-list. Port 0 stands for 443.
type AllowedNet struct {
	Prefix netip.Prefix
	Port   uint16
}

// Strict enforces the deny table without exceptions.
func Strict() Policy { return Policy{kind: kindStrict} }

// Development also permits loopback and private ranges, so that checks can be tried against local
// services. Observations made under it must be marked as relaxed; see Relaxed.
func Development() Policy { return Policy{kind: kindDevelopment} }

// Connector enforces the deny table except for the networks the operator allowed, and permits only port
// 443 unless an entry names another port.
func Connector(allowed ...AllowedNet) Policy {
	return Policy{kind: kindConnector, exceptions: slices.Clone(allowed)}
}

// Relaxed reports whether observations made under the policy must carry `netguard: relaxed`.
func (p Policy) Relaxed() bool { return p.kind == kindDevelopment }

// DeniedError says that the policy does not permit a destination.
type DeniedError struct {
	Addr   netip.Addr
	Port   uint16 // 0 if the address is denied on every port
	Reason string
}

func (e *DeniedError) Error() string {
	if e.Port != 0 {
		return fmt.Sprintf("netguard: %s is denied: %s", netip.AddrPortFrom(e.Addr, e.Port), e.Reason)
	}
	return fmt.Sprintf("netguard: %s is denied: %s", e.Addr, e.Reason)
}

var errInvalidAddr = errors.New("netguard: not an IP address")

// normalise brings an address into the one form that is judged. An IPv4-mapped IPv6 address becomes IPv4.
func normalise(addr netip.Addr) (netip.Addr, error) {
	switch {
	case !addr.IsValid():
		return netip.Addr{}, errInvalidAddr
	case addr.Zone() != "":
		return netip.Addr{}, &DeniedError{Addr: addr, Reason: "address with a zone"}
	}
	return addr.Unmap(), nil
}

// checkAddr judges an address without regard to the port: it passes if some port may be permitted.
func (p Policy) checkAddr(addr netip.Addr) (netip.Addr, error) {
	addr, err := normalise(addr)
	if err != nil {
		return netip.Addr{}, err
	}
	reason, denied := deniedReason(addr)
	if !denied {
		return addr, nil
	}
	if slices.ContainsFunc(p.exact, func(e netip.AddrPort) bool { return e.Addr() == addr }) {
		return addr, nil
	}
	switch p.kind {
	case kindDevelopment:
		if contains(developmentPrefixes, addr) && !contains(metadataPrefixes, addr) {
			return addr, nil
		}
	case kindConnector:
		if slices.ContainsFunc(p.exceptions, func(e AllowedNet) bool { return e.Prefix.Contains(addr) }) {
			return addr, nil
		}
	}
	return netip.Addr{}, &DeniedError{Addr: addr, Reason: reason}
}

// check judges the exact destination of a connection and returns it in normal form.
func (p Policy) check(dst netip.AddrPort) (netip.AddrPort, error) {
	addr, err := normalise(dst.Addr())
	if err != nil {
		return netip.AddrPort{}, err
	}
	dst = netip.AddrPortFrom(addr, dst.Port())
	if dst.Port() == 0 {
		return netip.AddrPort{}, &DeniedError{Addr: addr, Reason: "port 0"}
	}
	if slices.Contains(p.exact, dst) {
		return dst, nil
	}
	p.exact = nil // An exact exception is for its own port only.
	if _, err := p.checkAddr(addr); err != nil {
		return netip.AddrPort{}, err
	}
	if p.kind == kindConnector && !p.connectorMayUse(dst) {
		return netip.AddrPort{}, &DeniedError{Addr: addr, Port: dst.Port(),
			Reason: "connectors may use only port 443 or a destination in the operator's allow-list"}
	}
	return dst, nil
}

func (p Policy) connectorMayUse(dst netip.AddrPort) bool {
	if _, inTable := deniedReason(dst.Addr()); !inTable && dst.Port() == connectorPort {
		return true
	}
	return slices.ContainsFunc(p.exceptions, func(e AllowedNet) bool {
		port := e.Port
		if port == 0 {
			port = connectorPort
		}
		return port == dst.Port() && e.Prefix.Contains(dst.Addr())
	})
}
