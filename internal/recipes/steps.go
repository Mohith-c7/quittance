package recipes

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// maxAddresses bounds the addresses that are checked, and those that are recorded as denied. Load balancers
// with both families commonly return 8 of each.
const maxAddresses = 16

// probeResult is what a recipe found at one address.
type probeResult struct {
	outcome Outcome
	reason  Reason
	http    *HTTPFacts
	cert    *CertificateFacts
	// connectTimedOut asks for the path control, which then decides outcome and reason.
	connectTimedOut bool
}

// addressReasons returns the reasons that every recipe with checkAddresses can give: those of section 1.1, and those of
// connections that were not made.
func addressReasons() []Reason {
	return []Reason{
		ReasonNonPublicAddress, ReasonNameNotFound, ReasonNoAddress, ReasonResolverFailure, ReasonTooManyAddresses,
		ReasonConnectionRefused, ReasonFiltered, ReasonHostUnreachable, ReasonAddressFamilyUnavailable,
	}
}

// checkAddresses performs the steps that sections 1.1 and 1.2 share: it resolves the target, probes every
// allowed address, controls the path where a connection timed out, and combines the results.
func (e *Env) checkAddresses(ctx context.Context, res *Result, target string, port int, controlPorts []int,
	probe func(ctx context.Context, addr netip.AddrPort) probeResult) {
	resolution, err := e.guard.Resolve(ctx, target)
	if err != nil {
		// Not reached: the target was validated and the job has a deadline.
		res.conclude(Inconclusive, ReasonResolverFailure)
		return
	}
	if resolution.Resolver.IsValid() {
		res.Control.Resolver, res.Control.Resolved = resolution.Resolver.String(), true
	}
	addrs := res.recordAddresses(resolution.Allowed, resolution.Denied)

	switch {
	case resolution.Status == netguard.ResolveNameNotFound:
		res.conclude(NotExposed, ReasonNameNotFound)
		return
	case resolution.Status == netguard.ResolveNoAddress:
		res.conclude(NotExposed, ReasonNoAddress)
		return
	case resolution.Status != netguard.ResolveFound, len(addrs) == 0 && resolution.Incomplete:
		res.conclude(Inconclusive, ReasonResolverFailure)
		return
	case len(addrs) == 0:
		res.conclude(NotExposed, ReasonNonPublicAddress)
		return
	}

	// In parallel, so that several addresses that do not answer fit into the time of one job.
	endpoint := sync.OnceValue(func() endpointFamilies { return e.endpointAccepts(ctx) })
	results := make([]AddressResult, len(addrs))
	controls := make([][]ControlPortFact, len(addrs))
	endpointUsed := make([]bool, len(addrs))
	var wg sync.WaitGroup
	for i, addr := range addrs {
		wg.Go(func() {
			r := probe(ctx, netip.AddrPortFrom(addr, uint16(port)))
			if r.connectTimedOut {
				r.outcome, r.reason = Inconclusive, ReasonHostUnreachable
				var answered bool
				controls[i], answered = e.controlPath(ctx, addr, controlPorts)
				if !answered && e.controlEndpoint != "" {
					endpointUsed[i] = true
					// Only the same family: IPv4 may work where every IPv6 packet is lost, and the other way round.
					answered = endpoint().accepts(addr)
				}
				if answered {
					r.outcome, r.reason = NotExposed, ReasonFiltered
				}
			}
			results[i] = AddressResult{Address: addr, Outcome: r.outcome, Reason: r.reason, HTTP: r.http, Certificate: r.cert}
		})
	}
	wg.Wait()

	res.Facts.PerAddress = results
	res.Facts.ControlPorts = slices.Concat(controls...)
	if slices.Contains(endpointUsed, true) {
		families, reachable := endpoint(), true
		for i, used := range endpointUsed {
			reachable = reachable && (!used || families.accepts(addrs[i]))
		}
		res.Control.EndpointReachable = &reachable
		res.Control.EndpointFamilies = families.names()
	}
	res.conclude(combine(results))
	switch {
	case res.Outcome != NotExposed:
	case resolution.Incomplete:
		// The name may have addresses of the other family that nobody looked at.
		res.conclude(Inconclusive, ReasonResolverFailure)
	case res.Facts.UncheckedAddresses > 0:
		res.conclude(Inconclusive, ReasonTooManyAddresses)
	}
}

// recordAddresses notes what a name resolved to and returns the addresses that may be contacted, at most
// maxAddresses.
func (r *Result) recordAddresses(allowed, denied []netip.Addr) []netip.Addr {
	addrs := selectAddresses(allowed)
	r.Facts.Addresses = addrs
	r.Facts.UncheckedAddresses = len(allowed) - len(addrs)
	r.Facts.DeniedAddresses = selectAddresses(denied)
	return addrs
}

// selectAddresses takes the first addresses of each family alternately, so that a long list of one family
// does not hide the other, and sorts them so that the order of a DNS answer does not show in the result.
func selectAddresses(addrs []netip.Addr) []netip.Addr {
	var v4, v6 []netip.Addr
	for _, a := range addrs {
		if a.Is4() {
			v4 = append(v4, a)
		} else {
			v6 = append(v6, a)
		}
	}
	var out []netip.Addr
	for i := 0; len(out) < maxAddresses && (i < len(v4) || i < len(v6)); i++ {
		if i < len(v4) {
			out = append(out, v4[i])
		}
		if i < len(v6) && len(out) < maxAddresses {
			out = append(out, v6[i])
		}
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return out
}

// combine applies the rule for several addresses: exposed if any is, not exposed only if all are not. The
// reason is that of the first address with the combined outcome. The one exception is a certificate that has a
// defect nobody watches: the reason of another address must not hide it.
func combine(results []AddressResult) (Outcome, Reason) {
	rank := map[Outcome]int{Exposed: 0, Inconclusive: 1, NotExposed: 2}
	first := slices.MinFunc(results, func(a, b AddressResult) int { return cmp.Compare(rank[a.Outcome], rank[b.Outcome]) })
	if first.Outcome == NotExposed && slices.ContainsFunc(results, func(r AddressResult) bool { return r.Reason == ReasonWatchedDefectAbsent }) {
		return NotExposed, ReasonWatchedDefectAbsent
	}
	return first.Outcome, first.Reason
}

// connect opens a connection within the connect timeout. timedOut is set only if this attempt timed out,
// not if the job ran out of time or was cancelled.
func (e *Env) connect(ctx context.Context, addr netip.AddrPort) (failure netguard.DialFailure, timedOut, ok bool) {
	dialCtx, cancel := context.WithTimeout(ctx, e.timeouts.Connect)
	defer cancel()
	conn, err := e.guard.DialTCP(dialCtx, addr)
	if err == nil {
		_ = conn.Close() // The connection itself was the observation.
		return 0, false, true
	}
	failure = dialFailure(err)
	return failure, failure == netguard.DialTimeout && ctx.Err() == nil, false
}

func dialFailure(err error) netguard.DialFailure {
	var dialErr *netguard.DialError
	if errors.As(err, &dialErr) {
		return dialErr.Failure
	}
	return netguard.DialOther
}

// connectFailed is the result for an address to which no connection could be made. timedOut must be false if the
// job ended, because nothing was learnt then.
func connectFailed(failure netguard.DialFailure, timedOut bool) probeResult {
	switch {
	case timedOut:
		return probeResult{connectTimedOut: true}
	case failure == netguard.DialRefused:
		return probeResult{outcome: NotExposed, reason: ReasonConnectionRefused}
	case failure == netguard.DialUnreachable:
		return probeResult{outcome: Inconclusive, reason: ReasonHostUnreachable}
	case failure == netguard.DialNoFamily:
		return probeResult{outcome: Inconclusive, reason: ReasonAddressFamilyUnavailable}
	}
	return probeResult{outcome: Inconclusive, reason: ReasonVantageError}
}

// controlPath tries the control ports of the address. An accepted or refused connection is an answer.
func (e *Env) controlPath(ctx context.Context, addr netip.Addr, ports []int) ([]ControlPortFact, bool) {
	facts := make([]ControlPortFact, len(ports))
	var wg sync.WaitGroup
	for i, port := range ports {
		wg.Go(func() {
			result := "no_answer"
			failure, _, ok := e.connect(ctx, netip.AddrPortFrom(addr, uint16(port)))
			switch {
			case ok:
				result = "accepted"
			case failure == netguard.DialRefused:
				result = "refused"
			}
			facts[i] = ControlPortFact{Address: addr, Port: uint16(port), Result: result}
		})
	}
	wg.Wait()
	return facts, slices.ContainsFunc(facts, func(f ControlPortFact) bool { return f.Result != "no_answer" })
}

// endpointFamilies says in which address families the operator's control endpoint accepts connections.
type endpointFamilies struct{ ipv4, ipv6 bool }

func (f endpointFamilies) accepts(addr netip.Addr) bool {
	if addr.Is4() {
		return f.ipv4
	}
	return f.ipv6
}

func (f endpointFamilies) names() []string {
	var names []string
	if f.ipv4 {
		names = append(names, "ipv4")
	}
	if f.ipv6 {
		names = append(names, "ipv6")
	}
	return names
}

// endpointAccepts tries the addresses of the control endpoint at once, so that one that does not answer
// does not use up the time of the others.
func (e *Env) endpointAccepts(ctx context.Context) endpointFamilies {
	var families endpointFamilies
	host, port, err := splitHostPort(e.controlEndpoint)
	if err != nil {
		return families // Not reached: NewEnv validated it.
	}
	resolution, err := e.guard.Resolve(ctx, host)
	if err != nil {
		return families
	}
	addrs := selectAddresses(resolution.Allowed)
	accepted := make([]bool, len(addrs))
	var wg sync.WaitGroup
	for i, addr := range addrs {
		wg.Go(func() { _, _, accepted[i] = e.connect(ctx, netip.AddrPortFrom(addr, port)) })
	}
	wg.Wait()
	for i, addr := range addrs {
		families.ipv4 = families.ipv4 || accepted[i] && addr.Is4()
		families.ipv6 = families.ipv6 || accepted[i] && !addr.Is4()
	}
	return families
}
