package recipes

import (
	"context"
	"encoding/base64"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

const (
	challengeLabel  = "_quittance-challenge."
	challengePrefix = "quittance-challenge="
	maxNameServers  = 4
	// maxServerAddresses bounds the queries when name servers have many addresses each.
	maxServerAddresses = 16
)

// ownershipDNSTXTv1 observes whether the authoritative name servers publish the challenge value
// (recipes.md, section 2). For this recipe "exposed" means "published".
type ownershipDNSTXTv1 struct{}

type ownershipDNSTXTParams struct {
	Domain   string `json:"domain"`
	Expected string `json:"expected"`
}

func (ownershipDNSTXTv1) ID() string   { return "ownership.dns_txt" }
func (ownershipDNSTXTv1) Version() int { return 1 }

func (ownershipDNSTXTv1) Reasons() []Reason {
	return []Reason{ReasonValuePublished, ReasonValueAbsent, ReasonAuthoritativeDisagreement, ReasonResolverFailure}
}

func (ownershipDNSTXTv1) parse(data []byte) (ownershipDNSTXTParams, error) {
	var p ownershipDNSTXTParams
	if err := decodeStrict(data, &p); err != nil {
		return p, err
	}
	if err := checkTarget("domain", p.Domain); err != nil {
		return p, err
	}
	if !netguard.ValidHostname(challengeLabel + p.Domain) {
		return p, &ParamError{"domain", "is too long for the challenge record"}
	}
	value, ok := strings.CutPrefix(p.Expected, challengePrefix)
	random, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if !ok || err != nil || len(random) != 32 || len(value) != 43 {
		return p, &ParamError{"expected", "must be " + challengePrefix + " followed by 32 bytes in base64url without padding"}
	}
	return p, nil
}

func (r ownershipDNSTXTv1) CanonicalParams(params []byte) ([]byte, error) {
	p, err := r.parse(params)
	if err != nil {
		return nil, err
	}
	return encodeCanonical(p)
}

func (r ownershipDNSTXTv1) Run(ctx context.Context, env *Env, target string, params []byte) (Result, error) {
	p, err := r.parse(params)
	if err != nil {
		return Result{}, err
	}
	if target != p.Domain {
		return Result{}, &ParamError{"target", "must be the domain in the parameters"}
	}
	return env.run(ctx, func(ctx context.Context, res *Result) { observeChallenge(ctx, env, res, p) }), nil
}

func observeChallenge(ctx context.Context, env *Env, res *Result, p ownershipDNSTXTParams) {
	name := challengeLabel + p.Domain
	zone, servers := findZone(ctx, env, res, name)
	res.Facts.Zone = zone
	facts := serverAddresses(ctx, env, servers)

	var wg sync.WaitGroup
	for i := range facts {
		wg.Go(func() {
			f := &facts[i]
			answer, err := env.guard.QueryAuthority(ctx, f.Address, name, netguard.TypeTXT)
			if len(answer.CNAMEs) == 0 {
				f.TXTRecords = len(answer.TXT)
			}
			switch {
			case err != nil:
				f.Result = "no_answer"
			case answer.Status != netguard.StatusFound && answer.Status != netguard.StatusNoData && answer.Status != netguard.StatusNXDomain:
				f.Result = "no_answer"
			case !answer.Authoritative:
				f.Result = "not_authoritative"
			case len(answer.CNAMEs) > 0:
				// The records behind an alias are those of another name, which someone else may control: a
				// wildcard or dangling CNAME must not let its target prove this domain.
				f.Result = "alias"
			case slices.Contains(answer.TXT, p.Expected):
				f.Result = "match"
			default:
				f.Result = "no_match"
			}
		})
	}
	wg.Wait()
	res.Facts.NameServers = facts

	has := func(result string) bool {
		return slices.ContainsFunc(facts, func(f NameServerFact) bool { return f.Result == result })
	}
	switch match, noMatch := has("match"), has("no_match") || has("alias"); {
	case match && noMatch:
		res.conclude(Inconclusive, ReasonAuthoritativeDisagreement)
	case match:
		res.conclude(Exposed, ReasonValuePublished)
	case noMatch:
		res.conclude(NotExposed, ReasonValueAbsent)
	default:
		res.conclude(Inconclusive, ReasonResolverFailure)
	}
}

// findZone walks from name towards the root until a name has NS records. If the resolver fails on the way
// it finds nothing: a zone further up would not be the closest one.
func findZone(ctx context.Context, env *Env, res *Result, name string) (string, []string) {
	for {
		answer, err := env.guard.Resolver().Query(ctx, name, netguard.TypeNS)
		if err != nil {
			return "", nil
		}
		res.Control.Resolver, res.Control.Resolved = answer.Server.String(), true
		// Behind an alias are the name servers of another zone.
		if len(answer.NameServers) > 0 && len(answer.CNAMEs) == 0 {
			return name, answer.NameServers
		}
		if name == "." {
			return "", nil
		}
		_, parent, found := strings.Cut(name, ".")
		if !found {
			parent = "."
		}
		name = parent
	}
}

// serverAddresses returns one fact per address to query. Addresses that the guard denies are left out.
func serverAddresses(ctx context.Context, env *Env, servers []string) []NameServerFact {
	slices.Sort(servers)
	servers = slices.Compact(servers)
	servers = servers[:min(len(servers), maxNameServers)]
	addrs := make([][]netip.Addr, len(servers))
	var wg sync.WaitGroup
	for i, server := range servers {
		wg.Go(func() {
			// A name server that cannot be resolved is one that does not answer.
			if resolution, err := env.guard.Resolve(ctx, server); err == nil {
				addrs[i] = selectAddresses(resolution.Allowed)
			}
		})
	}
	wg.Wait()

	var facts []NameServerFact
	seen := map[netip.Addr]bool{}
	// One address of each server at a time, so that the bound does not cut off a whole server.
	for round := range maxAddresses {
		for i, server := range servers {
			if round < len(addrs[i]) && !seen[addrs[i][round]] && len(facts) < maxServerAddresses {
				seen[addrs[i][round]] = true
				facts = append(facts, NameServerFact{Name: server, Address: addrs[i][round]})
			}
		}
	}
	return facts
}
