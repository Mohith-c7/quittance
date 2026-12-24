package recipes_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

const target = "www.example.com"

func lookup(t *testing.T, id string) recipes.Recipe {
	t.Helper()
	registry, err := recipes.NewRegistry(recipes.All()...)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := registry.Lookup(id, 1)
	if !ok {
		t.Fatalf("%s version 1 is not registered", id)
	}
	return r
}

func run(t *testing.T, env *recipes.Env, id, params string) recipes.Result {
	t.Helper()
	name := target
	if id == "ownership.dns_txt" {
		name = domain
	}
	res, err := lookup(t, id).Run(t.Context(), env, name, []byte(params))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func want(t *testing.T, res recipes.Result, outcome recipes.Outcome, reason recipes.Reason) {
	t.Helper()
	if res.Outcome != outcome || res.OutcomeReason != reason {
		t.Errorf("got %s (%s), want %s (%s); %+v", res.Outcome, res.OutcomeReason, outcome, reason, res)
	}
}

func canonical(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func tcpParams(port uint16, control ...uint16) string {
	if control == nil {
		control = []uint16{}
	}
	return canonical(map[string]any{"port": port, "controlPorts": control})
}

type versioned struct {
	recipes.Recipe
	version int
}

func (v versioned) Version() int { return v.version }

func TestRegistry(t *testing.T) {
	first := lookup(t, "tcp.port_open")
	registry, err := recipes.NewRegistry(append(recipes.All(), versioned{first, 2})...)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ownership.dns_txt", "tcp.port_open", "http.path_exposed"} {
		if r, ok := registry.Lookup(id, 1); !ok || r.ID() != id || r.Version() != 1 {
			t.Errorf("%s: %v, %v", id, r, ok)
		}
	}
	if r, ok := registry.Lookup("tcp.port_open", 2); !ok || r.Version() != 2 {
		t.Errorf("version 2: %v, %v", r, ok)
	}
	for id, version := range map[string]int{"tcp.port_open": 3, "http.path_exposed": 2, "unknown": 1} {
		if _, ok := registry.Lookup(id, version); ok {
			t.Errorf("%s version %d was found", id, version)
		}
	}
	if _, err := recipes.NewRegistry(first, first); err == nil {
		t.Error("a recipe was registered twice")
	}
}

// recipes.md, section 5.3, point 3: the server must know that the certificate recipe depends on the clock, or it would not
// refuse observations with impossible times. TestTimesOfClockDependentRecipes in internal/checks tests that it does.
func TestCertificateRecipeIsOfferedAsClockDependent(t *testing.T) {
	var offered, dependent []string
	for _, r := range recipes.All() {
		offered = append(offered, r.ID())
		if c, ok := r.(recipes.ClockDependent); ok {
			dependent = append(dependent, r.ID())
			if c.ClockTolerance() != 5*time.Minute {
				t.Errorf("%s tolerates %s", r.ID(), c.ClockTolerance())
			}
		}
	}
	if want := []string{"ownership.dns_txt", "tcp.port_open", "http.path_exposed", "tls.certificate", "dns.dangling_cname"}; !slices.Equal(offered, want) {
		t.Errorf("jobs may be created for %q, want %q", offered, want)
	}
	if want := []string{"tls.certificate"}; !slices.Equal(dependent, want) {
		t.Errorf("%q depend on the clock, want %q", dependent, want)
	}
}

// Every pair of outcome and reason in the tables of the specification is the one that the server accepts.
func TestOutcomeOfMatchesTheSpecification(t *testing.T) {
	spec, err := os.ReadFile("../../docs/architecture/recipes.md")
	if err != nil {
		t.Fatal(err)
	}
	pairs := regexp.MustCompile("`(exposed|not_exposed|inconclusive)`(?: \\||, reason) `([a-z_]+)`").FindAllStringSubmatch(string(spec), -1)
	named := map[string]bool{}
	for _, m := range pairs {
		named[m[2]] = true
		if got, ok := recipes.OutcomeOf(recipes.Reason(m[2])); !ok || string(got) != m[1] {
			t.Errorf("%s stands for %q, %v; the specification says %s", m[2], got, ok, m[1])
		}
	}
	if len(named) < 35 {
		t.Errorf("only %d reasons were found in the specification: %v", len(named), named)
	}
	if o, ok := recipes.OutcomeOf("body"); ok {
		t.Errorf("an unknown reason stands for %q", o)
	}
}

// The reasons of each recipe are those of its own section, and those of section 1.1 if it uses the shared steps.
func TestReasonsOfEachRecipeMatchTheSpecification(t *testing.T) {
	spec, err := os.ReadFile("../../docs/architecture/recipes.md")
	if err != nil {
		t.Fatal(err)
	}
	pair := regexp.MustCompile("`(?:exposed|not_exposed|inconclusive)`(?: \\||, reason) `([a-z_]+)`")
	section := func(from, to string) (reasons []string) {
		t.Helper()
		_, text, found := strings.Cut(string(spec), "\n"+from)
		text, _, ends := strings.Cut(text, "\n"+to)
		if !found || !ends {
			t.Fatalf("recipes.md has no section from %q to %q", from, to)
		}
		for _, m := range pair.FindAllStringSubmatch(text, -1) {
			reasons = append(reasons, m[1])
		}
		return reasons
	}
	shared := section("### 1.1 ", "### 1.2 ")
	for i, r := range recipes.All() {
		want := section(fmt.Sprintf("## %d. `%s` version %d", i+2, r.ID(), r.Version()), fmt.Sprintf("## %d. ", i+3))
		if r.ID() != "ownership.dns_txt" && r.ID() != "dns.dangling_cname" {
			want = append(want, shared...)
		}
		var got []string
		for _, reason := range r.Reasons() {
			got = append(got, string(reason))
		}
		slices.Sort(want)
		slices.Sort(got)
		if want = slices.Compact(want); !slices.Equal(got, want) {
			t.Errorf("%s has the reasons\n%q, the specification\n%q", r.ID(), got, want)
		}
	}
}

func TestNewEnvRejects(t *testing.T) {
	g := fakenet.New(t).Guard()
	good := recipes.EnvConfig{Guard: g, Clock: clock.Real{}, Version: "v1", ControlEndpoint: "control.example.com:443"}
	if _, err := recipes.NewEnv(good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*recipes.EnvConfig){
		"no guard":         func(c *recipes.EnvConfig) { c.Guard = nil },
		"no clock":         func(c *recipes.EnvConfig) { c.Clock = nil },
		"no version":       func(c *recipes.EnvConfig) { c.Version = "" },
		"endpoint no port": func(c *recipes.EnvConfig) { c.ControlEndpoint = "control.example.com" },
		"endpoint port 0":  func(c *recipes.EnvConfig) { c.ControlEndpoint = "control.example.com:0" },
		"endpoint host":    func(c *recipes.EnvConfig) { c.ControlEndpoint = "127.1:80" },
	} {
		cfg := good
		change(&cfg)
		if _, err := recipes.NewEnv(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Section 1.1, for both recipes that share the step.
func TestResolutionStep(t *testing.T) {
	t.Parallel()
	for id, params := range map[string]func(uint16) string{
		"tcp.port_open":     func(port uint16) string { return tcpParams(port) },
		"http.path_exposed": func(port uint16) string { return httpParams(port, nil) },
	} {
		for _, tt := range []struct {
			name     string
			script   func(*fakenet.DNSServer)
			outcome  recipes.Outcome
			reason   recipes.Reason
			resolved bool
		}{
			{"all denied", func(r *fakenet.DNSServer) { r.SetHost(target, "10.0.0.1", "169.254.169.254", "::1") },
				recipes.NotExposed, recipes.ReasonNonPublicAddress, true},
			{"NXDOMAIN", func(*fakenet.DNSServer) {}, recipes.NotExposed, recipes.ReasonNameNotFound, true},
			{"no address", func(r *fakenet.DNSServer) { r.Set(target, dns.TypeTXT, fakenet.Records(`TXT "x"`)) },
				recipes.NotExposed, recipes.ReasonNoAddress, true},
			{"SERVFAIL", func(r *fakenet.DNSServer) { r.SetAll(fakenet.ServFail()) },
				recipes.Inconclusive, recipes.ReasonResolverFailure, false},
			{"REFUSED", func(r *fakenet.DNSServer) { r.SetAll(fakenet.Refused()) },
				recipes.Inconclusive, recipes.ReasonResolverFailure, false},
			{"timeout", func(r *fakenet.DNSServer) { r.SetAll(fakenet.NoReply()) },
				recipes.Inconclusive, recipes.ReasonResolverFailure, false},
			{"denied, other family unknown", func(r *fakenet.DNSServer) {
				r.Set(target, dns.TypeA, fakenet.Records("A 10.0.0.1"))
				r.Set(target, dns.TypeAAAA, fakenet.ServFail())
			}, recipes.Inconclusive, recipes.ReasonResolverFailure, true},
		} {
			t.Run(id+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				n := fakenet.New(t)
				tt.script(n.Resolver())
				res := run(t, n.Env(fakenet.EnvOptions{}), id, params(8080))
				want(t, res, tt.outcome, tt.reason)
				if res.Control.Resolved != tt.resolved || (res.Control.Resolver == n.Resolver().Addr().String()) != tt.resolved {
					t.Errorf("control: %+v", res.Control)
				}
				if tt.name == "all denied" && (len(res.Facts.DeniedAddresses) != 3 || len(res.Facts.Addresses) != 0) {
					t.Errorf("facts: %+v", res.Facts)
				}
			})
		}
	}
}

func TestTCPPortOpenOutcomes(t *testing.T) {
	t.Parallel()
	const port, control1, control2 = servicePort, 444, 81
	at := func(p uint16) netip.AddrPort { return fakenet.On(2, p) }
	yes, no := true, false
	for _, tt := range []struct {
		name     string
		script   func(n *fakenet.Network) (endpoint string)
		outcome  recipes.Outcome
		reason   recipes.Reason
		endpoint *bool
	}{
		{"refused", func(n *fakenet.Network) string { n.Refuse(at(port)); return "" },
			recipes.NotExposed, recipes.ReasonConnectionRefused, nil},
		{"timeout, control port refuses", func(n *fakenet.Network) string {
			n.Drop(at(port))
			n.Drop(at(control1))
			n.Refuse(at(control2))
			return ""
		}, recipes.NotExposed, recipes.ReasonFiltered, nil},
		{"timeout, no control answers", func(n *fakenet.Network) string {
			n.Drop(at(port))
			n.Drop(at(control1))
			n.Drop(at(control2))
			return ""
		}, recipes.Inconclusive, recipes.ReasonHostUnreachable, nil},
		{"timeout, control ports unreachable", func(n *fakenet.Network) string {
			n.Drop(at(port))
			n.Unreachable(at(control1))
			n.Fail(at(control2), syscall.EMFILE)
			return ""
		}, recipes.Inconclusive, recipes.ReasonHostUnreachable, nil},
		{"timeout, control endpoint accepts", func(n *fakenet.Network) string {
			n.Drop(at(port))
			n.Drop(at(control1))
			n.Drop(at(control2))
			endpoint := n.Accept(fakenet.Any(9))
			n.Resolver().SetHost("control.example.net", "127.0.0.9")
			return "control.example.net:" + strings.TrimPrefix(endpoint.String(), "127.0.0.9:")
		}, recipes.NotExposed, recipes.ReasonFiltered, &yes},
		{"timeout, control endpoint refuses", func(n *fakenet.Network) string {
			n.Drop(at(port))
			n.Drop(at(control1))
			n.Drop(at(control2))
			return n.Refuse(fakenet.On(9, 443)).String()
		}, recipes.Inconclusive, recipes.ReasonHostUnreachable, &no},
		{"timeout, control endpoint is not public", func(n *fakenet.Network) string {
			n.Drop(at(port))
			n.Drop(at(control1))
			n.Drop(at(control2))
			return "10.0.0.1:443"
		}, recipes.Inconclusive, recipes.ReasonHostUnreachable, &no},
		{"unreachable", func(n *fakenet.Network) string { n.Unreachable(at(port)); return "" },
			recipes.Inconclusive, recipes.ReasonHostUnreachable, nil},
		{"local error", func(n *fakenet.Network) string { n.Fail(at(port), syscall.EMFILE); return "" },
			recipes.Inconclusive, recipes.ReasonVantageError, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().SetHost(target, "127.0.0.2")
			env := n.Env(fakenet.EnvOptions{ControlEndpoint: tt.script(n)})
			res := run(t, env, "tcp.port_open", tcpParams(port, control1, control2))
			want(t, res, tt.outcome, tt.reason)
			if !reflect.DeepEqual(res.Control.EndpointReachable, tt.endpoint) {
				t.Errorf("control: %s", canonical(res.Control))
			}
			if n.Dialled(at(port)) != 1 {
				t.Errorf("%d attempts", n.Dialled(at(port)))
			}
		})
	}

	t.Run("accepted", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		received := make(chan int, 1)
		open := n.TCP(fakenet.Any(2), func(c net.Conn) {
			count, _ := c.Read(make([]byte, 1))
			received <- count
		})
		n.Resolver().SetHost(target, "127.0.0.2")
		start := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
		res := run(t, n.Env(fakenet.EnvOptions{Clock: clock.NewFake(start)}), "tcp.port_open", tcpParams(open.Port()))
		want(t, res, recipes.Exposed, recipes.ReasonConnectionAccepted)
		if <-received != 0 {
			t.Error("the recipe sent data")
		}
		if !res.StartedAt.Equal(start) || !res.FinishedAt.Equal(start) || res.Netguard != "enforced" {
			t.Errorf("%+v", res)
		}
		if len(res.Facts.ControlPorts) != 0 || len(res.Facts.PerAddress) != 1 {
			t.Errorf("facts: %+v", res.Facts)
		}
	})
}

// servicePort is the port of the fake services under test. It is not 5432, on which a PostgreSQL listens in CI
// and on many machines, and it is below the ports that systems hand out by themselves.
const servicePort = 15432

func TestSeveralAddresses(t *testing.T) {
	t.Parallel()
	const port, control = servicePort, 444
	open := func(n *fakenet.Network, host byte) { n.Accept(fakenet.On(host, port)) }
	refused := func(n *fakenet.Network, host byte) { n.Refuse(fakenet.On(host, port)) }
	unreachable := func(n *fakenet.Network, host byte) { n.Unreachable(fakenet.On(host, port)) }
	filtered := func(n *fakenet.Network, host byte) {
		n.Drop(fakenet.On(host, port))
		n.Refuse(fakenet.On(host, control))
	}
	type host = func(*fakenet.Network, byte)
	for _, tt := range []struct {
		name    string
		hosts   []host
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{"one exposed among several", []host{refused, unreachable, open}, recipes.Exposed, recipes.ReasonConnectionAccepted},
		{"all clean", []host{refused, filtered}, recipes.NotExposed, recipes.ReasonConnectionRefused},
		{"mixed with inconclusive", []host{refused, unreachable, filtered}, recipes.Inconclusive, recipes.ReasonHostUnreachable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			var names []string
			for i, h := range tt.hosts {
				h(n, byte(i+2))
				names = append(names, fakenet.Any(byte(i+2)).Addr().String())
			}
			slices.Reverse(names) // The order of the answer must not matter.
			n.Resolver().SetHost(target, append(names, "10.0.0.1")...)
			res := run(t, n.Env(fakenet.EnvOptions{}), "tcp.port_open", tcpParams(port, control))
			want(t, res, tt.outcome, tt.reason)
			if len(res.Facts.PerAddress) != len(tt.hosts) || len(res.Facts.Addresses) != len(tt.hosts) || len(res.Facts.DeniedAddresses) != 1 {
				t.Errorf("facts: %s", canonical(res.Facts))
			}
			for i, a := range res.Facts.PerAddress {
				if a.Address != fakenet.Any(byte(i+2)).Addr() || a.Outcome == "" || a.Reason == "" {
					t.Errorf("address %d: %+v", i, a)
				}
			}
		})
	}

	t.Run("one family could not be looked up", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			h       host
			outcome recipes.Outcome
			reason  recipes.Reason
		}{
			{refused, recipes.Inconclusive, recipes.ReasonResolverFailure},
			{open, recipes.Exposed, recipes.ReasonConnectionAccepted},
		} {
			n := fakenet.New(t)
			tt.h(n, 2)
			n.Resolver().Set(target, dns.TypeA, fakenet.Records("A 127.0.0.2"))
			n.Resolver().Set(target, dns.TypeAAAA, fakenet.ServFail())
			want(t, run(t, n.Env(fakenet.EnvOptions{}), "tcp.port_open", tcpParams(port)), tt.outcome, tt.reason)
		}
	})

	t.Run("more than the bound", func(t *testing.T) {
		t.Parallel()
		const bound = 16
		for _, tt := range []struct {
			name    string
			count   int
			exposed bool // the first address
			failing bool // the lookup of the other family
			outcome recipes.Outcome
			reason  recipes.Reason
		}{
			{"as many as the bound", bound, false, false, recipes.NotExposed, recipes.ReasonConnectionRefused},
			{"one more", bound + 1, false, false, recipes.Inconclusive, recipes.ReasonTooManyAddresses},
			{"many more", bound + 4, false, false, recipes.Inconclusive, recipes.ReasonTooManyAddresses},
			{"many more, one exposed", bound + 4, true, false, recipes.Exposed, recipes.ReasonConnectionAccepted},
			{"many more, other family unknown", bound + 4, false, true, recipes.Inconclusive, recipes.ReasonResolverFailure},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				n := fakenet.New(t)
				var records, deniedRecords []string
				for i := range tt.count {
					host := byte(i + 10)
					if i == 0 && tt.exposed {
						open(n, host)
					} else {
						refused(n, host)
					}
					records = append(records, "A "+fakenet.Any(host).Addr().String())
					deniedRecords = append(deniedRecords, "A "+netip.AddrFrom4([4]byte{10, 0, 0, host}).String())
				}
				n.Resolver().Set(target, dns.TypeA, fakenet.Records(append(records, deniedRecords...)...))
				n.Resolver().Set(target, dns.TypeAAAA, fakenet.NoData())
				if tt.failing {
					n.Resolver().Set(target, dns.TypeAAAA, fakenet.ServFail())
				}
				res := run(t, n.Env(fakenet.EnvOptions{}), "tcp.port_open", tcpParams(port))
				want(t, res, tt.outcome, tt.reason)
				f := res.Facts
				if len(f.Addresses) != bound || len(f.PerAddress) != bound || len(f.DeniedAddresses) != bound || f.UncheckedAddresses != tt.count-bound {
					t.Errorf("facts: %s", canonical(f))
				}
				if strings.Contains(canonical(f), `"uncheckedAddresses":`) != (tt.count > bound) {
					t.Errorf("facts: %s", canonical(f))
				}
			})
		}
	})
}

// Section 1.1: an address whose family the vantage point lacks was not observed. The reason must name the
// cause, and must not be given for an unreachable host.
func TestAddressFamilyUnavailable(t *testing.T) {
	t.Parallel()
	for id, params := range map[string]func(port uint16) string{
		"tcp.port_open":     func(port uint16) string { return tcpParams(port, 444) },
		"http.path_exposed": func(port uint16) string { return httpParams(port, gitConfig) },
	} {
		for _, tt := range []struct {
			name     string
			noIPv6   bool
			exposed  bool
			outcome  recipes.Outcome
			reason   recipes.Reason
			v6Reason recipes.Reason
		}{
			{"IPv4 closed", true, false, recipes.Inconclusive, recipes.ReasonAddressFamilyUnavailable, recipes.ReasonAddressFamilyUnavailable},
			{"IPv4 exposed", true, true, recipes.Exposed, "", recipes.ReasonAddressFamilyUnavailable},
			{"IPv6 host unreachable", false, false, recipes.Inconclusive, recipes.ReasonHostUnreachable, recipes.ReasonHostUnreachable},
		} {
			t.Run(id+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				n := fakenet.New(t)
				if tt.noIPv6 {
					n.WithoutIPv6()
				}
				v4 := fakenet.On(2, servicePort)
				if tt.exposed {
					v4 = n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: gitBody}).Addr() // A free port: the tests run in parallel.
				} else {
					n.Refuse(v4)
				}
				v6 := n.Unreachable(netip.AddrPortFrom(netip.IPv6Loopback(), v4.Port()))
				n.Resolver().SetHost(target, v4.Addr().String(), v6.Addr().String())
				res := run(t, n.Env(fakenet.EnvOptions{}), id, params(v4.Port()))
				if tt.reason == "" {
					tt.reason = map[string]recipes.Reason{
						"tcp.port_open": recipes.ReasonConnectionAccepted, "http.path_exposed": recipes.ReasonContentMatched,
					}[id]
				}
				want(t, res, tt.outcome, tt.reason)
				if a := res.Facts.PerAddress; len(a) != 2 || a[1].Address != v6.Addr() || a[1].Outcome != recipes.Inconclusive || a[1].Reason != tt.v6Reason {
					t.Errorf("facts: %s", canonical(res.Facts))
				}
			})
		}
	}
}

// Section 1.2: the control endpoint shows that the path works for its own address family only.
func TestControlEndpointCountsPerFamily(t *testing.T) {
	t.Parallel()
	const port = servicePort
	v6 := netip.AddrPortFrom(netip.IPv6Loopback(), port)
	for _, tt := range []struct {
		name     string
		v4Drops  bool
		outcome  recipes.Outcome
		reason   recipes.Reason
		v4Reason recipes.Reason
	}{
		{"IPv4 refuses", false, recipes.Inconclusive, recipes.ReasonHostUnreachable, recipes.ReasonConnectionRefused},
		{"IPv4 drops", true, recipes.Inconclusive, recipes.ReasonHostUnreachable, recipes.ReasonFiltered},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Drop(v6)
			if tt.v4Drops {
				n.Drop(fakenet.On(2, port))
			} else {
				n.Refuse(fakenet.On(2, port))
			}
			n.Resolver().SetHost(target, "127.0.0.2", "::1")
			env := n.Env(fakenet.EnvOptions{ControlEndpoint: n.Accept(fakenet.Any(9)).String()})
			res := run(t, env, "tcp.port_open", tcpParams(port))
			want(t, res, tt.outcome, tt.reason)
			if a := res.Facts.PerAddress; len(a) != 2 || a[0].Reason != tt.v4Reason || a[1].Reason != recipes.ReasonHostUnreachable {
				t.Errorf("facts: %s", canonical(res.Facts))
			}
			if got := canonical(res.Control); !strings.Contains(got, `"endpointReachable":false,"endpointFamilies":["ipv4"]`) {
				t.Errorf("control: %s", got)
			}
		})
	}
	t.Run("endpoint with both families", func(t *testing.T) {
		t.Parallel()
		ln, err := net.Listen("tcp", "[::1]:0")
		if err != nil {
			t.Skipf("no IPv6 on this machine: %v", err)
		}
		_ = ln.Close() // Only a look at the machine; the network starts its own listener.
		n := fakenet.New(t)
		n.Drop(v6)
		n.Drop(fakenet.On(2, port))
		n.Resolver().SetHost(target, "127.0.0.2", "::1")
		endpoint := n.Accept(netip.AddrPortFrom(netip.IPv6Loopback(), 0))
		n.Accept(fakenet.On(9, endpoint.Port()))
		n.Resolver().SetHost("control.example.net", "127.0.0.9", "::1")
		env := n.Env(fakenet.EnvOptions{ControlEndpoint: "control.example.net:" + canonical(endpoint.Port())})
		res := run(t, env, "tcp.port_open", tcpParams(port))
		want(t, res, recipes.NotExposed, recipes.ReasonFiltered)
		if got := canonical(res.Control); !strings.Contains(got, `"endpointReachable":true,"endpointFamilies":["ipv4","ipv6"]`) {
			t.Errorf("control: %s", got)
		}
	})
}

// An address of the control endpoint that does not answer must not use up the time of the next one.
func TestControlEndpointWithADeadAddress(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Drop(fakenet.On(2, servicePort))
	live := n.Accept(fakenet.Any(9))
	n.Drop(fakenet.On(8, live.Port()))
	n.Resolver().SetHost(target, "127.0.0.2")
	n.Resolver().SetHost("control.example.net", "127.0.0.8", "127.0.0.9")
	env := n.Env(fakenet.EnvOptions{ControlEndpoint: "control.example.net:" + canonical(live.Port())})
	want(t, run(t, env, "tcp.port_open", tcpParams(servicePort)), recipes.NotExposed, recipes.ReasonFiltered)
}

// If the job is cancelled or runs out of time, nothing was learnt about the port, whatever the path control
// would say.
func TestInterruptedJobIsInconclusive(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	n.Drop(fakenet.On(2, servicePort))
	n.Accept(fakenet.On(2, 0))
	timeouts := fakenet.DefaultTimeouts
	timeouts.Connect, timeouts.Job = 10*time.Second, 300*time.Millisecond
	env := n.Env(fakenet.EnvOptions{Timeouts: timeouts})
	want(t, run(t, env, "tcp.port_open", tcpParams(servicePort, 444)), recipes.Inconclusive, recipes.ReasonVantageError)
	want(t, run(t, env, "http.path_exposed", httpParams(servicePort, nil)), recipes.Inconclusive, recipes.ReasonProtocolError)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	res, err := lookup(t, "tcp.port_open").Run(ctx, env, target, []byte(tcpParams(servicePort)))
	if err != nil || res.Outcome != recipes.Inconclusive {
		t.Errorf("%+v, %v", res, err)
	}
}

func TestDevelopmentPolicyIsRecorded(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	n.Refuse(fakenet.On(2, servicePort))
	g := n.GuardWith(netguard.Development(), fakenet.DefaultDNSTimeout)
	if res := run(t, n.Env(fakenet.EnvOptions{Guard: g}), "tcp.port_open", tcpParams(servicePort)); res.Netguard != "relaxed" {
		t.Errorf("netguard: %q", res.Netguard)
	}
}

func TestParameters(t *testing.T) {
	expected := "quittance-challenge=" + strings.Repeat("A", 43)
	path := func(p string) string { return httpParams(443, map[string]any{"path": p}) }
	matcher := func(id, kind, pattern string) string {
		return httpParams(443, map[string]any{"matcher": map[string]string{"id": id, "kind": kind, "pattern": pattern}})
	}
	const defaults = `,"path":"/x","expectStatus":[200],"matcher":{"id":"m","kind":"contains","pattern":"p"},"controlPorts":`
	for _, tt := range []struct{ id, name, params, canonical string }{ // An empty canonical form means rejected.
		{"tcp.port_open", "defaults", `{"port":5432}`, `{"port":5432,"controlPorts":[80,443]}`},
		{"tcp.port_open", "default without the checked port", `{"port":443}`, `{"port":443,"controlPorts":[80]}`},
		{"tcp.port_open", "order and space", ` { "controlPorts": [443, 22, 80], "port": 22 } `, `{"port":22,"controlPorts":[80,443]}`},
		{"tcp.port_open", "no control ports", `{"port":1,"controlPorts":[]}`, `{"port":1,"controlPorts":[]}`},
		{"tcp.port_open", "highest port", `{"port":65535,"controlPorts":[1,2,3,4]}`, `{"port":65535,"controlPorts":[1,2,3,4]}`},
		{"tcp.port_open", "no port", `{}`, ""},
		{"tcp.port_open", "port 0", `{"port":0}`, ""},
		{"tcp.port_open", "negative port", `{"port":-1}`, ""},
		{"tcp.port_open", "port too high", `{"port":65536}`, ""},
		{"tcp.port_open", "port as text", `{"port":"22"}`, ""},
		{"tcp.port_open", "fraction", `{"port":22.5}`, ""},
		{"tcp.port_open", "null", `{"port":22,"controlPorts":null}`, ""},
		{"tcp.port_open", "five control ports", `{"port":22,"controlPorts":[1,2,3,4,5]}`, ""},
		{"tcp.port_open", "control port 0", `{"port":22,"controlPorts":[0]}`, ""},
		{"tcp.port_open", "control port too high", `{"port":22,"controlPorts":[65536]}`, ""},
		{"tcp.port_open", "control port twice", `{"port":22,"controlPorts":[80,80]}`, ""},
		{"tcp.port_open", "unknown member", `{"port":22,"timeout":1}`, ""},
		{"tcp.port_open", "other case", `{"Port":22}`, ""},
		{"tcp.port_open", "member twice", `{"port":22,"port":23}`, ""},
		{"tcp.port_open", "two values", `{"port":22}{"port":23}`, ""},
		{"tcp.port_open", "not an object", `[22]`, ""},
		{"tcp.port_open", "not JSON", `port=22`, ""},
		{"tcp.port_open", "empty", ``, ""},
		{"tcp.port_open", "too long", `{"port":22` + strings.Repeat(" ", 5000) + `}`, ""},

		{"ownership.dns_txt", "valid", `{"expected":"` + expected + `","domain":"example.com"}`, `{"domain":"example.com","expected":"` + expected + `"}`},
		{"ownership.dns_txt", "no domain", `{"expected":"` + expected + `"}`, ""},
		{"ownership.dns_txt", "no value", `{"domain":"example.com"}`, ""},
		{"ownership.dns_txt", "uppercase", `{"domain":"Example.com","expected":"` + expected + `"}`, ""},
		{"ownership.dns_txt", "trailing dot", `{"domain":"example.com.","expected":"` + expected + `"}`, ""},
		{"ownership.dns_txt", "IP address", `{"domain":"8.8.8.8","expected":"` + expected + `"}`, ""},
		{"ownership.dns_txt", "domain too long", `{"domain":"` + strings.Repeat("a23456789.", 24) + `com","expected":"` + expected + `"}`, ""},
		{"ownership.dns_txt", "no prefix", `{"domain":"example.com","expected":"` + strings.Repeat("A", 43) + `"}`, ""},
		{"ownership.dns_txt", "value too short", `{"domain":"example.com","expected":"` + expected[:62] + `"}`, ""},
		{"ownership.dns_txt", "value too long", `{"domain":"example.com","expected":"` + expected + `A"}`, ""},
		{"ownership.dns_txt", "not base64url", `{"domain":"example.com","expected":"` + expected[:62] + `+"}`, ""},
		{"ownership.dns_txt", "not 32 bytes exactly", `{"domain":"example.com","expected":"` + expected[:62] + `B"}`, ""},
		{"ownership.dns_txt", "line break in the value", `{"domain":"example.com","expected":"` + expected[:62] + `\n"}`, ""},
		{"ownership.dns_txt", "unknown member", `{"domain":"example.com","expected":"` + expected + `","x":1}`, ""},

		{"http.path_exposed", "https defaults", `{"scheme":"https"` + defaults[:len(defaults)-16] + `}`, `{"scheme":"https","port":443` + defaults + `[80]}`},
		{"http.path_exposed", "http defaults", `{"scheme":"http"` + defaults[:len(defaults)-16] + `}`, `{"scheme":"http","port":80` + defaults + `[443]}`},
		{"http.path_exposed", "status codes are sorted", httpParams(443, map[string]any{"expectStatus": []int{206, 200}}),
			`{"scheme":"http","port":443,"path":"/x","expectStatus":[200,206],"matcher":{"id":"m","kind":"contains","pattern":"p"},"controlPorts":[]}`},
		{"http.path_exposed", "characters are kept", matcher("a.b_c-1", "regex", `<&>\[(core|credentials)\]`),
			`{"scheme":"http","port":443,"path":"/x","expectStatus":[200],"matcher":{"id":"a.b_c-1","kind":"regex","pattern":"<&>\\[(core|credentials)\\]"},"controlPorts":[]}`},
		{"http.path_exposed", "longest path", path("/" + strings.Repeat("a", 511)), "ok"},
		{"http.path_exposed", "dots in a segment", path("/..a/b../...%2e"), "ok"},
		{"http.path_exposed", "longest pattern", matcher("m", "contains", strings.Repeat("a", 256)), "ok"},
		{"http.path_exposed", "five codes", httpParams(443, map[string]any{"expectStatus": []int{200, 201, 202, 203, 299}}), "ok"},
		{"http.path_exposed", "matcher of finding-mapping.md", matcher("dotenv", "regex", `(?mi)^(APP_(NAME|ENV|KEY|DEBUG|URL|PASSWORD)|DB_(HOST|PASSWORD|DATABASE))=`), "ok"},
		{"http.path_exposed", "no scheme", httpParams(443, map[string]any{"scheme": nil}), ""},
		{"http.path_exposed", "other scheme", httpParams(443, map[string]any{"scheme": "ftp"}), ""},
		{"http.path_exposed", "port 0", httpParams(0, nil), ""},
		{"http.path_exposed", "port too high", httpParams(443, map[string]any{"port": 65536}), ""},
		{"http.path_exposed", "no path", httpParams(443, map[string]any{"path": nil}), ""},
		{"http.path_exposed", "relative path", path("x"), ""},
		{"http.path_exposed", "path too long", path("/" + strings.Repeat("a", 512)), ""},
		{"http.path_exposed", "query", path("/x?y"), ""},
		{"http.path_exposed", "fragment", path("/x#y"), ""},
		{"http.path_exposed", "control character", path("/x\r\ny"), ""},
		{"http.path_exposed", "DEL", path("/x\x7f"), ""},
		{"http.path_exposed", "encoded control character", path("/x%0d%0ay"), ""},
		{"http.path_exposed", "invalid encoding", path("/x%zz"), ""},
		{"http.path_exposed", "parent segment", path("/a/../b"), ""},
		{"http.path_exposed", "parent segment at the end", path("/a/.."), ""},
		{"http.path_exposed", "encoded parent segment", path("/a/%2e%2E/b"), ""},
		{"http.path_exposed", "parent segment with an encoded slash", path("/a%2f..%2fb"), ""},
		{"http.path_exposed", "parent segment with a backslash", path(`/a\..\b`), ""},
		{"http.path_exposed", "encoded query", path("/x%3Fy"), ""},
		{"http.path_exposed", "encoded fragment", path("/x%23y"), ""},
		{"http.path_exposed", "parent segment encoded twice", path("/a/%252e%252E/b"), ""},
		{"http.path_exposed", "parent segment encoded three times", path("/a/%25252e%25252e/b"), ""},
		{"http.path_exposed", "query encoded twice", path("/x%253Fy"), ""},
		{"http.path_exposed", "parent segment encoded twice beside a percent sign", path("/a/%252e%252e/%25zz"), ""},
		{"http.path_exposed", "query encoded twice beside a percent sign", path("/a%253Fb/%25"), ""},
		{"http.path_exposed", "control character encoded twice beside a percent sign", path("/%25/a%250ab"), ""},
		{"http.path_exposed", "encoding made of decoded parts", path("/a/%25%2532e%25%2532e"), ""},
		{"http.path_exposed", "percent signs that encode nothing", path("/%25/%25z/100%25"), "ok"},
		{"http.path_exposed", "parent segment with a parameter", path("/a/..;x=1/b"), ""},
		{"http.path_exposed", "parent segment with an encoded parameter", path("/a/..%3b/b"), ""},
		{"http.path_exposed", "encoded percent sign", path("/100%25/a;b=../%2541"), "ok"},
		{"http.path_exposed", "matcher id of punctuation", matcher("_env", "contains", "p"), "ok"},
		{"http.path_exposed", "largest regex", matcher("m", "regex", "[ab]{97}c"), "ok"},
		{"http.path_exposed", "costly regex", matcher("m", "regex", `(?:\pL?){47}\d`), "ok"},
		{"http.path_exposed", "regex above the largest", matcher("m", "regex", "[ab]{98}c"), ""},
		{"http.path_exposed", "no codes", httpParams(443, map[string]any{"expectStatus": []int{}}), ""},
		{"http.path_exposed", "codes missing", httpParams(443, map[string]any{"expectStatus": nil}), ""},
		{"http.path_exposed", "six codes", httpParams(443, map[string]any{"expectStatus": []int{200, 201, 202, 203, 204, 205}}), ""},
		{"http.path_exposed", "code 199", httpParams(443, map[string]any{"expectStatus": []int{199}}), ""},
		{"http.path_exposed", "code 300", httpParams(443, map[string]any{"expectStatus": []int{300}}), ""},
		{"http.path_exposed", "code twice", httpParams(443, map[string]any{"expectStatus": []int{200, 200}}), ""},
		{"http.path_exposed", "no matcher", httpParams(443, map[string]any{"matcher": nil}), ""},
		{"http.path_exposed", "matcher without id", matcher("", "contains", "p"), ""},
		{"http.path_exposed", "matcher id with other characters", matcher("a b", "contains", "p"), ""},
		{"http.path_exposed", "matcher id too long", matcher(strings.Repeat("a", 65), "contains", "p"), ""},
		{"http.path_exposed", "unknown kind", matcher("m", "glob", "p"), ""},
		{"http.path_exposed", "empty pattern", matcher("m", "contains", ""), ""},
		{"http.path_exposed", "pattern too long", matcher("m", "contains", strings.Repeat("a", 257)), ""},
		{"http.path_exposed", "invalid regex", matcher("m", "regex", "("), ""},
		{"http.path_exposed", "not RE2", matcher("m", "regex", `(?=a)`), ""},
		{"http.path_exposed", "regex that matches everything", matcher("m", "regex", ".*"), ""},
		{"http.path_exposed", "regex that is too complex", matcher("m", "regex", strings.Repeat("[^x]{900}", 20)), ""},
		{"http.path_exposed", "unknown matcher member", httpParams(443, map[string]any{"matcher": map[string]any{"id": "m", "kind": "contains", "pattern": "p", "x": 1}}), ""},
		{"http.path_exposed", "unknown member", httpParams(443, map[string]any{"headers": map[string]string{"Authorization": "x"}}), ""},
		{"http.path_exposed", "control port", httpParams(443, map[string]any{"controlPorts": []int{70000}}), ""},
	} {
		t.Run(tt.id+"/"+tt.name, func(t *testing.T) {
			recipe := lookup(t, tt.id)
			got, err := recipe.CanonicalParams([]byte(tt.params))
			if tt.canonical == "" {
				var paramErr *recipes.ParamError
				if !errors.As(err, &paramErr) {
					t.Fatalf("accepted as %s, err = %v", got, err)
				}
				name := target
				if tt.id == "ownership.dns_txt" {
					name = domain
				}
				if _, err := recipe.Run(t.Context(), nil, name, []byte(tt.params)); !errors.As(err, &paramErr) {
					t.Errorf("Run: %v", err)
				}
				return
			}
			if err != nil || (tt.canonical != "ok" && string(got) != tt.canonical) {
				t.Fatalf("got  %s, %v\nwant %s", got, err, tt.canonical)
			}
			if again, err := recipe.CanonicalParams(got); err != nil || string(again) != string(got) {
				t.Errorf("the canonical form changes: %s, %v", again, err)
			}
		})
	}
}

func TestTargetIsValidated(t *testing.T) {
	expected := "quittance-challenge=" + strings.Repeat("A", 43)
	for id, params := range map[string]string{
		"tcp.port_open": tcpParams(80), "http.path_exposed": httpParams(80, nil),
		"ownership.dns_txt": `{"domain":"example.com","expected":"` + expected + `"}`,
	} {
		for _, bad := range []string{"", "8.8.8.8", "::1", "127.1", "Example.com", "example.com.", "example.com:80", "a/b", "*.example.com", "other.example/"} {
			var paramErr *recipes.ParamError
			// The nil environment shows that nothing is attempted.
			if _, err := lookup(t, id).Run(t.Context(), nil, bad, []byte(params)); !errors.As(err, &paramErr) {
				t.Errorf("%s: %q: %v", id, bad, err)
			}
		}
	}
	var paramErr *recipes.ParamError
	_, err := lookup(t, "ownership.dns_txt").Run(t.Context(), nil, "example.org", []byte(`{"domain":"example.com","expected":"`+expected+`"}`))
	if !errors.As(err, &paramErr) {
		t.Errorf("another domain than the parameters': %v", err)
	}
}
