// Package assets has the domains of an organisation, the proof that it controls them, and their host names. It owns
// `domains`, `ownership_proofs` and `hostnames`, and decides which targets may be checked.
//
// A proof rests on a random value that the organisation publishes at _quittance-challenge.<domain>. Runs of
// internal/checks look for it, and their verdicts come back to ConcludeRun. Each step of a proof is an entry of the ledger.
//
// Whatever changes something here holds the lock of the ledger, host names included, so that changes of one organisation
// follow each other and the quota of host names is exact.
package assets

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"golang.org/x/net/publicsuffix"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/store"
)

// docs/decisions/0013-domains-and-runs.md gives the reasons for these numbers.
const (
	// MissLimit is the number of checks in a row that find that the record is not there, after which a proof has failed.
	MissLimit = 3
	// MaxDomains is how many domains an organisation can have. Each costs entries and checks, whether it is ever proven or not.
	MaxDomains = 1000

	// seenWithin is how long after the last check that saw the record hosts may be checked. It does not depend on the policy: an
	// organisation could otherwise keep the right to check a domain that it has lost, with settings under which no check
	// can find that the record is gone. It leaves a day for repetitions after a check that could not tell.
	seenWithin = 48 * time.Hour

	// A valid proof is checked again well within a day, also if that check has to be repeated.
	renewEvery = 23 * time.Hour
	// A domain that was just added is checked often, because somebody is waiting for the result.
	firstChecks = 15 * time.Minute
	// Everything else that is not as it should be is checked every hour for a week, and then once a day.
	retryEvery = time.Hour
	keenFor    = 24 * time.Hour
	patientFor = 7 * 24 * time.Hour
	// A domain that has not been proven by then is checked only if somebody asks.
	abandonedAfter = 30 * 24 * time.Hour

	// quotaPause is how long the checks that are due wait if the quota of runs is used up.
	quotaPause = 5 * time.Minute
)

const (
	challengeLabel  = "_quittance-challenge."
	challengePrefix = "quittance-challenge="
	proofMethod     = "dns_txt"
)

// The states of a proof. 0007_domains.sql says what they mean.
type state string

const (
	pending state = "pending"
	valid   state = "valid"
	failed  state = "failed"
	expired state = "expired"
)

// proof is a row of ownership_proofs with the domain that it is about.
type proof struct {
	DomainID  uuid.UUID
	Domain    string
	AddedAt   time.Time
	Challenge string
	State     state
	// VerifiedAt and ExpiresAt are nil until it has succeeded once.
	VerifiedAt, ExpiresAt *time.Time
	Misses                int
	IssuedSeq             uint64
	DecidedSeq            *uint64
	AnswersSeq            uint64
	// NextCheckAt is nil if none is planned.
	NextCheckAt *time.Time
}

// checksAllowed is the rule for every check of a host name under the domain.
func (p proof) checksAllowed(now time.Time) bool {
	return p.State == valid && now.Before(*p.ExpiresAt) && now.Before(p.VerifiedAt.Add(seenWithin))
}

// overdue means that it has ended, but that no entry says so yet.
func (p proof) overdue(now time.Time) bool { return p.State == valid && !now.Before(*p.ExpiresAt) }

func (p proof) challengeDigest() evidence.Digest { return evidence.DigestOf([]byte(p.Challenge)) }

// nextCheck returns when to check again after a check that ended now, or nil if only somebody who asks for it can start the
// next one. seen says whether the check saw the record.
func (p proof) nextCheck(now time.Time, seen bool) *time.Time {
	since := p.AddedAt
	if p.VerifiedAt != nil {
		since = *p.VerifiedAt
	}
	switch age := now.Sub(since); {
	case seen:
		return new(now.Add(renewEvery))
	case p.State == pending && age < keenFor:
		return new(now.Add(firstChecks))
	case p.State == pending && age >= abandonedAfter:
		return nil
	case p.State == valid || age < patientFor:
		return new(now.Add(retryEvery))
	}
	return new(now.Add(renewEvery))
}

func (p proof) event(event evidence.OwnershipEventType, c *checks.Conclusion, validity time.Duration) ledger.Build {
	return func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
		e := &evidence.OwnershipProof{EntryHeader: h, Event: event, Domain: p.Domain, Method: proofMethod, ChallengeDigest: p.challengeDigest()}
		if validity > 0 {
			e.ValidUntil = evidence.At(h.RecordedAt.Time().Add(validity))
		}
		if c == nil {
			return e, nil
		}
		var err error
		e.Verdict, err = c.Verdict(h)
		return e, err
	}
}

var (
	errDomainExists   = errors.New("the organisation has this domain already")
	errDomainQuota    = errors.New("the organisation has as many domains as it can have")
	errHostnameExists = errors.New("the organisation has this host name already")
	errHostnameQuota  = errors.New("the quota of host names is used up")
	errOtherDomain    = errors.New("the name does not belong to this domain")
	errHostnameInUse  = errors.New("there is a case about this host name")
)

// Options are what the service needs.
type Options struct {
	Store  *store.Store
	Clock  clock.Clock
	Ledger *ledger.Ledger
	Checks *checks.Service
	Logger *slog.Logger
}

// Service manages domains. It is the checks.Authority, and the checks.VerdictHandler for ownership runs.
type Service struct {
	st     *store.Store
	clk    clock.Clock
	ledger *ledger.Ledger
	checks *checks.Service
	logger *slog.Logger
	cases  Cases
}

var (
	_ checks.Authority      = (*Service)(nil)
	_ checks.VerdictHandler = (*Service)(nil)
)

// New returns the service.
func New(o Options) *Service {
	return &Service{st: o.Store, clk: o.Clock, ledger: o.Ledger, checks: o.Checks, logger: o.Logger, cases: noCases{}}
}

// write runs fn in a transaction that holds the lock of the ledger.
func (s *Service) write(ctx context.Context, orgID uuid.UUID, fn func(context.Context, store.Tx, *ledger.Writer) error) error {
	return s.ledger.Write(ctx, s.st, orgID, fn)
}

// normaliseDomain returns the normal form of a name that somebody typed, or says in plain words why an organisation cannot
// own it.
func normaliseDomain(input string) (name, problem string) {
	name, err := netguard.NormaliseHostname(input)
	switch {
	case errors.Is(err, netguard.ErrIPAddress):
		return "", "Must be a domain name, not an IP address."
	case err != nil:
		return "", "Must be a domain name such as example.com."
	}
	// Whoever controls a suffix such as co.uk does not control the domains below it. The list has the suffixes under which
	// companies give names to their customers too, such as github.io.
	if _, err := publicsuffix.EffectiveTLDPlusOne(name); err != nil {
		return "", "Must be a domain that an organisation can own, not a public suffix."
	}
	if !netguard.ValidHostname(challengeLabel + name) {
		return "", "Is too long: there is no room for the name of the challenge record before it."
	}
	return name, ""
}

func newChallenge() string {
	b := make([]byte, 32)
	rand.Read(b) // It never fails: see its documentation.
	return challengePrefix + base64.RawURLEncoding.EncodeToString(b)
}

// addDomain gives a domain its challenge. Another organisation may have the same domain; nobody is told. Each needs its own
// value in the DNS, and a name can have several TXT records, so neither can use or prevent the proof of the other.
func (s *Service) addDomain(ctx context.Context, c ledger.Caller, name string) (id uuid.UUID, err error) {
	err = s.write(ctx, c.OrgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		exists, count, err := countDomains(ctx, tx, c.OrgID, name)
		switch {
		case err != nil:
			return err
		case exists:
			return errDomainExists
		case count >= MaxDomains:
			return errDomainQuota
		}
		p := proof{DomainID: uuid.NewV7(), Domain: name, AddedAt: w.Now(), Challenge: newChallenge(), State: pending}
		id = p.DomainID
		if err := insertDomain(ctx, tx, c, p); err != nil {
			return err
		}
		e, err := w.Append(ctx, c.Actor, p.event(evidence.OwnershipIssued, nil, 0))
		if err != nil {
			return err
		}
		p.IssuedSeq, p.AnswersSeq, p.NextCheckAt = e.Seq, e.Seq, p.nextCheck(e.RecordedAt, false)
		if err := insertProof(ctx, tx, c.OrgID, p); err != nil {
			return err
		}
		restored, err := s.restoreHostnames(ctx, tx, w, c, name)
		if err != nil {
			return err
		}
		details := map[string]string{"domain": name, "seq": strconv.FormatUint(e.Seq, 10)}
		if restored > 0 {
			details["restoredHostnames"] = strconv.Itoa(restored)
		}
		return s.record(ctx, tx, c, e.RecordedAt, audit.DomainAdded, p.DomainID, details)
	})
	return id, err
}

func (s *Service) record(ctx context.Context, tx store.Tx, c ledger.Caller, at time.Time, action audit.Action, domainID uuid.UUID, details map[string]string) error {
	e := c.AuditEvent(at, action, details)
	e.TargetType, e.TargetID = audit.TargetDomain, domainID
	return audit.Record(ctx, tx, e)
}

// removeDomain ends the proof. The jobs that wait for the domain are refused when a vantage point asks for them, because
// AuthoriseTarget does not find it any more.
func (s *Service) removeDomain(ctx context.Context, c ledger.Caller, id uuid.UUID) error {
	return s.write(ctx, c.OrgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		p, err := getProof(ctx, tx, c.OrgID, id)
		if err != nil {
			return err
		}
		before, err := proofBeforeRemoval(ctx, tx, c.OrgID, id, w.Now())
		if err != nil {
			return err
		}
		e, err := w.Append(ctx, c.Actor, p.event(evidence.OwnershipSuspended, nil, 0))
		if err != nil {
			return err
		}
		if err := s.cases.DomainRemoved(ctx, tx, c.OrgID, before, e); err != nil {
			return err
		}
		if err := deleteDomain(ctx, tx, c.OrgID, id); err != nil {
			return err
		}
		return s.record(ctx, tx, c, e.RecordedAt, audit.DomainRemoved, id, map[string]string{"domain": p.Domain, "seq": strconv.FormatUint(e.Seq, 10)})
	})
}

func (s *Service) checkNow(ctx context.Context, orgID, id uuid.UUID) error {
	return s.write(ctx, orgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		p, err := getProof(ctx, tx, orgID, id)
		if err != nil {
			return err
		}
		return s.startCheck(ctx, tx, w, p, false)
	})
}

type ownershipParams struct {
	Domain   string `json:"domain"`
	Expected string `json:"expected"`
}

// startCheck starts an ownership run. recheck is explained at checks.Request.
func (s *Service) startCheck(ctx context.Context, tx store.Tx, w *ledger.Writer, p proof, recheck bool) error {
	params, err := json.Marshal(ownershipParams{p.Domain, p.Challenge})
	if err != nil {
		return fmt.Errorf("encode parameters: %w", err)
	}
	_, err = s.checks.Create(ctx, tx, w, checks.Request{
		Subject:      checks.Subject{Purpose: evidence.PurposeOwnership, Target: p.Domain, Params: params, DomainID: p.DomainID},
		Recipe:       evidence.Recipe{ID: evidence.OwnershipRecipe, Version: 1},
		AnswersState: string(p.State), AnswersSeq: p.AnswersSeq, Recheck: recheck,
	})
	return err
}

// AuthoriseTarget allows an ownership run to look for the current challenge of a domain, and any other run to check a host
// name whose domain has a valid proof.
func (s *Service) AuthoriseTarget(ctx context.Context, tx store.Tx, orgID uuid.UUID, subject checks.Subject) error {
	var p proof
	var err error
	if subject.Purpose == evidence.PurposeOwnership {
		p, err = getProof(ctx, tx, orgID, subject.DomainID)
	} else {
		p, err = proofOfHostname(ctx, tx, orgID, subject.Target)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("%w: the organisation does not have %s", checks.ErrNotAuthorised, subject.Target)
	case err != nil:
		return err
	case subject.Purpose == evidence.PurposeOwnership:
		var params ownershipParams
		if json.Unmarshal(subject.Params, &params) != nil || params != (ownershipParams{p.Domain, p.Challenge}) || subject.Target != p.Domain {
			return fmt.Errorf("%w: this is not the challenge of %s", checks.ErrNotAuthorised, p.Domain)
		}
	case !p.checksAllowed(s.clk.Now()):
		return fmt.Errorf("%w: there is no valid proof of %s", checks.ErrNotAuthorised, p.Domain)
	}
	return nil
}

// ConcludeRun applies the verdict of an ownership run. `exposed` means that the record is published.
//
// Only what changes the proof has an entry: a success, and the miss that makes it fail. Checks that could not tell, the
// misses before the last one, and failures while there is no proof change nothing that others rely on.
func (s *Service) ConcludeRun(ctx context.Context, tx store.Tx, w *ledger.Writer, c *checks.Conclusion) (checks.Effect, error) {
	orgID := w.OrgID()
	p, err := getProof(ctx, tx, orgID, c.DomainID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && p.AnswersSeq != c.AnswersSeq {
		return checks.Effect{}, nil // The domain has been removed, or its proof has moved on.
	}
	if err != nil {
		return checks.Effect{}, err
	}
	if p.overdue(w.Now()) {
		if p, err = s.expire(ctx, tx, w, p); err != nil {
			return checks.Effect{}, err
		}
	}
	before, effect := p, checks.Effect{Applied: true}
	decide := func(event evidence.OwnershipEventType, validity time.Duration) error {
		e, err := w.Append(ctx, evidence.SystemActor(), p.event(event, c, validity))
		if err != nil {
			return err
		}
		effect.Entry, p.DecidedSeq, p.AnswersSeq = &e, &e.Seq, e.Seq
		return nil
	}
	seen := c.Run.Verdict == evidence.Exposed
	switch {
	case seen:
		current, err := policy.Get(ctx, tx, orgID)
		if err != nil {
			return checks.Effect{}, err
		}
		event := evidence.OwnershipVerified
		if p.State == valid {
			event = evidence.OwnershipRenewed
		}
		validity := time.Duration(current.Policy.ProofValiditySeconds) * time.Second
		if err := decide(event, validity); err != nil {
			return checks.Effect{}, err
		}
		at := effect.Entry.RecordedAt
		p.State, p.Misses, p.VerifiedAt, p.ExpiresAt = valid, 0, &at, new(at.Add(validity))
	case c.Run.Verdict == evidence.NotExposed && p.State == valid:
		if p.Misses++; p.Misses >= MissLimit {
			if err := decide(evidence.OwnershipFailed, 0); err != nil {
				return checks.Effect{}, err
			}
			p.State = failed
		}
	}
	p.NextCheckAt = p.nextCheck(w.Now(), seen)
	if err := updateProof(ctx, tx, orgID, p); err != nil {
		return checks.Effect{}, err
	}
	return effect, s.tellCases(ctx, tx, orgID, before, p, w.Now())
}

// expire records that a proof has ended.
func (s *Service) expire(ctx context.Context, tx store.Tx, w *ledger.Writer, p proof) (proof, error) {
	e, err := w.Append(ctx, evidence.SystemActor(), p.event(evidence.OwnershipExpired, nil, 0))
	if err != nil {
		return p, err
	}
	before := p
	p.State, p.Misses, p.DecidedSeq = expired, 0, &e.Seq
	if err := updateProof(ctx, tx, w.OrgID(), p); err != nil {
		return p, err
	}
	return p, s.tellCases(ctx, tx, w.OrgID(), before, p, w.Now())
}

// sweepLimit bounds the work for one organisation at a time, so that one with many domains does not keep the others waiting.
const sweepLimit = 100

// Sweep records the proofs of an organisation that have ended and starts the checks that are due. It can run in several
// servers at once: whoever gets the lock of the ledger first does the work, and the other finds nothing to do.
//
// The proofs that are valid come first, and the quotas of runs do not hold up their checks: they show whether the hosts may
// still be checked. MaxDomains bounds what that costs. All others wait if a quota is used up.
func (s *Service) Sweep(ctx context.Context, orgID uuid.UUID) error {
	var overdue, due []uuid.UUID
	if err := s.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) (err error) {
		if overdue, err = overdueProofs(ctx, tx, orgID, s.clk.Now(), sweepLimit); err != nil {
			return err
		}
		due, err = dueProofs(ctx, tx, orgID, s.clk.Now(), sweepLimit)
		return err
	}); err != nil {
		return err
	}
	var problems []error
	for _, id := range overdue {
		if err := s.write(ctx, orgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
			p, err := getProof(ctx, tx, orgID, id)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.overdue(w.Now()) {
				return nil
			}
			if err != nil {
				return err
			}
			_, err = s.expire(ctx, tx, w, p)
			return err
		}); err != nil {
			problems = append(problems, fmt.Errorf("expire the proof of domain %s: %w", id, err))
		}
	}
	for _, id := range due {
		var quota *checks.LimitError
		err := s.write(ctx, orgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
			p, err := getProof(ctx, tx, orgID, id)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && (p.NextCheckAt == nil || p.NextCheckAt.After(w.Now())) {
				return nil
			}
			if err != nil {
				return err
			}
			err = s.startCheck(ctx, tx, w, p, p.State == valid)
			limit, limited := errors.AsType[*checks.LimitError](err)
			switch {
			case limited && limit.Limit == checks.LimitSpacing:
				p.NextCheckAt = new(w.Now().Add(limit.RetryAfter))
				return updateProof(ctx, tx, orgID, p)
			case limited:
				quota = limit
				return postponeChecks(ctx, tx, orgID, w.Now().Add(quotaPause))
			}
			return err
		})
		if err == nil && quota != nil {
			s.logger.WarnContext(ctx, "checks of domains without a valid proof are due, but the organisation has used up its quota of runs",
				"org_id", orgID.String(), "next_attempt_in", quotaPause.String(), "retry_after", quota.RetryAfter.String())
			break // The others would meet the same quota, and wait too.
		}
		if err != nil && !errors.Is(err, checks.ErrRunning) {
			problems = append(problems, fmt.Errorf("check domain %s: %w", id, err))
		}
	}
	return errors.Join(problems...)
}

func (s *Service) addHostname(ctx context.Context, c ledger.Caller, domainID uuid.UUID, name string) (id uuid.UUID, err error) {
	err = s.write(ctx, c.OrgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		// The longest domain that has the name. If it is another one than that of the request, the proof of that one counts.
		owner, err := domainOf(ctx, tx, c.OrgID, name)
		if err == nil && owner != domainID || errors.Is(err, pgx.ErrNoRows) {
			if _, err := getProof(ctx, tx, c.OrgID, domainID); err != nil {
				return err
			}
			return errOtherDomain
		}
		if err != nil {
			return err
		}
		exists, count, err := countHostnames(ctx, tx, c.OrgID, name)
		if err != nil {
			return err
		}
		current, err := policy.Get(ctx, tx, c.OrgID)
		if err != nil {
			return err
		}
		switch {
		case exists:
			return errHostnameExists
		case count >= current.Quotas.MaxHostnames:
			return errHostnameQuota
		}
		id = uuid.NewV7()
		if err := insertHostname(ctx, tx, c, id, domainID, name, w.Now()); err != nil {
			return err
		}
		p, err := getProof(ctx, tx, c.OrgID, domainID)
		if err != nil {
			return err
		}
		if err := s.cases.HostnamesAdded(ctx, tx, c.OrgID, domainID, p.Domain, []string{name}, w.Now()); err != nil {
			return err
		}
		return s.record(ctx, tx, c, w.Now(), audit.HostnameAdded, domainID, map[string]string{"hostname": name})
	})
	return id, err
}

func (s *Service) removeHostname(ctx context.Context, c ledger.Caller, domainID, id uuid.UUID) error {
	return s.write(ctx, c.OrgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		name, err := deleteHostname(ctx, tx, c.OrgID, domainID, id)
		if err != nil {
			return err
		}
		if used, err := s.cases.HasCase(ctx, tx, c.OrgID, name); err != nil {
			return err
		} else if used {
			return errHostnameInUse // Which undoes the removal.
		}
		return s.record(ctx, tx, c, w.Now(), audit.HostnameRemoved, domainID, map[string]string{"hostname": name})
	})
}
