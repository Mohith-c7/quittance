package recipes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

const (
	domain        = "example.com"
	challengeName = "_quittance-challenge.example.com"
)

var (
	challenge       = "quittance-challenge=" + strings.Repeat("Zz0-_", 8) + "ZzA"
	challengeParams = `{"domain":"example.com","expected":"` + challenge + `"}`
	published       = fakenet.Records(`TXT "` + challenge + `"`)
)

// zone delegates example.com to the hosts 127.0.0.<host>, named ns<host>.example.net.
func zone(n *fakenet.Network, hosts ...byte) []*fakenet.DNSServer {
	var ns []string
	var servers []*fakenet.DNSServer
	for _, h := range hosts {
		s := n.NameServer(h)
		name := "ns" + s.Addr().Addr().String()[len("127.0.0."):] + ".example.net"
		n.Resolver().SetHost(name, s.Addr().Addr().String())
		ns = append(ns, "NS "+name+".")
		servers = append(servers, s)
	}
	n.Resolver().Set(domain, dns.TypeNS, fakenet.Records(ns...))
	return servers
}

func TestOwnershipOutcomes(t *testing.T) {
	t.Parallel()
	other := fakenet.Records(`TXT "quittance-challenge=` + strings.Repeat("B", 43) + `"`)
	for _, tt := range []struct {
		name    string
		script  func(n *fakenet.Network)
		outcome recipes.Outcome
		reason  recipes.Reason
		servers []string // results per server
	}{
		{"published everywhere", func(n *fakenet.Network) {
			for _, s := range zone(n, 2, 3) {
				s.Set(challengeName, dns.TypeTXT, published)
			}
		}, recipes.Exposed, recipes.ReasonValuePublished, []string{"match", "match"}},
		{"published, one server down", func(n *fakenet.Network) {
			s := zone(n, 2, 3)
			s[0].Set(challengeName, dns.TypeTXT, published)
			s[1].SetAll(fakenet.NoReply())
		}, recipes.Exposed, recipes.ReasonValuePublished, []string{"match", "no_answer"}},
		{"published in two strings among others, over TCP", func(n *fakenet.Network) {
			zone(n, 2)[0].Set(challengeName, dns.TypeTXT, fakenet.DNSReply{Truncated: true,
				Answer: []string{`TXT "unrelated"`, `TXT "` + challenge[:30] + `" "` + challenge[30:] + `"`}})
		}, recipes.Exposed, recipes.ReasonValuePublished, []string{"match"}},
		{"NXDOMAIN", func(n *fakenet.Network) { zone(n, 2, 3) },
			recipes.NotExposed, recipes.ReasonValueAbsent, []string{"no_match", "no_match"}},
		{"NOERROR without records", func(n *fakenet.Network) { zone(n, 2)[0].Set(challengeName, dns.TypeTXT, fakenet.NoData()) },
			recipes.NotExposed, recipes.ReasonValueAbsent, []string{"no_match"}},
		{"another value", func(n *fakenet.Network) { zone(n, 2)[0].Set(challengeName, dns.TypeTXT, other) },
			recipes.NotExposed, recipes.ReasonValueAbsent, []string{"no_match"}},
		{"value with an addition", func(n *fakenet.Network) {
			zone(n, 2)[0].Set(challengeName, dns.TypeTXT, fakenet.Records(`TXT "`+challenge+` "`, `TXT " `+challenge+`"`, `TXT "`+strings.ToLower(challenge)+`"`))
		}, recipes.NotExposed, recipes.ReasonValueAbsent, []string{"no_match"}},
		{"disagreement", func(n *fakenet.Network) { zone(n, 2, 3)[1].Set(challengeName, dns.TypeTXT, published) },
			recipes.Inconclusive, recipes.ReasonAuthoritativeDisagreement, []string{"no_match", "match"}},
		{"no authoritative server answers", func(n *fakenet.Network) {
			s := zone(n, 2, 3, 4)
			s[0].SetAll(fakenet.NoReply())
			s[1].SetAll(fakenet.ServFail())
			s[2].SetAll(fakenet.Refused())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, []string{"no_answer", "no_answer", "no_answer"}},
		{"the server is not authoritative", func(n *fakenet.Network) {
			reply := published
			reply.Lame = true
			zone(n, 2)[0].Set(challengeName, dns.TypeTXT, reply)
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, []string{"not_authoritative"}},
		{"no zone", func(n *fakenet.Network) {}, recipes.Inconclusive, recipes.ReasonResolverFailure, nil},
		{"the resolver fails", func(n *fakenet.Network) { n.Resolver().SetAll(fakenet.ServFail()) },
			recipes.Inconclusive, recipes.ReasonResolverFailure, nil},
		{"the resolver fails below the zone", func(n *fakenet.Network) {
			zone(n, 2)[0].Set(challengeName, dns.TypeTXT, published)
			n.Resolver().Set(challengeName, dns.TypeNS, fakenet.ServFail())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, nil},
		{"name server without address", func(n *fakenet.Network) {
			n.Resolver().Set(domain, dns.TypeNS, fakenet.Records("NS gone.example.net."))
		},
			recipes.Inconclusive, recipes.ReasonResolverFailure, nil},
		{"name server at a denied address", func(n *fakenet.Network) {
			n.Resolver().Set(domain, dns.TypeNS, fakenet.Records("NS ns.example.net."))
			n.Resolver().SetHost("ns.example.net", "10.0.0.1", "169.254.169.254")
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			tt.script(n)
			res := run(t, n.Env(fakenet.EnvOptions{}), "ownership.dns_txt", challengeParams)
			want(t, res, tt.outcome, tt.reason)
			var got []string
			for _, s := range res.Facts.NameServers {
				got = append(got, s.Result)
			}
			if !slices.Equal(got, tt.servers) {
				t.Errorf("per server: %v, want %v", got, tt.servers)
			}
			if text := canonical(res); strings.Contains(text, challenge) || strings.Contains(text, "unrelated") {
				t.Errorf("a TXT value is in the result: %s", text)
			}
		})
	}
}

func TestOwnershipFacts(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	zone(n, 2)[0].Set(challengeName, dns.TypeTXT, fakenet.Records(`TXT "a"`, `TXT "`+challenge+`"`))
	res := run(t, n.Env(fakenet.EnvOptions{}), "ownership.dns_txt", challengeParams)
	const facts = `{"zone":"example.com","nameServers":[{"name":"ns2.example.net","address":"127.0.0.2","result":"match","txtRecords":2}]}`
	if got := canonical(res.Facts); got != facts {
		t.Errorf("got  %s\nwant %s", got, facts)
	}
	if !res.Control.Resolved || res.Control.Resolver != n.Resolver().Addr().String() {
		t.Errorf("control: %+v", res.Control)
	}
}

func TestOwnershipUsesTheClosestZone(t *testing.T) {
	t.Parallel()
	t.Run("the challenge name is a zone", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		zone(n, 2)
		child := n.NameServer(3)
		child.Set(challengeName, dns.TypeTXT, published)
		n.Resolver().Set(challengeName, dns.TypeNS, fakenet.Records("NS child.example.net."))
		n.Resolver().SetHost("child.example.net", "127.0.0.3")
		res := run(t, n.Env(fakenet.EnvOptions{}), "ownership.dns_txt", challengeParams)
		want(t, res, recipes.Exposed, recipes.ReasonValuePublished)
		if res.Facts.Zone != challengeName || len(res.Facts.NameServers) != 1 {
			t.Errorf("facts: %+v", res.Facts)
		}
	})
	// The NS records behind an alias are those of someone else's zone.
	t.Run("the challenge name is an alias", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		zone(n, 2)
		n.NameServer(3).Set(challengeName, dns.TypeTXT, published)
		n.Resolver().SetHost("ns.attacker.example", "127.0.0.3")
		n.Resolver().Set(challengeName, dns.TypeNS, fakenet.Records("CNAME attacker.example.", "attacker.example. 60 IN NS ns.attacker.example."))
		res := run(t, n.Env(fakenet.EnvOptions{}), "ownership.dns_txt", challengeParams)
		want(t, res, recipes.NotExposed, recipes.ReasonValueAbsent)
		if res.Facts.Zone != domain {
			t.Errorf("zone: %s", res.Facts.Zone)
		}
	})
	// Name servers of a DNS host serve the zones of many customers and follow an alias from one to another.
	t.Run("the value is behind an alias", func(t *testing.T) {
		t.Parallel()
		behindAlias := fakenet.Records("CNAME _x.attacker.example.", `_x.attacker.example. 60 IN TXT "`+challenge+`"`)
		for _, tt := range []struct {
			second  fakenet.DNSReply
			outcome recipes.Outcome
			reason  recipes.Reason
		}{
			{behindAlias, recipes.NotExposed, recipes.ReasonValueAbsent},
			{published, recipes.Inconclusive, recipes.ReasonAuthoritativeDisagreement},
		} {
			n := fakenet.New(t)
			servers := zone(n, 2, 3)
			servers[0].Set(challengeName, dns.TypeTXT, behindAlias)
			servers[1].Set(challengeName, dns.TypeTXT, tt.second)
			res := run(t, n.Env(fakenet.EnvOptions{}), "ownership.dns_txt", challengeParams)
			want(t, res, tt.outcome, tt.reason)
			if f := res.Facts.NameServers; len(f) != 2 || f[0].Result != "alias" || f[0].TXTRecords != 0 {
				t.Errorf("facts: %+v", f)
			}
		}
	})
	t.Run("the domain is gone", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		zone(n, 2)
		n.Resolver().Set(domain, dns.TypeNS, fakenet.NXDomain())
		n.Resolver().Set("com", dns.TypeNS, fakenet.Records("NS ns2.example.net."))
		res := run(t, n.Env(fakenet.EnvOptions{}), "ownership.dns_txt", challengeParams)
		want(t, res, recipes.NotExposed, recipes.ReasonValueAbsent)
		if res.Facts.Zone != "com" {
			t.Errorf("zone: %s", res.Facts.Zone)
		}
	})
}

func TestOwnershipQueriesAtMostFourServers(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	servers := zone(n, 2, 3, 4, 5, 6, 7)
	n.Resolver().SetHost("ns3.example.net", "127.0.0.3", "10.0.0.1") // The denied address is left out.
	res := run(t, n.Env(fakenet.EnvOptions{}), "ownership.dns_txt", challengeParams)
	want(t, res, recipes.NotExposed, recipes.ReasonValueAbsent)
	asked := 0
	for _, s := range servers {
		for _, q := range s.Queries() {
			asked++
			if q.RecursionDesired || q.Name != challengeName || q.Type != dns.TypeTXT {
				t.Errorf("query: %+v", q)
			}
		}
	}
	if asked != 4 || len(res.Facts.NameServers) != 4 {
		t.Errorf("%d queries, facts %+v", asked, res.Facts.NameServers)
	}
}
