package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

const maxDNSResolvers = 4

// Checks is the configuration of a process that runs check recipes.
type Checks struct {
	// DNSResolvers are tried in order.
	DNSResolvers []netip.AddrPort
	// VantageControlAddr is host:port, or empty.
	VantageControlAddr string
}

// AllowedCIDR is a network that connectors may reach although it is not public. Port 0 stands for 443.
type AllowedCIDR struct {
	Prefix netip.Prefix
	Port   uint16
}

// LoadChecks reads the configuration for running recipes. The error lists every problem.
func LoadChecks(getenv Getenv) (Checks, error) {
	resolvers, resolversErr := loadDNSResolvers(getenv)
	control, controlErr := loadVantageControlAddr(getenv)
	if err := errors.Join(resolversErr, controlErr); err != nil {
		return Checks{}, err
	}
	return Checks{DNSResolvers: resolvers, VantageControlAddr: control}, nil
}

func loadDNSResolvers(getenv Getenv) ([]netip.AddrPort, error) {
	v := getenv(DNSResolversVar)
	if strings.TrimSpace(v) == "" {
		// No discovery: the resolvers of the operating system differ per machine and are part of the evidence.
		return nil, fmt.Errorf("%s is required, for example 1.1.1.1,8.8.8.8", DNSResolversVar)
	}
	var out []netip.AddrPort
	for item := range strings.SplitSeq(v, ",") {
		item = strings.TrimSpace(item)
		addr, err := netip.ParseAddrPort(item)
		if err != nil {
			ip, ipErr := netip.ParseAddr(item)
			if ipErr != nil {
				return nil, fmt.Errorf("%s must list IP addresses with an optional port, got %q", DNSResolversVar, item)
			}
			addr = netip.AddrPortFrom(ip, 53)
		}
		addr = netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port())
		switch {
		case addr.Port() == 0, addr.Addr().Zone() != "", addr.Addr().IsUnspecified(), addr.Addr().IsMulticast():
			return nil, fmt.Errorf("%s: %q cannot be a resolver", DNSResolversVar, item)
		case slices.Contains(out, addr):
			return nil, fmt.Errorf("%s lists %s twice", DNSResolversVar, addr)
		}
		out = append(out, addr)
	}
	if len(out) > maxDNSResolvers {
		return nil, fmt.Errorf("%s must list at most %d resolvers", DNSResolversVar, maxDNSResolvers)
	}
	return out, nil
}

func loadVantageControlAddr(getenv Getenv) (string, error) {
	v := getenv(VantageControlAddrVar)
	if v == "" {
		return "", nil
	}
	host, port, err := net.SplitHostPort(v)
	if err != nil || host == "" || strings.TrimSpace(host) != host {
		return "", fmt.Errorf("%s must be host:port, got %q", VantageControlAddrVar, v)
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return "", fmt.Errorf("%s must have a port between 1 and 65535, got %q", VantageControlAddrVar, port)
	}
	return v, nil
}

// LoadConnectorAllowedCIDRs reads the exceptions to the address policy of connectors. An entry is a CIDR
// prefix, optionally followed by a colon and a port. None is the default.
func LoadConnectorAllowedCIDRs(getenv Getenv) ([]AllowedCIDR, error) {
	v := getenv(ConnectorAllowedCIDRsVar)
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	var out []AllowedCIDR
	for item := range strings.SplitSeq(v, ",") {
		item = strings.TrimSpace(item)
		fail := func(problem string) ([]AllowedCIDR, error) {
			return nil, fmt.Errorf("%s: %q %s", ConnectorAllowedCIDRsVar, item, problem)
		}
		addr, rest, _ := strings.Cut(item, "/")
		bits, port, hasPort := strings.Cut(rest, ":")
		prefix, err := netip.ParsePrefix(addr + "/" + bits)
		var entry AllowedCIDR
		switch {
		case err != nil:
			return fail("is not a CIDR prefix with an optional port, such as 10.1.0.0/16 or 10.1.0.0/16:8443")
		case prefix.Addr().Is4In6():
			return fail("must be written as an IPv4 prefix")
		case prefix != prefix.Masked():
			return fail("has bits set after the prefix; did you mean " + prefix.Masked().String() + "?")
		case prefix.Bits() == 0:
			return fail("would allow every address")
		}
		entry.Prefix = prefix
		if hasPort {
			n, err := strconv.ParseUint(port, 10, 16)
			if err != nil || n == 0 {
				return fail("must have a port between 1 and 65535")
			}
			entry.Port = uint16(n)
		}
		if slices.Contains(out, entry) {
			return fail("is listed twice")
		}
		out = append(out, entry)
	}
	return out, nil
}
