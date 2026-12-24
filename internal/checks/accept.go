package checks

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/store"
)

// RefusalCode says why a result was not accepted.
type RefusalCode string

const (
	// RefusedMalformed: the envelope is not a signed observation, or has members or values that recipes.md does not allow.
	RefusedMalformed RefusalCode = "malformed_observation"
	// RefusedSignature: the key of the vantage point has not signed it.
	RefusedSignature RefusalCode = "invalid_signature"
	// RefusedUnknownJob: this vantage point has no such job.
	RefusedUnknownJob RefusalCode = "unknown_job"
	// RefusedMismatch: recipe, version, parameters or target are not those of the job.
	RefusedMismatch RefusalCode = "job_mismatch"
	// RefusedNoLease: the lease has run out, or the run is concluded, or the job was given up.
	RefusedNoLease RefusalCode = "lease_expired"
	// RefusedAnswered: the job has another result already.
	RefusedAnswered RefusalCode = "already_answered"
	// RefusedTooOld: the observation started before the entry that the run answers, or long before the lease.
	RefusedTooOld RefusalCode = "observation_too_old"
	// RefusedAhead: the observation finishes later than now. If that is because the clock of the vantage point is a little
	// ahead, the same result is accepted a moment later.
	RefusedAhead RefusalCode = "observation_in_future"
)

// Refusal is the error for a result that is not accepted. The job stays leased until its lease runs out.
type Refusal struct {
	Code   RefusalCode
	Detail string
}

func (r *Refusal) Error() string { return string(r.Code) + ": " + r.Detail }

func refuse(code RefusalCode, format string, args ...any) error {
	return &Refusal{code, fmt.Sprintf(format, args...)}
}

// Accept stores the signed result of a job. The error is a *Refusal if the result is not acceptable. The same bytes again
// are accepted again and change nothing, so a vantage point that got no answer can repeat its request.
//
// The caller has established who sends the result, with Authenticate, or because the vantage point is part of the server.
func (s *Service) Accept(ctx context.Context, vantageID uuid.UUID, raw []byte) error {
	if len(raw) > MaxObservationBytes {
		return refuse(RefusedMalformed, "the envelope has more than %d bytes", MaxObservationBytes)
	}
	env, err := evidence.ParseEnvelope(raw)
	if err != nil {
		return refuse(RefusedMalformed, "%v", err)
	}
	var v Vantage
	if err := s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		v, err = activeVantage(ctx, tx, vantageID)
		return err
	}); err != nil {
		return err
	}
	if !env.SignedBy(v.PublicKey) {
		return refuse(RefusedSignature, "the envelope is not signed by the key of vantage point %s", vantageID)
	}
	o, err := parseObservation(env)
	if err != nil {
		return refuse(RefusedMalformed, "%v", err)
	}
	if o.VantageID != evidence.ID(vantageID) {
		return refuse(RefusedUnknownJob, "the observation names vantage point %s", o.VantageID)
	}
	orgID, runID := uuid.UUID(o.OrgID), uuid.UUID(o.RunID)
	if err := s.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		return s.store(ctx, tx, orgID, o, env)
	}); err != nil {
		return err
	}
	s.concludeSoon(ctx, orgID, runID)
	return nil
}

// store checks the observation against its job and keeps it. It locks the run first, so that the run is not concluded
// meanwhile.
func (s *Service) store(ctx context.Context, tx store.Tx, orgID uuid.UUID, o *evidence.Observation, env *evidence.Envelope) error {
	r, err := getRun(ctx, tx, orgID, uuid.UUID(o.RunID), "for share")
	if errors.Is(err, pgx.ErrNoRows) {
		return refuse(RefusedUnknownJob, "there is no run %s", o.RunID)
	}
	if err != nil {
		return err
	}
	j, err := lockJob(ctx, tx, orgID, r.ID, uuid.UUID(o.JobID), uuid.UUID(o.VantageID))
	if errors.Is(err, pgx.ErrNoRows) {
		return refuse(RefusedUnknownJob, "the vantage point has no job %s", o.JobID)
	}
	if err != nil {
		return err
	}
	if j.Digest != nil {
		if bytes.Equal(j.Digest, digestBytes(env)) {
			return nil
		}
		return refuse(RefusedAnswered, "job %s has another result", o.JobID)
	}
	received := s.now()
	if r.ConcludedAt != nil || j.State != jobLeased || !received.Before(*j.LeaseExpiresAt) {
		return refuse(RefusedNoLease, "job %s is not leased any more", o.JobID)
	}
	want := rules.Check{Recipe: r.Recipe, Params: r.Params, Target: r.Target}
	if got := (rules.Check{Recipe: o.Recipe, Params: o.Params, Target: o.Target}); !got.Equal(want) {
		return refuse(RefusedMismatch, "recipe, version, parameters or target are not those of job %s", o.JobID)
	}
	recipe, ok := s.recipes.Lookup(r.Recipe.ID, r.Recipe.Version)
	if !ok {
		return fmt.Errorf("recipe %s version %d of run %s is not known", r.Recipe.ID, r.Recipe.Version, r.ID)
	}
	if err := checkReasons(o, recipe); err != nil {
		return err
	}
	if err := checkTimes(o, r, recipe, *j.LeasedAt, received); err != nil {
		return err
	}
	return insertObservation(ctx, tx, orgID, o, env, received)
}

// checkReasons refuses reasons that are not in the outcome table of the recipe. parseObservation has checked that they are in
// that of some recipe, and that they fit their outcomes.
func checkReasons(o *evidence.Observation, recipe recipes.Recipe) error {
	facts, err := ParseFacts(o.Facts)
	if err != nil {
		return err
	}
	table := recipe.Reasons()
	if !slices.Contains(table, recipes.Reason(o.OutcomeReason)) ||
		slices.ContainsFunc(facts.PerAddress, func(a recipes.AddressResult) bool { return !slices.Contains(table, a.Reason) }) {
		return refuse(RefusedMalformed, "a reason is not in the outcome table of recipe %s", recipe.ID())
	}
	return nil
}

// checkTimes refuses observations that no entry could rest on (evidence-spec.md, sections 4.2 and 9, step 8). There is no
// tolerance, because the verifier has none. An outcome that depends on the clock needs times that also fit the lease
// (recipes.md, section 5.3): that the observation is not newer than its receipt follows from the first rule.
func checkTimes(o *evidence.Observation, r run, recipe recipes.Recipe, leasedAt, received time.Time) error {
	started, finished := o.StartedAt.Time(), o.FinishedAt.Time()
	if started.Before(r.NotBefore) {
		return refuse(RefusedTooOld, "it started at %s, before entry %d of %s, which the run answers", o.StartedAt, r.AnswersSeq, evidence.At(r.NotBefore))
	}
	if finished.After(received) {
		return refuse(RefusedAhead, "it finished at %s, but it is only %s", o.FinishedAt, evidence.At(received))
	}
	if c, ok := recipe.(recipes.ClockDependent); ok && started.Before(leasedAt.Add(-c.ClockTolerance())) {
		return refuse(RefusedTooOld, "it started at %s, more than %s before the lease at %s", o.StartedAt, c.ClockTolerance(), evidence.At(leasedAt))
	}
	return nil
}

// strictEnvelope, strictStatement and strictFacts have every member that an honest vantage point writes. Verifiers ignore
// others, but the server does not keep them: a member that nobody checks could contain what must not be stored.
type strictEnvelope struct {
	PayloadType string `json:"payloadType"`
	Payload     string `json:"payload"`
	Signatures  []struct {
		KeyID string `json:"keyid"`
		Sig   string `json:"sig"`
	} `json:"signatures"`
}

type strictStatement struct {
	Type    string `json:"_type"`
	Subject []struct {
		Name   string            `json:"name"`
		Digest map[string]string `json:"digest"`
	} `json:"subject"`
	PredicateType string               `json:"predicateType"`
	Predicate     evidence.Observation `json:"predicate"`
}

// parseObservation returns the observation in an envelope if it has nothing else in it and its facts are within the bounds of
// recipes.md. It does not check the signature.
func parseObservation(env *evidence.Envelope) (*evidence.Observation, error) {
	p, err := env.Statement()
	if err != nil {
		return nil, err
	}
	o, ok := p.(*evidence.Observation)
	if !ok {
		return nil, fmt.Errorf("the statement is a %s", p.PredicateType())
	}
	var e strictEnvelope
	var st strictStatement
	if json.Unmarshal(env.Bytes(), &e, json.RejectUnknownMembers(true)) != nil || len(e.Signatures) != 1 ||
		len(e.Signatures[0].KeyID) > 100 || json.Unmarshal(env.Payload(), &st, json.RejectUnknownMembers(true)) != nil ||
		len(st.Subject[0].Digest) != 1 {
		return nil, errors.New("the envelope has more in it than one signed observation") // Not the text of the error, which can quote it.
	}
	outcome, known := recipes.OutcomeOf(recipes.Reason(o.OutcomeReason))
	if !known || string(outcome) != string(o.Outcome) {
		return nil, errors.New("outcome and reason are not in the tables of the recipes")
	}
	if !resolver(o.Control.Resolver) {
		return nil, errors.New("the resolver is not an address with a port")
	}
	return o, checkFacts(o.Facts)
}
