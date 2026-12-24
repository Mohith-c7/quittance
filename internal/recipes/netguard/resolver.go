package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"
)

const (
	// dnsTimeout bounds one attempt. UDP gets a second attempt, because a lost packet is not an answer.
	dnsTimeout  = 2 * time.Second
	udpAttempts = 2
	// udpSize is the EDNS buffer size that avoids IP fragmentation (DNS flag day 2020).
	udpSize = 1232
	// maxCNAMEs bounds a chain, which may also be a loop.
	maxCNAMEs = 16
)

// RecordType is a DNS record type that a query can ask for.
type RecordType uint16

const (
	TypeA    = RecordType(dns.TypeA)
	TypeAAAA = RecordType(dns.TypeAAAA)
	TypeNS   = RecordType(dns.TypeNS)
	TypeTXT  = RecordType(dns.TypeTXT)
)

// Status is what a DNS server said.
type Status int

const (
	StatusFound    Status = iota // NOERROR with records of the type asked for
	StatusNoData                 // NOERROR without such records
	StatusNXDomain               // the name does not exist
	StatusServFail               // the server could not get an answer
	StatusRefused                // the server does not serve us
	StatusOther                  // another error code, a referral instead of an answer, or a chain of aliases without an end
)

func (s Status) String() string {
	return [...]string{"NOERROR", "NODATA", "NXDOMAIN", "SERVFAIL", "REFUSED", "unusable answer"}[s]
}

// Answer is a DNS response reduced to what recipes use.
type Answer struct {
	Server netip.AddrPort
	Status Status
	// Authoritative is the AA bit.
	Authoritative bool
	// CNAMEs is the chain of aliases as returned, from the name asked for to the last one.
	CNAMEs []string
	// Records of the type asked for, at the end of the chain.
	Addrs       []netip.Addr
	NameServers []string
	// TXT holds one string per record: its character-strings, concatenated.
	TXT []string
}

// Resolver asks the recursive resolvers that the operator configured. They are exempt from the address
// policy: their addresses come from configuration, and a resolver in the operator's own network is normal.
type Resolver struct {
	servers []netip.AddrPort
	ex      exchanger
}

// NewResolver returns a resolver that tries the servers in order.
func NewResolver(servers []netip.AddrPort) (*Resolver, error) {
	if len(servers) == 0 {
		return nil, errors.New("netguard: at least one DNS resolver is required")
	}
	for _, s := range servers {
		if !s.IsValid() || s.Port() == 0 {
			return nil, fmt.Errorf("netguard: %q is not the address of a DNS resolver", s)
		}
	}
	return &Resolver{
		servers: slices.Clone(servers),
		ex:      exchanger{dial: new(net.Dialer).DialContext, timeout: dnsTimeout},
	}, nil
}

// ServerFailure is one resolver's failure to answer. Err is nil if it responded with an unusable status.
type ServerFailure struct {
	Server  netip.AddrPort
	Status  Status
	Timeout bool
	Err     error
}

// ResolverError means that no configured resolver gave a conclusive answer.
type ResolverError struct{ Failures []ServerFailure }

func (e *ResolverError) Error() string {
	parts := make([]string, len(e.Failures))
	for i, f := range e.Failures {
		switch {
		case f.Err == nil:
			parts[i] = fmt.Sprintf("%s: %s", f.Server, f.Status)
		case f.Timeout:
			parts[i] = fmt.Sprintf("%s: timeout", f.Server)
		default:
			parts[i] = fmt.Sprintf("%s: %v", f.Server, f.Err)
		}
	}
	return "netguard: no DNS resolver answered: " + strings.Join(parts, "; ")
}

// Query returns the first conclusive answer: records, NODATA or NXDOMAIN. Its error is a *ResolverError,
// or ErrNoDeadline.
func (r *Resolver) Query(ctx context.Context, name string, t RecordType) (Answer, error) {
	if _, ok := ctx.Deadline(); !ok {
		return Answer{}, ErrNoDeadline
	}
	failed := &ResolverError{}
	for _, server := range r.servers {
		answer, err := r.ex.query(ctx, server, name, t, true)
		if err != nil {
			failed.Failures = append(failed.Failures, ServerFailure{Server: server, Timeout: isTimeout(err), Err: err})
			continue
		}
		switch answer.Status {
		case StatusFound, StatusNoData, StatusNXDomain:
			return answer, nil
		}
		failed.Failures = append(failed.Failures, ServerFailure{Server: server, Status: answer.Status})
	}
	return Answer{}, failed
}

// exchanger sends queries over connections from dial.
type exchanger struct {
	dial    dialFunc
	timeout time.Duration
}

func (ex exchanger) query(ctx context.Context, server netip.AddrPort, name string, t RecordType, recurse bool) (Answer, error) {
	if _, ok := ctx.Deadline(); !ok {
		return Answer{}, ErrNoDeadline
	}
	msg := new(dns.Msg)
	msg.SetQuestion(dns.Fqdn(name), uint16(t))
	msg.RecursionDesired = recurse
	msg.SetEdns0(udpSize, false)

	var resp *dns.Msg
	var err error
	for range udpAttempts {
		if resp, err = ex.exchange(ctx, "udp", server, msg); !isTimeout(err) || ctx.Err() != nil {
			break
		}
	}
	if err == nil && resp.Truncated {
		resp, err = ex.exchange(ctx, "tcp", server, msg)
	}
	if err != nil {
		return Answer{}, err
	}
	return readAnswer(server, resp, t, recurse), nil
}

func (ex exchanger) exchange(ctx context.Context, network string, server netip.AddrPort, msg *dns.Msg) (*dns.Msg, error) {
	ctx, cancel := context.WithTimeout(ctx, ex.timeout)
	defer cancel()
	raw, err := ex.dial(ctx, network, server.String())
	if err != nil {
		return nil, err
	}
	conn := &dns.Conn{Conn: raw, UDPSize: udpSize}
	defer func() { _ = conn.Close() }() // The exchange is over; there is nothing left to lose.
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	// Cancellation has to interrupt a read that has started.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	if err := conn.WriteMsg(msg); err != nil {
		return nil, err
	}
	for {
		wire, err := conn.ReadMsgHeader(nil)
		if err != nil {
			return nil, err
		}
		resp := new(dns.Msg)
		unpackErr := resp.Unpack(wire)
		if resp.Id != msg.Id || !resp.Response {
			if network == "udp" {
				continue // A forged or stray datagram must not end the wait for the real one.
			}
			return nil, errors.New("netguard: DNS response does not belong to the query")
		}
		if resp.Truncated && network == "udp" {
			return resp, nil // The records may be cut short; TCP will bring them.
		}
		if unpackErr != nil || resp.Truncated {
			return nil, errors.New("netguard: malformed DNS response")
		}
		if len(resp.Question) != 1 || !sameQuestion(resp.Question[0], msg.Question[0]) {
			return nil, errors.New("netguard: DNS response is for another question")
		}
		return resp, nil
	}
}

func sameQuestion(a, b dns.Question) bool {
	return strings.EqualFold(a.Name, b.Name) && a.Qtype == b.Qtype && a.Qclass == b.Qclass
}

func readAnswer(server netip.AddrPort, resp *dns.Msg, t RecordType, recurse bool) Answer {
	a := Answer{Server: server, Authoritative: resp.Authoritative}
	switch resp.Rcode {
	case dns.RcodeSuccess:
		a.Status = StatusNoData
	case dns.RcodeNameError:
		a.Status = StatusNXDomain
	case dns.RcodeServerFailure:
		a.Status = StatusServFail
		return a
	case dns.RcodeRefused:
		a.Status = StatusRefused
		return a
	default:
		a.Status = StatusOther
		return a
	}

	name := resp.Question[0].Name
	for {
		alias := ""
		for _, rr := range resp.Answer {
			h := rr.Header()
			if h.Class != dns.ClassINET || !strings.EqualFold(h.Name, name) {
				continue
			}
			switch rr := rr.(type) {
			case *dns.CNAME:
				alias = rr.Target
			case *dns.A:
				if addr, ok := netip.AddrFromSlice(rr.A.To4()); ok && t == TypeA {
					a.Addrs = append(a.Addrs, addr)
				}
			case *dns.AAAA:
				// Not unmapped here: the policy does that when it judges the address.
				if addr, ok := netip.AddrFromSlice(rr.AAAA.To16()); ok && t == TypeAAAA {
					a.Addrs = append(a.Addrs, addr)
				}
			case *dns.NS:
				if t == TypeNS {
					a.NameServers = append(a.NameServers, strings.ToLower(strings.TrimSuffix(rr.Ns, ".")))
				}
			case *dns.TXT:
				if t == TypeTXT {
					a.TXT = append(a.TXT, strings.Join(rr.Txt, ""))
				}
			}
		}
		if len(a.Addrs)+len(a.NameServers)+len(a.TXT) > 0 {
			a.Status = StatusFound
			return a
		}
		if alias == "" {
			break
		}
		if len(a.CNAMEs) == maxCNAMEs {
			// We stopped following, so nothing is known about the records at the end.
			a.Status = StatusOther
			return a
		}
		a.CNAMEs = append(a.CNAMEs, strings.ToLower(strings.TrimSuffix(alias, ".")))
		name = alias
	}
	// A server that offers no recursion and has no authority gives a referral. That is not "no records".
	if recurse && a.Status == StatusNoData && !resp.RecursionAvailable && !resp.Authoritative {
		a.Status = StatusOther
	}
	return a
}
