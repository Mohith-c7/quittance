package recipes

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/publicsuffix"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

const (
	// maxServiceAddresses bounds the connection attempts for the one request to a hosting service.
	maxServiceAddresses = 4
	maxServiceBodyBytes = 64 << 10
	serviceHTTPPort     = 80
)

// hostingService is a row of the table in recipes.md, section 6.4. Rows change only with the version of the
// recipe.
type hostingService struct {
	id   string
	form *regexp.Regexp
	// asked says that the sign of an unclaimed name is an HTTP answer. Otherwise it is that the name does not
	// exist.
	asked bool
}

const awsRegion = `[a-z]{2}(?:-[a-z]+)+-[0-9]+`

var hostingServices = []hostingService{
	{"aws-s3", regexp.MustCompile(`^(?:.+\.)?s3(?:\.` + awsRegion + `|\.dualstack\.` + awsRegion + `|-` + awsRegion +
		`|-website[.-]` + awsRegion + `)?\.amazonaws\.com$`), true},
	{"aws-elastic-beanstalk", regexp.MustCompile(`^[^.]+\.` + awsRegion + `\.elasticbeanstalk\.com$`), false},
	{"azure-app-service", regexp.MustCompile(`^[^.]+\.azurewebsites\.net$`), false},
}

// Error codes of Amazon S3, in the forms of its XML and HTML answers.
var (
	bucketMissing = s3Codes("NoSuchBucket")
	bucketExists  = s3Codes("NoSuchKey")
)

func s3Codes(codes ...string) (forms [][]byte) {
	for _, code := range codes {
		forms = append(forms, []byte("<Code>"+code+"</Code>"), []byte("<li>Code: "+code+"</li>"))
	}
	return forms
}

func containsAny(body []byte, forms [][]byte) bool {
	return slices.ContainsFunc(forms, func(form []byte) bool { return bytes.Contains(body, form) })
}

// dnsDanglingCNAMEv1 observes whether the target is an alias that leads to nothing (recipes.md, section 6).
type dnsDanglingCNAMEv1 struct{}

func (dnsDanglingCNAMEv1) ID() string   { return "dns.dangling_cname" }
func (dnsDanglingCNAMEv1) Version() int { return 1 }

func (dnsDanglingCNAMEv1) Reasons() []Reason {
	return []Reason{
		ReasonResolverFailure, ReasonNameNotFound, ReasonNoAlias, ReasonServiceNameNotFound, ReasonAliasWithinDomain,
		ReasonAliasTargetExists, ReasonAliasDomainNotFound, ReasonAliasTargetNotFound, ReasonVantageError,
		// Of the HTTP request, section 6.5.
		ReasonServiceSaysUnclaimed, ReasonServiceNameInUse, ReasonServiceAnswerUnclear, ReasonRateLimited, ReasonServerError,
		ReasonServiceUnreachable,
	}
}

func (dnsDanglingCNAMEv1) CanonicalParams(params []byte) ([]byte, error) {
	var none struct{}
	if err := decodeStrict(params, &none); err != nil {
		return nil, err
	}
	return encodeCanonical(none)
}

func (r dnsDanglingCNAMEv1) Run(ctx context.Context, env *Env, target string, params []byte) (Result, error) {
	if _, err := r.CanonicalParams(params); err != nil {
		return Result{}, err
	}
	if err := checkTarget("target", target); err != nil {
		return Result{}, err
	}
	return env.run(ctx, func(ctx context.Context, res *Result) { observeAlias(ctx, env, res, target) }), nil
}

// undetermined is the conclusion if a step failed. If the job has ended, that is the cause, and nothing was learnt
// about the resolver or the service.
func undetermined(ctx context.Context, reason Reason) (Outcome, Reason) {
	if jobEnded(ctx) {
		reason = ReasonVantageError
	}
	return Inconclusive, reason
}

// aliasVerdict is what is known about one chain of aliases.
type aliasVerdict struct {
	chain                               []string
	resolver                            string // the one that showed the chain
	outcome                             Outcome
	reason                              Reason
	missingName, missingDomain, service string
	// asks is the name in the chain whose service has to be asked, as long as that is what decides.
	asks string
}

func observeAlias(ctx context.Context, env *Env, res *Result, target string) {
	answers, complete := env.lookUp(ctx, target)
	if len(answers) > 0 {
		res.Control.Resolver, res.Control.Resolved = answers[0].Server.String(), true
	}
	// The two answers can show different chains, if the alias is weighted or was just changed. Each is judged.
	var verdicts []aliasVerdict
	for _, a := range answers {
		chain := printable(a.CNAMEs)
		if len(chain) > 0 && !slices.ContainsFunc(verdicts, func(v aliasVerdict) bool { return slices.Equal(v.chain, chain) }) {
			v := aliasVerdict{chain: chain, resolver: a.Server.String()}
			v.judge(ctx, env, target, answers)
			verdicts = append(verdicts, v)
		}
	}
	if len(verdicts) == 0 {
		switch existence(answers, complete) {
		case nameMissing:
			res.conclude(NotExposed, ReasonNameNotFound)
		case nameExists:
			res.conclude(NotExposed, ReasonNoAlias)
		default:
			res.conclude(undetermined(ctx, ReasonResolverFailure))
		}
	} else {
		if !slices.ContainsFunc(verdicts, func(v aliasVerdict) bool { return v.outcome == Exposed }) {
			env.askService(ctx, res, target, verdicts)
		}
		res.concludeAliases(verdicts)
	}
	if res.Outcome == NotExposed && !complete {
		res.conclude(undetermined(ctx, ReasonResolverFailure)) // The answer that is missing may show another alias.
	}
}

// concludeAliases applies the rule for two chains: exposed if one is, not exposed only if both are not. If both have
// the same outcome, the one whose service was asked goes first, because the facts of the request belong to it.
func (r *Result) concludeAliases(verdicts []aliasVerdict) {
	rank := func(v aliasVerdict) int {
		n := 4
		switch v.outcome {
		case Exposed:
			n = 0
		case Inconclusive:
			n = 2
		}
		if v.asks == "" {
			n++
		}
		return n
	}
	decisive := slices.MinFunc(verdicts, func(a, b aliasVerdict) int { return cmp.Compare(rank(a), rank(b)) })
	r.Control.Resolver = decisive.resolver
	r.Facts.Aliases, r.Facts.Service = decisive.chain, decisive.service
	r.Facts.MissingName, r.Facts.MissingDomain = decisive.missingName, decisive.missingDomain
	for _, v := range verdicts {
		if !slices.Equal(v.chain, decisive.chain) {
			r.Facts.OtherAliases = v.chain
		}
	}
	r.conclude(decisive.outcome, decisive.reason)
}

// judge decides about the chain by the DNS, or notes that a service has to be asked.
func (v *aliasVerdict) judge(ctx context.Context, env *Env, target string, answers []netguard.Answer) {
	if i := slices.IndexFunc(v.chain, func(name string) bool { return serviceOf(name) != nil }); i >= 0 {
		v.service = serviceOf(v.chain[i]).id
	}
	end := v.chain[len(v.chain)-1]
	if !hasAddressOf(answers, end) {
		// The response code of a chain is that of its last name, but not every server keeps to that.
		direct, complete := env.lookUp(ctx, end)
		state := existence(direct, complete)
		if state == nameUnknown || slices.ContainsFunc(direct, func(a netguard.Answer) bool { return len(a.CNAMEs) > 0 }) {
			v.outcome, v.reason = undetermined(ctx, ReasonResolverFailure)
			return
		}
		if state == nameMissing {
			v.missingName = end
			v.classifyMissing(ctx, env, target)
			return
		}
	}
	if name := askedName(v.chain); name != "" {
		v.asks, v.service = name, serviceOf(name).id
		return
	}
	// Not a repair that was seen: a stranger may have created the name, and that would look the same.
	v.outcome, v.reason = Inconclusive, ReasonAliasTargetExists
}

// askedName returns the first name in the chain that belongs to a service whose sign is an HTTP answer.
func askedName(chain []string) string {
	for _, name := range chain {
		if s := serviceOf(name); s != nil && s.asked {
			return name
		}
	}
	return ""
}

// lookUp asks for the A and the AAAA records of a name and returns the conclusive answers, A first. complete says
// that there are two.
func (e *Env) lookUp(ctx context.Context, name string) (answers []netguard.Answer, complete bool) {
	types := []netguard.RecordType{netguard.TypeA, netguard.TypeAAAA}
	results, failed := make([]netguard.Answer, len(types)), make([]bool, len(types))
	var wg sync.WaitGroup
	for i, t := range types {
		wg.Go(func() {
			answer, err := e.guard.Resolver().Query(ctx, name, t)
			results[i], failed[i] = answer, err != nil
		})
	}
	wg.Wait()
	for i, answer := range results {
		if !failed[i] {
			answers = append(answers, answer)
		}
	}
	return answers, len(answers) == len(types)
}

type nameState int

const (
	nameUnknown nameState = iota
	nameMissing
	nameExists
)

// existence says whether a name exists. An address proves that it does. Without one it takes two answers that agree:
// some resolvers answer every AAAA query with an empty NOERROR, which must not outweigh an NXDOMAIN.
func existence(answers []netguard.Answer, complete bool) nameState {
	missing := 0
	for _, a := range answers {
		if len(a.Addrs) > 0 {
			return nameExists
		}
		if a.Status == netguard.StatusNXDomain {
			missing++
		}
	}
	switch {
	case complete && missing == 0:
		return nameExists
	case complete && missing == len(answers):
		return nameMissing
	}
	return nameUnknown
}

// printable writes the root of the DNS as a dot instead of nothing.
func printable(names []string) []string {
	out := slices.Clone(names)
	for i, name := range out {
		if name == "" {
			out[i] = "."
		}
	}
	return out
}

func hasAddressOf(answers []netguard.Answer, end string) bool {
	return slices.ContainsFunc(answers, func(a netguard.Answer) bool {
		names := printable(a.CNAMEs)
		return len(a.Addrs) > 0 && len(names) > 0 && names[len(names)-1] == end
	})
}

func serviceOf(name string) *hostingService {
	name = hostTail(name)
	for i := range hostingServices {
		if hostingServices[i].form.MatchString(name) {
			return &hostingServices[i]
		}
	}
	return nil
}

// hostTail returns the labels of a name after the last one that contains an escaped byte. Without it, the single
// label "a.example" of the name a\.example.com would pass for two, and the name for one below example.com.
func hostTail(name string) string {
	start, plain := 0, true
	for i := 0; i < len(name); i++ {
		switch name[i] {
		case '\\':
			plain = false
			if i+1 < len(name) && name[i+1] >= '0' && name[i+1] <= '9' {
				i += 3 // \DDD
			} else {
				i++ // \X
			}
		case '.':
			if !plain {
				start, plain = i+1, true
			}
		}
	}
	if !plain {
		return ""
	}
	return name[start:]
}

// classifyMissing applies the table of section 6.3 to an alias whose end does not exist.
func (v *aliasVerdict) classifyMissing(ctx context.Context, env *Env, target string) {
	if s := serviceOf(v.missingName); s != nil && !s.asked {
		v.service = s.id
		v.outcome, v.reason = Exposed, ReasonServiceNameNotFound
		return
	}
	tail := hostTail(v.missingName)
	// An error means that the target has no domain of its own, so the name cannot be in it.
	if own, err := publicsuffix.EffectiveTLDPlusOne(target); err == nil && (tail == own || strings.HasSuffix(tail, "."+own)) {
		v.outcome, v.reason = NotExposed, ReasonAliasWithinDomain
		if len(v.chain) > 1 {
			// The names before the end exist. Whoever took one of them can point it at a missing name in this domain.
			v.outcome, v.reason = Inconclusive, ReasonAliasTargetExists
		}
		return
	}
	if domain, suffix, ok := registrableDomain(tail); ok {
		missing := map[string]bool{}
		for _, name := range []string{suffix, domain} {
			answer, err := env.guard.Resolver().Query(ctx, name, netguard.TypeNS)
			if err != nil {
				v.outcome, v.reason = undetermined(ctx, ReasonResolverFailure)
				return
			}
			// Behind an alias, NXDOMAIN is about the last name of the chain. The name itself exists: it has the alias.
			missing[name] = answer.Status == netguard.StatusNXDomain && len(answer.CNAMEs) == 0
		}
		if !missing[suffix] && missing[domain] {
			v.missingDomain = domain
			v.outcome, v.reason = Exposed, ReasonAliasDomainNotFound
			return
		}
	}
	v.outcome, v.reason = Exposed, ReasonAliasTargetNotFound
}

// registrableDomain returns the name that somebody registered, or could, to own a host name, and the public
// suffix above it. Only suffixes of registries count: github.io is a suffix too, but it is a domain that belongs
// to somebody.
func registrableDomain(name string) (domain, suffix string, ok bool) {
	for above := name; ; {
		suffix, _ = publicsuffix.PublicSuffix(above)
		// Asked about a longer name, the package can call a private suffix one of ICANN: for
		// dualstack.us-east-1.amazonaws.com it does. Asked about the suffix itself, it says what the list says.
		if _, icann := publicsuffix.PublicSuffix(suffix); icann {
			break
		}
		_, parent, found := strings.Cut(suffix, ".")
		if !found {
			// The list can have rules below a top-level domain only: *.ck, and !www.ck as an exception to it.
			if _, icann := publicsuffix.PublicSuffix("x." + suffix); icann {
				break
			}
			return "", "", false // The top-level domain is not on the list.
		}
		above = parent
	}
	rest, found := strings.CutSuffix(name, "."+suffix)
	if !found {
		return "", "", false // The name is itself a suffix.
	}
	domain = rest[strings.LastIndexByte(rest, '.')+1:] + "." + suffix
	return domain, suffix, netguard.ValidHostname(domain)
}

// askService sends the one request of section 6.5, if a chain leads to a service that has to be asked, and gives
// its result to every such chain. One request is enough for two chains, because the service goes by the host name.
func (e *Env) askService(ctx context.Context, res *Result, target string, verdicts []aliasVerdict) {
	first := slices.IndexFunc(verdicts, func(v aliasVerdict) bool { return v.asks != "" })
	if first < 0 {
		return
	}
	outcome, reason := e.requestSite(ctx, res, target, serviceOf(verdicts[first].asks), verdicts)
	for i := range verdicts {
		if verdicts[i].asks != "" {
			verdicts[i].outcome, verdicts[i].reason = outcome, reason
		}
	}
}

// requestSite looks up the target again and sends the request to an address to which a chain through the service
// leads. Other addresses of the target belong to other hosts, whose answers say nothing about the service.
func (e *Env) requestSite(ctx context.Context, res *Result, target string, s *hostingService, verdicts []aliasVerdict) (Outcome, Reason) {
	answers, _ := e.lookUp(ctx, target)
	var found []netip.Addr
	for _, a := range answers {
		chain := printable(a.CNAMEs)
		name := askedName(chain)
		switch {
		case name != "" && slices.ContainsFunc(verdicts, func(v aliasVerdict) bool { return v.asks == name }):
			// What follows the name of the service is the provider's business and may vary.
			found = append(found, a.Addrs...)
		case len(chain) > 0 && !slices.ContainsFunc(verdicts, func(v aliasVerdict) bool { return slices.Equal(v.chain, chain) }):
			return undetermined(ctx, ReasonResolverFailure) // The records changed, and nobody has judged this chain.
		}
	}
	reason := ReasonServiceUnreachable
	addrs := res.recordAddresses(e.guard.Judge(found)) // IPv4 comes first in their order.
	for i, addr := range addrs[:min(len(addrs), maxServiceAddresses)] {
		r, connected := e.probeService(ctx, target, s, netip.AddrPortFrom(addr, serviceHTTPPort))
		result := AddressResult{Address: addr, Outcome: r.outcome, Reason: r.reason, HTTP: r.http}
		if connected {
			res.Facts.PerAddress = []AddressResult{result}
			return r.outcome, r.reason
		}
		res.Facts.PerAddress = append(res.Facts.PerAddress, result)
		if i == 0 || r.reason == ReasonServiceUnreachable {
			reason = r.reason // An error of this machine is the reason only if there was no other.
		}
		if jobEnded(ctx) {
			break
		}
	}
	return undetermined(ctx, reason)
}

// probeService sends the request to one address. connected is false if there was no connection to send it on, so
// that another address may be tried.
func (e *Env) probeService(ctx context.Context, target string, s *hostingService, addr netip.AddrPort) (r probeResult, connected bool) {
	unanswered := func() probeResult {
		if jobEnded(ctx) {
			return probeResult{outcome: Inconclusive, reason: ReasonVantageError}
		}
		return probeResult{outcome: Inconclusive, reason: ReasonServiceUnreachable}
	}
	resp, err := e.get(ctx, addr, target, "http", "/", maxServiceBodyBytes)
	if err != nil {
		r = unanswered()
		var dialErr *netguard.DialError
		if !errors.As(err, &dialErr) {
			return r, true
		}
		if dialErr.Failure == netguard.DialOther {
			r.reason = ReasonVantageError
		}
		return r, false
	}
	defer func() { _ = resp.Body.Close() }() // Nothing depends on the rest of the body.

	r.http = httpFacts(resp)
	switch code := resp.StatusCode; {
	case code == http.StatusNotFound:
		body, err := io.ReadAll(resp.Body)
		truncated := errors.Is(err, netguard.ErrResponseTooLarge)
		if err != nil && !truncated {
			facts := r.http
			r = unanswered()
			r.http = facts
			return r, true
		}
		missing, exists := containsAny(body, bucketMissing), containsAny(body, bucketExists)
		r.http.Body = &BodyFacts{
			Length: len(body), SHA256: hexSHA256(body), Truncated: truncated, MatcherID: s.id, Matched: missing,
		}
		switch {
		case missing && !exists:
			r.outcome, r.reason = Exposed, ReasonServiceSaysUnclaimed
		case exists && !missing:
			r.outcome, r.reason = Inconclusive, ReasonServiceNameInUse // By whom, nobody can see.
		default:
			r.outcome, r.reason = Inconclusive, ReasonServiceAnswerUnclear
		}
	case code >= 200 && code <= 399, code == http.StatusUnauthorized, code == http.StatusForbidden:
		r.outcome, r.reason = Inconclusive, ReasonServiceNameInUse
	case code == http.StatusTooManyRequests:
		r.outcome, r.reason = Inconclusive, ReasonRateLimited
	case code >= 400 && code <= 499:
		r.outcome, r.reason = Inconclusive, ReasonServiceAnswerUnclear
	case code >= 500 && code <= 599:
		r.outcome, r.reason = Inconclusive, ReasonServerError
	default:
		r.outcome, r.reason = Inconclusive, ReasonServiceUnreachable // Not a status of a final answer.
	}
	return r, true
}
