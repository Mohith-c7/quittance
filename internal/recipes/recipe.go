// Package recipes contains the check recipes: fixed methods for observing one thing about one host name
// from one vantage point. docs/architecture/recipes.md is the specification. Changing a method or an
// outcome table means a new version next to the old one, never a change to the old one.
package recipes

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"time"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// Outcome is what an observation says about the condition a recipe looks for.
type Outcome string

const (
	Exposed      Outcome = "exposed"      // the condition was observed
	NotExposed   Outcome = "not_exposed"  // the condition is absent from this vantage point
	Inconclusive Outcome = "inconclusive" // something prevented a determination
)

// Reason is a code from the outcome tables in recipes.md.
type Reason string

const (
	// Resolution, section 1.1.
	ReasonNonPublicAddress Reason = "non_public_address"
	ReasonNameNotFound     Reason = "name_not_found"
	ReasonNoAddress        Reason = "no_address"
	ReasonResolverFailure  Reason = "resolver_failure"
	ReasonTooManyAddresses Reason = "too_many_addresses"

	// Connections, sections 1.2, 3 and 4.
	ReasonConnectionAccepted Reason = "connection_accepted"
	ReasonConnectionRefused  Reason = "connection_refused"
	ReasonFiltered           Reason = "filtered"
	ReasonHostUnreachable    Reason = "host_unreachable"
	// The vantage point has no route for the family of the address, so it did not observe the address.
	ReasonAddressFamilyUnavailable Reason = "address_family_unavailable"
	ReasonVantageError             Reason = "vantage_error"

	// ownership.dns_txt, section 2.
	ReasonValuePublished            Reason = "value_published"
	ReasonValueAbsent               Reason = "value_absent"
	ReasonAuthoritativeDisagreement Reason = "authoritative_disagreement"

	// http.path_exposed, section 4.
	ReasonContentMatched Reason = "content_matched"
	ReasonMarkerAbsent   Reason = "marker_absent"
	ReasonAccessDenied   Reason = "access_denied"
	ReasonNotFound       Reason = "not_found"
	ReasonRedirect       Reason = "redirect"
	ReasonStatusMismatch Reason = "status_mismatch"
	ReasonRateLimited    Reason = "rate_limited"
	ReasonServerError    Reason = "server_error"
	ReasonTLSError       Reason = "tls_error"
	ReasonProtocolError  Reason = "protocol_error"

	// tls.certificate, section 5.
	ReasonCertificateExpired      Reason = "certificate_expired"
	ReasonCertificateNameMismatch Reason = "certificate_name_mismatch"
	ReasonCertificateNotYetValid  Reason = "certificate_not_yet_valid"
	ReasonCertificateUntrusted    Reason = "certificate_untrusted"
	ReasonCertificateValid        Reason = "certificate_valid"
	ReasonWatchedDefectAbsent     Reason = "watched_defect_absent"
	ReasonValidityBoundary        Reason = "validity_boundary"

	// dns.dangling_cname, section 6.
	ReasonNoAlias              Reason = "no_alias"
	ReasonAliasTargetExists    Reason = "alias_target_exists"
	ReasonAliasTargetNotFound  Reason = "alias_target_not_found"
	ReasonAliasDomainNotFound  Reason = "alias_domain_not_found"
	ReasonAliasWithinDomain    Reason = "alias_within_domain"
	ReasonServiceNameNotFound  Reason = "service_name_not_found"
	ReasonServiceSaysUnclaimed Reason = "service_says_unclaimed"
	ReasonServiceNameInUse     Reason = "service_name_in_use"
	ReasonServiceAnswerUnclear Reason = "service_answer_unclear"
	ReasonServiceUnreachable   Reason = "service_unreachable"
)

// outcomes says which outcome each reason stands for. It is the same in all tables of recipes.md.
var outcomes = map[Reason]Outcome{
	ReasonNonPublicAddress: NotExposed, ReasonNameNotFound: NotExposed, ReasonNoAddress: NotExposed,
	ReasonResolverFailure: Inconclusive, ReasonTooManyAddresses: Inconclusive,

	ReasonConnectionAccepted: Exposed, ReasonConnectionRefused: NotExposed, ReasonFiltered: NotExposed,
	ReasonHostUnreachable: Inconclusive, ReasonAddressFamilyUnavailable: Inconclusive, ReasonVantageError: Inconclusive,

	ReasonValuePublished: Exposed, ReasonValueAbsent: NotExposed, ReasonAuthoritativeDisagreement: Inconclusive,

	ReasonContentMatched: Exposed, ReasonMarkerAbsent: NotExposed, ReasonAccessDenied: NotExposed, ReasonNotFound: NotExposed,
	ReasonRedirect: NotExposed, ReasonStatusMismatch: NotExposed, ReasonRateLimited: Inconclusive, ReasonServerError: Inconclusive,
	ReasonTLSError: Inconclusive, ReasonProtocolError: Inconclusive,

	ReasonCertificateExpired: Exposed, ReasonCertificateNameMismatch: Exposed, ReasonCertificateNotYetValid: Exposed,
	ReasonCertificateUntrusted: Exposed, ReasonCertificateValid: NotExposed, ReasonWatchedDefectAbsent: NotExposed,
	ReasonValidityBoundary: Inconclusive,

	ReasonNoAlias: NotExposed, ReasonAliasTargetExists: Inconclusive, ReasonAliasTargetNotFound: Exposed,
	ReasonAliasDomainNotFound: Exposed, ReasonAliasWithinDomain: NotExposed, ReasonServiceNameNotFound: Exposed,
	ReasonServiceSaysUnclaimed: Exposed, ReasonServiceNameInUse: Inconclusive, ReasonServiceAnswerUnclear: Inconclusive,
	ReasonServiceUnreachable: Inconclusive,
}

// OutcomeOf returns the outcome that a reason stands for, and false for a code that is in no table.
func OutcomeOf(r Reason) (Outcome, bool) {
	o, ok := outcomes[r]
	return o, ok
}

// Recipe is one version of one check.
type Recipe interface {
	ID() string
	Version() int
	// CanonicalParams validates parameters strictly and returns them in the one form that stands for them:
	// defaults filled in, members in a fixed order, lists sorted. Its error is a *ParamError.
	CanonicalParams(params []byte) ([]byte, error)
	// Reasons returns the reasons in the outcome table of this recipe, for the target and for each of its addresses.
	Reasons() []Reason
	// Run observes the target. Whatever goes wrong on the network is an outcome; the error is a *ParamError
	// and means that nothing was sent.
	Run(ctx context.Context, env *Env, target string, params []byte) (Result, error)
}

// ClockDependent is a recipe whose outcome depends on the clock of the vantage point. Observations of it are worth
// nothing if that clock is wrong by more than the tolerance, so the server refuses those that start longer than that
// before the lease of their job, or finish longer than that after their receipt (recipes.md, section 5.3).
type ClockDependent interface {
	Recipe
	ClockTolerance() time.Duration
}

// ParamError says why parameters or a target were rejected.
type ParamError struct{ Field, Problem string }

func (e *ParamError) Error() string { return e.Field + ": " + e.Problem }

// Result is everything that is kept from a run. It has no member for a body, for headers beyond those in
// HTTPFacts, or for the text of an error.
type Result struct {
	Outcome       Outcome   `json:"outcome"`
	OutcomeReason Reason    `json:"outcomeReason"`
	Control       Control   `json:"control"`
	Facts         Facts     `json:"facts"`
	Netguard      string    `json:"netguard"` // "enforced" or "relaxed"
	StartedAt     time.Time `json:"startedAt"`
	FinishedAt    time.Time `json:"finishedAt"`
}

// Control shows that the vantage point was in a position to observe.
type Control struct {
	Resolver string `json:"resolver,omitempty"` // the resolver that answered
	Resolved bool   `json:"resolved"`
	// EndpointReachable is absent if the operator's control endpoint was not needed or not configured. It is
	// true if the endpoint accepted a connection in every address family in which it was needed.
	EndpointReachable *bool `json:"endpointReachable,omitempty"`
	// EndpointFamilies lists the families, "ipv4" and "ipv6", in which the endpoint accepted a connection.
	EndpointFamilies []string `json:"endpointFamilies,omitempty"`
}

// Facts are the bounded, structured facts that recipes.md lists.
type Facts struct {
	Addresses []netip.Addr `json:"addresses,omitempty"`
	// UncheckedAddresses counts the public addresses beyond the bound, which nobody looked at.
	UncheckedAddresses int               `json:"uncheckedAddresses,omitempty"`
	DeniedAddresses    []netip.Addr      `json:"deniedAddresses,omitempty"`
	PerAddress         []AddressResult   `json:"perAddress,omitempty"`
	ControlPorts       []ControlPortFact `json:"controlPorts,omitempty"`

	// ownership.dns_txt
	Zone        string           `json:"zone,omitempty"`
	NameServers []NameServerFact `json:"nameServers,omitempty"`

	// dns.dangling_cname. Names are in the presentation format of the DNS.
	Aliases       []string `json:"aliases,omitempty"`       // the chain after the target that decided
	OtherAliases  []string `json:"otherAliases,omitempty"`  // the chain in the other answer, if it is another one
	MissingName   string   `json:"missingName,omitempty"`   // the end of the chain, if it does not exist
	MissingDomain string   `json:"missingDomain,omitempty"` // its registrable domain, if that is not in the DNS
	Service       string   `json:"service,omitempty"`       // the id of the hosting service in recipes.md, section 6.4
}

// AddressResult is the outcome for one address of the target.
type AddressResult struct {
	Address     netip.Addr        `json:"address"`
	Outcome     Outcome           `json:"outcome"`
	Reason      Reason            `json:"reason"`
	HTTP        *HTTPFacts        `json:"http,omitempty"`
	Certificate *CertificateFacts `json:"certificate,omitempty"`
}

// ControlPortFact is one connection attempt of the path control.
type ControlPortFact struct {
	Address netip.Addr `json:"address"`
	Port    uint16     `json:"port"`
	Result  string     `json:"result"` // "accepted", "refused" or "no_answer"
}

// NameServerFact is the answer of one authoritative name server.
type NameServerFact struct {
	Name    string     `json:"name"`
	Address netip.Addr `json:"address"`
	// Result is "match", "no_match", "alias", "not_authoritative" or "no_answer".
	Result string `json:"result"`
	// TXTRecords counts the records of the name itself, not those behind an alias.
	TXTRecords int `json:"txtRecords"`
}

// HTTPFacts is what is kept from a response.
type HTTPFacts struct {
	Status        int    `json:"status"`
	ContentType   string `json:"contentType,omitempty"`
	ContentLength string `json:"contentLength,omitempty"`
	Server        string `json:"server,omitempty"`
	// Of the redirect target only the scheme and the host are kept.
	LocationScheme string     `json:"locationScheme,omitempty"`
	LocationHost   string     `json:"locationHost,omitempty"`
	Body           *BodyFacts `json:"body,omitempty"`
	TLS            *TLSFacts  `json:"tls,omitempty"`
}

// BodyFacts describes a body that was read and matched. It is absent if the status decided the outcome.
type BodyFacts struct {
	Length    int    `json:"length"`
	SHA256    string `json:"sha256"`
	Truncated bool   `json:"truncated"`
	MatcherID string `json:"matcherId"`
	Matched   bool   `json:"matched"`
}

// TLSFacts describes the connection.
type TLSFacts struct {
	Version        string `json:"version"`
	LeafSHA256     string `json:"leafSha256"`
	ChainValidated bool   `json:"chainValidated"`
}

// CertificateFacts describes the certificate that tls.certificate judged. Names, issuers and serial numbers are
// left out: they are text chosen by whoever made the certificate.
type CertificateFacts struct {
	JudgedAt         time.Time `json:"judgedAt"`
	TLSVersion       string    `json:"tlsVersion"`
	LeafSHA256       string    `json:"leafSha256"`
	NotBefore        time.Time `json:"notBefore"`
	NotAfter         time.Time `json:"notAfter"`
	SelfSigned       bool      `json:"selfSigned"`
	SentCertificates int       `json:"sentCertificates"`
	RootSHA256       string    `json:"rootSha256,omitempty"`
	// Defects are present whatever the clock says within its tolerance; the uncertain ones depend on it.
	Defects          []CertificateDefect `json:"defects"`
	UncertainDefects []CertificateDefect `json:"uncertainDefects"`
}

func tlsFacts(state *tls.ConnectionState) *TLSFacts {
	if state == nil || len(state.PeerCertificates) == 0 {
		return nil
	}
	return &TLSFacts{
		Version:        tls.VersionName(state.Version),
		LeafSHA256:     hexSHA256(state.PeerCertificates[0].Raw),
		ChainValidated: len(state.VerifiedChains) > 0,
	}
}

// Fixed by recipes.md, section 1.2. They are not parameters and not configuration.
const (
	connectTimeout        = 5 * time.Second
	tlsHandshakeTimeout   = 5 * time.Second
	responseHeaderTimeout = 10 * time.Second
	jobTimeout            = 45 * time.Second
)

// Timeouts bounds the steps of a run.
type Timeouts struct{ Connect, TLSHandshake, ResponseHeader, Job time.Duration }

// Env is what a vantage point provides to the recipes it runs. It is safe for concurrent use.
type Env struct {
	guard           *netguard.Guard
	controlEndpoint string
	userAgent       string
	clock           clock.Clock
	timeouts        Timeouts
	// matchSlots bounds the regular expressions that are matched at once.
	matchSlots chan struct{}
}

// EnvConfig configures an Env.
type EnvConfig struct {
	Guard *netguard.Guard
	// ControlEndpoint is the operator's host:port for the path control, or empty. The guard judges it like
	// a target: reaching a private address would say nothing about the path to the internet.
	ControlEndpoint string
	// Version of Quittance, sent in the User-Agent header.
	Version string
	Clock   clock.Clock
}

// NewEnv returns the environment for recipes to run in.
func NewEnv(cfg EnvConfig) (*Env, error) {
	if cfg.Guard == nil || cfg.Clock == nil || cfg.Version == "" {
		return nil, errors.New("recipes: a guard, a clock and a version are required")
	}
	if cfg.ControlEndpoint != "" {
		if _, _, err := splitHostPort(cfg.ControlEndpoint); err != nil {
			return nil, fmt.Errorf("recipes: control endpoint: %w", err)
		}
	}
	return &Env{
		guard:           cfg.Guard,
		controlEndpoint: cfg.ControlEndpoint,
		userAgent:       "Quittance/" + cfg.Version + " (+https://github.com/Mohith-c7/quittance)",
		clock:           cfg.Clock,
		timeouts:        Timeouts{connectTimeout, tlsHandshakeTimeout, responseHeaderTimeout, jobTimeout},
		matchSlots:      make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2)),
	}, nil
}

// WithTimeoutsForTest returns a copy with other timeouts. TestSourceWalk in package netguard fails if code
// outside tests uses it.
func (e *Env) WithTimeoutsForTest(t Timeouts) *Env {
	c := *e
	c.timeouts = t
	return &c
}

// run gives observe the time of one job and completes the result with what is common to all recipes.
func (e *Env) run(ctx context.Context, observe func(context.Context, *Result)) Result {
	res := Result{Netguard: "enforced", StartedAt: e.clock.Now()}
	if e.guard.Policy().Relaxed() {
		res.Netguard = "relaxed"
	}
	ctx, cancel := context.WithTimeout(ctx, e.timeouts.Job)
	defer cancel()
	observe(ctx, &res)
	res.FinishedAt = e.clock.Now()
	return res
}

// jobEnded reports whether the job was cancelled or its time is up. A connection whose deadline is that of the job
// can fail a moment before the context says so.
func jobEnded(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()
	return ctx.Err() != nil || ok && !time.Now().Before(deadline)
}

func (r *Result) conclude(o Outcome, reason Reason) { r.Outcome, r.OutcomeReason = o, reason }

// Registry finds recipes by id and version.
type Registry struct{ recipes map[key]Recipe }

type key struct {
	id      string
	version int
}

// NewRegistry returns a registry of the given recipes. Several versions of one id may be in it.
func NewRegistry(recipes ...Recipe) (*Registry, error) {
	r := &Registry{recipes: make(map[key]Recipe, len(recipes))}
	for _, recipe := range recipes {
		k := key{recipe.ID(), recipe.Version()}
		if _, exists := r.recipes[k]; exists {
			return nil, fmt.Errorf("recipes: %s version %d is registered twice", k.id, k.version)
		}
		r.recipes[k] = recipe
	}
	return r, nil
}

// All returns every version of every recipe for which jobs may be created. A new version is added here; old ones
// stay. One whose outcome depends on the clock must be a ClockDependent.
func All() []Recipe {
	return []Recipe{ownershipDNSTXTv1{}, tcpPortOpenV1{}, httpPathExposedV1{}, tlsCertificateV1{}, dnsDanglingCNAMEv1{}}
}

// Lookup returns exactly the version asked for.
func (r *Registry) Lookup(id string, version int) (Recipe, bool) {
	recipe, ok := r.recipes[key{id, version}]
	return recipe, ok
}
