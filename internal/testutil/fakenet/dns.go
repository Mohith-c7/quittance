package fakenet

import (
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

// DNSReply is one scripted answer.
type DNSReply struct {
	Rcode int
	// Answer holds records in zone-file form. A record that starts with a type belongs to the name asked for.
	Answer []string
	// Truncated sets the TC bit and leaves out the records over UDP; TCP gets the full answer.
	Truncated bool
	// Delay before the reply. Drop sends none.
	Delay time.Duration
	Drop  bool
	// Lame clears the bits that say the server is authoritative or offers recursion.
	Lame bool
	// WrongQuestion answers a question that was not asked. Garbage sends bytes that are not a DNS message.
	WrongQuestion, Garbage bool
}

// Records is a NOERROR reply. "A 127.0.0.2" is a record of the name asked for; "b.example.com. A 127.0.0.2"
// one of another name.
func Records(records ...string) DNSReply { return DNSReply{Answer: records} }

// NoData is a NOERROR reply without records.
func NoData() DNSReply { return DNSReply{} }

// NXDomain, ServFail and Refused are replies with these codes.
func NXDomain() DNSReply { return DNSReply{Rcode: dns.RcodeNameError} }
func ServFail() DNSReply { return DNSReply{Rcode: dns.RcodeServerFailure} }
func Refused() DNSReply  { return DNSReply{Rcode: dns.RcodeRefused} }

// NoReply stands for a server that is down.
func NoReply() DNSReply { return DNSReply{Drop: true} }

// DNSQuery is a query that a server received.
type DNSQuery struct {
	Name             string
	Type             uint16
	Transport        string // "udp" or "tcp"
	RecursionDesired bool
}

type question struct {
	name  string
	qtype uint16
}

// DNSServer answers over UDP and TCP on one port. A name without a script gets NXDOMAIN, or NODATA if
// another type is scripted for it. A script for "*.example.com" is a wildcard.
type DNSServer struct {
	addr          netip.AddrPort
	authoritative bool
	mu            sync.Mutex
	script        map[question][]DNSReply
	all           *DNSReply
	queries       []DNSQuery
}

// Resolver returns the recursive resolver of the network, which it starts on first use.
func (n *Network) Resolver() *DNSServer {
	n.t.Helper()
	n.mu.Lock()
	existing := n.resolver
	n.mu.Unlock()
	if existing != nil {
		return existing
	}
	s := n.StartResolver()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.resolver = s
	return s
}

// StartResolver starts a further recursive resolver.
func (n *Network) StartResolver() *DNSServer {
	n.t.Helper()
	return n.startDNS(Any(1), false)
}

// NameServer starts an authoritative name server on 127.0.0.host. All of them share one port, which the
// guard uses in place of port 53.
func (n *Network) NameServer(host byte) *DNSServer {
	n.t.Helper()
	n.mu.Lock()
	port := n.nsPort
	n.mu.Unlock()
	s := n.startDNS(On(host, port), true)
	n.allow(s.addr)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.nsPort = s.addr.Port()
	return s
}

func (n *Network) startDNS(addr netip.AddrPort, authoritative bool) *DNSServer {
	n.t.Helper()
	// The operating system gives out ports for one protocol only. Windows reserves long ranges per protocol
	// and gives out ports in sequence, so asking again would mostly find the next reserved port. A random
	// port below the usual ephemeral ranges is free for both with few attempts.
	var udp net.PacketConn
	var tcp net.Listener
	for attempt := 1; ; attempt++ {
		try := addr
		if addr.Port() == 0 {
			try = netip.AddrPortFrom(addr.Addr(), uint16(20000+rand.IntN(12000)))
		}
		var err error
		if udp, err = net.ListenPacket("udp", try.String()); err == nil {
			if tcp, err = net.Listen("tcp", try.String()); err == nil {
				break
			}
			_ = udp.Close() // Another port will be tried.
		}
		if addr.Port() != 0 || attempt == 50 {
			n.t.Fatalf("fakenet: start DNS server on %s: %v", addr, err)
		}
	}
	s := &DNSServer{addr: addrPort(udp.LocalAddr()), authoritative: authoritative, script: map[question][]DNSReply{}}
	done := make(chan struct{})
	for _, srv := range []*dns.Server{{PacketConn: udp}, {Listener: tcp}} {
		srv.Handler = dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) { s.serve(w, req, done) })
		started := make(chan struct{})
		srv.NotifyStartedFunc = func() { close(started) }
		stopped := make(chan error, 1)
		go func() { stopped <- srv.ActivateAndServe() }()
		select {
		case <-started:
		case err := <-stopped:
			n.t.Fatalf("fakenet: DNS server: %v", err)
		}
		n.t.Cleanup(func() {
			if err := srv.Shutdown(); err != nil {
				n.t.Errorf("fakenet: stop DNS server: %v", err)
			}
			<-stopped
		})
	}
	n.t.Cleanup(func() { close(done) }) // Runs first: it wakes the handlers that Shutdown waits for.
	return s
}

// Addr returns the address of the server.
func (s *DNSServer) Addr() netip.AddrPort { return s.addr }

// Set scripts the answers to a question. Successive queries get successive replies; the last one repeats.
// A retry after a truncated or missing reply counts as a query.
func (s *DNSServer) Set(name string, qtype uint16, replies ...DNSReply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.script[question{strings.ToLower(dns.Fqdn(name)), qtype}] = slices.Clone(replies)
}

// SetHost scripts the addresses of a name, IPv4 and IPv6.
func (s *DNSServer) SetHost(name string, addrs ...string) {
	var a, aaaa []string
	for _, addr := range addrs {
		if netip.MustParseAddr(addr).Is4() {
			a = append(a, "A "+addr)
		} else {
			aaaa = append(aaaa, "AAAA "+addr)
		}
	}
	s.Set(name, dns.TypeA, Records(a...))
	s.Set(name, dns.TypeAAAA, Records(aaaa...))
}

// SetAll makes the server give one reply to every question.
func (s *DNSServer) SetAll(reply DNSReply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all = &reply
}

// Queries returns what the server was asked.
func (s *DNSServer) Queries() []DNSQuery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.queries)
}

func (s *DNSServer) next(q question, transport string, rd bool) DNSReply {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries = append(s.queries, DNSQuery{Name: strings.TrimSuffix(q.name, "."), Type: q.qtype, Transport: transport, RecursionDesired: rd})
	if s.all != nil {
		return *s.all
	}
	q.name = s.closest(q.name)
	replies := s.script[q]
	if len(replies) == 0 {
		for other := range s.script {
			if other.name == q.name {
				return NoData()
			}
		}
		return NXDomain()
	}
	if len(replies) > 1 {
		s.script[q] = replies[1:]
	}
	return replies[0]
}

// closest returns the name whose script answers a question about name: the name itself, or the wildcard below
// its closest parent that exists, as in RFC 4592.
func (s *DNSServer) closest(name string) string {
	exists := func(name string) bool {
		for q := range s.script {
			if q.name == name || strings.HasSuffix(q.name, "."+name) {
				return true
			}
		}
		return false
	}
	if exists(name) {
		return name
	}
	for parent := name; parent != "."; {
		if _, parent, _ = strings.Cut(parent, "."); parent == "" {
			break
		}
		if exists(parent) {
			return "*." + parent
		}
	}
	return name
}

func (s *DNSServer) serve(w dns.ResponseWriter, req *dns.Msg, done <-chan struct{}) {
	if len(req.Question) != 1 {
		return
	}
	q := req.Question[0]
	transport := w.LocalAddr().Network()
	reply := s.next(question{strings.ToLower(q.Name), q.Qtype}, transport, req.RecursionDesired)
	if reply.Delay > 0 {
		select {
		case <-time.After(reply.Delay):
		case <-done:
			return
		}
	}
	if reply.Drop {
		return
	}
	resp := new(dns.Msg)
	resp.SetReply(req)
	resp.Rcode = reply.Rcode
	resp.Authoritative = s.authoritative && !reply.Lame
	resp.RecursionAvailable = !s.authoritative && !reply.Lame
	if reply.WrongQuestion {
		resp.Question[0].Name = "wrong.example."
	}
	if reply.Truncated && transport == "udp" {
		resp.Truncated = true
	} else {
		for _, text := range reply.Answer {
			rr, err := dns.NewRR(record(q.Name, text))
			if err != nil || rr == nil {
				panic("fakenet: bad record " + text) // A mistake in the test's script.
			}
			resp.Answer = append(resp.Answer, rr)
		}
	}
	if transport == "udp" {
		size := dns.MinMsgSize
		if opt := req.IsEdns0(); opt != nil {
			size = int(opt.UDPSize())
		}
		resp.Truncate(size) // As a real server does. It sets the TC bit only if records were left out.
	}
	wire, err := resp.Pack()
	if err != nil {
		panic("fakenet: " + err.Error())
	}
	if reply.Garbage {
		wire = append(wire[:12:12], 0xff, 0xff, 0xff)
	}
	_, _ = w.Write(wire) // The client may have given up.
}

func record(name, text string) string {
	first, _, _ := strings.Cut(text, " ")
	if _, isType := dns.StringToType[first]; isType {
		return name + " 60 IN " + text
	}
	return text
}
