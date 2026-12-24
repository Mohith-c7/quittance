package recipes_test

import (
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

// aliasChain returns a chain of n aliases from the name asked for to an A record of addr.
func aliasChain(n int, addr string) fakenet.DNSReply {
	records := []string{"CNAME c1.example.net."}
	for i := 1; i < n; i++ {
		records = append(records, fmt.Sprintf("c%d.example.net. 60 IN CNAME c%d.example.net.", i, i+1))
	}
	return fakenet.Records(append(records, fmt.Sprintf("c%d.example.net. 60 IN A %s", n, addr))...)
}

// recipes.md 1.1: not_exposed (no_address) is a positive statement that the name has no address. A chain that
// the implementation stopped following, although the answer holds the address, does not support it.
func TestLongAliasChainIsNotReportedAsNoAddress(t *testing.T) {
	t.Parallel()
	for _, length := range []int{1, 16, 17} {
		t.Run(fmt.Sprint(length), func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			open := n.Accept(fakenet.Any(2))
			n.Resolver().Set(target, dns.TypeA, aliasChain(length, "127.0.0.2"))
			n.Resolver().Set(target, dns.TypeAAAA, fakenet.NoData())
			res := run(t, n.Env(fakenet.EnvOptions{}), "tcp.port_open", tcpParams(open.Port()))
			if res.Outcome == recipes.NotExposed {
				t.Errorf("an open port behind %d aliases is %s (%s)", length, res.Outcome, res.OutcomeReason)
			}
		})
	}
}

// recipes.md 4: the rules for a path "hold for the percent-decoded path too".
func TestEncodedQueryAndFragmentAreRejected(t *testing.T) {
	for _, path := range []string{"/x%3Fy=1", "/x%3fy=1", "/x%23y"} {
		got, err := lookup(t, "http.path_exposed").CanonicalParams([]byte(httpParams(443, map[string]any{"path": path})))
		if err == nil {
			t.Errorf("%s was accepted: %s", path, got)
		}
	}
}

// recipes.md 1.3: "A port, control port or status code that is listed twice is rejected."
func TestCheckedPortListedTwiceAsControlPortIsRejected(t *testing.T) {
	if got, err := lookup(t, "tcp.port_open").CanonicalParams([]byte(`{"port":22,"controlPorts":[22,22]}`)); err == nil {
		t.Errorf("accepted as %s", got)
	}
}

// An IPv4-mapped AAAA record is the same address as the A record. It must be probed and recorded once.
func TestMappedAddressIsProbedOnce(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	addr := n.Refuse(fakenet.On(2, servicePort))
	n.Resolver().SetHost(target, "127.0.0.2", "::ffff:127.0.0.2")
	res := run(t, n.Env(fakenet.EnvOptions{}), "tcp.port_open", tcpParams(servicePort))
	want(t, res, recipes.NotExposed, recipes.ReasonConnectionRefused)
	if n.Dialled(addr) != 1 || len(res.Facts.PerAddress) != 1 {
		t.Errorf("%d connections, facts %s", n.Dialled(addr), canonical(res.Facts))
	}
}

// recipes.md 4: a body in an encoding that is not decoded is protocol_error, never marker_absent.
func TestSeveralContentEncodings(t *testing.T) {
	t.Parallel()
	for name, header := range map[string][]string{
		"one line": {"identity, br"}, "two lines": {"identity", "br"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().SetHost(target, "127.0.0.2")
			srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: "\x0b\x02\x80", Header: http.Header{"Content-Encoding": header}})
			res := run(t, n.Env(fakenet.EnvOptions{}), "http.path_exposed", httpParams(srv.Addr().Port(), gitConfig))
			want(t, res, recipes.Inconclusive, recipes.ReasonProtocolError)
		})
	}
}

// abBody is 1 MiB that keeps many instructions of the patterns below active at every byte.
func abBody() string {
	r := rand.New(rand.NewPCG(1, 2))
	body := make([]byte, 1<<20)
	for i := range body {
		body[i] = "ab"[r.IntN(2)]
	}
	return string(body)
}

// expensivePatterns are accepted and need far longer for 1 MiB than the jobs below have. There may be costlier
// ones: the bound must come from the end of the job, not from the limit on patterns.
var expensivePatterns = []string{`[ab]{97}c`, `(?:\pL?){47}\d`}

func regexMatcher(pattern string) map[string]any {
	return map[string]any{"matcher": map[string]string{"id": "m", "kind": "regex", "pattern": pattern}}
}

// The whole job is bounded (recipes.md 1.2). Matching happens after the last read, so the bound must hold for
// an accepted pattern that is expensive and a body that the target chose to make it so.
func TestExpensiveRegexRespectsTheJobTimeout(t *testing.T) {
	body := abBody()
	for _, pattern := range expensivePatterns {
		t.Run(pattern, func(t *testing.T) {
			n := fakenet.New(t)
			n.Resolver().SetHost(target, "127.0.0.2")
			srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: body})
			timeouts := fakenet.DefaultTimeouts
			timeouts.Job = 500 * time.Millisecond
			start := time.Now()
			res := run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "http.path_exposed", httpParams(srv.Addr().Port(), regexMatcher(pattern)))
			elapsed := time.Since(start)
			t.Logf("one address, 1 MiB: %s, %s (%s)", elapsed, res.Outcome, res.OutcomeReason)
			if elapsed > timeouts.Job+2*time.Second {
				t.Errorf("a job limited to %s took %s", timeouts.Job, elapsed)
			}
			// The body was not searched to its end, so its lack of a match is no observation.
			want(t, res, recipes.Inconclusive, recipes.ReasonProtocolError)
		})
	}
}

// The limit of the job holds for as many addresses as are checked at most, although their matches wait for each
// other.
func TestExpensiveRegexOnSixteenAddressesRespectsTheJobTimeout(t *testing.T) {
	n := fakenet.New(t)
	body := abBody()
	var port uint16
	var names []string
	for host := byte(2); host < 18; host++ {
		srv := n.HTTP(fakenet.On(host, port), fakenet.HTTPReply{Body: body})
		port = srv.Addr().Port()
		names = append(names, srv.Addr().Addr().String())
	}
	n.Resolver().SetHost(target, names...)
	timeouts := fakenet.DefaultTimeouts
	timeouts.Job = time.Second
	start := time.Now()
	res := run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "http.path_exposed", httpParams(port, regexMatcher(expensivePatterns[1])))
	if elapsed := time.Since(start); elapsed > timeouts.Job+2*time.Second {
		t.Errorf("a job limited to %s took %s", timeouts.Job, elapsed)
	}
	want(t, res, recipes.Inconclusive, recipes.ReasonProtocolError)
	if len(res.Facts.PerAddress) != 16 {
		t.Errorf("facts: %s", canonical(res.Facts))
	}
}

// With the timeouts of the product at a twentieth, sixteen addresses that drop everything, their control ports and
// a control endpoint that does not answer fit into one job, so no result is cut off.
func TestSixteenSilentAddressesFitIntoOneJob(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	var names []string
	for host := byte(2); host < 18; host++ {
		for _, port := range []uint16{servicePort, 80, 443} {
			n.Drop(fakenet.On(host, port))
		}
		names = append(names, fakenet.Any(host).Addr().String())
	}
	n.Resolver().SetHost(target, names...)
	timeouts := recipes.Timeouts{Connect: 250 * time.Millisecond, TLSHandshake: 250 * time.Millisecond, ResponseHeader: 500 * time.Millisecond, Job: 2250 * time.Millisecond}
	env := n.Env(fakenet.EnvOptions{Timeouts: timeouts, ControlEndpoint: n.Drop(fakenet.On(30, 443)).String()})
	start := time.Now()
	res := run(t, env, "tcp.port_open", tcpParams(servicePort, 80, 443))
	if elapsed := time.Since(start); elapsed >= timeouts.Job {
		t.Errorf("took %s, all the time of the job", elapsed)
	}
	want(t, res, recipes.Inconclusive, recipes.ReasonHostUnreachable)
	for _, a := range res.Facts.PerAddress {
		if a.Reason != recipes.ReasonHostUnreachable {
			t.Errorf("%s: %s", a.Address, a.Reason)
		}
	}
	if len(res.Facts.PerAddress) != 16 || len(res.Facts.ControlPorts) != 32 {
		t.Errorf("facts: %s", canonical(res.Facts))
	}
}

// The end of the text that an interrupted match sees is not the end of the body.
func TestInterruptedRegexDoesNotMatchAtTheCut(t *testing.T) {
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: strings.Repeat("a", 1<<20-1) + "b"})
	timeouts := fakenet.DefaultTimeouts
	timeouts.Job = 300 * time.Millisecond
	params := httpParams(srv.Addr().Port(), map[string]any{
		"matcher": map[string]string{"id": "m", "kind": "regex", "pattern": "(?:a{90}|a)$"},
	})
	res := run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "http.path_exposed", params)
	if res.Outcome == recipes.Exposed {
		t.Errorf("%s (%s) for a body that does not match", res.Outcome, res.OutcomeReason)
	}
}

// With the timeouts of the product, eight addresses that all serve an expensive body for this pattern fit into one
// job. That is no general promise: with a costlier pattern or more addresses the job may end first.
func TestExpensiveRegexOnEightAddresses(t *testing.T) {
	if testing.Short() {
		t.Skip("uses several cores for some seconds")
	}
	n := fakenet.New(t)
	body := abBody()
	var port uint16
	var names []string
	for host := byte(2); host < 10; host++ {
		srv := n.HTTP(fakenet.On(host, port), fakenet.HTTPReply{Body: body})
		port = srv.Addr().Port()
		names = append(names, srv.Addr().Addr().String())
	}
	n.Resolver().SetHost(target, names...)
	timeouts := recipes.Timeouts{Connect: 5 * time.Second, TLSHandshake: 5 * time.Second, ResponseHeader: 10 * time.Second, Job: 45 * time.Second}
	params := httpParams(port, regexMatcher("[ab]{97}c"))
	start := time.Now()
	res := run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "http.path_exposed", params)
	t.Logf("eight addresses, 1 MiB each: %s", time.Since(start))
	want(t, res, recipes.NotExposed, recipes.ReasonMarkerAbsent)
}

// A server that sends one byte at a time must not hold a job longer than its limits.
func TestSlowLorisServers(t *testing.T) {
	t.Parallel()
	dribble := func(prefix, unit string) func(net.Conn) {
		return func(c net.Conn) {
			if _, err := c.Read(make([]byte, 4096)); err != nil {
				return
			}
			if _, err := io.WriteString(c, prefix); err != nil {
				return
			}
			for {
				if _, err := io.WriteString(c, unit); err != nil {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
		}
	}
	for name, serve := range map[string]func(net.Conn){
		"headers":           dribble("HTTP/1.1 200 OK\r\nX: ", "a"),
		"body":              dribble("HTTP/1.1 200 OK\r\n\r\n", "a"),
		"interim responses": dribble("", "HTTP/1.1 103 Early Hints\r\n\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().SetHost(target, "127.0.0.2")
			addr := n.TCP(fakenet.Any(2), serve)
			timeouts := fakenet.DefaultTimeouts
			timeouts.ResponseHeader, timeouts.Job = 400*time.Millisecond, 1500*time.Millisecond
			start := time.Now()
			res := run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "http.path_exposed", httpParams(addr.Port(), gitConfig))
			want(t, res, recipes.Inconclusive, recipes.ReasonProtocolError)
			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Errorf("took %s", elapsed)
			}
		})
	}
}

// One environment serves many jobs at once; their results must not mix.
func TestConcurrentRunsDoNotMix(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	open := n.Accept(fakenet.Any(2))
	n.Refuse(fakenet.On(3, open.Port()))
	n.Resolver().SetHost("open.example.com", "127.0.0.2")
	n.Resolver().SetHost("closed.example.com", "127.0.0.3")
	env, recipe := n.Env(fakenet.EnvOptions{}), lookup(t, "tcp.port_open")
	var wg sync.WaitGroup
	for i := range 40 {
		name, outcome := "open.example.com", recipes.Exposed
		if i%2 == 1 {
			name, outcome = "closed.example.com", recipes.NotExposed
		}
		wg.Go(func() {
			res, err := recipe.Run(t.Context(), env, name, []byte(tcpParams(open.Port())))
			if err != nil || res.Outcome != outcome {
				t.Errorf("%s: %+v, %v", name, res, err)
			}
		})
	}
	wg.Wait()
}

// Only the target is contacted: neither the host in a Location header nor a second address of the first answer.
func TestRecipeDoesNotFollowARebindingName(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: gitBody})
	n.Resolver().Set(target, dns.TypeA, fakenet.Records("A 127.0.0.2"), fakenet.Records("A 169.254.169.254"))
	n.Resolver().Set(target, dns.TypeAAAA, fakenet.NoData())
	env := n.Env(fakenet.EnvOptions{})
	params := httpParams(srv.Addr().Port(), gitConfig)
	want(t, run(t, env, "http.path_exposed", params), recipes.Exposed, recipes.ReasonContentMatched)
	want(t, run(t, env, "http.path_exposed", params), recipes.NotExposed, recipes.ReasonNonPublicAddress)
	if len(srv.Requests()) != 1 {
		t.Errorf("%d requests", len(srv.Requests()))
	}
}

// A DNS name server that spells its host as an internal address must not be queried.
func TestOwnershipNameServerSpelledAsAddress(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().Set(domain, dns.TypeNS, fakenet.Records("NS 169.254.169.254.", "NS 127.1.", "NS localhost."))
	res := run(t, n.Env(fakenet.EnvOptions{}), "ownership.dns_txt", challengeParams)
	want(t, res, recipes.Inconclusive, recipes.ReasonResolverFailure)
	if strings.Contains(canonical(res), "169.254") {
		t.Errorf("facts: %s", canonical(res.Facts))
	}
}
