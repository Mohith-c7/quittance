package netguard_test

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

func deadline(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	t.Cleanup(cancel)
	return ctx
}

func resolve(t *testing.T, g *netguard.Guard, host string) netguard.Resolution {
	t.Helper()
	res, err := g.Resolve(deadline(t, 30*time.Second), host)
	if err != nil {
		t.Fatalf("resolve %s: %v", host, err)
	}
	return res
}

func addrs(list ...string) []netip.Addr {
	var out []netip.Addr
	for _, s := range list {
		out = append(out, netip.MustParseAddr(s))
	}
	return out
}

func TestResolveSeparatesAllowedFromDenied(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().SetHost("mixed.example.com", "8.8.8.8", "10.0.0.1", "2606:4700::1", "::ffff:127.0.0.1", "fe80::1")
	n.Resolver().SetHost("private.example.com", "10.0.0.1", "169.254.169.254", "::1")
	g := n.Guard()

	mixed := resolve(t, g, "mixed.example.com")
	if !slices.Equal(mixed.Allowed, addrs("8.8.8.8", "2606:4700::1")) || len(mixed.Denied) != 3 || mixed.Status != netguard.ResolveFound {
		t.Errorf("mixed: %+v", mixed)
	}
	if mixed.Resolver != n.Resolver().Addr() || mixed.Incomplete {
		t.Errorf("mixed: %+v", mixed)
	}
	private := resolve(t, g, "private.example.com")
	if len(private.Allowed) != 0 || len(private.Denied) != 3 || private.Status != netguard.ResolveFound {
		t.Errorf("private: %+v", private)
	}
}

func TestResolveStatus(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	r := n.Resolver()
	r.Set("empty.example.com", dns.TypeTXT, fakenet.Records(`TXT "x"`))
	r.Set("down.example.com", dns.TypeA, fakenet.ServFail())
	r.Set("down.example.com", dns.TypeAAAA, fakenet.ServFail())
	r.Set("half.example.com", dns.TypeA, fakenet.Records("A 8.8.8.8"))
	r.Set("half.example.com", dns.TypeAAAA, fakenet.ServFail())
	r.Set("half-empty.example.com", dns.TypeA, fakenet.NoData())
	r.Set("half-empty.example.com", dns.TypeAAAA, fakenet.ServFail())
	r.Set("half-nx.example.com", dns.TypeA, fakenet.Records("A 8.8.8.8"))
	r.Set("half-nx.example.com", dns.TypeAAAA, fakenet.NXDomain())
	r.Set("empty-nx.example.com", dns.TypeA, fakenet.NoData())
	r.Set("empty-nx.example.com", dns.TypeAAAA, fakenet.NXDomain())
	g := n.Guard()
	for host, want := range map[string]struct {
		status     netguard.ResolveStatus
		incomplete bool
	}{
		"empty.example.com":      {netguard.ResolveNoAddress, false},
		"missing.example.com":    {netguard.ResolveNameNotFound, false},
		"down.example.com":       {netguard.ResolveFailed, true},
		"half.example.com":       {netguard.ResolveFound, true},
		"half-empty.example.com": {netguard.ResolveFailed, true},
		"half-nx.example.com":    {netguard.ResolveFound, false},
		"empty-nx.example.com":   {netguard.ResolveNameNotFound, false},
	} {
		if got := resolve(t, g, host); got.Status != want.status || got.Incomplete != want.incomplete {
			t.Errorf("%s: %+v, want %+v", host, got, want)
		}
	}
}

func TestResolveHostForms(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	g := n.Guard()
	// Not one of these may become a query or an address.
	for _, host := range []string{
		"", "127.1", "0177.0.0.1", "0x7f.0.0.1", "2130706433", "127.0.0.1.", "[::1]", "Example.com", "example.com.", "a b", "127.0.0.1:80",
	} {
		if res, err := g.Resolve(deadline(t, time.Second), host); !errors.Is(err, netguard.ErrInvalidHost) {
			t.Errorf("%q: %+v, %v", host, res, err)
		}
	}
	for host, allowed := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1": true, "::ffff:8.8.8.8": true,
		"127.0.0.1": false, "::1": false, "::ffff:127.0.0.1": false, "fe80::1%eth0": false, "2606:4700::1%1": false,
	} {
		if res := resolve(t, g, host); (len(res.Allowed) == 1) != allowed || len(res.Allowed)+len(res.Denied) != 1 {
			t.Errorf("%q: %+v", host, res)
		}
	}
	if q := n.Resolver().Queries(); len(q) != 0 {
		t.Errorf("queries: %v", q)
	}
}

func TestOperationsNeedADeadline(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	addr := n.Accept(fakenet.Any(2))
	g := n.Guard()
	ctx := context.Background()
	if _, err := g.DialTCP(ctx, addr); !errors.Is(err, netguard.ErrNoDeadline) {
		t.Errorf("DialTCP: %v", err)
	}
	if _, err := g.Resolve(ctx, "example.com"); !errors.Is(err, netguard.ErrNoDeadline) {
		t.Errorf("Resolve: %v", err)
	}
	if _, err := g.Resolver().Query(ctx, "example.com", netguard.TypeA); !errors.Is(err, netguard.ErrNoDeadline) {
		t.Errorf("Query: %v", err)
	}
	if _, err := g.QueryAuthority(ctx, addr.Addr(), "example.com", netguard.TypeTXT); !errors.Is(err, netguard.ErrNoDeadline) {
		t.Errorf("QueryAuthority: %v", err)
	}
}

func TestDialTCPValidatesAgain(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	allowed := n.Accept(fakenet.Any(2))
	g := n.Guard()
	conn, err := g.DialTCP(deadline(t, 5*time.Second), allowed)
	if err != nil {
		t.Fatal(err)
	}
	if got := conn.RemoteAddr().String(); got != allowed.String() {
		t.Errorf("connected to %s", got)
	}
	_ = conn.Close()

	for _, dst := range []string{"127.0.0.3:80", "10.0.0.1:443", "[::1]:80", "[::ffff:127.0.0.1]:80", "169.254.169.254:80"} {
		addr := netip.MustParseAddrPort(dst)
		_, err := g.DialTCP(deadline(t, time.Second), addr)
		var dialErr *netguard.DialError
		if !errors.As(err, &dialErr) || dialErr.Failure != netguard.DialDenied {
			t.Errorf("%s: %v", dst, err)
		}
		if n.Dialled(addr) != 0 {
			t.Errorf("%s was dialled", dst)
		}
	}
}

func TestDialFailures(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	cases := map[netip.AddrPort]netguard.DialFailure{
		n.ClosedPort(2):                           netguard.DialRefused, // The real error of the operating system.
		n.Refuse(fakenet.On(3, 81)):               netguard.DialRefused,
		n.Drop(fakenet.On(3, 82)):                 netguard.DialTimeout,
		n.Unreachable(fakenet.On(3, 83)):          netguard.DialUnreachable,
		n.Fail(fakenet.On(3, 84), syscall.EMFILE): netguard.DialOther,
	}
	g := n.Guard()
	for addr, want := range cases {
		// Windows takes two seconds to report a refused connection on loopback.
		_, err := g.DialTCP(deadline(t, 4*time.Second), addr)
		var dialErr *netguard.DialError
		if !errors.As(err, &dialErr) || dialErr.Failure != want {
			t.Errorf("%s: %v, want %s", addr, err, want)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	cancel()
	var dialErr *netguard.DialError
	if _, err := g.DialTCP(ctx, fakenet.On(3, 82)); !errors.As(err, &dialErr) || dialErr.Failure == netguard.DialTimeout {
		t.Errorf("a cancelled attempt is reported as %v", err)
	}
}

// The name points to an allowed address when it is judged and to a denied one afterwards.
func TestRebinding(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	public := n.Accept(fakenet.Any(2))
	ln, err := net.Listen("tcp", fakenet.On(3, public.Port()).String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	private := netip.MustParseAddrPort(ln.Addr().String()) // Not in the network's allow-list.
	n.Resolver().Set("rebind.example.com", dns.TypeA, fakenet.Records("A 127.0.0.2"), fakenet.Records("A 127.0.0.3"))
	n.Resolver().Set("rebind.example.com", dns.TypeAAAA, fakenet.NoData())
	g := n.Guard()

	first := resolve(t, g, "rebind.example.com")
	if !slices.Equal(first.Allowed, addrs("127.0.0.2")) {
		t.Fatalf("first: %+v", first)
	}
	client, err := g.HTTPClient(netip.AddrPortFrom(first.Allowed[0], public.Port()), "rebind.example.com", limits, netguard.RequireValidCertificate)
	if err != nil {
		t.Fatal(err)
	}
	// The fake at the first address closes no connection and sends nothing, so the request times out there.
	if _, err := get(t, client, "http://rebind.example.com/", 2*time.Second); !errors.Is(err, netguard.ErrResponseTimeout) {
		t.Errorf("err = %v", err)
	}
	if n.Dialled(public) != 1 || n.Dialled(private) != 0 {
		t.Errorf("dialled %d and %d times", n.Dialled(public), n.Dialled(private))
	}
	if q := n.Resolver().Queries(); len(q) != 2 {
		t.Errorf("the client resolved the name again: %v", q)
	}
	second := resolve(t, g, "rebind.example.com")
	if len(second.Allowed) != 0 || !slices.Equal(second.Denied, addrs("127.0.0.3")) {
		t.Errorf("second: %+v", second)
	}
}

func TestResolverStatuses(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	r := n.Resolver()
	r.Set("found.example.com", dns.TypeA, fakenet.Records("A 8.8.8.8", "A 8.8.4.4"))
	r.Set("alias.example.com", dns.TypeA, fakenet.Records("CNAME b.example.net.", "b.example.net. 60 IN CNAME C.example.org.", "c.example.org. 60 IN A 1.1.1.1", "other.example.org. 60 IN A 9.9.9.9"))
	r.Set("dangling.example.com", dns.TypeA, fakenet.Records("CNAME gone.example.net."))
	r.Set("dangling-nx.example.com", dns.TypeA, fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: []string{"CNAME gone.example.net."}})
	r.Set("loop.example.com", dns.TypeA, fakenet.Records("CNAME loop.example.com."))
	r.Set("txt.example.com", dns.TypeTXT, fakenet.Records(`TXT "one " "two"`, `TXT "three"`))
	r.Set("example.com", dns.TypeNS, fakenet.Records("NS NS1.example.com.", "NS ns2.example.com."))
	resolver := n.Guard().Resolver()

	query := func(name string, rt netguard.RecordType) netguard.Answer {
		t.Helper()
		a, err := resolver.Query(deadline(t, 30*time.Second), name, rt)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return a
	}
	if a := query("found.example.com", netguard.TypeA); a.Status != netguard.StatusFound || len(a.Addrs) != 2 || a.Server != r.Addr() {
		t.Errorf("found: %+v", a)
	}
	if a := query("found.example.com", netguard.TypeAAAA); a.Status != netguard.StatusNoData {
		t.Errorf("no data: %+v", a)
	}
	if a := query("missing.example.com", netguard.TypeA); a.Status != netguard.StatusNXDomain {
		t.Errorf("missing: %+v", a)
	}
	if a := query("alias.example.com", netguard.TypeA); !slices.Equal(a.CNAMEs, []string{"b.example.net", "c.example.org"}) || !slices.Equal(a.Addrs, addrs("1.1.1.1")) {
		t.Errorf("alias: %+v", a)
	}
	if a := query("dangling.example.com", netguard.TypeA); a.Status != netguard.StatusNoData || !slices.Equal(a.CNAMEs, []string{"gone.example.net"}) {
		t.Errorf("dangling: %+v", a)
	}
	if a := query("dangling-nx.example.com", netguard.TypeA); a.Status != netguard.StatusNXDomain || len(a.CNAMEs) != 1 {
		t.Errorf("dangling with NXDOMAIN: %+v", a)
	}
	// A chain that was not followed to its end is no statement about addresses.
	var failed *netguard.ResolverError
	if a, err := resolver.Query(deadline(t, 30*time.Second), "loop.example.com", netguard.TypeA); !errors.As(err, &failed) ||
		len(failed.Failures) != 1 || failed.Failures[0].Status != netguard.StatusOther {
		t.Errorf("loop: %+v, %v", a, err)
	}
	if a := query("txt.example.com", netguard.TypeTXT); !slices.Equal(a.TXT, []string{"one two", "three"}) {
		t.Errorf("TXT: %+v", a)
	}
	if a := query("example.com", netguard.TypeNS); !slices.Equal(a.NameServers, []string{"ns1.example.com", "ns2.example.com"}) {
		t.Errorf("NS: %+v", a)
	}
}

func TestResolverTriesServersInOrder(t *testing.T) {
	t.Parallel()
	ok := fakenet.Records("A 8.8.8.8")
	for _, tt := range []struct {
		name  string
		first fakenet.DNSReply
		want  netguard.ServerFailure
	}{
		{"SERVFAIL", fakenet.ServFail(), netguard.ServerFailure{Status: netguard.StatusServFail}},
		{"REFUSED", fakenet.Refused(), netguard.ServerFailure{Status: netguard.StatusRefused}},
		{"another code", fakenet.DNSReply{Rcode: dns.RcodeNotImplemented}, netguard.ServerFailure{Status: netguard.StatusOther}},
		{"referral", fakenet.DNSReply{Lame: true}, netguard.ServerFailure{Status: netguard.StatusOther}},
		{"no reply", fakenet.NoReply(), netguard.ServerFailure{Timeout: true}},
		{"another question", fakenet.DNSReply{WrongQuestion: true, Answer: ok.Answer}, netguard.ServerFailure{}},
		{"not DNS", fakenet.DNSReply{Garbage: true, Answer: ok.Answer}, netguard.ServerFailure{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			bad, good := n.StartResolver(), n.StartResolver()
			bad.SetAll(tt.first)
			good.SetAll(ok)
			a, err := n.Guard(bad.Addr(), good.Addr()).Resolver().Query(deadline(t, 30*time.Second), "a.example.com", netguard.TypeA)
			if err != nil || a.Server != good.Addr() || len(bad.Queries()) == 0 {
				t.Errorf("%+v, %v", a, err)
			}

			_, err = n.Guard(bad.Addr()).Resolver().Query(deadline(t, 30*time.Second), "a.example.com", netguard.TypeA)
			var failed *netguard.ResolverError
			if !errors.As(err, &failed) || len(failed.Failures) != 1 {
				t.Fatalf("err = %v", err)
			}
			f := failed.Failures[0]
			if f.Server != bad.Addr() || f.Status != tt.want.Status || f.Timeout != tt.want.Timeout {
				t.Errorf("failure %+v, want %+v", f, tt.want)
			}
			if !strings.Contains(err.Error(), bad.Addr().String()) {
				t.Errorf("error does not name the server: %v", err)
			}
		})
	}
	t.Run("negative answers are answers", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		first, second := n.StartResolver(), n.StartResolver()
		first.SetAll(fakenet.NXDomain())
		a, err := n.Guard(first.Addr(), second.Addr()).Resolver().Query(deadline(t, 30*time.Second), "a.example.com", netguard.TypeA)
		if err != nil || a.Status != netguard.StatusNXDomain || len(second.Queries()) != 0 {
			t.Errorf("%+v, %v", a, err)
		}
	})
}

func TestResolverUsesTCPAfterTruncation(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().Set("big.example.com", dns.TypeA, fakenet.DNSReply{Truncated: true, Answer: []string{"A 8.8.8.8"}})
	a, err := n.Guard().Resolver().Query(deadline(t, 30*time.Second), "big.example.com", netguard.TypeA)
	if err != nil || !slices.Equal(a.Addrs, addrs("8.8.8.8")) {
		t.Fatalf("%+v, %v", a, err)
	}
	q := n.Resolver().Queries()
	if len(q) != 2 || q[0].Transport != "udp" || q[1].Transport != "tcp" || !q[0].RecursionDesired {
		t.Errorf("queries: %+v", q)
	}
}

func TestResolverRepeatsALostDatagram(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().Set("a.example.com", dns.TypeA, fakenet.NoReply(), fakenet.Records("A 8.8.8.8"))
	a, err := n.Guard().Resolver().Query(deadline(t, 30*time.Second), "a.example.com", netguard.TypeA)
	if err != nil || len(a.Addrs) != 1 {
		t.Errorf("%+v, %v", a, err)
	}
}

func TestNewResolverRejects(t *testing.T) {
	for _, servers := range [][]netip.AddrPort{nil, {{}}, {netip.MustParseAddrPort("8.8.8.8:0")}} {
		if _, err := netguard.NewResolver(servers); err == nil {
			t.Errorf("%v was accepted", servers)
		}
	}
	if _, err := netguard.New(netguard.Strict(), nil); err == nil {
		t.Error("a guard without a resolver was accepted")
	}
}

func TestQueryAuthority(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	ns := n.NameServer(2)
	ns.Set("_c.example.com", dns.TypeTXT, fakenet.DNSReply{Truncated: true, Answer: []string{`TXT "v"`}})
	g := n.Guard()
	a, err := g.QueryAuthority(deadline(t, 30*time.Second), ns.Addr().Addr(), "_c.example.com", netguard.TypeTXT)
	if err != nil || !a.Authoritative || !slices.Equal(a.TXT, []string{"v"}) {
		t.Errorf("%+v, %v", a, err)
	}
	for _, q := range ns.Queries() {
		if q.RecursionDesired {
			t.Error("recursion was requested")
		}
	}
	// The address of a name server comes from the DNS, so it is judged.
	_, err = g.QueryAuthority(deadline(t, time.Second), netip.MustParseAddr("127.0.0.9"), "_c.example.com", netguard.TypeTXT)
	var dialErr *netguard.DialError
	if !errors.As(err, &dialErr) || dialErr.Failure != netguard.DialDenied {
		t.Errorf("err = %v", err)
	}
}
