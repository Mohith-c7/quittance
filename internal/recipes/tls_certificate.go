package recipes

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// clockTolerance is the error of the vantage point's clock that must not decide a result (recipes.md, section
// 5.3).
const clockTolerance = 5 * time.Minute

// CertificateDefect is one of the four defects in recipes.md, section 5.1.
type CertificateDefect string

const (
	DefectExpired        CertificateDefect = "expired"
	DefectNameMismatch   CertificateDefect = "name_mismatch"
	DefectNotYetValid    CertificateDefect = "not_yet_valid"
	DefectUntrustedChain CertificateDefect = "untrusted_chain"
)

type defectReason struct {
	defect CertificateDefect
	reason Reason
}

// certificateDefects is the closed list with its reasons. The order, which is alphabetical, decides which of
// several defects gives the reason.
var certificateDefects = []defectReason{
	{DefectExpired, ReasonCertificateExpired},
	{DefectNameMismatch, ReasonCertificateNameMismatch},
	{DefectNotYetValid, ReasonCertificateNotYetValid},
	{DefectUntrustedChain, ReasonCertificateUntrusted},
}

// tlsCertificateV1 observes whether the certificate of a server has one of the watched defects (recipes.md,
// section 5).
type tlsCertificateV1 struct{}

type tlsCertificateParams struct {
	Port         int                 `json:"port"`
	Defects      []CertificateDefect `json:"defects"`
	ControlPorts []int               `json:"controlPorts"`
}

func (tlsCertificateV1) ID() string   { return "tls.certificate" }
func (tlsCertificateV1) Version() int { return 1 }

func (tlsCertificateV1) Reasons() []Reason {
	return append(addressReasons(), ReasonCertificateExpired, ReasonCertificateNameMismatch, ReasonCertificateNotYetValid,
		ReasonCertificateUntrusted, ReasonValidityBoundary, ReasonCertificateValid, ReasonWatchedDefectAbsent, ReasonTLSError, ReasonVantageError)
}

// ClockTolerance makes the recipe a ClockDependent.
func (tlsCertificateV1) ClockTolerance() time.Duration { return clockTolerance }

func (tlsCertificateV1) parse(data []byte) (tlsCertificateParams, error) {
	var raw struct {
		Port         *int                `json:"port"`
		Defects      []CertificateDefect `json:"defects"`
		ControlPorts *[]int              `json:"controlPorts"`
	}
	fail := func(field, problem string) (tlsCertificateParams, error) {
		return tlsCertificateParams{}, &ParamError{field, problem}
	}
	if err := decodeStrict(data, &raw); err != nil {
		return tlsCertificateParams{}, err
	}
	p := tlsCertificateParams{Port: 443, Defects: raw.Defects}
	if raw.Port != nil {
		p.Port = *raw.Port
	}
	if err := checkPort("port", p.Port); err != nil {
		return tlsCertificateParams{}, err
	}
	if len(p.Defects) == 0 {
		return fail("defects", "must name at least one defect")
	}
	slices.Sort(p.Defects)
	for i, d := range p.Defects {
		if !slices.ContainsFunc(certificateDefects, func(known defectReason) bool { return known.defect == d }) {
			return fail("defects", "must be expired, name_mismatch, not_yet_valid or untrusted_chain")
		}
		if i > 0 && d == p.Defects[i-1] {
			return fail("defects", "a defect is listed twice")
		}
	}
	var err error
	p.ControlPorts, err = normaliseControlPorts(raw.ControlPorts, p.Port)
	return p, err
}

func (r tlsCertificateV1) CanonicalParams(params []byte) ([]byte, error) {
	p, err := r.parse(params)
	if err != nil {
		return nil, err
	}
	return encodeCanonical(p)
}

func (r tlsCertificateV1) Run(ctx context.Context, env *Env, target string, params []byte) (Result, error) {
	p, err := r.parse(params)
	if err != nil {
		return Result{}, err
	}
	if err := checkTarget("target", target); err != nil {
		return Result{}, err
	}
	return env.run(ctx, func(ctx context.Context, res *Result) {
		env.checkAddresses(ctx, res, target, p.Port, p.ControlPorts, func(ctx context.Context, addr netip.AddrPort) probeResult {
			return probeCertificate(ctx, env, target, p.Defects, addr)
		})
	}), nil
}

func probeCertificate(ctx context.Context, env *Env, target string, watched []CertificateDefect, addr netip.AddrPort) probeResult {
	state, err := env.guard.ObserveTLS(ctx, addr, target, env.timeouts.Connect, env.timeouts.TLSHandshake)
	judgedAt := env.clock.Now()
	var tlsErr *netguard.TLSError
	switch {
	case errors.As(err, &tlsErr) && jobEnded(ctx):
		// The job ended, which says nothing about the server.
		return probeResult{outcome: Inconclusive, reason: ReasonVantageError}
	case errors.As(err, &tlsErr), err == nil && len(state.PeerCertificates) == 0:
		return probeResult{outcome: Inconclusive, reason: ReasonTLSError}
	case err != nil:
		failure := dialFailure(err)
		return connectFailed(failure, failure == netguard.DialTimeout && !jobEnded(ctx))
	}
	facts := judgeCertificate(env.guard, state, target, judgedAt)
	outcome, reason := classifyCertificate(facts, watched)
	return probeResult{outcome: outcome, reason: reason, cert: facts}
}

// classifyCertificate applies the rows of the outcome table for a completed handshake.
func classifyCertificate(facts *CertificateFacts, watched []CertificateDefect) (Outcome, Reason) {
	for _, d := range certificateDefects {
		if slices.Contains(watched, d.defect) && slices.Contains(facts.Defects, d.defect) {
			return Exposed, d.reason
		}
	}
	for _, d := range watched {
		if slices.Contains(facts.UncertainDefects, d) {
			return Inconclusive, ReasonValidityBoundary
		}
	}
	if len(facts.Defects)+len(facts.UncertainDefects) > 0 {
		return NotExposed, ReasonWatchedDefectAbsent
	}
	return NotExposed, ReasonCertificateValid
}

// judgeCertificate determines the defects at both ends of the interval in which the true time is assumed to lie.
func judgeCertificate(guard *netguard.Guard, state tls.ConnectionState, target string, judgedAt time.Time) *CertificateFacts {
	leaf := state.PeerCertificates[0]
	early, earlyRoot := defectsAt(guard, state.PeerCertificates, target, judgedAt.Add(-clockTolerance))
	late, lateRoot := defectsAt(guard, state.PeerCertificates, target, judgedAt.Add(clockTolerance))
	facts := &CertificateFacts{
		JudgedAt:         judgedAt,
		TLSVersion:       tls.VersionName(state.Version),
		LeafSHA256:       hexSHA256(leaf.Raw),
		NotBefore:        recordableTime(leaf.NotBefore),
		NotAfter:         recordableTime(leaf.NotAfter),
		SelfSigned:       isSelfSigned(leaf),
		SentCertificates: len(state.PeerCertificates),
		Defects:          []CertificateDefect{},
		UncertainDefects: []CertificateDefect{},
	}
	if earlyRoot != nil && lateRoot != nil && earlyRoot.Equal(lateRoot) {
		facts.RootSHA256 = hexSHA256(earlyRoot.Raw)
	}
	for _, d := range certificateDefects {
		switch {
		case early[d.defect] && late[d.defect]:
			facts.Defects = append(facts.Defects, d.defect)
		case early[d.defect] || late[d.defect]:
			facts.UncertainDefects = append(facts.UncertainDefects, d.defect)
		}
	}
	return facts
}

// defectsAt judges the certificate as if the time were t, and returns the root of its chain if there is one.
func defectsAt(guard *netguard.Guard, certs []*x509.Certificate, target string, t time.Time) (map[CertificateDefect]bool, *x509.Certificate) {
	leaf := certs[0]
	expired, notYetValid := t.After(leaf.NotAfter), t.Before(leaf.NotBefore)
	// Go looks at the dates of the leaf before anything else. The chain is judged at the nearest time at which
	// the leaf is valid, so that an expired certificate does not count as untrusted for being expired.
	if notYetValid {
		t = leaf.NotBefore
	}
	if t.After(leaf.NotAfter) {
		t = leaf.NotAfter
	}
	root, trusted := guard.VerifyChainAt(certs, t)
	return map[CertificateDefect]bool{
		DefectExpired:        expired,
		DefectNameMismatch:   leaf.VerifyHostname(target) != nil,
		DefectNotYetValid:    notYetValid,
		DefectUntrustedChain: !trusted,
	}, root
}

func isSelfSigned(c *x509.Certificate) bool {
	return bytes.Equal(c.RawIssuer, c.RawSubject) && c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) == nil
}

// recordableTime moves a date that JSON cannot express in UTC to the nearest one that it can. A certificate may
// state the year 0 or 9999 with an offset that leads out of the range of years, and encoding the result would fail.
func recordableTime(t time.Time) time.Time {
	t = t.UTC()
	switch {
	case t.Year() < 1:
		return time.Time{}
	case t.Year() > 9999:
		return time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	}
	return t
}
