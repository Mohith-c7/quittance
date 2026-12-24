package cases

import (
	"context"
	"errors"
	"io"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/assets"
	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/store"
)

var errCaseQuota = errors.New("the quota of open cases is used up")

// Limits of what findings can add to an organisation within findingPeriod. Neither findings nor ledger entries can be removed,
// and a pack needs room for the digest of every entry since the first (docs/decisions/0016-cases-on-the-server.md, section 7).
const (
	// maxPeriodFindings leaves room for one full file and more. Beyond it findings are refused.
	maxPeriodFindings = 30_000
	// freePeriodEntries is how many entries findings can have before those that tell nothing new get none any more.
	freePeriodEntries = 1000
	findingPeriod     = 24 * time.Hour
)

// maxPeriodActions limits, for the same reason, the entries that people and keys can add within actionPeriod by what they do to
// cases. It is enough to act once on every case of the default quota of open cases.
const (
	maxPeriodActions = 10_000
	actionPeriod     = 24 * time.Hour
)

// actionQuotaError says until when nobody in the organisation can act on a case.
type actionQuotaError struct{ until time.Time }

func (e actionQuotaError) Error() string {
	return "the limit of what is done to cases is used up until " + e.until.Format(time.RFC3339)
}

// findingQuotaError says until when there is no room for the findings.
type findingQuotaError struct{ until time.Time }

func (e findingQuotaError) Error() string {
	return "the limit of findings is used up until " + e.until.Format(time.RFC3339)
}

// rejection is the error for a finding whose target is not acceptable.
type rejection struct{ Reason Reason }

func (r rejection) Error() string { return "the finding is rejected: " + string(r.Reason) }

// claim is a finding with its check, ready to be stored.
type claim struct {
	Finding
	mapping     Mapping
	fingerprint rowDigest
}

func newClaim(orgID uuid.UUID, f Finding, m Mapping) claim {
	return claim{f, m, rowDigest(Fingerprint(evidence.ID(orgID), f, m))}
}

// taken says what became of findings, in their order.
type taken struct {
	findings []finding
	// opened and joined count the cases that were opened and the findings that joined one.
	opened, joined int
	// newHostnames are those that had to be added.
	newHostnames []string
	domains      map[string]uuid.UUID
}

// take adds findings to the cases with their fingerprints, or opens cases for them. Every target must be under a domain of the
// organisation. The lock of the ledger makes the look for a case and its creation one step, so that two findings with the
// same fingerprint never open two.
func (s *Service) take(ctx context.Context, tx store.Tx, w *ledger.Writer, c ledger.Caller, claims []claim, file *evidence.Digest) (*taken, error) {
	now := w.Hold()
	since := now.Add(-findingPeriod)
	lately, err := countArrived(ctx, tx, c.OrgID, since)
	if err != nil {
		return nil, err
	}
	if over := lately.findings + len(claims) - maxPeriodFindings; over > 0 {
		at, err := nthArrived(ctx, tx, c.OrgID, since, over)
		if err != nil {
			return nil, err
		}
		return nil, findingQuotaError{at.Add(findingPeriod)}
	}
	hostnames, prints := map[string]bool{}, map[rowDigest]bool{}
	for _, f := range claims {
		hostnames[f.Target.Hostname], prints[f.fingerprint] = true, true
	}
	var wanted [][]byte
	for p := range prints {
		wanted = append(wanted, slices.Clone(p[:]))
	}
	// This comes first, because it can give a case its domain back.
	out := &taken{}
	if out.domains, out.newHostnames, err = s.Assets.EnsureHostnames(ctx, tx, w, c, slices.Sorted(maps.Keys(hostnames))); err != nil {
		return nil, err
	}
	known, err := casesByFingerprint(ctx, tx, c.OrgID, wanted)
	if err != nil {
		return nil, err
	}
	existed := maps.Clone(known)
	current, err := policy.Get(ctx, tx, c.OrgID)
	if err != nil {
		return nil, err
	}
	// Those that open count for the quota: new cases, and closed ones that the finding returns to an open state.
	opening := int64(len(prints) - len(known))
	for _, r := range known {
		if reopened, err := opens(r.facts()); err != nil {
			return nil, err
		} else if reopened {
			opening++
		}
	}
	if opening > 0 {
		open, err := countOpenCases(ctx, tx, c.OrgID)
		if err != nil {
			return nil, err
		}
		if open+opening > current.Quotas.MaxOpenCases {
			return nil, errCaseQuota
		}
	}
	domainNames := map[uuid.UUID]string{}
	all, err := assets.Domains(ctx, tx, c.OrgID)
	if err != nil {
		return nil, err
	}
	for name, id := range all {
		domainNames[id] = name
	}

	var changed []*stored
	touched, entries := map[uuid.UUID]bool{}, map[uuid.UUID][]entry{}
	if err := w.Together(ctx, func() error {
		for _, f := range claims {
			next := nextEntry(w)
			r := known[f.fingerprint]
			repeated := r != nil && lately.entries >= freePeriodEntries && Repeats(r.facts(), r.Sources, f.Source, f.Severity)
			var change Change
			switch {
			case r == nil:
				domainID := out.domains[f.Target.Hostname]
				r = &stored{record: record{
					ID: uuid.NewV7(), OrgID: c.OrgID, Fingerprint: f.fingerprint, Hostname: f.Target.Hostname,
					DomainID: &domainID, DomainName: domainNames[domainID], Title: f.Title, TitleKey: titleKey(f.Title),
					ObservedReasons: []string{},
				}}
				r.setCheck(f.mapping)
				known[f.fingerprint] = r
				out.opened++
				change, err = Opened(f.mapping, r.Hostname, f.Source, f.Severity, next)
			case repeated:
				out.joined++
			default:
				out.joined++
				// Only the policy matters for what a finding does.
				change, err = Found(r.facts(), Conditions{Policy: current.Policy}, f.Source, f.Severity, next)
			}
			if err != nil {
				return err
			}
			if !touched[r.ID] {
				touched[r.ID] = true
				changed = append(changed, r)
			}
			if !repeated {
				_, moved, err := r.appendChange(ctx, w, c.Actor, change, next, nil)
				if err != nil {
					return err
				}
				entries[r.ID] = append(entries[r.ID], moved...)
				lately.entries++
			}
			r.addSource(f.Source)
			out.findings = append(out.findings, finding{
				ID: uuid.NewV7(), CaseID: r.ID, Finding: f.Finding, ReceivedAt: now, ReceivedBy: c.Actor, FileSHA256: file,
				Entry: r.FindingSeq, Repeated: repeated, Number: r.Findings,
			})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, s.storeTaken(ctx, tx, w, changed, existed, entries, out.findings)
}

// storeTaken writes the cases that findings have changed, with everything that belongs to them.
func (s *Service) storeTaken(ctx context.Context, tx store.Tx, w *ledger.Writer, changed []*stored, existed map[rowDigest]*stored, entries map[uuid.UUID][]entry, findings []finding) error {
	orgID, now := w.OrgID(), w.Now()
	a, err := around(ctx, tx, orgID, now, changed)
	if err != nil {
		return err
	}
	var added, updated []*record
	var links []linked
	for _, r := range changed {
		r.plan(r.facts(), a.conditions(&r.record), a.policy.Version, now)
		if existed[r.Fingerprint] == nil {
			added = append(added, &r.record)
		} else {
			updated = append(updated, &r.record)
		}
		links = append(links, linked{caseID: r.ID, entries: entries[r.ID]})
	}
	if err := addCases(ctx, tx, added); err != nil {
		return err
	}
	if err := saveCases(ctx, tx, orgID, updated...); err != nil {
		return err
	}
	if err := addEntries(ctx, tx, orgID, links); err != nil {
		return err
	}
	return addFindings(ctx, tx, orgID, findings)
}

// domainNames reads the domains for judging targets, in a transaction of its own.
func (s *Service) domainNames(ctx context.Context, orgID uuid.UUID) (names []string, err error) {
	err = s.Store.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		all, err := assets.Domains(ctx, tx, orgID)
		names = slices.Collect(maps.Keys(all))
		return err
	})
	return names, err
}

// add stores a finding that somebody entered, with the check that they chose, and reports whether it opened a case.
func (s *Service) add(ctx context.Context, c ledger.Caller, target, title string, severity evidence.Severity, m Mapping) (f finding, opened bool, err error) {
	err = s.write(ctx, c.OrgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		domains, err := assets.Domains(ctx, tx, c.OrgID)
		if err != nil {
			return err
		}
		manual, reason := NewManualFinding(target, title, severity, slices.Collect(maps.Keys(domains)))
		if reason != "" {
			return rejection{reason}
		}
		out, err := s.take(ctx, tx, w, c, []claim{newClaim(c.OrgID, manual, m)}, nil)
		if err != nil {
			return err
		}
		f, opened = out.findings[0], out.opened == 1
		for _, name := range out.newHostnames {
			if err := s.Assets.RecordHostname(ctx, tx, c, w.Now(), out.domains[name], name); err != nil {
				return err
			}
		}
		return nil
	})
	return f, opened, err
}

// preview says what add would do.
type preview struct {
	hostname    string
	newHostname bool
	ownership   assets.Proof
	existing    *stored
}

func (s *Service) preview(ctx context.Context, orgID uuid.UUID, target, title string, severity evidence.Severity, m Mapping) (p preview, err error) {
	err = s.Store.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		domains, err := assets.Domains(ctx, tx, orgID)
		if err != nil {
			return err
		}
		manual, reason := NewManualFinding(target, title, severity, slices.Collect(maps.Keys(domains)))
		if reason != "" {
			return rejection{reason}
		}
		p.hostname = manual.Target.Hostname
		known, room, err := assets.Hostnames(ctx, tx, orgID, []string{p.hostname})
		if err != nil {
			return err
		}
		domainID, exists := known[p.hostname]
		if !exists {
			if room == 0 {
				return rejection{ReasonHostnameQuotaExceeded}
			}
			p.newHostname, domainID = true, domains[manual.Target.Domain]
		}
		proofs, err := assets.Proofs(ctx, tx, orgID, s.Clock.Now(), []uuid.UUID{domainID})
		if err != nil {
			return err
		}
		p.ownership = proofs[domainID]
		print := newClaim(orgID, manual, m).fingerprint
		found, err := casesByFingerprint(ctx, tx, orgID, [][]byte{print[:]})
		p.existing = found[print]
		return err
	})
	return p, err
}

// uploaded says what became of a file.
type uploaded struct {
	SHA256         evidence.Digest
	Opened, Joined int
	Rejected       []RejectedLine
}

// upload reads a file of nuclei and stores its findings, all or none. Reading takes seconds, so it is done before the
// transaction, which holds up everybody else who writes to the ledger. The domains are looked at again in it.
func (s *Service) upload(ctx context.Context, c ledger.Caller, file io.Reader) (*uploaded, error) {
	domains, err := s.domainNames(ctx, c.OrgID)
	if err != nil {
		return nil, err
	}
	read, err := ReadNuclei(ctx, file, domains)
	if err != nil {
		return nil, err
	}
	claims := map[int]claim{}
	for _, line := range read.Accepted {
		m, err := s.Mapper.Nuclei(line.Finding)
		if err != nil {
			return nil, err
		}
		claims[line.Line] = newClaim(c.OrgID, line.Finding, m)
	}
	out := &uploaded{SHA256: read.SHA256}
	err = s.write(ctx, c.OrgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) (err error) {
		if err := s.rejectLate(ctx, tx, c.OrgID, read); err != nil {
			return err
		}
		var accepted []claim
		for _, line := range read.Accepted {
			accepted = append(accepted, claims[line.Line])
		}
		done := &taken{}
		if len(accepted) > 0 {
			if done, err = s.take(ctx, tx, w, c, accepted, &read.SHA256); err != nil {
				return err
			}
		}
		out.Opened, out.Joined, out.Rejected = done.opened, done.joined, read.Rejected
		return audit.Record(ctx, tx, c.AuditEvent(w.Now(), audit.FindingFileUploaded, map[string]string{
			"sha256": read.SHA256.String(), "accepted": strconv.Itoa(len(accepted)), "rejected": strconv.Itoa(len(read.Rejected)),
			"openedCases": strconv.Itoa(done.opened), "newHostnames": strconv.Itoa(len(done.newHostnames)),
		}))
	})
	return out, err
}

// rejectLate rejects the lines whose domain was removed since the file was read, and those for whose host name there is no room.
func (s *Service) rejectLate(ctx context.Context, tx store.Tx, orgID uuid.UUID, read *Upload) error {
	domains, err := assets.Domains(ctx, tx, orgID)
	if err != nil {
		return err
	}
	names := slices.Collect(maps.Keys(domains))
	var kept []AcceptedLine
	wanted := map[string]bool{}
	for _, line := range read.Accepted {
		if _, reason := ownedTarget(line.Finding.Target.Hostname, names); reason != "" {
			read.Rejected = append(read.Rejected, RejectedLine{line.Line, reason})
			continue
		}
		kept = append(kept, line)
		wanted[line.Finding.Target.Hostname] = true
	}
	read.Accepted = kept
	known, room, err := assets.Hostnames(ctx, tx, orgID, slices.Collect(maps.Keys(wanted)))
	if err != nil {
		return err
	}
	read.LimitHostnames(func(hostname string) bool { _, ok := known[hostname]; return ok }, int(room)) // It also sorts.
	return nil
}

// slots limits how many uploads are worked on at a time: one for each organisation, so that none takes the turns of the
// others, and maxUploads for the server, each of which can keep a processor busy for seconds.
type slots struct {
	mu   sync.Mutex
	busy map[uuid.UUID]bool
}

const maxUploads = 3

// enter returns false if there is no slot. Otherwise the caller has to call leave.
func (s *slots) enter(orgID uuid.UUID) (leave func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[orgID] || len(s.busy) >= maxUploads {
		return nil, false
	}
	s.busy[orgID] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.busy, orgID)
	}, true
}
