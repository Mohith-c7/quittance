package checks

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Sweep does what is due for the runs of one organisation: it gives up jobs from which nothing can come any more, and
// concludes the runs that have no open job or no time left. It can run in several servers at once.
func (s *Service) Sweep(ctx context.Context, orgID uuid.UUID) error {
	var ready []uuid.UUID
	if err := s.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) (err error) {
		if err := closeHopelessJobs(ctx, tx, orgID, s.now()); err != nil {
			return err
		}
		ready, err = readyRuns(ctx, tx, orgID, s.now())
		return err
	}); err != nil {
		return err
	}
	var problems []error
	for _, runID := range ready {
		if err := s.conclude(ctx, orgID, runID); err != nil { // One that fails must not hold up the others.
			problems = append(problems, fmt.Errorf("run %s: %w", runID, err))
		}
	}
	return errors.Join(problems...)
}

// concludeSoon concludes the run if it is ready. A failure is logged only: what led here is done, and Sweep tries again.
func (s *Service) concludeSoon(ctx context.Context, orgID, runID uuid.UUID) {
	if err := s.conclude(ctx, orgID, runID); err != nil {
		s.logger.ErrorContext(ctx, "a run could not be concluded and will be tried again", "org_id", orgID.String(), "run_id", runID.String(), "error", err.Error())
	}
}

// conclude turns the observations of a run into a verdict and hands it to whoever asked for it, all in one transaction. It
// does nothing if the run is not ready, or if somebody else was faster.
func (s *Service) conclude(ctx context.Context, orgID, runID uuid.UUID) error {
	return s.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		if ready, err := isReady(ctx, tx, orgID, runID, s.now()); err != nil || !ready {
			return err
		}
		w, err := s.ledger.Lock(ctx, tx, orgID)
		if err != nil {
			return err
		}
		// Accept may be adding a result to a run whose time is up. After this it cannot any more.
		r, err := getRun(ctx, tx, orgID, runID, "for update")
		if err != nil {
			return err
		}
		if r.ConcludedAt != nil {
			return nil
		}
		eligible, err := eligibleVantages(ctx, tx, orgID)
		if err != nil {
			return err
		}
		results, err := listResults(ctx, tx, orgID, runID)
		if err != nil {
			return err
		}
		c := &Conclusion{
			Subject: r.Subject, RunID: r.ID, AnswersState: r.AnswersState, AnswersSeq: r.AnswersSeq, Attempt: r.Attempt,
			Run: rules.Run{ID: evidence.ID(r.ID)},
			verdict: evidence.Verdict{
				RunID: evidence.ID(r.ID), Purpose: r.Purpose, Policy: r.Quorum, EligibleVantages: len(eligible),
				Observations: []evidence.ObservationRef{},
			},
		}
		netguard := evidence.NetguardEnforced
		counted := []uuid.UUID{}
		var votes []rules.Vote
		for _, result := range results {
			v, ok := eligible[result.Vantage.ID]
			if result.Envelope == nil || !ok {
				continue // An observation by a revoked key cannot support an entry (evidence-spec.md, section 6).
			}
			o, env, err := readObservation(result)
			if err != nil {
				return err
			}
			if !env.SignedBy(v.PublicKey) {
				return fmt.Errorf("the stored observation of job %s is not signed by its vantage point", result.JobID)
			}
			if o.Netguard == evidence.NetguardRelaxed {
				netguard = evidence.NetguardRelaxed
			}
			counted = append(counted, result.JobID)
			votes = append(votes, rules.Vote{Vantage: o.VantageID, Outcome: o.Outcome})
			c.verdict.Observations = append(c.verdict.Observations, evidence.ObservationRef{
				EnvelopeDigest: env.Digest(), VantageID: o.VantageID, OperatorClass: v.Class, Outcome: o.Outcome,
			})
			c.Run.Observations = append(c.Run.Observations, rules.Observation{
				Digest: env.Digest(), JobID: o.JobID, Outcome: o.Outcome, StartedAt: o.StartedAt.Time(), FinishedAt: o.FinishedAt.Time(),
				Check: rules.Check{Recipe: o.Recipe, Params: o.Params, Target: o.Target},
			})
		}
		if c.Run.Time().After(w.Now()) {
			// The clock of the server that accepted the result is ahead of this one. Sweep tries again.
			return errAheadOfClock
		}
		if c.verdict.Verdict, c.verdict.Reason, err = rules.Quorum(r.Quorum, len(eligible), votes); err != nil {
			return err
		}
		c.Run.Verdict = c.verdict.Verdict

		effect, err := s.handlers[r.Purpose].ConcludeRun(ctx, tx, w, c)
		if err != nil {
			return err
		}
		at := w.Now()
		if effect.Entry != nil {
			at, r.EntrySeq = effect.Entry.RecordedAt, &effect.Entry.Seq
		}
		r.ConcludedAt, r.EligibleVantages, r.Netguard = &at, new(len(eligible)), &netguard
		r.Verdict, r.Reason = &c.verdict.Verdict, &c.verdict.Reason
		r.Applied, r.CleanStreak = &effect.Applied, effect.CleanStreak
		return concludeRun(ctx, tx, orgID, r, counted)
	})
}

// readObservation parses a stored observation and checks that it is the one of its job.
func readObservation(r result) (*evidence.Observation, *evidence.Envelope, error) {
	env, err := evidence.ParseEnvelope(r.Envelope)
	if err != nil {
		return nil, nil, fmt.Errorf("observation of job %s: %w", r.JobID, err)
	}
	p, err := env.Statement()
	if err != nil {
		return nil, nil, fmt.Errorf("observation of job %s: %w", r.JobID, err)
	}
	o, ok := p.(*evidence.Observation)
	if !ok || o.JobID != evidence.ID(r.JobID) || o.VantageID != evidence.ID(r.Vantage.ID) {
		return nil, nil, fmt.Errorf("the stored observation of job %s is about something else", r.JobID)
	}
	return o, env, nil
}
