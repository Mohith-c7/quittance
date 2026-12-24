package recipes_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

// Some resolvers and home routers switch IPv6 off by answering every AAAA query with an empty NOERROR, whether or
// not the name exists. The A queries say plainly that the end of the alias does not exist, so the recipe must not
// record that the alias leads to a name that exists. recipes.md, section 1.1, reads the same pair of answers as
// "NXDOMAIN decides".
func TestDanglingWithAResolverThatEmptiesAAAA(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"shop.us-east-1.elasticbeanstalk.com", "shop.azurewebsites.net", "www.gone.net"} {
		t.Run(end, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			s := n.Resolver()
			zones(s, "net")
			s.Set(target, dns.TypeA, fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords(end)})
			s.Set(target, dns.TypeAAAA, fakenet.NoData())
			s.Set(end, dns.TypeA, fakenet.NXDomain())
			s.Set(end, dns.TypeAAAA, fakenet.NoData())
			if res := dangling(t, n); res.Outcome == recipes.NotExposed {
				t.Errorf("a dangling alias was recorded as %s (%s): %s", res.Outcome, res.OutcomeReason, canonical(res.Facts))
			}
		})
	}
}

// DNS providers offer weighted aliases, where each query may get another one. If one of the two answers shows an
// alias that leads nowhere, the exposure was seen, whichever query type happened to show it.
func TestDanglingAliasSeenInOnlyOneOfTwoDifferentAnswers(t *testing.T) {
	t.Parallel()
	live := fakenet.Records("CNAME live.example.net.", "live.example.net. 60 IN A 127.0.0.2")
	liveV6 := fakenet.Records("CNAME live.example.net.", "live.example.net. 60 IN AAAA 2606:4700::1")
	broken := fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords("shop.azurewebsites.net")}
	for name, answers := range map[string][2]fakenet.DNSReply{
		"the A answer is broken": {broken, liveV6}, "the AAAA answer is broken": {live, broken},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().Set(target, dns.TypeA, answers[0])
			n.Resolver().Set(target, dns.TypeAAAA, answers[1])
			if res := dangling(t, n); res.Outcome == recipes.NotExposed {
				t.Errorf("an answer with a dangling alias was recorded as %s (%s): %s", res.Outcome, res.OutcomeReason, canonical(res.Facts))
			}
		})
	}
}

// Answers of a DNS server that are cut short, broken, or for another question.
func TestDanglingUnusualDNSAnswers(t *testing.T) {
	t.Parallel()
	const end = "gone.example.net"
	nx := fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords(end)}
	change := func(f func(*fakenet.DNSReply)) func(*fakenet.DNSServer) {
		r := nx
		f(&r)
		return func(s *fakenet.DNSServer) {
			s.Set(target, dns.TypeA, r)
			s.Set(target, dns.TypeAAAA, r)
		}
	}
	for _, tt := range []struct {
		name    string
		script  func(*fakenet.DNSServer)
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{"truncated, complete over TCP", change(func(r *fakenet.DNSReply) { r.Truncated = true }), recipes.Exposed, recipes.ReasonAliasTargetNotFound},
		{"malformed", change(func(r *fakenet.DNSReply) { r.Garbage = true }), recipes.Inconclusive, recipes.ReasonResolverFailure},
		{"another question", change(func(r *fakenet.DNSReply) { r.WrongQuestion = true }), recipes.Inconclusive, recipes.ReasonResolverFailure},
		{"upper case", func(s *fakenet.DNSServer) { setAlias(s, "Shop.US-East-1.ElasticBeanstalk.COM") },
			recipes.Exposed, recipes.ReasonServiceNameNotFound},
		{"first query lost", func(s *fakenet.DNSServer) {
			s.Set(target, dns.TypeA, fakenet.NoReply(), nx)
			s.Set(target, dns.TypeAAAA, fakenet.NoReply(), nx)
		}, recipes.Exposed, recipes.ReasonAliasTargetNotFound},
		{"NS query for the suffix unanswered", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			s.Set("net", dns.TypeNS, fakenet.NoReply())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure},
		{"NS query for the domain refused", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			s.Set("example.net", dns.TypeNS, fakenet.Refused())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure},
		{"internationalised domain", func(s *fakenet.DNSServer) {
			setAlias(s, "www.xn--e1afmkfd.xn--p1ai")
			zones(s, "xn--p1ai")
		}, recipes.Exposed, recipes.ReasonAliasDomainNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			zones(n.Resolver(), "net", "example.net")
			tt.script(n.Resolver())
			env := n.Env(fakenet.EnvOptions{Guard: n.GuardWith(n.Guard().Policy(), 700*time.Millisecond)})
			want(t, run(t, env, "dns.dangling_cname", `{}`), tt.outcome, tt.reason)
			onlyResolverContacted(t, n)
		})
	}
}

// Ways in which a service, or whoever answers in its place, may send the answer. A site that exists is inconclusive
// and no longer not_exposed, because it may be that of a stranger (see danglingOutcomes).
func TestDanglingUnusualServiceAnswers(t *testing.T) {
	t.Parallel()
	sign := fmt.Sprintf(s3XML, "NoSuchBucket")
	raw := func(response string) func(net.Conn) {
		return func(c net.Conn) {
			_, _ = c.Read(make([]byte, 4096))
			_, _ = io.WriteString(c, response)
		}
	}
	chunked := func(parts ...string) string {
		var b strings.Builder
		b.WriteString("HTTP/1.1 404 Not Found\r\nTransfer-Encoding: chunked\r\n\r\n")
		for _, p := range parts {
			fmt.Fprintf(&b, "%x\r\n%s\r\n", len(p), p)
		}
		return b.String()
	}
	for _, tt := range []struct {
		name    string
		serve   func(net.Conn)
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{"sign split over two chunks", raw(chunked(sign[:60], sign[60:]) + "0\r\n\r\n"), recipes.Exposed, recipes.ReasonServiceSaysUnclaimed},
		{"chunks without an end", raw(chunked(sign)), recipes.Inconclusive, recipes.ReasonServiceUnreachable},
		{"no length, ended by closing", raw("HTTP/1.0 404 Not Found\r\n\r\n" + sign), recipes.Exposed, recipes.ReasonServiceSaysUnclaimed},
		{"interim answer first", raw("HTTP/1.1 103 Early Hints\r\nLink: </x>\r\n\r\nHTTP/1.1 404 Not Found\r\nContent-Length: " +
			fmt.Sprint(len(sign)) + "\r\n\r\n" + sign), recipes.Exposed, recipes.ReasonServiceSaysUnclaimed},
		{"only interim answers", raw(strings.Repeat("HTTP/1.1 100 Continue\r\n\r\n", 50)), recipes.Inconclusive, recipes.ReasonServiceUnreachable},
		{"switching protocols", raw("HTTP/1.1 101 Switching Protocols\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n"),
			recipes.Inconclusive, recipes.ReasonServiceUnreachable},
		{"204", raw("HTTP/1.1 204 No Content\r\n\r\n"), recipes.Inconclusive, recipes.ReasonServiceNameInUse},
		{"304", raw("HTTP/1.1 304 Not Modified\r\n\r\n"), recipes.Inconclusive, recipes.ReasonServiceNameInUse},
		{"headers that never end", raw("HTTP/1.1 404 Not Found\r\n" + strings.Repeat("X-A: "+strings.Repeat("a", 1000)+"\r\n", 2000)),
			recipes.Inconclusive, recipes.ReasonServiceUnreachable},
		{"closed without an answer", raw(""), recipes.Inconclusive, recipes.ReasonServiceUnreachable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket)
			n.Forward(fakenet.On(2, 80), n.TCP(fakenet.Any(9), tt.serve))
			want(t, dangling(t, n), tt.outcome, tt.reason)
			if got := n.Dialled(fakenet.On(2, 80)); got != 1 {
				t.Errorf("%d connections", got)
			}
			onlyTargetContacted(t, n, fakenet.On(2, 80))
		})
	}
}

// A body that arrives a byte at a time is cut off with the job and decides nothing.
func TestDanglingSlowBodyEndsWithTheJob(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket)
	n.Forward(fakenet.On(2, 80), n.TCP(fakenet.Any(9), func(c net.Conn) {
		_, _ = c.Read(make([]byte, 4096))
		_, _ = io.WriteString(c, "HTTP/1.1 404 Not Found\r\n\r\n"+fmt.Sprintf(s3XML, "NoSuchBucket"))
		for {
			if _, err := io.WriteString(c, "a"); err != nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}))
	timeouts := fakenet.DefaultTimeouts
	timeouts.Job = time.Second
	start := time.Now()
	want(t, run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "dns.dangling_cname", `{}`), recipes.Inconclusive, recipes.ReasonVantageError)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %s", took)
	}
}

// The service is asked at the target's own addresses. If they change to nothing between the two look-ups, no
// request is sent and nothing is concluded.
func TestDanglingTargetVanishesBeforeTheRequest(t *testing.T) {
	t.Parallel()
	for name, later := range map[string]fakenet.DNSReply{"NXDOMAIN": fakenet.NXDomain(), "SERVFAIL": fakenet.ServFail(), "no address": fakenet.NoData()} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().Set(target, dns.TypeA, fakenet.Records("CNAME "+bucket+".", bucket+". 60 IN A 127.0.0.2"), later)
			n.Resolver().Set(target, dns.TypeAAAA, fakenet.Records("CNAME "+bucket+"."), later)
			want(t, dangling(t, n), recipes.Inconclusive, recipes.ReasonServiceUnreachable)
			onlyTargetContacted(t, n)
		})
	}
}

// One environment serves many jobs at once. No result may contain anything of another job. Those with a site are
// inconclusive and no longer not_exposed (see danglingOutcomes).
func TestDanglingJobsAtTheSameTime(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	s := n.Resolver()
	zones(s, "net")
	missing := n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 404, Body: fmt.Sprintf(s3XML, "NoSuchBucket")})
	present := n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 200})
	n.Forward(fakenet.On(2, 80), missing.Addr())
	n.Forward(fakenet.On(3, 80), present.Addr())
	kinds := []struct {
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{recipes.Exposed, recipes.ReasonServiceSaysUnclaimed}, {recipes.Inconclusive, recipes.ReasonServiceNameInUse},
		{recipes.Exposed, recipes.ReasonAliasDomainNotFound}, {recipes.NotExposed, recipes.ReasonNoAlias},
	}
	const jobs = 40
	name := func(i int) string { return fmt.Sprintf("job%d.example.com", i) }
	end := func(i int) string {
		if i%4 == 2 {
			return fmt.Sprintf("www.gone%d.net", i)
		}
		return fmt.Sprintf("b%d.s3.amazonaws.com", i)
	}
	for i := range jobs {
		a := fakenet.Records("CNAME "+end(i)+".", fmt.Sprintf("%s. 60 IN A 127.0.0.%d", end(i), 2+i%4))
		aaaa := fakenet.Records("CNAME " + end(i) + ".")
		switch i % 4 {
		case 2:
			a = fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords(end(i))}
			aaaa = a
		case 3:
			a, aaaa = fakenet.Records("A 127.0.0.4"), fakenet.NoData()
		}
		s.Set(name(i), dns.TypeA, a)
		s.Set(name(i), dns.TypeAAAA, aaaa)
	}
	env, recipe := n.Env(fakenet.EnvOptions{}), lookup(t, "dns.dangling_cname")
	var wg sync.WaitGroup
	for i := range jobs {
		wg.Go(func() {
			res, err := recipe.Run(t.Context(), env, name(i), []byte(`{}`))
			if err != nil {
				t.Error(err)
				return
			}
			want(t, res, kinds[i%4].outcome, kinds[i%4].reason)
			if i%4 != 3 && !slices.Equal(res.Facts.Aliases, []string{end(i)}) {
				t.Errorf("job %d: aliases %q", i, res.Facts.Aliases)
			}
		})
	}
	wg.Wait()
	if got := len(missing.Requests()) + len(present.Requests()); got != jobs/2 {
		t.Errorf("%d requests, want %d", got, jobs/2)
	}
}

// With more addresses than are recorded, the attempts stay bounded and the rest is counted.
func TestDanglingManyAddresses(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	var names []string
	var tried []netip.AddrPort
	for i := range 20 {
		addr := n.Refuse(fakenet.On(byte(10+i), 80))
		names = append(names, addr.Addr().String())
		if i < 4 {
			tried = append(tried, addr)
		}
	}
	setLiveAlias(n.Resolver(), names, bucket)
	res := dangling(t, n)
	want(t, res, recipes.Inconclusive, recipes.ReasonServiceUnreachable)
	if f := res.Facts; len(f.Addresses) != 16 || f.UncheckedAddresses != 4 || len(f.PerAddress) != 4 {
		t.Errorf("facts: %s", canonical(f))
	}
	onlyTargetContacted(t, n, tried...)
}

// The target chooses its alias names. Whatever bytes they hold, the result can be written as JSON and stays small.
func TestDanglingHostileAliasNames(t *testing.T) {
	t.Parallel()
	label := strings.Repeat(`\255`, 60)
	long := label + "." + label + "." + label + ".example.net"
	for _, end := range []string{long, `\"\\\<script\>.example.net`, `\000.example.net`, `x\..example.net`, `\*.example.net`} {
		n := fakenet.New(t)
		zones(n.Resolver(), "net", "example.net")
		setAlias(n.Resolver(), end)
		res := dangling(t, n)
		want(t, res, recipes.Exposed, recipes.ReasonAliasTargetNotFound)
		if text := canonical(res); len(text) > 4096 || res.Facts.MissingDomain != "" {
			t.Errorf("%d bytes: %.200s", len(text), text)
		}
		onlyResolverContacted(t, n)
	}
}

// No header that the service sets, other than the three on the list, reaches the result. The outcome is inconclusive
// and no longer not_exposed (see danglingOutcomes).
func TestDanglingRecordsNoOtherHeader(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	srv := n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 302, Header: http.Header{
		"Location": {"http://user:canary@login.example.net/canary?token=canary#canary"}, "Www-Authenticate": {"canary"},
		"X-Amz-Error-Message": {"canary"}, "Server": {strings.Repeat("s", 500)},
	}, Body: "canary"})
	setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket)
	n.Forward(fakenet.On(2, 80), srv.Addr())
	res := dangling(t, n)
	want(t, res, recipes.Inconclusive, recipes.ReasonServiceNameInUse)
	if h := httpFacts(t, res); strings.Contains(canonical(res), "canary") || h.LocationHost != "login.example.net" || len(h.Server) != 200 {
		t.Errorf("facts: %s", canonical(h))
	}
}
