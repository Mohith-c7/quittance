package recipes_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

const bucket = "www.example.com.s3-website-us-east-1.amazonaws.com"

// chainRecords returns the records of a chain of aliases from the name asked for.
func chainRecords(names ...string) []string {
	records := []string{"CNAME " + dns.Fqdn(names[0])}
	for i := 1; i < len(names); i++ {
		records = append(records, dns.Fqdn(names[i-1])+" 60 IN CNAME "+dns.Fqdn(names[i]))
	}
	return records
}

// setAlias makes the target an alias whose end does not exist.
func setAlias(s *fakenet.DNSServer, names ...string) {
	reply := fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords(names...)}
	s.Set(target, dns.TypeA, reply)
	s.Set(target, dns.TypeAAAA, reply)
}

// setLiveAlias makes the target an alias whose end has the addresses.
func setLiveAlias(s *fakenet.DNSServer, addrs []string, names ...string) {
	a, aaaa := chainRecords(names...), chainRecords(names...)
	for _, addr := range addrs {
		record := dns.Fqdn(names[len(names)-1]) + " 60 IN "
		if netip.MustParseAddr(addr).Is4() {
			a = append(a, record+"A "+addr)
		} else {
			aaaa = append(aaaa, record+"AAAA "+addr)
		}
	}
	s.Set(target, dns.TypeA, fakenet.Records(a...))
	s.Set(target, dns.TypeAAAA, fakenet.Records(aaaa...))
}

// zones makes names exist that have name servers.
func zones(s *fakenet.DNSServer, names ...string) {
	for _, name := range names {
		s.Set(name, dns.TypeNS, fakenet.Records("NS ns1."+dns.Fqdn(name)))
	}
}

// danglingOutcomes has the one outcome of every reason that this recipe gives. alias_target_exists and
// service_name_in_use were not_exposed until the CTO decided point 6 of ADR 0009: a stranger who took the missing name
// produces the same observation as an owner who repaired it, and a completed takeover must never be recorded as a
// verified fix. The tests below that expected not_exposed with these two reasons expect inconclusive since then.
var danglingOutcomes = map[recipes.Reason]recipes.Outcome{
	recipes.ReasonNameNotFound:         recipes.NotExposed,
	recipes.ReasonNoAlias:              recipes.NotExposed,
	recipes.ReasonAliasWithinDomain:    recipes.NotExposed,
	recipes.ReasonAliasTargetExists:    recipes.Inconclusive,
	recipes.ReasonServiceNameInUse:     recipes.Inconclusive,
	recipes.ReasonServiceAnswerUnclear: recipes.Inconclusive,
	recipes.ReasonServiceUnreachable:   recipes.Inconclusive,
	recipes.ReasonRateLimited:          recipes.Inconclusive,
	recipes.ReasonServerError:          recipes.Inconclusive,
	recipes.ReasonResolverFailure:      recipes.Inconclusive,
	recipes.ReasonVantageError:         recipes.Inconclusive,
	recipes.ReasonAliasDomainNotFound:  recipes.Exposed,
	recipes.ReasonAliasTargetNotFound:  recipes.Exposed,
	recipes.ReasonServiceNameNotFound:  recipes.Exposed,
	recipes.ReasonServiceSaysUnclaimed: recipes.Exposed,
}

func dangling(t *testing.T, n *fakenet.Network) recipes.Result {
	t.Helper()
	res := run(t, n.Env(fakenet.EnvOptions{}), "dns.dangling_cname", `{}`)
	if outcome, ok := danglingOutcomes[res.OutcomeReason]; !ok || res.Outcome != outcome {
		t.Errorf("%s with outcome %s, want %q", res.OutcomeReason, res.Outcome, outcome)
	}
	return res
}

// askedRow stands for the row of section 6.6 that refers to the table of section 6.5.
const askedRow recipes.Reason = "as in §6.5"

// danglingTables has the reason of every row of the tables in recipes.md that give outcomes of this recipe. A reason
// can have several rows, and each is compared: the rows are where a reader looks up what a situation leads to.
var danglingTables = []struct {
	heading string
	reasons []recipes.Reason
}{
	{"### 6.3 Which kind of missing name", []recipes.Reason{
		recipes.ReasonServiceNameNotFound, recipes.ReasonAliasWithinDomain, recipes.ReasonAliasTargetExists,
		recipes.ReasonResolverFailure, recipes.ReasonAliasDomainNotFound, recipes.ReasonAliasTargetNotFound,
	}},
	{"### 6.5 The HTTP request", []recipes.Reason{
		recipes.ReasonServiceSaysUnclaimed, recipes.ReasonServiceNameInUse, recipes.ReasonServiceAnswerUnclear,
		recipes.ReasonRateLimited, recipes.ReasonServerError, recipes.ReasonResolverFailure, recipes.ReasonServiceUnreachable,
	}},
	{"### 6.6 Outcome table", []recipes.Reason{
		recipes.ReasonResolverFailure, recipes.ReasonNameNotFound, recipes.ReasonNoAlias, recipes.ReasonServiceNameNotFound,
		recipes.ReasonAliasWithinDomain, recipes.ReasonAliasTargetExists, recipes.ReasonAliasDomainNotFound,
		recipes.ReasonAliasTargetNotFound, askedRow, recipes.ReasonAliasTargetExists, recipes.ReasonVantageError,
	}},
	{plainWords, []recipes.Reason{
		recipes.ReasonNoAlias, recipes.ReasonAliasTargetExists, recipes.ReasonAliasWithinDomain, recipes.ReasonServiceNameInUse,
		recipes.ReasonAliasDomainNotFound, recipes.ReasonServiceNameNotFound, recipes.ReasonServiceSaysUnclaimed,
		recipes.ReasonAliasTargetNotFound, recipes.ReasonServiceAnswerUnclear, recipes.ReasonServiceUnreachable,
	}},
}

const plainWords = "## 7. Reasons of sections 5 and 6 in plain words"

// danglingContradictions compares the tables of recipes.md with danglingTables and danglingOutcomes.
func danglingContradictions(doc string) (found []string) {
	for _, table := range danglingTables {
		_, section, _ := strings.Cut(doc, "\n"+table.heading+"\n")
		section, _, _ = strings.Cut(section, "\n#")
		var rows [][]string
		for line := range strings.Lines(section) {
			if strings.HasPrefix(line, "|") {
				cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
				for i := range cells {
					cells[i] = strings.TrimSpace(cells[i])
				}
				rows = append(rows, cells)
			}
		}
		if len(rows) < 2 {
			found = append(found, table.heading+": no table")
			continue
		}
		outcomeAt := slices.Index(rows[0], "Outcome")
		reasonAt := slices.IndexFunc(rows[0], func(cell string) bool { return cell == "Reason" || cell == "Reason code" })
		if outcomeAt < 0 || reasonAt < 0 {
			found = append(found, table.heading+": no columns for the outcome and the reason")
			continue
		}
		var got, want []string
		for _, cells := range rows[2:] { // After the header and the line below it.
			if len(cells) != len(rows[0]) {
				found = append(found, fmt.Sprintf("%s: %d cells in the row %q", table.heading, len(cells), cells))
				continue
			}
			reason := strings.Trim(cells[reasonAt], "`")
			if _, ours := danglingOutcomes[recipes.Reason(reason)]; !ours && table.heading == plainWords {
				continue // A reason of tls.certificate.
			}
			got = append(got, reason+": "+cells[outcomeAt])
		}
		for _, reason := range table.reasons {
			outcome := "`" + string(danglingOutcomes[reason]) + "`"
			if reason == askedRow {
				outcome = "as in §6.5, never `not_exposed`"
			}
			want = append(want, string(reason)+": "+outcome)
		}
		if !slices.Equal(got, want) {
			found = append(found, fmt.Sprintf("%s has the rows\n%s\nwant\n%s", table.heading, strings.Join(got, "\n"), strings.Join(want, "\n")))
		}
	}
	return found
}

func specification(t *testing.T) string {
	t.Helper()
	doc, err := os.ReadFile("../../docs/architecture/recipes.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(doc)
}

// The outcome tables and the plain words in recipes.md say the same as the code, in every row.
func TestDanglingReasonsInTheSpecification(t *testing.T) {
	for _, problem := range danglingContradictions(specification(t)) {
		t.Error(problem)
	}
}

// The comparison sees a contradiction in any row, also if another row or table has the same reason and is right.
func TestDanglingContradictionsAreFound(t *testing.T) {
	doc := specification(t)
	for _, tt := range []struct{ name, row, old, new string }{
		{"6.3, one row", `(?m)^\| .E. is in .* through other names \|.*$`, "`inconclusive`", "`not_exposed`"},
		{"6.5, the service has a site", "(?m)^\\| .* \\| `service_name_in_use` \\|$", "`inconclusive`", "`not_exposed`"},
		{"6.6, the first of two rows with one reason", `(?m)^\| .E. does not exist, .* through other names \|.*$`, "`inconclusive`", "`not_exposed`"},
		{"6.6, the second of them", `(?m)^\| .E. exists, any other \|.*$`, "`inconclusive`", "`not_exposed`"},
		{"6.6, the row that refers to 6.5", `(?m)^\| .E. exists, the alias leads to .*$`, ", never `not_exposed`", ""},
		{"6.6, another reason with its own outcome", `(?m)^\| .E. does not exist, .* through other names \|.*$`,
			"`inconclusive` | `alias_target_exists`", "`not_exposed` | `alias_within_domain`"},
		{"7, plain words", "(?m)^\\| `service_name_in_use` \\|.*$", "`inconclusive`", "`not_exposed`"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rows := regexp.MustCompile(tt.row).FindAllString(doc, -1)
			if len(rows) != 1 || !strings.Contains(rows[0], tt.old) {
				t.Fatalf("%d rows match, want one with %s: %q", len(rows), tt.old, rows)
			}
			changed := strings.Replace(rows[0], tt.old, tt.new, 1)
			if found := danglingContradictions(strings.Replace(doc, rows[0], changed, 1)); len(found) != 1 {
				t.Errorf("%d contradictions found, want 1: %q", len(found), found)
			}
			if found := danglingContradictions(strings.Replace(doc, rows[0]+"\n", "", 1)); len(found) != 1 {
				t.Errorf("%d contradictions found without the row, want 1: %q", len(found), found)
			}
		})
	}
}

// asked returns the questions that the resolver got, sorted, each once.
func asked(s *fakenet.DNSServer) []string {
	var out []string
	for _, q := range s.Queries() {
		out = append(out, dns.TypeToString[q.Type]+" "+q.Name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func addressQueries(names ...string) []string {
	var out []string
	for _, name := range names {
		out = append(out, "A "+name, "AAAA "+name)
	}
	slices.Sort(out)
	return out
}

func onlyResolverContacted(t *testing.T, n *fakenet.Network) {
	t.Helper()
	if got := n.Contacted(); !slices.Equal(got, []netip.AddrPort{n.Resolver().Addr()}) {
		t.Errorf("contacted %v, not only the resolver", got)
	}
}

// Sections 6.2 and 6.6: what the DNS alone decides about the target. A name that exists is inconclusive and no longer
// not_exposed, because nobody can see who created it (see danglingOutcomes).
func TestDanglingLookups(t *testing.T) {
	t.Parallel()
	nx := func(names ...string) fakenet.DNSReply {
		return fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords(names...)}
	}
	long := func(n int) (names []string) {
		for i := range n {
			names = append(names, fmt.Sprintf("c%d.example.net", i+1))
		}
		return names
	}
	both := func(s *fakenet.DNSServer, name string, a, aaaa fakenet.DNSReply) {
		s.Set(name, dns.TypeA, a)
		s.Set(name, dns.TypeAAAA, aaaa)
	}
	const end = "gone.example.net"
	for _, tt := range []struct {
		name    string
		script  func(*fakenet.DNSServer)
		outcome recipes.Outcome
		reason  recipes.Reason
		aliases []string
		missing string
	}{
		{"no such name", func(*fakenet.DNSServer) {}, recipes.NotExposed, recipes.ReasonNameNotFound, nil, ""},
		{"addresses, no alias", func(s *fakenet.DNSServer) { s.SetHost(target, "127.0.0.2") }, recipes.NotExposed, recipes.ReasonNoAlias, nil, ""},
		{"exists without addresses", func(s *fakenet.DNSServer) { s.Set(target, dns.TypeTXT, fakenet.Records(`TXT "x"`)) },
			recipes.NotExposed, recipes.ReasonNoAlias, nil, ""},
		{"one type fails, the other shows that the name exists", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.ServFail(), fakenet.NoData())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},
		{"one type fails, the other has an address and no alias", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.Records("A 127.0.0.2"), fakenet.ServFail())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},
		{"one type says NXDOMAIN, the other that the name exists", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.NXDomain(), fakenet.NoData())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},
		{"one type says NXDOMAIN, the other has an address", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.Records("A 127.0.0.2"), fakenet.NXDomain())
		}, recipes.NotExposed, recipes.ReasonNoAlias, nil, ""},
		{"NXDOMAIN for one type, the other fails", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.NXDomain(), fakenet.ServFail())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},
		{"SERVFAIL", func(s *fakenet.DNSServer) { s.SetAll(fakenet.ServFail()) }, recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},
		{"REFUSED", func(s *fakenet.DNSServer) { s.SetAll(fakenet.Refused()) }, recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},
		{"no answer", func(s *fakenet.DNSServer) { s.SetAll(fakenet.NoReply()) }, recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},
		{"referral", func(s *fakenet.DNSServer) { s.SetAll(fakenet.DNSReply{Lame: true}) }, recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},

		{"alias with an address", func(s *fakenet.DNSServer) { setLiveAlias(s, []string{"127.0.0.2"}, "live.example.net") },
			recipes.Inconclusive, recipes.ReasonAliasTargetExists, []string{"live.example.net"}, ""},
		{"alias with a private address", func(s *fakenet.DNSServer) { setLiveAlias(s, []string{"10.0.0.1"}, "live.example.net") },
			recipes.Inconclusive, recipes.ReasonAliasTargetExists, []string{"live.example.net"}, ""},
		{"alias with an IPv6 address only", func(s *fakenet.DNSServer) { setLiveAlias(s, []string{"2606:4700::1"}, "live.example.net") },
			recipes.Inconclusive, recipes.ReasonAliasTargetExists, []string{"live.example.net"}, ""},
		{"alias to a name without addresses", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.Records(chainRecords("mail.example.net")...), fakenet.Records(chainRecords("mail.example.net")...))
			s.Set("mail.example.net", dns.TypeMX, fakenet.Records("MX 10 mx.example.net."))
		}, recipes.Inconclusive, recipes.ReasonAliasTargetExists, []string{"mail.example.net"}, ""},
		{"alias to the root", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.Records("CNAME ."), fakenet.Records("CNAME ."))
			zones(s, ".")
		}, recipes.Inconclusive, recipes.ReasonAliasTargetExists, []string{"."}, ""},
		{"several aliases, the end is missing", func(s *fakenet.DNSServer) { setAlias(s, "a.example.net", "b.example.org", end) },
			recipes.Exposed, recipes.ReasonAliasTargetNotFound, []string{"a.example.net", "b.example.org", end}, end},
		{"16 aliases", func(s *fakenet.DNSServer) { setLiveAlias(s, []string{"127.0.0.2"}, long(16)...) },
			recipes.Inconclusive, recipes.ReasonAliasTargetExists, long(16), ""},
		{"17 aliases", func(s *fakenet.DNSServer) { setLiveAlias(s, []string{"127.0.0.2"}, long(17)...) },
			recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},
		{"loop", func(s *fakenet.DNSServer) { setAlias(s, "a.example.net", "b.example.net", "a.example.net") },
			recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},
		{"alias to itself", func(s *fakenet.DNSServer) { setAlias(s, target) }, recipes.Inconclusive, recipes.ReasonResolverFailure, nil, ""},

		{"the first answer says NXDOMAIN, but the end exists", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			s.Set(end, dns.TypeTXT, fakenet.Records(`TXT "x"`))
		}, recipes.Inconclusive, recipes.ReasonAliasTargetExists, []string{end}, ""},
		{"the first answer says NOERROR, but the end is missing", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.Records(chainRecords(end)...), fakenet.Records(chainRecords(end)...))
		}, recipes.Exposed, recipes.ReasonAliasTargetNotFound, []string{end}, end},
		{"the end cannot be looked up", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			both(s, end, fakenet.ServFail(), fakenet.ServFail())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, []string{end}, ""},
		{"the end can be looked up by one type, which says NXDOMAIN", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			both(s, end, fakenet.NXDomain(), fakenet.ServFail())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, []string{end}, ""},
		{"the types disagree about the end", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			both(s, end, fakenet.NXDomain(), fakenet.NoData())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, []string{end}, ""},
		{"the types disagree about the end, the other way round", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			both(s, end, fakenet.NoData(), fakenet.NXDomain())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, []string{end}, ""},
		{"one type fails for the end, the other has no records", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			both(s, end, fakenet.ServFail(), fakenet.NoData())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, []string{end}, ""},
		{"one type says NXDOMAIN for the end, the other has an address", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			both(s, end, fakenet.Records("A 127.0.0.2"), fakenet.NXDomain())
		}, recipes.Inconclusive, recipes.ReasonAliasTargetExists, []string{end}, ""},
		// The reason was resolver_failure while a working alias was not_exposed. It is inconclusive by itself now, and
		// its own reason tells the reader what to do.
		{"A shows a working alias, AAAA fails", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.Records("CNAME live.example.net.", "live.example.net. 60 IN A 127.0.0.2"), fakenet.ServFail())
		}, recipes.Inconclusive, recipes.ReasonAliasTargetExists, []string{"live.example.net"}, ""},
		{"A fails, AAAA shows an alias within the own domain", func(s *fakenet.DNSServer) {
			both(s, target, fakenet.ServFail(), nx("old.example.com"))
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, []string{"old.example.com"}, "old.example.com"},
		{"the end has become an alias", func(s *fakenet.DNSServer) {
			setAlias(s, end)
			both(s, end, nx("new.example.net"), nx("new.example.net"))
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, []string{end}, ""},

		{"A fails, AAAA shows the alias", func(s *fakenet.DNSServer) { both(s, target, fakenet.ServFail(), nx(end)) },
			recipes.Exposed, recipes.ReasonAliasTargetNotFound, []string{end}, end},
		{"A shows no alias, AAAA shows a broken one", func(s *fakenet.DNSServer) { both(s, target, fakenet.NXDomain(), nx(end)) },
			recipes.Exposed, recipes.ReasonAliasTargetNotFound, []string{end}, end},
		{"A shows the alias, AAAA nothing", func(s *fakenet.DNSServer) { both(s, target, nx(end), fakenet.NoData()) },
			recipes.Exposed, recipes.ReasonAliasTargetNotFound, []string{end}, end},
		// The address belongs to another name, so it does not show that the first end exists.
		{"A and AAAA show different aliases", func(s *fakenet.DNSServer) {
			both(s, target, nx(end), fakenet.Records("CNAME live.example.net.", "live.example.net. 60 IN AAAA 2606:4700::1"))
		}, recipes.Exposed, recipes.ReasonAliasTargetNotFound, []string{end}, end},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			zones(n.Resolver(), "net", "example.net")
			tt.script(n.Resolver())
			res := dangling(t, n)
			want(t, res, tt.outcome, tt.reason)
			f := res.Facts
			if !slices.Equal(f.Aliases, tt.aliases) || f.MissingName != tt.missing || f.MissingDomain != "" || f.Service != "" || f.Addresses != nil {
				t.Errorf("facts: %s", canonical(f))
			}
			if answered := !slices.Contains([]string{"SERVFAIL", "REFUSED", "no answer", "referral", "17 aliases", "loop", "alias to itself"}, tt.name); res.Control.Resolved != answered ||
				(res.Control.Resolver == n.Resolver().Addr().String()) != answered {
				t.Errorf("control: %+v", res.Control)
			}
			onlyResolverContacted(t, n)
		})
	}
}

// Section 6.3, and the names that are asked about: no more than are needed.
func TestDanglingKindOfMissingName(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		end     string
		script  func(*fakenet.DNSServer)
		outcome recipes.Outcome
		reason  recipes.Reason
		service string
		domain  string   // facts.missingDomain
		ns      []string // names of the NS queries
	}{
		{"service", "shop.us-east-1.elasticbeanstalk.com", nil, recipes.Exposed, recipes.ReasonServiceNameNotFound, "aws-elastic-beanstalk", "", nil},
		{"own domain", "old.example.com", nil, recipes.NotExposed, recipes.ReasonAliasWithinDomain, "", "", nil},
		{"own domain, deeper", "a.b.example.com", nil, recipes.NotExposed, recipes.ReasonAliasWithinDomain, "", "", nil},
		{"own domain itself", "example.com", nil, recipes.NotExposed, recipes.ReasonAliasWithinDomain, "", "", nil},
		{"own domain, escaped label", `a\ b.example.com`, nil, recipes.NotExposed, recipes.ReasonAliasWithinDomain, "", "", nil},
		{"domain that only ends like the own one", "www.notexample.com", func(s *fakenet.DNSServer) { zones(s, "com") },
			recipes.Exposed, recipes.ReasonAliasDomainNotFound, "", "notexample.com", []string{"com", "notexample.com"}},
		// One label "a.example" below com, which nobody can register.
		{"escaped dot", `a\.example.com`, nil, recipes.Exposed, recipes.ReasonAliasTargetNotFound, "", "", nil},

		{"unregistered domain", "www.gone.net", func(s *fakenet.DNSServer) { zones(s, "net") },
			recipes.Exposed, recipes.ReasonAliasDomainNotFound, "", "gone.net", []string{"gone.net", "net"}},
		{"unregistered domain itself", "gone.net", func(s *fakenet.DNSServer) { zones(s, "net") },
			recipes.Exposed, recipes.ReasonAliasDomainNotFound, "", "gone.net", []string{"gone.net", "net"}},
		{"unregistered domain, suffix of two labels", "www.gone.co.uk", func(s *fakenet.DNSServer) { zones(s, "co.uk") },
			recipes.Exposed, recipes.ReasonAliasDomainNotFound, "", "gone.co.uk", []string{"co.uk", "gone.co.uk"}},
		// The NXDOMAIN is about parked.example.org. The domain itself has a record, so it is not free.
		{"registered domain with an alias that leads nowhere", "www.kept.net", func(s *fakenet.DNSServer) {
			zones(s, "net")
			s.Set("kept.net", dns.TypeNS, fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords("parked.example.org")})
		}, recipes.Exposed, recipes.ReasonAliasTargetNotFound, "", "", []string{"kept.net", "net"}},
		{"suffix without name servers of its own", "www.gone.co.uk", func(s *fakenet.DNSServer) { s.Set("co.uk", dns.TypeNS, fakenet.NoData()) },
			recipes.Exposed, recipes.ReasonAliasDomainNotFound, "", "gone.co.uk", []string{"co.uk", "gone.co.uk"}},
		{"registered domain", "www.kept.net", func(s *fakenet.DNSServer) { zones(s, "net", "kept.net") },
			recipes.Exposed, recipes.ReasonAliasTargetNotFound, "", "", []string{"kept.net", "net"}},
		{"private suffix", "gone.github.io", func(s *fakenet.DNSServer) { zones(s, "io", "github.io") },
			recipes.Exposed, recipes.ReasonAliasTargetNotFound, "", "", []string{"github.io", "io"}},
		{"several private suffixes", "b.s3.dualstack.us-east-1.amazonaws.com", func(s *fakenet.DNSServer) {
			zones(s, "com", "amazonaws.com", "us-east-1.amazonaws.com")
		}, recipes.Exposed, recipes.ReasonAliasTargetNotFound, "aws-s3", "", []string{"amazonaws.com", "com"}},
		{"top-level domain that is not on the list", "db.corp.internal", nil, recipes.Exposed, recipes.ReasonAliasTargetNotFound, "", "", nil},
		{"top-level domain that is not in the root zone", "www.gone.onion", nil,
			recipes.Exposed, recipes.ReasonAliasTargetNotFound, "", "", []string{"gone.onion", "onion"}},
		{"the end is a suffix", "co.uk", nil, recipes.Exposed, recipes.ReasonAliasTargetNotFound, "", "", nil},
		{"the domain is no host name", `x.a\ b.net`, nil, recipes.Exposed, recipes.ReasonAliasTargetNotFound, "", "", nil},

		{"NS query for the suffix fails", "www.gone.net", func(s *fakenet.DNSServer) { s.Set("net", dns.TypeNS, fakenet.ServFail()) },
			recipes.Inconclusive, recipes.ReasonResolverFailure, "", "", []string{"net"}},
		{"NS query for the domain fails", "www.gone.net", func(s *fakenet.DNSServer) {
			zones(s, "net")
			s.Set("gone.net", dns.TypeNS, fakenet.ServFail())
		}, recipes.Inconclusive, recipes.ReasonResolverFailure, "", "", []string{"gone.net", "net"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			setAlias(n.Resolver(), tt.end)
			if tt.script != nil {
				tt.script(n.Resolver())
			}
			res := dangling(t, n)
			want(t, res, tt.outcome, tt.reason)
			f := res.Facts
			if f.MissingName != tt.end || f.MissingDomain != tt.domain || f.Service != tt.service || !slices.Equal(f.Aliases, []string{tt.end}) {
				t.Errorf("facts: %s", canonical(f))
			}
			queries := addressQueries(target, tt.end)
			for _, name := range tt.ns {
				queries = append(queries, "NS "+name)
			}
			slices.Sort(queries)
			if got := asked(n.Resolver()); !slices.Equal(got, queries) {
				t.Errorf("asked %q, want %q", got, queries)
			}
			onlyResolverContacted(t, n)
		})
	}

	// Two customers below one private suffix are strangers to each other.
	t.Run("neighbour below a private suffix", func(t *testing.T) {
		t.Parallel()
		const mine, other = "mine.github.io", "other.github.io"
		n := fakenet.New(t)
		zones(n.Resolver(), "io", "github.io")
		reply := fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords(other)}
		n.Resolver().Set(mine, dns.TypeA, reply)
		n.Resolver().Set(mine, dns.TypeAAAA, reply)
		res, err := lookup(t, "dns.dangling_cname").Run(t.Context(), n.Env(fakenet.EnvOptions{}), mine, []byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		want(t, res, recipes.Exposed, recipes.ReasonAliasTargetNotFound)
	})
}

// Every form of section 6.4, and names that only look like one. The end does not exist, which is the sign of two of
// the services; the third needs an HTTP answer, for which a missing name gives no occasion.
func TestDanglingServiceForms(t *testing.T) {
	t.Parallel()
	for name, service := range map[string]string{
		"s3.amazonaws.com":                                  "aws-s3",
		"b.s3.amazonaws.com":                                "aws-s3",
		"a.b.s3.amazonaws.com":                              "aws-s3",
		"b.s3.eu-west-1.amazonaws.com":                      "aws-s3",
		"b.s3.dualstack.us-gov-west-1.amazonaws.com":        "aws-s3",
		"b.s3-ap-southeast-2.amazonaws.com":                 "aws-s3",
		"b.s3-website-us-east-1.amazonaws.com":              "aws-s3",
		"b.s3-website.eu-central-1.amazonaws.com":           "aws-s3",
		`a\007b.s3.amazonaws.com`:                           "aws-s3",
		"shop.us-east-1.elasticbeanstalk.com":               "aws-elastic-beanstalk",
		"shop.azurewebsites.net":                            "azure-app-service",
		"s3.amazonaws.com.example.net":                      "",
		"xs3.amazonaws.com":                                 "",
		`b\.s3.amazonaws.com`:                               "",
		"b.s3.useast1.amazonaws.com":                        "",
		"b.s3-website.amazonaws.com":                        "",
		"b.s3.dualstack.amazonaws.com":                      "",
		"b.s3xamazonaws.com":                                "",
		"b.s3.amazonaws.com.cn":                             "",
		"d111111abcdef8.cloudfront.net":                     "",
		"a.shop.us-east-1.elasticbeanstalk.com":             "",
		"shop.elasticbeanstalk.com":                         "",
		"us-east-1.elasticbeanstalk.com":                    "",
		"a.shop.azurewebsites.net":                          "",
		"shop-a1b2c3d4e5f6g7h8.eastus-01.azurewebsites.net": "",
		"azurewebsites.net":                                 "",
		"shop.azurewebsites.net.example.net":                "",
		"shop.azurewebsitesxnet":                            "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			setAlias(n.Resolver(), name)
			zones(n.Resolver(), "com", "net", "cn", "com.cn", "amazonaws.com", "amazonaws.com.cn", "s3xamazonaws.com",
				"cloudfront.net", "elasticbeanstalk.com", "azurewebsites.net", "example.net")
			// Without the scripts below, a name that exists as a zone would not be missing.
			n.Resolver().Set(name, dns.TypeA, fakenet.NXDomain())
			n.Resolver().Set(name, dns.TypeAAAA, fakenet.NXDomain())
			res := dangling(t, n)
			reason := recipes.ReasonAliasTargetNotFound
			if service == "aws-elastic-beanstalk" || service == "azure-app-service" {
				reason = recipes.ReasonServiceNameNotFound
			}
			want(t, res, recipes.Exposed, reason)
			if res.Facts.Service != service {
				t.Errorf("service %q, want %q", res.Facts.Service, service)
			}
			onlyResolverContacted(t, n)
		})
	}
}

// For the two services whose sign is NXDOMAIN, a name that exists is in use. No request is needed to see it. By whom
// it is used cannot be seen, so this is inconclusive and no longer not_exposed (see danglingOutcomes).
func TestDanglingServiceNameThatExists(t *testing.T) {
	t.Parallel()
	for name, service := range map[string]string{
		"shop.us-east-1.elasticbeanstalk.com": "aws-elastic-beanstalk", "shop.azurewebsites.net": "azure-app-service",
	} {
		n := fakenet.New(t)
		setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, name)
		res := dangling(t, n)
		want(t, res, recipes.Inconclusive, recipes.ReasonAliasTargetExists)
		if res.Facts.Service != service {
			t.Errorf("service %q", res.Facts.Service)
		}
		onlyResolverContacted(t, n)
	}
}

// A stranger who took a name that the alias leads to must not be able to end the case, whatever he then puts there:
// a site, a name without addresses, or an alias of his own to a missing name in the domain of the target. The last
// one was alias_within_domain and so not_exposed before ADR 0009 was accepted. A stranger cannot produce the results
// that stay not_exposed: they need a change of the target's own records.
func TestDanglingCompletedTakeoverIsNeverClean(t *testing.T) {
	t.Parallel()
	const taken = "shop.azurewebsites.net"
	same := func(reply fakenet.DNSReply) func(*fakenet.DNSServer) {
		return func(s *fakenet.DNSServer) {
			s.Set(target, dns.TypeA, reply)
			s.Set(target, dns.TypeAAAA, reply)
		}
	}
	for _, tt := range []struct {
		name    string
		script  func(*fakenet.DNSServer)
		outcome recipes.Outcome
		reason  recipes.Reason
		missing string
	}{
		{"not taken yet", func(s *fakenet.DNSServer) { setAlias(s, taken) }, recipes.Exposed, recipes.ReasonServiceNameNotFound, taken},
		{"taken, with a site", func(s *fakenet.DNSServer) { setLiveAlias(s, []string{"127.0.0.2"}, taken) },
			recipes.Inconclusive, recipes.ReasonAliasTargetExists, ""},
		{"taken, without an address", func(s *fakenet.DNSServer) {
			same(fakenet.Records(chainRecords(taken)...))(s)
			s.Set(taken, dns.TypeTXT, fakenet.Records(`TXT "x"`))
		}, recipes.Inconclusive, recipes.ReasonAliasTargetExists, ""},
		{"taken, and led to a missing name in the own domain", func(s *fakenet.DNSServer) { setAlias(s, taken, "nothing.example.com") },
			recipes.Inconclusive, recipes.ReasonAliasTargetExists, "nothing.example.com"},
		// The name between may belong to a customer of a shared domain, so its own domain does not clear it.
		{"through another name of the own domain", func(s *fakenet.DNSServer) { setAlias(s, "web.example.com", "nothing.example.com") },
			recipes.Inconclusive, recipes.ReasonAliasTargetExists, "nothing.example.com"},

		{"alias changed to a missing name in the own domain", func(s *fakenet.DNSServer) { setAlias(s, "nothing.example.com") },
			recipes.NotExposed, recipes.ReasonAliasWithinDomain, "nothing.example.com"},
		{"alias replaced by an address", func(s *fakenet.DNSServer) { s.SetHost(target, "127.0.0.2") },
			recipes.NotExposed, recipes.ReasonNoAlias, ""},
		{"alias removed, other records kept", same(fakenet.NoData()), recipes.NotExposed, recipes.ReasonNoAlias, ""},
		{"name removed", same(fakenet.NXDomain()), recipes.NotExposed, recipes.ReasonNameNotFound, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			tt.script(n.Resolver())
			res := dangling(t, n)
			want(t, res, tt.outcome, tt.reason)
			if res.Facts.MissingName != tt.missing {
				t.Errorf("facts: %s", canonical(res.Facts))
			}
			onlyResolverContacted(t, n)
		})
	}
}

// If the A and the AAAA answer show different chains, both are judged, whichever answer shows which. "Both work" is
// inconclusive and no longer not_exposed (see danglingOutcomes).
func TestDanglingTwoChains(t *testing.T) {
	t.Parallel()
	const live, moved, gone = "live.example.net", "moved.example.net", "www.gone.net"
	// leads returns the answer for one type: a chain, and the address at its end unless that is empty.
	leads := func(end, address string) fakenet.DNSReply {
		if address == "" {
			return fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords(end)}
		}
		return fakenet.Records("CNAME "+end+".", end+". 60 IN "+address)
	}
	for _, tt := range []struct {
		name           string
		a, aaaa        fakenet.DNSReply
		outcome        recipes.Outcome
		reason         recipes.Reason
		aliases, other string
	}{
		{"AAAA is broken", leads(live, "A 127.0.0.2"), leads(gone, ""), recipes.Exposed, recipes.ReasonAliasDomainNotFound, gone, live},
		{"A is broken", leads(gone, ""), leads(live, "AAAA 2606:4700::1"), recipes.Exposed, recipes.ReasonAliasDomainNotFound, gone, live},
		{"both work", leads(live, "A 127.0.0.2"), leads(moved, "AAAA 2606:4700::1"), recipes.Inconclusive, recipes.ReasonAliasTargetExists, live, moved},
		// Both are inconclusive now, so that of the A answer goes first. The first one used to be not_exposed.
		{"one works, nothing is known about the other", leads(live, "A 127.0.0.2"), leads("unknown.example.net", ""),
			recipes.Inconclusive, recipes.ReasonAliasTargetExists, live, "unknown.example.net"},
		{"one works, the other ends within the own domain", leads("old.example.com", ""), leads(live, "AAAA 2606:4700::1"),
			recipes.Inconclusive, recipes.ReasonAliasTargetExists, live, "old.example.com"},
		{"both end within the own domain", leads("old.example.com", ""), leads("older.example.com", ""),
			recipes.NotExposed, recipes.ReasonAliasWithinDomain, "old.example.com", "older.example.com"},
		{"one is broken, nothing is known about the other", leads("unknown.example.net", ""), leads(gone, ""),
			recipes.Exposed, recipes.ReasonAliasDomainNotFound, gone, "unknown.example.net"},
		// The site need not be asked: the other chain decides.
		{"one leads to a service, the other is broken", leads(bucket, "A 127.0.0.2"), leads(gone, ""),
			recipes.Exposed, recipes.ReasonAliasDomainNotFound, gone, bucket},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			s := n.Resolver()
			zones(s, "net")
			s.Set(target, dns.TypeA, tt.a)
			s.Set(target, dns.TypeAAAA, tt.aaaa)
			s.Set("unknown.example.net", dns.TypeA, fakenet.ServFail())
			s.Set("unknown.example.net", dns.TypeAAAA, fakenet.ServFail())
			res := dangling(t, n)
			want(t, res, tt.outcome, tt.reason)
			if f := res.Facts; !slices.Equal(f.Aliases, []string{tt.aliases}) || !slices.Equal(f.OtherAliases, []string{tt.other}) {
				t.Errorf("facts: %s", canonical(f))
			}
			onlyResolverContacted(t, n)
		})
	}
}

// If both chains have the same outcome, the one that led to a request goes first: the facts of the request belong to
// it. Otherwise that of the A answer does.
func TestDanglingChainThatWasAskedGoesFirst(t *testing.T) {
	t.Parallel()
	const unknown, live = "unknown.example.net", "live.example.net"
	lost := fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords(unknown)}
	works := fakenet.Records("CNAME "+live+".", live+". 60 IN A 127.0.0.3")
	worksV6 := fakenet.Records("CNAME "+live+".", live+". 60 IN AAAA 2606:4700::1")
	toBucket := fakenet.Records("CNAME "+bucket+".", bucket+". 60 IN A 127.0.0.2")
	toBucketV6 := fakenet.Records("CNAME "+bucket+".", bucket+". 60 IN AAAA ::1")
	v4, v6 := fakenet.On(2, 80), netip.AddrPortFrom(netip.IPv6Loopback(), 80)
	for _, tt := range []struct {
		name    string
		a, aaaa fakenet.DNSReply
		status  int
		reason  recipes.Reason
		other   string
		asked   netip.AddrPort
	}{
		{"A cannot be looked up, AAAA gives an error", lost, toBucketV6, 500, recipes.ReasonServerError, unknown, v6},
		{"A gives an error, AAAA cannot be looked up", toBucket, lost, 500, recipes.ReasonServerError, unknown, v4},
		{"A exists, AAAA is in use", works, toBucketV6, 200, recipes.ReasonServiceNameInUse, live, v6},
		{"A is in use, AAAA exists", toBucket, worksV6, 200, recipes.ReasonServiceNameInUse, live, v4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().Set(target, dns.TypeA, tt.a)
			n.Resolver().Set(target, dns.TypeAAAA, tt.aaaa)
			n.Resolver().Set(unknown, dns.TypeA, fakenet.ServFail())
			n.Resolver().Set(unknown, dns.TypeAAAA, fakenet.ServFail())
			n.Forward(tt.asked, n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: tt.status}).Addr())
			res := dangling(t, n)
			want(t, res, recipes.Inconclusive, tt.reason)
			f := res.Facts
			if !slices.Equal(f.Aliases, []string{bucket}) || !slices.Equal(f.OtherAliases, []string{tt.other}) || f.Service != "aws-s3" || len(f.PerAddress) != 1 {
				t.Errorf("facts: %s", canonical(f))
			}
		})
	}
}

// Only an address behind the alias to the service is asked: the answer of any other host says nothing about the
// service.
func TestDanglingAsksOnlyTheService(t *testing.T) {
	t.Parallel()
	toBucket := fakenet.Records("CNAME "+bucket+".", bucket+". 60 IN A 127.0.0.2")
	bucketOnly := fakenet.Records("CNAME " + bucket + ".")
	bucketV6 := fakenet.Records("CNAME "+bucket+".", bucket+". 60 IN AAAA ::1")
	elsewhere := fakenet.Records("CNAME live.example.net.", "live.example.net. 60 IN A 127.0.0.3")
	plain := fakenet.Records("A 127.0.0.3")
	varied := fakenet.Records("CNAME "+bucket+".", bucket+". 60 IN CNAME s3-w.example.net.", "s3-w.example.net. 60 IN A 127.0.0.2")
	service, other, serviceV6 := fakenet.On(2, 80), fakenet.On(3, 80), netip.AddrPortFrom(netip.IPv6Loopback(), 80)
	for _, tt := range []struct {
		name    string
		a, aaaa []fakenet.DNSReply // the answers to the first and to the second look-up
		outcome recipes.Outcome
		reason  recipes.Reason
		asked   []netip.AddrPort
	}{
		{"a plain address besides the alias", []fakenet.DNSReply{plain}, []fakenet.DNSReply{bucketOnly},
			recipes.Inconclusive, recipes.ReasonServiceUnreachable, nil},
		{"a plain address, and the alias with one of its own", []fakenet.DNSReply{plain}, []fakenet.DNSReply{bucketV6},
			recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, []netip.AddrPort{serviceV6}},
		{"another alias besides", []fakenet.DNSReply{elsewhere}, []fakenet.DNSReply{bucketV6},
			recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, []netip.AddrPort{serviceV6}},
		{"the alias changed between the look-ups", []fakenet.DNSReply{toBucket, elsewhere}, []fakenet.DNSReply{bucketOnly},
			recipes.Inconclusive, recipes.ReasonResolverFailure, nil},
		{"the alias became an address between the look-ups", []fakenet.DNSReply{toBucket, plain}, []fakenet.DNSReply{bucketOnly},
			recipes.Inconclusive, recipes.ReasonServiceUnreachable, nil},
		{"only the part behind the service changed", []fakenet.DNSReply{toBucket, varied}, []fakenet.DNSReply{bucketOnly},
			recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, []netip.AddrPort{service}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().Set(target, dns.TypeA, tt.a...)
			n.Resolver().Set(target, dns.TypeAAAA, tt.aaaa...)
			n.Resolver().SetHost(bucket, "127.0.0.2")
			missing := n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 404, Body: fmt.Sprintf(s3XML, "NoSuchBucket")})
			n.Forward(service, missing.Addr())
			n.Forward(serviceV6, missing.Addr())
			n.Forward(other, n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 200}).Addr())
			want(t, dangling(t, n), tt.outcome, tt.reason)
			contacted := append([]netip.AddrPort{n.Resolver().Addr()}, tt.asked...)
			slices.SortFunc(contacted, netip.AddrPort.Compare)
			if got := n.Contacted(); !slices.Equal(got, contacted) {
				t.Errorf("contacted %v, want %v", got, contacted)
			}
		})
	}
}

// A wildcard makes every name an alias, or makes every name behind an alias exist. The latter is inconclusive and no
// longer not_exposed (see danglingOutcomes).
func TestDanglingWildcards(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		script  func(*fakenet.DNSServer)
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{"the target comes from a wildcard alias", func(s *fakenet.DNSServer) {
			reply := fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords("shop.azurewebsites.net")}
			s.Set("*.example.com", dns.TypeA, reply)
			s.Set("*.example.com", dns.TypeAAAA, reply)
		}, recipes.Exposed, recipes.ReasonServiceNameNotFound},
		{"the end comes from a wildcard", func(s *fakenet.DNSServer) {
			reply := fakenet.Records(chainRecords("gone.example.net")...)
			s.Set(target, dns.TypeA, reply)
			s.Set(target, dns.TypeAAAA, reply)
			s.SetHost("*.example.net", "127.0.0.2")
		}, recipes.Inconclusive, recipes.ReasonAliasTargetExists},
		{"the target comes from a wildcard address", func(s *fakenet.DNSServer) { s.SetHost("*.example.com", "127.0.0.2") },
			recipes.NotExposed, recipes.ReasonNoAlias},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			tt.script(n.Resolver())
			want(t, dangling(t, n), tt.outcome, tt.reason)
			onlyResolverContacted(t, n)
		})
	}
}

// The resolvers are tried in order. The first conclusive answer counts, also if a later one would disagree.
// "Repaired" is inconclusive and no longer not_exposed: it may be a takeover (see danglingOutcomes).
func TestDanglingSeveralResolvers(t *testing.T) {
	t.Parallel()
	const end = "gone.example.net"
	broken := func(s *fakenet.DNSServer) {
		zones(s, "net", "example.net")
		setAlias(s, end)
	}
	repaired := func(s *fakenet.DNSServer) { setLiveAlias(s, []string{"127.0.0.2"}, end) }
	fails := func(s *fakenet.DNSServer) { s.SetAll(fakenet.ServFail()) }
	refuses := func(s *fakenet.DNSServer) { s.SetAll(fakenet.Refused()) }
	endFails := func(s *fakenet.DNSServer) {
		setAlias(s, end)
		s.Set(end, dns.TypeA, fakenet.ServFail())
		s.Set(end, dns.TypeAAAA, fakenet.ServFail())
	}
	for _, tt := range []struct {
		name          string
		first, second func(*fakenet.DNSServer)
		outcome       recipes.Outcome
		reason        recipes.Reason
		resolver      int // the index of the one that answered, or -1
	}{
		{"the first fails", fails, broken, recipes.Exposed, recipes.ReasonAliasTargetNotFound, 1},
		{"both fail", fails, refuses, recipes.Inconclusive, recipes.ReasonResolverFailure, -1},
		{"the first says broken, the second repaired", broken, repaired, recipes.Exposed, recipes.ReasonAliasTargetNotFound, 0},
		{"the first says repaired, the second broken", repaired, broken, recipes.Inconclusive, recipes.ReasonAliasTargetExists, 0},
		{"the first cannot look up the end, the second finds nothing", endFails, broken, recipes.Exposed, recipes.ReasonAliasTargetNotFound, 0},
		{"neither can look up the end", endFails, fails, recipes.Inconclusive, recipes.ReasonResolverFailure, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			servers := []*fakenet.DNSServer{n.StartResolver(), n.StartResolver()}
			tt.first(servers[0])
			tt.second(servers[1])
			env := n.Env(fakenet.EnvOptions{Guard: n.Guard(servers[0].Addr(), servers[1].Addr())})
			res := run(t, env, "dns.dangling_cname", `{}`)
			want(t, res, tt.outcome, tt.reason)
			resolver := ""
			if tt.resolver >= 0 {
				resolver = servers[tt.resolver].Addr().String()
			}
			if res.Control.Resolver != resolver || res.Control.Resolved != (resolver != "") {
				t.Errorf("control: %+v, want %q", res.Control, resolver)
			}
		})
	}
}

const (
	s3XML  = `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>m</Message></Error>`
	s3HTML = "<html><body><h1>404 Not Found</h1>\n<ul>\n<li>Code: %s</li>\n<li>Message: m</li>\n</ul></body></html>"
)

// Section 6.5: every row for an answer. The service gets exactly one request, whatever it answers. An answer that shows
// a site is inconclusive and no longer not_exposed: the site may be that of a stranger (see danglingOutcomes).
func TestDanglingServiceAnswers(t *testing.T) {
	t.Parallel()
	missing, missingHTML := fmt.Sprintf(s3XML, "NoSuchBucket"), fmt.Sprintf(s3HTML, "NoSuchBucket")
	noKey, noKeyHTML := fmt.Sprintf(s3XML, "NoSuchKey"), fmt.Sprintf(s3HTML, "NoSuchKey")
	const limit = 64 << 10
	padding := strings.Repeat("a", limit)
	for _, tt := range []struct {
		name    string
		reply   fakenet.HTTPReply
		outcome recipes.Outcome
		reason  recipes.Reason
		matched bool
	}{
		{"no such bucket, XML", fakenet.HTTPReply{Status: 404, Body: missing}, recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, true},
		{"no such bucket, HTML", fakenet.HTTPReply{Status: 404, Body: missingHTML}, recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, true},
		{"no such bucket, gzip", fakenet.HTTPReply{Status: 404, Body: missing, Gzip: true}, recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, true},
		{"sign at the end of the limit", fakenet.HTTPReply{Status: 404, Body: padding[:limit-len(missing)] + missing},
			recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, true},

		{"no such key, XML", fakenet.HTTPReply{Status: 404, Body: noKey}, recipes.Inconclusive, recipes.ReasonServiceNameInUse, false},
		{"no such key, HTML", fakenet.HTTPReply{Status: 404, Body: noKeyHTML}, recipes.Inconclusive, recipes.ReasonServiceNameInUse, false},
		{"no website configuration", fakenet.HTTPReply{Status: 404, Body: fmt.Sprintf(s3HTML, "NoSuchWebsiteConfiguration")},
			recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, false},
		{"200 with the sign in the page", fakenet.HTTPReply{Status: 200, Body: missing}, recipes.Inconclusive, recipes.ReasonServiceNameInUse, false},
		{"redirect", fakenet.HTTPReply{Status: 301, Header: http.Header{"Location": {"http://127.0.0.7/x"}}, Body: missing},
			recipes.Inconclusive, recipes.ReasonServiceNameInUse, false},
		{"401", fakenet.HTTPReply{Status: 401, Body: missing}, recipes.Inconclusive, recipes.ReasonServiceNameInUse, false},
		{"403", fakenet.HTTPReply{Status: 403, Body: missing}, recipes.Inconclusive, recipes.ReasonServiceNameInUse, false},

		{"404 of a site's own", fakenet.HTTPReply{Status: 404, Body: "<html>not here</html>"}, recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, false},
		{"404 without a body", fakenet.HTTPReply{Status: 404}, recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, false},
		{"404 that mentions the code", fakenet.HTTPReply{Status: 404, Body: "What does NoSuchBucket mean? <Code> NoSuchBucket"},
			recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, false},
		{"404 with both codes", fakenet.HTTPReply{Status: 404, Body: noKeyHTML + missing}, recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, true},
		{"sign beyond the limit", fakenet.HTTPReply{Status: 404, Body: padding + missing}, recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, false},
		{"compressed body that expands", fakenet.HTTPReply{Status: 404, Body: strings.Repeat(padding, 50) + missing, Gzip: true},
			recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, false},
		{"unknown encoding", fakenet.HTTPReply{Status: 404, Header: http.Header{"Content-Encoding": {"br"}}, Body: "\x0b\x02\x80"},
			recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, false},
		{"400", fakenet.HTTPReply{Status: 400, Body: missing}, recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, false},
		{"410", fakenet.HTTPReply{Status: 410, Body: missing}, recipes.Inconclusive, recipes.ReasonServiceAnswerUnclear, false},
		{"429", fakenet.HTTPReply{Status: 429, Body: missing}, recipes.Inconclusive, recipes.ReasonRateLimited, false},
		{"500", fakenet.HTTPReply{Status: 500, Body: missing}, recipes.Inconclusive, recipes.ReasonServerError, false},
		{"503", fakenet.HTTPReply{Status: 503, Body: missing}, recipes.Inconclusive, recipes.ReasonServerError, false},
		{"status that does not exist", fakenet.HTTPReply{Status: 600, Body: missing}, recipes.Inconclusive, recipes.ReasonServiceUnreachable, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			srv := n.HTTP(fakenet.Any(9), tt.reply)
			setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket, "s3-website-us-east-1.amazonaws.com")
			n.Forward(fakenet.On(2, 80), srv.Addr())
			res := dangling(t, n)
			want(t, res, tt.outcome, tt.reason)
			if len(srv.Requests()) != 1 || n.Dialled(fakenet.On(2, 80)) != 1 {
				t.Errorf("%d requests, %d connections", len(srv.Requests()), n.Dialled(fakenet.On(2, 80)))
			}
			f, h := res.Facts, httpFacts(t, res)
			if f.Service != "aws-s3" || f.MissingName != "" || len(f.Aliases) != 2 || h.Status != max(tt.reply.Status, 200) {
				t.Errorf("facts: %s", canonical(f))
			}
			if a := f.PerAddress[0]; a.Outcome != tt.outcome || a.Reason != tt.reason {
				t.Errorf("address: %s", canonical(a))
			}
			if (h.Body != nil) != (tt.reply.Status == 404) || h.Body != nil && (h.Body.Matched != tt.matched || h.Body.MatcherID != "aws-s3" || h.Body.Length > limit) {
				t.Errorf("body: %+v", h.Body)
			}
			onlyTargetContacted(t, n, fakenet.On(2, 80))
		})
	}
}

// onlyTargetContacted checks connections, and that the DNS was asked only about the target.
func onlyTargetContacted(t *testing.T, n *fakenet.Network, addrs ...netip.AddrPort) {
	t.Helper()
	contacted := append([]netip.AddrPort{n.Resolver().Addr()}, addrs...)
	slices.SortFunc(contacted, netip.AddrPort.Compare)
	if got := n.Contacted(); !slices.Equal(got, contacted) {
		t.Errorf("contacted %v, want %v", got, contacted)
	}
	if got := asked(n.Resolver()); !slices.Equal(got, addressQueries(target)) {
		t.Errorf("asked %q", got)
	}
}

func TestDanglingServiceRequest(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	srv := n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 404, Header: http.Header{"Set-Cookie": {"a=b"}, "Server": {"AmazonS3"}}, Body: fmt.Sprintf(s3XML, "NoSuchBucket")})
	setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket)
	n.Forward(fakenet.On(2, 80), srv.Addr())
	res := dangling(t, n)
	want(t, res, recipes.Exposed, recipes.ReasonServiceSaysUnclaimed)
	requests := srv.Requests()
	if len(requests) != 1 {
		t.Fatalf("%d requests", len(requests))
	}
	r := requests[0]
	if r.Method != "GET" || r.RequestURI != "/" || r.Host != target || r.ContentLength != 0 ||
		r.UserAgent() != "Quittance/v0.0.0-test (+https://github.com/Mohith-c7/quittance)" || r.Header.Get("Accept") != "*/*" {
		t.Errorf("%s %s, host %q, %v", r.Method, r.RequestURI, r.Host, r.Header)
	}
	for name := range r.Header {
		if name != "User-Agent" && name != "Accept" && name != "Connection" {
			t.Errorf("unexpected header %s", name)
		}
	}
	body := fmt.Sprintf(s3XML, "NoSuchBucket")
	wantFacts := `{"addresses":["127.0.0.2"],"perAddress":[{"address":"127.0.0.2","outcome":"exposed","reason":"service_says_unclaimed",` +
		`"http":{"status":404,"contentType":"text/xml; charset=utf-8","contentLength":"` + canonical(len(body)) + `","server":"AmazonS3",` +
		`"body":{"length":` + canonical(len(body)) + `,"sha256":"` + sha([]byte(body)) + `","truncated":false,"matcherId":"aws-s3","matched":true}}}],` +
		`"aliases":["` + bucket + `"],"service":"aws-s3"}`
	if got := canonical(res.Facts); got != wantFacts {
		t.Errorf("got  %s\nwant %s", got, wantFacts)
	}
}

// Section 6.5: the addresses are tried in order until a connection is established; then the request is sent once.
func TestDanglingServiceConnections(t *testing.T) {
	t.Parallel()
	v6 := netip.AddrPortFrom(netip.IPv6Loopback(), 80)
	at := func(host byte) netip.AddrPort { return fakenet.On(host, 80) }
	answers := func(n *fakenet.Network, addr netip.AddrPort) {
		n.Forward(addr, n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 404, Body: fmt.Sprintf(s3XML, "NoSuchBucket")}).Addr())
	}
	fails := func(n *fakenet.Network, addr netip.AddrPort) {
		n.Forward(addr, n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 500}).Addr())
	}
	speaks := func(response string) func(*fakenet.Network, netip.AddrPort) {
		return func(n *fakenet.Network, addr netip.AddrPort) { n.Forward(addr, n.Raw(fakenet.Any(9), response)) }
	}
	silent := func(n *fakenet.Network, addr netip.AddrPort) { n.Forward(addr, n.Accept(fakenet.Any(9))) }
	refuses := func(n *fakenet.Network, addr netip.AddrPort) { n.Refuse(addr) }
	drops := func(n *fakenet.Network, addr netip.AddrPort) { n.Drop(addr) }
	unreachable := func(n *fakenet.Network, addr netip.AddrPort) { n.Unreachable(addr) }
	localError := func(n *fakenet.Network, addr netip.AddrPort) { n.Fail(addr, syscall.EMFILE) }
	type host struct {
		addr   netip.AddrPort
		script func(*fakenet.Network, netip.AddrPort)
	}
	for _, tt := range []struct {
		name    string
		hosts   []host
		outcome recipes.Outcome
		reason  recipes.Reason
		tried   int // the first of the hosts, and no others
		entries int // in facts.perAddress
	}{
		{"the first address answers", []host{{at(2), answers}, {at(3), fails}, {v6, fails}}, recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, 1, 1},
		{"the first that connects answers", []host{{at(2), refuses}, {at(3), drops}, {v6, answers}},
			recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, 3, 1},
		{"IPv6 only", []host{{v6, answers}}, recipes.Exposed, recipes.ReasonServiceSaysUnclaimed, 1, 1},
		{"an error answer is not retried elsewhere", []host{{at(2), fails}, {at(3), answers}}, recipes.Inconclusive, recipes.ReasonServerError, 1, 1},
		{"no answer is not retried elsewhere", []host{{at(2), silent}, {at(3), answers}}, recipes.Inconclusive, recipes.ReasonServiceUnreachable, 1, 1},
		{"not HTTP", []host{{at(2), speaks("SSH-2.0-OpenSSH_9.9\r\n")}, {at(3), answers}}, recipes.Inconclusive, recipes.ReasonServiceUnreachable, 1, 1},
		{"404 cut off", []host{{at(2), speaks("HTTP/1.1 404 Not Found\r\nContent-Length: 999\r\n\r\n<Code>NoSuchBucket</Code>")}},
			recipes.Inconclusive, recipes.ReasonServiceUnreachable, 1, 1},
		{"404 with broken gzip", []host{{at(2), speaks("HTTP/1.1 404 Not Found\r\nContent-Encoding: gzip\r\nContent-Length: 1\r\n\r\nx")}},
			recipes.Inconclusive, recipes.ReasonServiceUnreachable, 1, 1},
		{"no connection", []host{{at(2), refuses}, {at(3), drops}, {v6, unreachable}}, recipes.Inconclusive, recipes.ReasonServiceUnreachable, 3, 3},
		{"at most four addresses", []host{{at(2), refuses}, {at(3), refuses}, {at(4), refuses}, {at(5), refuses}, {at(6), answers}},
			recipes.Inconclusive, recipes.ReasonServiceUnreachable, 4, 4},
		{"local error", []host{{at(2), localError}}, recipes.Inconclusive, recipes.ReasonVantageError, 1, 1},
		{"local error, then refused", []host{{at(2), localError}, {at(3), refuses}}, recipes.Inconclusive, recipes.ReasonServiceUnreachable, 2, 2},
		{"refused, then local error", []host{{at(2), refuses}, {at(3), localError}}, recipes.Inconclusive, recipes.ReasonServiceUnreachable, 2, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			var names []string
			var contacted []netip.AddrPort
			for i, h := range tt.hosts {
				h.script(n, h.addr)
				names = append(names, h.addr.Addr().String())
				if i < tt.tried {
					contacted = append(contacted, h.addr)
				}
			}
			slices.Reverse(names) // The order of the answer must not matter.
			setLiveAlias(n.Resolver(), names, bucket)
			timeouts := fakenet.DefaultTimeouts
			if tt.name == "no answer is not retried elsewhere" {
				timeouts.ResponseHeader = 300 * time.Millisecond
			}
			res := run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "dns.dangling_cname", `{}`)
			want(t, res, tt.outcome, tt.reason)
			onlyTargetContacted(t, n, contacted...)
			if f := res.Facts; len(f.PerAddress) != tt.entries || len(f.Addresses) != len(tt.hosts) || f.ControlPorts != nil {
				t.Errorf("facts: %s", canonical(f))
			}
		})
	}

	t.Run("no public address", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		setLiveAlias(n.Resolver(), []string{"10.0.0.1", "169.254.169.254", "::1", "::ffff:10.0.0.2"}, bucket)
		res := dangling(t, n)
		want(t, res, recipes.Inconclusive, recipes.ReasonServiceUnreachable)
		if f := res.Facts; len(f.Addresses) != 0 || len(f.DeniedAddresses) != 4 || len(f.PerAddress) != 0 {
			t.Errorf("facts: %s", canonical(f))
		}
		onlyTargetContacted(t, n)
	})
	t.Run("rebinding to a private address", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		public := fakenet.Records("CNAME "+bucket+".", bucket+". 60 IN A 127.0.0.2")
		n.Resolver().Set(target, dns.TypeA, public, fakenet.Records("CNAME "+bucket+".", bucket+". 60 IN A 169.254.169.254"))
		n.Resolver().Set(target, dns.TypeAAAA, fakenet.Records("CNAME "+bucket+"."))
		answers(n, at(2))
		want(t, dangling(t, n), recipes.Inconclusive, recipes.ReasonServiceUnreachable)
		onlyTargetContacted(t, n)
	})
}

// The redirect of a service, and hosts that its page names, are left alone. The outcome is inconclusive and no longer
// not_exposed (see danglingOutcomes).
func TestDanglingFollowsNothing(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	other := n.HTTP(fakenet.Any(7), fakenet.HTTPReply{Body: "x"})
	srv := n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 307, Header: http.Header{"Location": {"http://" + other.Addr().String() + "/canary"}}})
	setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket)
	n.Forward(fakenet.On(2, 80), srv.Addr())
	res := dangling(t, n)
	want(t, res, recipes.Inconclusive, recipes.ReasonServiceNameInUse)
	if h := httpFacts(t, res); h.LocationHost != other.Addr().String() || strings.Contains(canonical(res), "canary") {
		t.Errorf("facts: %s", canonical(h))
	}
	onlyTargetContacted(t, n, fakenet.On(2, 80))
}

func TestInterruptedDanglingJob(t *testing.T) {
	t.Parallel()
	timeouts := fakenet.DefaultTimeouts
	timeouts.Connect, timeouts.ResponseHeader, timeouts.Job = 10*time.Second, 10*time.Second, 300*time.Millisecond
	slow := fakenet.DNSReply{Delay: time.Minute}
	for name, script := range map[string]func(*fakenet.Network){
		"looking up the target": func(n *fakenet.Network) { n.Resolver().SetAll(slow) },
		"looking up the end": func(n *fakenet.Network) {
			setAlias(n.Resolver(), "gone.example.net")
			n.Resolver().Set("gone.example.net", dns.TypeA, slow)
			n.Resolver().Set("gone.example.net", dns.TypeAAAA, slow)
		},
		"asking for the domain": func(n *fakenet.Network) {
			setAlias(n.Resolver(), "gone.example.net")
			n.Resolver().Set("net", dns.TypeNS, slow)
		},
		"connecting": func(n *fakenet.Network) {
			setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket)
			n.Drop(fakenet.On(2, 80))
		},
		"waiting for the answer": func(n *fakenet.Network) {
			setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket)
			n.Forward(fakenet.On(2, 80), n.Accept(fakenet.Any(9)))
		},
		"reading the body": func(n *fakenet.Network) {
			setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket)
			body := fmt.Sprintf(s3XML, "NoSuchBucket")
			n.Forward(fakenet.On(2, 80), n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 404, Body: body, BodyDelay: time.Minute}).Addr())
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			script(n)
			res := run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "dns.dangling_cname", `{}`)
			want(t, res, recipes.Inconclusive, recipes.ReasonVantageError)
		})
	}
	t.Run("cancelled", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		res, err := lookup(t, "dns.dangling_cname").Run(ctx, fakenet.New(t).Env(fakenet.EnvOptions{}), target, []byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		want(t, res, recipes.Inconclusive, recipes.ReasonVantageError)
	})
}

// What the service serves must appear nowhere but in the memory of the matcher.
func TestDanglingSecretHygiene(t *testing.T) {
	const canary = "CANARY-9b1f"
	var logged bytes.Buffer
	defer func(w io.Writer, l *slog.Logger) { log.SetOutput(w); slog.SetDefault(l) }(log.Writer(), slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(&logged)

	header := http.Header{"Set-Cookie": {canary}, "X-Amz-Request-Id": {canary}, "Location": {"https://login.example.net/" + canary}}
	body := fmt.Sprintf(s3XML, "NoSuchBucket") + canary
	for name, start := range map[string]func(*fakenet.Network) netip.AddrPort{
		"match": func(n *fakenet.Network) netip.AddrPort {
			return n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 404, Header: header, Body: body}).Addr()
		},
		"redirect": func(n *fakenet.Network) netip.AddrPort {
			return n.HTTP(fakenet.Any(9), fakenet.HTTPReply{Status: 302, Header: header, Body: body}).Addr()
		},
		"not HTTP": func(n *fakenet.Network) netip.AddrPort { return n.Raw(fakenet.Any(9), canary+"\r\n\r\n") },
		"cut short": func(n *fakenet.Network) netip.AddrPort {
			return n.Raw(fakenet.Any(9), "HTTP/1.1 404 Not Found\r\nContent-Length: 999\r\n\r\n"+body)
		},
		"speaks first": func(n *fakenet.Network) netip.AddrPort {
			return n.TCP(fakenet.Any(9), func(c net.Conn) { _, _ = io.WriteString(c, canary); _, _ = c.Read(make([]byte, 1)) })
		},
	} {
		n := fakenet.New(t)
		setLiveAlias(n.Resolver(), []string{"127.0.0.2"}, bucket)
		n.Resolver().Set(target, dns.TypeTXT, fakenet.Records(`TXT "`+canary+`"`))
		n.Forward(fakenet.On(2, 80), start(n))
		res := dangling(t, n)
		slog.Info("result", "result", res) // What a careless caller would log.
		if text := canonical(res); strings.Contains(text, canary) {
			t.Errorf("%s: %s", name, text)
		}
		if name == "match" {
			want(t, res, recipes.Exposed, recipes.ReasonServiceSaysUnclaimed)
		}
	}
	time.Sleep(50 * time.Millisecond) // For goroutines of the transport that still have something to log.
	log.SetOutput(io.Discard)
	slog.SetDefault(slog.New(slog.DiscardHandler))
	if strings.Contains(logged.String(), canary) {
		t.Errorf("log: %s", logged.String())
	}
	if !strings.Contains(logged.String(), "service_says_unclaimed") {
		t.Error("the log was not captured")
	}
}

func TestDanglingParameters(t *testing.T) {
	for _, tt := range []struct{ name, params, canonical string }{ // An empty canonical form means rejected.
		{"empty object", `{}`, `{}`},
		{"space", " {\n} ", `{}`},
		{"any member", `{"port":80}`, ""},
		{"service", `{"service":"aws-s3"}`, ""},
		{"null member", `{"port":null}`, ""},
		{"null", `null`, ""},
		{"list", `[]`, ""},
		{"text", `"x"`, ""},
		{"two values", `{}{}`, ""},
		{"not JSON", `{`, ""},
		{"empty", ``, ""},
		{"too long", `{` + strings.Repeat(" ", 5000) + `}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) { checkParams(t, "dns.dangling_cname", tt.params, tt.canonical) })
	}
	checkTargets(t, "dns.dangling_cname", `{}`)
}
