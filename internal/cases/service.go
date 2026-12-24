package cases

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/assets"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Options are what the service needs.
type Options struct {
	Store  *store.Store
	Clock  clock.Clock
	Ledger *ledger.Ledger
	Checks *checks.Service
	Assets *assets.Service
	Mapper *Mapper
	Logger *slog.Logger
}

// Service keeps the cases. Every change of a case reads it, decides with the pure functions of this package, and writes the
// entries and the case, in one transaction under the lock of the ledger.
//
// It is the checks.VerdictHandler for the runs of cases, and tells internal/assets about cases (assets.Cases).
type Service struct{ Options }

var (
	_ checks.VerdictHandler = (*Service)(nil)
	_ assets.Cases          = (*Service)(nil)
)

// New returns the service. The caller registers it with internal/checks and internal/assets.
func New(o Options) *Service { return &Service{o} }

// write runs fn in a transaction that holds the lock of the ledger, and in which the time stands still.
func (s *Service) write(ctx context.Context, orgID uuid.UUID, fn func(context.Context, store.Tx, *ledger.Writer) error) error {
	return s.Ledger.Write(ctx, s.Store, orgID, fn)
}

// nextEntry is the entry that comes next, with the time that it and everything else in the transaction will get.
func nextEntry(w *ledger.Writer) Entry { return Entry{Seq: w.Head().Seq + 1, At: w.Hold()} }

// surroundings are the conditions around some cases of an organisation at one time.
type surroundings struct {
	policy        policy.Current
	available     int
	quotaExceeded bool
	quotaUntil    time.Time
	proofs        map[uuid.UUID]assets.Proof
	started       map[string]time.Time // the last run of each host name
}

func around(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, cases []*stored) (*surroundings, error) {
	var domains []uuid.UUID
	var hostnames []string
	for _, r := range cases {
		if r.DomainID != nil && !slices.Contains(domains, *r.DomainID) {
			domains = append(domains, *r.DomainID)
		}
		hostnames = append(hostnames, r.Hostname)
	}
	slices.Sort(hostnames)
	a := &surroundings{}
	var err error
	if a.policy, err = policy.Get(ctx, tx, orgID); err != nil {
		return nil, err
	}
	if a.available, err = checks.Available(ctx, tx, orgID, now); err != nil {
		return nil, err
	}
	if a.quotaExceeded, a.quotaUntil, err = checks.QuotaExceeded(ctx, tx, orgID, a.policy.Quotas, now); err != nil {
		return nil, err
	}
	if a.proofs, err = assets.Proofs(ctx, tx, orgID, now, domains); err != nil {
		return nil, err
	}
	a.started, err = checks.LastStarted(ctx, tx, orgID, slices.Compact(hostnames))
	return a, err
}

// ownership returns the proof under which a case is checked. That of a domain that was removed does not hold.
func (a *surroundings) ownership(r *record) assets.Proof {
	if r.DomainID != nil {
		if p, ok := a.proofs[*r.DomainID]; ok {
			return p
		}
	}
	return assets.Proof{Domain: r.DomainName, State: ownershipRemoved, EndedAt: utc(r.ProofEndedAt), Entry: value(r.RemovedSeq), EntryAt: utc(r.RemovedAt)}
}

// ownershipRemoved is the state of the proof of a domain that the organisation does not have any more.
const ownershipRemoved = "removed"

func (a *surroundings) conditions(r *record) Conditions {
	proof := a.ownership(r)
	c := Conditions{
		Proof:  Proof{ChecksAllowed: proof.ChecksAllowed, EndedAt: proof.EndedAt, Entry: Entry{proof.Entry, proof.EntryAt}},
		Policy: a.policy.Policy, VantagePoints: a.available, QuotaExceeded: a.quotaExceeded, QuotaUntil: a.quotaUntil,
	}
	if !proof.ChecksAllowed && c.Proof.EndedAt.IsZero() {
		c.Proof.EndedAt = utc(r.ProofEndedAt) // It was proven before it was removed and added again.
	}
	if started, ok := a.started[r.Hostname]; ok {
		c.SpacingUntil = started.Add(seconds(a.policy.Quotas.MinCheckSpacing))
	}
	return c
}

// complete adds to an event what every event of a case has.
func (r *record) complete(e *evidence.CaseEvent) ledger.Build {
	return func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
		e.EntryHeader, e.Hostname, e.CaseID, e.Fingerprint = h, r.Hostname, evidence.ID(r.ID), evidence.Digest(r.Fingerprint)
		return e, nil
	}
}

// appendChange writes the entries of a decision and applies it to the case, which the caller has to store. next is what the
// decision was made for.
func (r *record) appendChange(ctx context.Context, w *ledger.Writer, actor evidence.Actor, c Change, next Entry, runID *uuid.UUID) ([]ledger.Entry, []entry, error) {
	var written []ledger.Entry
	for i, e := range c.Events {
		at, err := w.Append(ctx, actor, r.complete(e))
		if err != nil {
			return nil, nil, fmt.Errorf("case %s: %w", r.ID, err)
		}
		if at.Seq != next.Seq+uint64(i) || !at.RecordedAt.Equal(next.At) {
			return nil, nil, fmt.Errorf("case %s: the decision was made for entry %d at %s, not for entry %d at %s", r.ID, next.Seq+uint64(i), next.At, at.Seq, at.RecordedAt)
		}
		written = append(written, at)
	}
	return written, r.apply(c, next, runID), nil
}

// commit writes a decision about one case and works out when the scheduler has to look at it again.
func (s *Service) commit(ctx context.Context, tx store.Tx, w *ledger.Writer, actor evidence.Actor, r *stored, c Change, a *surroundings, next Entry, runID *uuid.UUID) ([]ledger.Entry, error) {
	written, entries, err := r.appendChange(ctx, w, actor, c, next, runID)
	if err != nil {
		return nil, err
	}
	r.plan(c.After, a.conditions(&r.record), a.policy.Version, next.At)
	if err := saveCases(ctx, tx, w.OrgID(), &r.record); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return written, nil
	}
	links := linked{caseID: r.ID, entries: entries}
	if actor != evidence.SystemActor() {
		links.actedAt = &next.At
	}
	return written, addEntries(ctx, tx, w.OrgID(), []linked{links})
}

// startRun creates the run that a decision has started, and gives it its id.
func (s *Service) startRun(ctx context.Context, tx store.Tx, w *ledger.Writer, r *stored, f *Facts) error {
	run := *f.Running
	req := checks.Request{
		Subject: checks.Subject{Purpose: run.Purpose, Target: r.Hostname, Params: f.Check.Params, CaseID: r.ID},
		Recipe:  f.Check.Recipe, AnswersState: string(run.State), AnswersSeq: run.Entered, Quorum: run.Quorum,
	}
	switch run.Purpose {
	case evidence.PurposeReproduce:
		req.Attempt = r.Reproductions
	case evidence.PurposeVerifyFix:
		req.Attempt = r.FixAttempts
	case evidence.PurposeRegression:
		// It has to be newer than the closure or the last clean re-check (evidence-spec.md, section 4.2).
		req.Attempt, req.AnswersSeq = r.Watches, value(r.WatchSeq)
	}
	id, err := s.Checks.Create(ctx, tx, w, req)
	run.ID = evidence.ID(id)
	f.Running = &run
	return err
}

// act does what a person or a program asks for. The error is a Refusal if it is not possible, and pgx.ErrNoRows, wrapped, if
// there is no such case.
func (s *Service) act(ctx context.Context, c ledger.Caller, who Caller, id uuid.UUID, action Action, version uint64) error {
	return s.write(ctx, c.OrgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		r, err := getCase(ctx, tx, c.OrgID, id)
		if err != nil {
			return err
		}
		next := nextEntry(w)
		a, err := around(ctx, tx, c.OrgID, next.At, []*stored{r})
		if err != nil {
			return err
		}
		change, err := Act(action, r.facts(), a.conditions(&r.record), who, version, next)
		if err != nil {
			return err
		}
		if len(change.Events) > 0 {
			full, err := roomForActions(ctx, tx, c.OrgID, next.At.Add(-actionPeriod), maxPeriodActions)
			if err != nil {
				return err
			}
			if !full.IsZero() {
				return actionQuotaError{full.Add(actionPeriod)}
			}
		}
		if action == ActionCheckAgain {
			if err := s.startRun(ctx, tx, w, r, &change.After); err != nil {
				return err
			}
		}
		_, err = s.commit(ctx, tx, w, c.Actor, r, change, a, next, nil)
		return err
	})
}

// ConcludeRun applies the verdict of a run. One that the case no longer waits for is noted as the last run and changes
// nothing else.
func (s *Service) ConcludeRun(ctx context.Context, tx store.Tx, w *ledger.Writer, c *checks.Conclusion) (checks.Effect, error) {
	orgID := w.OrgID()
	r, err := getCase(ctx, tx, orgID, c.CaseID)
	if err != nil {
		return checks.Effect{}, err
	}
	next := nextEntry(w)
	a, err := around(ctx, tx, orgID, next.At, []*stored{r})
	if err != nil {
		return checks.Effect{}, err
	}
	verdict, err := c.Verdict(evidence.EntryHeader{RecordedAt: evidence.At(next.At)})
	if err != nil {
		return checks.Effect{}, err
	}
	f := r.facts()
	ended := Concluded{Run: Run{ID: evidence.ID(c.RunID), Purpose: c.Purpose, State: evidence.State(c.AnswersState)}, Verdict: *verdict}
	if f.Running != nil && f.Running.ID == ended.Run.ID {
		ended.Run.Entered, ended.Run.Quorum, ended.Run.CreatedAt = f.Running.Entered, f.Running.Quorum, f.Running.CreatedAt
		if f.State == evidence.StateVerifying {
			runs, err := checks.VerdictRuns(ctx, tx, orgID, r.ID, f.Confirmed.Seq, r.FixAttempts)
			if err != nil {
				return checks.Effect{}, err
			}
			if f, err = f.withRuns(runs); err != nil {
				return checks.Effect{}, err
			}
		}
	}
	for i, o := range c.Run.Observations {
		signed := c.Statements[i]
		ended.Observations = append(ended.Observations, SignedObservation{Observation: o, RunID: signed.RunID, VantageID: signed.VantageID})
	}
	change, applied, err := Conclude(f, a.conditions(&r.record), ended, next)
	if err != nil {
		return checks.Effect{}, err
	}
	r.LastRunID, r.LastRunAt = &c.RunID, &next.At
	if applied {
		r.SingleVantagePoint = r.SingleVantagePoint || verdict.Policy.N == 1
		for _, o := range c.Statements {
			r.RelaxedNetwork = r.RelaxedNetwork || o.Netguard == evidence.NetguardRelaxed
			if !slices.Contains(r.ObservedReasons, o.OutcomeReason) {
				r.ObservedReasons = append(r.ObservedReasons, o.OutcomeReason)
			}
		}
	}
	entries, err := s.commit(ctx, tx, w, evidence.SystemActor(), r, change, a, next, &c.RunID)
	if err != nil {
		return checks.Effect{}, err
	}
	effect := checks.Effect{Applied: applied}
	for i, e := range change.Events {
		if e.Verdict != nil {
			effect.Entry, effect.CleanStreak = &entries[i], e.CleanStreak
		}
	}
	return effect, nil
}

const (
	// planLimit is how many cases a sweep looks at, and carryLimit how many it does something to, so that an organisation with
	// many cases does not keep the others waiting.
	planLimit  = 1000
	carryLimit = 100
)

// Sweep does what is due for the cases of an organisation: it starts runs, ends attempts whose window is over, and records that
// checks have stopped or go on. It can run in several servers at once, because every decision is made again under the lock.
func (s *Service) Sweep(ctx context.Context, orgID uuid.UUID) error {
	var due []uuid.UUID
	waiting, err := s.anyDue(ctx, orgID)
	if err != nil || !waiting {
		return err
	}
	// Most of what is looked at has to wait again, for example for a quota. That is noted for all of them at once.
	if err := s.write(ctx, orgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		due = nil
		now := w.Hold()
		current, err := policy.Get(ctx, tx, orgID)
		if err != nil {
			return err
		}
		cases, err := dueCases(ctx, tx, orgID, now, current.Version, planLimit)
		if err != nil || len(cases) == 0 {
			return err
		}
		a, err := around(ctx, tx, orgID, now, cases)
		if err != nil {
			return err
		}
		var later []*record
		for _, r := range cases {
			if p := r.plan(r.facts(), a.conditions(&r.record), a.policy.Version, now); !p.Due(now) {
				later = append(later, &r.record)
			} else if len(due) < carryLimit {
				due = append(due, r.ID)
			}
		}
		return replan(ctx, tx, orgID, later)
	}); err != nil {
		return err
	}
	var problems []error
	for _, id := range due {
		if ctx.Err() != nil {
			problems = append(problems, ctx.Err())
			break
		}
		err := s.write(ctx, orgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error { return s.carry(ctx, tx, w, id) })
		if err == nil || ctx.Err() != nil {
			continue
		}
		// It must not hold up the others, now or in the next sweep, where it would come first again.
		problems = append(problems, fmt.Errorf("case %s: %w", id, err), s.postpone(ctx, orgID, id))
	}
	return errors.Join(problems...)
}

// postpone lets a case wait for which the scheduler could not do what is due.
func (s *Service) postpone(ctx context.Context, orgID, id uuid.UUID) error {
	return s.write(ctx, orgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		current, err := policy.Get(ctx, tx, orgID)
		if err != nil {
			return err
		}
		return postponeCase(ctx, tx, orgID, id, w.Now(), current.Version)
	})
}

// anyDue looks without the lock, which would hold up others every few seconds for nothing.
func (s *Service) anyDue(ctx context.Context, orgID uuid.UUID) (found bool, err error) {
	err = s.Store.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		current, err := policy.Get(ctx, tx, orgID)
		if err != nil {
			return err
		}
		found, err = hasDueCases(ctx, tx, orgID, s.Clock.Now(), current.Version)
		return err
	})
	return found, err
}

// carry carries out what is due for one case.
func (s *Service) carry(ctx context.Context, tx store.Tx, w *ledger.Writer, id uuid.UUID) error {
	orgID := w.OrgID()
	r, err := getCase(ctx, tx, orgID, id)
	if err != nil {
		return err
	}
	now := w.Hold()
	a, err := around(ctx, tx, orgID, now, []*stored{r})
	if err != nil {
		return err
	}
	f := r.facts()
	for {
		next := nextEntry(w)
		c := a.conditions(&r.record)
		p := Next(f, c, next.At)
		if !p.Due(next.At) {
			r.plan(f, c, a.policy.Version, next.At)
			return replan(ctx, tx, orgID, []*record{&r.record})
		}
		change, err := Carry(p, f, c, next)
		if err != nil {
			return err
		}
		if p.Do == DoRun {
			switch wait, err := s.startOrWait(ctx, tx, w, r, &change.After); {
			case err != nil:
				return err
			case wait > 0:
				r.NextAt, r.PlannedSeq = new(next.At.Add(wait)), a.policy.Version
				return replan(ctx, tx, orgID, []*record{&r.record})
			}
		}
		if _, err := s.commit(ctx, tx, w, evidence.SystemActor(), r, change, a, next, nil); err != nil {
			return err
		}
		if f = change.After; p.Do == DoRun {
			return nil
		}
	}
}

// startOrWait starts a run that is due. If internal/checks does not allow it now, although the plan did, it returns how long to
// wait. Until then nothing has been changed.
func (s *Service) startOrWait(ctx context.Context, tx store.Tx, w *ledger.Writer, r *stored, f *Facts) (wait time.Duration, err error) {
	err = s.startRun(ctx, tx, w, r, f)
	limit, limited := errors.AsType[*checks.LimitError](err)
	switch {
	case limited:
		return limit.RetryAfter, nil
	case errors.Is(err, checks.ErrRunning), errors.Is(err, checks.ErrNotAuthorised):
		// A run that the case does not wait for has not ended yet, or the proof ends at this moment.
		s.Logger.WarnContext(ctx, "a check of a case is due but cannot start", "org_id", w.OrgID().String(), "case_id", r.ID.String(), "error", err.Error())
		return pollEvery, nil
	}
	return 0, err
}
