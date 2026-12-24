package recipes_test

import (
	"testing"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

// Security audit, phase 5A. Some resolvers answer every AAAA query themselves with an empty NOERROR, to switch IPv6
// off. Their A answers are right: the alias is there and its end does not exist. The empty AAAA answer must not turn
// a real exposure into not_exposed.
func TestAuditEmptyAAAAAnswersDoNotHideADanglingAlias(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"shop.azurewebsites.net", "shop.us-east-1.elasticbeanstalk.com", "www.gone.net"} {
		t.Run(end, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			s := n.Resolver()
			zones(s, "net")
			s.Set(target, dns.TypeA, fakenet.DNSReply{Rcode: dns.RcodeNameError, Answer: chainRecords(end)})
			s.Set(target, dns.TypeAAAA, fakenet.NoData())
			s.Set(end, dns.TypeA, fakenet.NXDomain())
			s.Set(end, dns.TypeAAAA, fakenet.NoData())
			res := dangling(t, n)
			if res.Outcome == recipes.NotExposed {
				t.Errorf("%s (%s) although the A answers say NXDOMAIN for %s", res.Outcome, res.OutcomeReason, end)
			}
		})
	}
}

// The evidence must name a resolver that showed the alias, not one that said there is no such name.
func TestAuditResolverFactNamesTheOneThatShowedTheAlias(t *testing.T) {
	t.Parallel()
	const end = "shop.azurewebsites.net"
	n := fakenet.New(t)
	first, second := n.StartResolver(), n.StartResolver()
	first.Set(target, dns.TypeA, fakenet.NXDomain())
	first.Set(target, dns.TypeAAAA, fakenet.ServFail())
	setAlias(second, end)
	env := n.Env(fakenet.EnvOptions{Guard: n.Guard(first.Addr(), second.Addr())})
	res := run(t, env, "dns.dangling_cname", `{}`)
	want(t, res, recipes.Exposed, recipes.ReasonServiceNameNotFound)
	if got := res.Control.Resolver; got != second.Addr().String() {
		t.Errorf("control.resolver is %s, which answered NXDOMAIN without an alias; %s showed the alias", got, second.Addr())
	}
}
