package fakenet

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// The timeouts for what is expected to answer leave room for a busy machine; the one for silence does not.
const answerTimeout, silenceTimeout = 5 * time.Second, 300 * time.Millisecond

func query(t *testing.T, addr netip.AddrPort, network, name string, qtype uint16) (*dns.Msg, error) {
	t.Helper()
	return queryWithin(t, answerTimeout, addr, network, name, qtype)
}

func queryWithin(t *testing.T, timeout time.Duration, addr netip.AddrPort, network, name string, qtype uint16) (*dns.Msg, error) {
	t.Helper()
	msg := new(dns.Msg)
	msg.SetQuestion(dns.Fqdn(name), qtype)
	resp, _, err := (&dns.Client{Net: network, Timeout: timeout}).Exchange(msg, addr.String())
	return resp, err
}

func TestDNSScript(t *testing.T) {
	t.Parallel()
	n := New(t)
	s := n.Resolver()
	s.Set("a.example.com", dns.TypeA, Records("A 127.0.0.2"), Records("A 127.0.0.3"), NoReply(), ServFail())
	for i, wantAddr := range []string{"127.0.0.2", "127.0.0.3"} {
		resp, err := query(t, s.Addr(), "udp", "A.example.com", dns.TypeA)
		if err != nil || len(resp.Answer) != 1 || resp.Answer[0].(*dns.A).A.String() != wantAddr {
			t.Errorf("reply %d: %v, %v", i, resp, err)
		}
	}
	if resp, err := queryWithin(t, silenceTimeout, s.Addr(), "udp", "a.example.com", dns.TypeA); err == nil {
		t.Errorf("a dropped query got %v", resp)
	}
	for range 2 { // The last reply repeats.
		if resp, err := query(t, s.Addr(), "udp", "a.example.com", dns.TypeA); err != nil || resp.Rcode != dns.RcodeServerFailure {
			t.Errorf("%v, %v", resp, err)
		}
	}
	if resp, err := query(t, s.Addr(), "udp", "a.example.com", dns.TypeAAAA); err != nil || resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 0 {
		t.Errorf("other type: %v, %v", resp, err)
	}
	if resp, err := query(t, s.Addr(), "udp", "b.example.com", dns.TypeA); err != nil || resp.Rcode != dns.RcodeNameError {
		t.Errorf("other name: %v, %v", resp, err)
	}
	if got := len(s.Queries()); got != 7 {
		t.Errorf("%d queries", got)
	}
}

func TestDNSRolesAndTruncation(t *testing.T) {
	t.Parallel()
	n := New(t)
	first, second := n.NameServer(2), n.NameServer(3)
	if first.Addr().Port() != second.Addr().Port() {
		t.Errorf("name servers on %s and %s", first.Addr(), second.Addr())
	}
	resp, err := query(t, first.Addr(), "udp", "a.example.com", dns.TypeA)
	if err != nil || !resp.Authoritative || resp.RecursionAvailable {
		t.Errorf("name server: %v, %v", resp, err)
	}
	resp, err = query(t, n.Resolver().Addr(), "udp", "a.example.com", dns.TypeA)
	if err != nil || resp.Authoritative || !resp.RecursionAvailable {
		t.Errorf("resolver: %v, %v", resp, err)
	}

	first.Set("t.example.com", dns.TypeA, DNSReply{Truncated: true, Answer: []string{"A 127.0.0.2"}})
	var many []string
	for i := range 100 {
		many = append(many, "A "+On(byte(i), 1).Addr().String())
	}
	first.Set("many.example.com", dns.TypeA, Records(many...))
	for name, count := range map[string]int{"t.example.com": 1, "many.example.com": 100} {
		if resp, err := query(t, first.Addr(), "udp", name, dns.TypeA); err != nil || !resp.Truncated || len(resp.Answer) >= count {
			t.Errorf("%s over UDP: %v, %v", name, resp, err)
		}
		if resp, err := query(t, first.Addr(), "tcp", name, dns.TypeA); err != nil || resp.Truncated || len(resp.Answer) != count {
			t.Errorf("%s over TCP: %v, %v", name, resp, err)
		}
	}
}

func TestScriptedConnections(t *testing.T) {
	t.Parallel()
	n := New(t)
	accepts := n.Accept(Any(2))
	want := map[netip.AddrPort]netguard.DialFailure{
		n.Refuse(On(3, 80)):      netguard.DialRefused,
		n.Drop(On(3, 81)):        netguard.DialTimeout,
		n.Unreachable(On(3, 82)): netguard.DialUnreachable,
	}
	g := n.Guard()
	dial := func(addr netip.AddrPort, timeout time.Duration) error {
		ctx, cancel := context.WithTimeout(t.Context(), timeout)
		defer cancel()
		conn, err := g.DialTCP(ctx, addr)
		if err == nil {
			_ = conn.Close()
		}
		return err
	}
	if err := dial(accepts, answerTimeout); err != nil {
		t.Error(err)
	}
	for addr, failure := range want {
		err := dial(addr, silenceTimeout)
		var dialErr *netguard.DialError
		if !errors.As(err, &dialErr) || dialErr.Failure != failure {
			t.Errorf("%s: %v", addr, err)
		}
		if n.Dialled(addr) != 1 {
			t.Errorf("%s: dialled %d times", addr, n.Dialled(addr))
		}
	}
	// What the test did not set up stays out of reach.
	if err := dial(On(4, 80), silenceTimeout); err == nil {
		t.Error("an unknown address was reachable")
	}
}

func TestRoutesOfTheMachine(t *testing.T) {
	t.Parallel()
	n := New(t)
	both, err := n.Guard().RoutedFamilies()
	if err != nil || both != (netguard.Families{IPv4: true, IPv6: true}) {
		t.Errorf("%+v, %v", both, err)
	}
	n.WithoutIPv6()
	if got, err := n.Guard().RoutedFamilies(); err != nil || got != (netguard.Families{IPv4: true}) {
		t.Errorf("without IPv6: %+v, %v", got, err)
	}
}

// recorder stands in for the test that a Network belongs to.
type recorder struct {
	testing.TB
	failed bool
}

func (r *recorder) Errorf(string, ...any) { r.failed = true }

func TestLeavingLoopbackFailsTheTest(t *testing.T) {
	n := New(t)
	rec := &recorder{TB: t}
	n.t = rec
	if conn, err := n.dial(t.Context(), "tcp", "192.0.2.1:80"); err == nil {
		_ = conn.Close()
		t.Error("connected")
	}
	if !rec.failed {
		t.Error("a connection outside loopback did not fail the test")
	}
}

func TestDNSWildcard(t *testing.T) {
	t.Parallel()
	n := New(t)
	s := n.Resolver()
	s.SetHost("*.example.com", "127.0.0.2")
	s.SetHost("a.b.example.com", "127.0.0.3")
	for name, rcode := range map[string]int{
		"x.example.com": dns.RcodeSuccess, "x.y.example.com": dns.RcodeSuccess, "x.example.net": dns.RcodeNameError,
		// b.example.com exists, so the wildcard does not reach below it.
		"x.b.example.com": dns.RcodeNameError,
	} {
		resp, err := query(t, s.Addr(), "udp", name, dns.TypeA)
		if err != nil || resp.Rcode != rcode || (len(resp.Answer) == 1) != (rcode == dns.RcodeSuccess) {
			t.Errorf("%s: %v, %v", name, resp, err)
			continue
		}
		if len(resp.Answer) == 1 && resp.Answer[0].Header().Name != dns.Fqdn(name) {
			t.Errorf("%s: %v", name, resp.Answer[0])
		}
	}
}

func TestForwardAndContacted(t *testing.T) {
	t.Parallel()
	n := New(t)
	server := n.Raw(Any(2), "hello")
	outside := netip.AddrPortFrom(netip.IPv6Loopback(), 80)
	n.Forward(outside, server)
	n.Refuse(On(3, 80))
	n.Resolver().SetHost("www.example.com", "127.0.0.2")
	g := n.Guard()
	ctx, cancel := context.WithTimeout(t.Context(), answerTimeout)
	defer cancel()
	conn, err := g.DialTCP(ctx, outside)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	answer := make([]byte, 5)
	if _, err := conn.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, answer); err != nil || string(answer) != "hello" {
		t.Errorf("%q, %v", answer, err)
	}
	if _, err := g.DialTCP(ctx, On(3, 80)); err == nil {
		t.Error("connected to a port that refuses")
	}
	if _, err := g.DialTCP(ctx, netip.MustParseAddrPort("10.0.0.1:80")); err == nil {
		t.Error("connected to an address that the policy denies")
	}
	if _, err := g.Resolve(ctx, "www.example.com"); err != nil {
		t.Fatal(err)
	}
	want := []netip.AddrPort{n.Resolver().Addr(), On(3, 80), outside}
	if got := n.Contacted(); !slices.Equal(got, want) {
		t.Errorf("contacted %v, want %v", got, want)
	}
}

// A machine that is too busy to connect to its own loopback within the timeout of a test must not make a target look silent.
func TestOnlyDropRunsOutOfTime(t *testing.T) {
	t.Parallel()
	n := New(t)
	door := n.Door(2)
	dropped := n.Drop(On(3, 81))
	g := n.Guard()
	dial := func(ctx context.Context, addr netip.AddrPort) netguard.DialFailure {
		conn, err := g.DialTCP(ctx, addr)
		if err == nil {
			_ = conn.Close()
			return -1
		}
		var dialErr *netguard.DialError
		if !errors.As(err, &dialErr) {
			t.Fatal(err)
		}
		return dialErr.Failure
	}
	late, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	door.Open()
	if got := dial(late, door.Addr()); got != -1 {
		t.Errorf("an open port: %v", got)
	}
	if got := dial(late, dropped); got != netguard.DialTimeout {
		t.Errorf("a dropped packet: %v", got)
	}
	door.Close()
	if got := dial(late, door.Addr()); got != netguard.DialRefused {
		t.Errorf("a closed port: %v", got)
	}
	door.Open() // It can be opened again.
	if got := dial(late, door.Addr()); got != -1 {
		t.Errorf("a port that is open again: %v", got)
	}
	cancelled, cancel := context.WithTimeout(t.Context(), time.Minute)
	cancel()
	if got := dial(cancelled, door.Addr()); got == -1 {
		t.Error("a cancelled attempt has connected")
	}
}
