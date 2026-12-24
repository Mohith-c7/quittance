package devlab

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func start(t *testing.T, domain string) (*Lab, string) {
	t.Helper()
	zone := filepath.Join(t.TempDir(), "dev", "lab.zone")
	lab, err := Start(domain, zone, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lab.Stop(); err != nil {
			t.Error(err)
		}
	})
	return lab, zone
}

func ask(t *testing.T, lab *Lab, network, name string, qtype uint16) *dns.Msg {
	t.Helper()
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), qtype)
	resp, _, err := (&dns.Client{Net: network, Timeout: 10 * time.Second}).Exchange(m, lab.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestTheZoneFileIsTheZone(t *testing.T) {
	lab, zone := start(t, "Lab.Test")
	if !lab.Addr().Addr().IsLoopback() {
		t.Fatalf("it listens on %s", lab.Addr())
	}
	content, err := os.ReadFile(zone)
	if err != nil {
		t.Fatal(err)
	}
	write := func(more string) {
		t.Helper()
		if err := os.WriteFile(zone, append(content, more...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := func(name string, qtype uint16, rcode int, answer string) {
		t.Helper()
		for _, network := range []string{"udp", "tcp"} {
			resp := ask(t, lab, network, name, qtype)
			var got []string
			for _, rr := range resp.Answer {
				got = append(got, strings.ReplaceAll(rr.String(), "\t", " "))
			}
			if resp.Rcode != rcode || strings.Join(got, ", ") != answer {
				t.Errorf("%s %s over %s = %s %q, want %s %q", name, dns.TypeToString[qtype], network, dns.RcodeToString[resp.Rcode], got, dns.RcodeToString[rcode], answer)
			}
		}
	}
	const challenge = "_quittance-challenge.lab.test"
	want("db.lab.test", dns.TypeA, dns.RcodeSuccess, "db.lab.test. 1 IN A 127.0.0.1")
	want("DB.lab.test", dns.TypeAAAA, dns.RcodeSuccess, "")
	want("lab.test", dns.TypeNS, dns.RcodeSuccess, "lab.test. 1 IN NS ns1.lab.test.")
	want(challenge, dns.TypeTXT, dns.RcodeSuccess, "") // Nothing answers for the developer.
	want("example.com", dns.TypeA, dns.RcodeRefused, "")
	want("notlab.test", dns.TypeA, dns.RcodeRefused, "")

	// It is read again for every question.
	write("_quittance-challenge TXT \"canary\"\n")
	want(challenge, dns.TypeTXT, dns.RcodeSuccess, challenge+`. 1 IN TXT "canary"`)
	write("")
	want(challenge, dns.TypeTXT, dns.RcodeSuccess, "")
	content = []byte("$TTL 1\n@ NS ns1\nns1 A 127.0.0.1\na.b A 127.0.0.2\n")
	write("")
	want("b.lab.test", dns.TypeA, dns.RcodeSuccess, "") // Exists, because a.b does.
	want("c.lab.test", dns.TypeA, dns.RcodeNameError, "")

	// A mistake in the file is not an answer that says that something is absent.
	for _, mistake := range []string{"x A nonsense\n", "www.example.com. A 127.0.0.1\n", "$INCLUDE /etc/passwd\n"} {
		write(mistake)
		want("ns1.lab.test", dns.TypeA, dns.RcodeServerFailure, "")
	}
}

func TestStartKeepsTheZoneAndRefusesABadOne(t *testing.T) {
	zone := filepath.Join(t.TempDir(), "lab.zone")
	const mine = "@ 1 NS ns1\nns1 1 A 127.0.0.1\n"
	if err := os.WriteFile(zone, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	lab, err := Start("lab.test", zone, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if err := lab.Stop(); err != nil {
		t.Error(err)
	}
	if got, err := os.ReadFile(zone); err != nil || string(got) != mine {
		t.Errorf("zone = %q, %v", got, err)
	}
	if _, err := Start("not a domain", zone, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("it starts for a name that is none")
	}
	if err := os.WriteFile(zone, []byte("nonsense"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Start("lab.test", zone, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("it starts with a zone that it cannot read")
	}
}

// The guard reaches programs on this machine, and says that it is not the strict one.
func TestGuardReachesThisMachineOnly(t *testing.T) {
	lab, _ := start(t, "lab.test")
	guard, err := lab.Guard()
	if err != nil {
		t.Fatal(err)
	}
	if !guard.Policy().Relaxed() {
		t.Error("the policy is not marked as relaxed")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conn, err := guard.DialTCP(ctx, netip.MustParseAddrPort(ln.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	// The address of the metadata service of a cloud stays out of reach.
	if conn, err := guard.DialTCP(ctx, netip.MustParseAddrPort("169.254.169.254:80")); err == nil {
		_ = conn.Close()
		t.Error("the metadata address was reached")
	}
}
