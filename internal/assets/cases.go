package assets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Cases is the package that has cases about host names. It is told of what changes for them, always in the transaction of the
// change and under the lock of the ledger, and must not append to the ledger then.
type Cases interface {
	// ProofChanged says that checks under the domain have begun or ceased to be allowed.
	ProofChanged(ctx context.Context, tx store.Tx, orgID, domainID uuid.UUID, now time.Time) error
	// DomainRemoved says that the domain will be removed with its host names. The proof is what it was before, and entry
	// records the removal.
	DomainRemoved(ctx context.Context, tx store.Tx, orgID uuid.UUID, p Proof, entry ledger.Entry) error
	// LostHostnames returns host names of the domain name, or under it, that have a case but were removed with their domain,
	// in alphabetical order and not more than limit.
	LostHostnames(ctx context.Context, tx store.Tx, orgID uuid.UUID, domain string, limit int64) ([]string, error)
	// HostnamesAdded says that the organisation has these host names now, under the domain.
	HostnamesAdded(ctx context.Context, tx store.Tx, orgID, domainID uuid.UUID, domain string, hostnames []string, now time.Time) error

	// BlockedCases counts the cases of each domain whose checks are stopped because the proof does not hold.
	BlockedCases(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, domains []uuid.UUID) (map[uuid.UUID]int, error)
	// OpenCases counts the open cases of each host name.
	OpenCases(ctx context.Context, tx store.Tx, orgID uuid.UUID, hostnames []string) (map[string]int, error)
	// HasCase reports whether there is a case about the host name, open or closed.
	HasCase(ctx context.Context, tx store.Tx, orgID uuid.UUID, hostname string) (bool, error)
}

// SetCases registers who has the cases. It must be called before the service is used. Without it there are none.
func (s *Service) SetCases(c Cases) { s.cases = c }

type noCases struct{}

func (noCases) ProofChanged(context.Context, store.Tx, uuid.UUID, uuid.UUID, time.Time) error {
	return nil
}
func (noCases) DomainRemoved(context.Context, store.Tx, uuid.UUID, Proof, ledger.Entry) error {
	return nil
}
func (noCases) LostHostnames(context.Context, store.Tx, uuid.UUID, string, int64) ([]string, error) {
	return nil, nil
}
func (noCases) HostnamesAdded(context.Context, store.Tx, uuid.UUID, uuid.UUID, string, []string, time.Time) error {
	return nil
}
func (noCases) BlockedCases(context.Context, store.Tx, uuid.UUID, time.Time, []uuid.UUID) (map[uuid.UUID]int, error) {
	return nil, nil
}
func (noCases) OpenCases(context.Context, store.Tx, uuid.UUID, []string) (map[string]int, error) {
	return nil, nil
}
func (noCases) HasCase(context.Context, store.Tx, uuid.UUID, string) (bool, error) { return false, nil }

// ErrHostnameQuota means that the organisation has as many host names as its policy allows.
var ErrHostnameQuota = errHostnameQuota

// Proof is what others need to know about the proof of a domain.
type Proof struct {
	DomainID uuid.UUID
	Domain   string
	// State is a ProofState of the API.
	State         string
	ChecksAllowed bool
	// ValidUntil is zero if the proof has never succeeded.
	ValidUntil time.Time
	// EndedAt is when a proof that had succeeded stopped to allow checks. It is zero while it does, and if it never did.
	EndedAt time.Time
	// Entry last proved, renewed or ended the proof, at EntryAt. Both are zero if there is none.
	Entry   uint64
	EntryAt time.Time
}

func (d domainRow) view(now, entryAt time.Time) Proof {
	p := Proof{DomainID: d.DomainID, Domain: d.Domain, State: string(d.Shown), ChecksAllowed: d.checksAllowed(now)}
	if d.DecidedSeq != nil {
		p.Entry, p.EntryAt = *d.DecidedSeq, entryAt
	}
	if d.ExpiresAt != nil {
		p.ValidUntil = d.ExpiresAt.UTC()
	}
	switch {
	case p.ChecksAllowed || d.State == pending:
	case d.State == failed:
		p.EndedAt = entryAt
	default:
		p.EndedAt = p.ValidUntil
	}
	return p
}

func collectNames(rows pgx.Rows) (map[string]uuid.UUID, error) {
	ids := map[string]uuid.UUID{}
	var name string
	var id uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&name, &id}, func() error {
		ids[name] = id
		return nil
	}); err != nil {
		return nil, fmt.Errorf("list names: %w", err)
	}
	return ids, nil
}

// EnsureHostnames adds those of the names that the organisation does not have, because findings are about them. It returns
// the domain of each name and which it has added. Every name must be under a domain of the organisation; a new one goes to the
// longest, whether that is proven or not. It fails with ErrHostnameQuota if there is not enough room.
//
// w must come from tx.
func (s *Service) EnsureHostnames(ctx context.Context, tx store.Tx, w *ledger.Writer, c ledger.Caller, names []string) (map[string]uuid.UUID, []string, error) {
	known, room, err := Hostnames(ctx, tx, c.OrgID, names)
	if err != nil {
		return nil, nil, err
	}
	var added []string
	for _, name := range names {
		if _, ok := known[name]; !ok {
			known[name] = uuid.Nil()
			added = append(added, name)
		}
	}
	if int64(len(added)) > room {
		return nil, nil, errHostnameQuota
	}
	if len(added) == 0 {
		return known, nil, nil
	}
	domains, err := Domains(ctx, tx, c.OrgID)
	if err != nil {
		return nil, nil, err
	}
	byDomain := map[string][]string{}
	for _, name := range added {
		owner := ""
		for domain := range domains {
			if len(domain) > len(owner) && (name == domain || len(name) > len(domain) && name[len(name)-len(domain)-1:] == "."+domain) {
				owner = domain
			}
		}
		if owner == "" {
			return nil, nil, fmt.Errorf("host name %s: %w", name, errOtherDomain)
		}
		known[name] = domains[owner]
		byDomain[owner] = append(byDomain[owner], name)
	}
	for domain, names := range byDomain {
		if err := s.addFromFindings(ctx, tx, c, domains[domain], domain, names, w.Now()); err != nil {
			return nil, nil, err
		}
	}
	return known, added, nil
}

// RecordHostname writes the audit event of a host name that EnsureHostnames has added.
func (s *Service) RecordHostname(ctx context.Context, tx store.Tx, c ledger.Caller, at time.Time, domainID uuid.UUID, name string) error {
	return s.record(ctx, tx, c, at, audit.HostnameAdded, domainID, map[string]string{"hostname": name})
}

// restoreHostnames gives a domain that was added again the host names of its cases, as far as the quota allows, and returns how
// many. The others come back with the next finding about them, or when somebody adds them.
func (s *Service) restoreHostnames(ctx context.Context, tx store.Tx, w *ledger.Writer, c ledger.Caller, domain string) (int, error) {
	_, room, err := Hostnames(ctx, tx, c.OrgID, nil)
	if err != nil {
		return 0, err
	}
	names, err := s.cases.LostHostnames(ctx, tx, c.OrgID, domain, room)
	if err != nil || len(names) == 0 {
		return 0, err
	}
	_, added, err := s.EnsureHostnames(ctx, tx, w, c, slices.Compact(names))
	return len(added), err
}

// tellCases compares what a proof allows before and after a change.
func (s *Service) tellCases(ctx context.Context, tx store.Tx, orgID uuid.UUID, before, after proof, now time.Time) error {
	if before.checksAllowed(now) == after.checksAllowed(now) && before.State == after.State {
		return nil
	}
	return s.cases.ProofChanged(ctx, tx, orgID, after.DomainID, now)
}

// proofBeforeRemoval returns the proof of a domain for DomainRemoved.
func proofBeforeRemoval(ctx context.Context, tx store.Tx, orgID, id uuid.UUID, now time.Time) (Proof, error) {
	proofs, err := Proofs(ctx, tx, orgID, now, []uuid.UUID{id})
	if err != nil {
		return Proof{}, err
	}
	p, ok := proofs[id]
	if !ok {
		return Proof{}, errors.New("the domain has no proof")
	}
	return p, nil
}
