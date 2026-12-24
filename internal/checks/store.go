package checks

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Vantage is a vantage point of the installation.
type Vantage struct {
	ID        uuid.UUID
	Name      string
	Class     evidence.OperatorClass
	PublicKey ed25519.PublicKey
	RevokedAt *time.Time
	// LastSeenAt and ClockOffset are nil until it has reported.
	LastSeenAt  *time.Time
	ClockOffset *time.Duration
}

// Reporting reports whether the vantage point has asked for work lately.
func (v Vantage) Reporting(now time.Time) bool {
	return v.RevokedAt == nil && v.LastSeenAt != nil && now.Sub(*v.LastSeenAt) < SilentAfter
}

// ClockInBounds reports whether its clock was right at the last report. It is false if there was none.
func (v Vantage) ClockInBounds() bool {
	return v.ClockOffset != nil && v.ClockOffset.Abs() <= ClockBound
}

// Available reports whether the vantage point can take part now: it reports, and its clock is within the bound.
func (v Vantage) Available(now time.Time) bool { return v.Reporting(now) && v.ClockInBounds() }

const selectVantage = `select id, name, operator_class, public_key, revoked_at, last_seen_at, clock_offset_ms from public.vantages `

func scanVantage(row pgx.CollectableRow) (v Vantage, err error) {
	var key []byte
	var offset *int64
	err = row.Scan(&v.ID, &v.Name, &v.Class, &key, &v.RevokedAt, &v.LastSeenAt, &offset)
	v.PublicKey = key
	if offset != nil {
		v.ClockOffset = new(time.Duration(*offset) * time.Millisecond)
	}
	return v, err
}

func activeVantages(ctx context.Context, tx store.Tx) ([]Vantage, error) {
	rows, err := tx.Query(ctx, selectVantage+`where revoked_at is null`)
	if err != nil {
		return nil, fmt.Errorf("list vantage points: %w", err)
	}
	all, err := pgx.CollectRows(rows, scanVantage)
	if err != nil {
		return nil, fmt.Errorf("list vantage points: %w", err)
	}
	return all, nil
}

func activeVantage(ctx context.Context, tx store.Tx, id uuid.UUID) (Vantage, error) {
	rows, err := tx.Query(ctx, selectVantage+`where id = $1 and revoked_at is null`, id)
	if err != nil {
		return Vantage{}, fmt.Errorf("look up vantage point: %w", err)
	}
	v, err := pgx.CollectExactlyOneRow(rows, scanVantage)
	if errors.Is(err, pgx.ErrNoRows) {
		return Vantage{}, ErrUnknownVantage
	}
	if err != nil {
		return Vantage{}, fmt.Errorf("look up vantage point: %w", err)
	}
	return v, nil
}

func vantageByCredential(ctx context.Context, tx store.Tx, hash []byte) (id uuid.UUID, err error) {
	err = tx.QueryRow(ctx, `select id from public.vantages where credential_hash = $1 and revoked_at is null`, hash).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, ErrUnknownVantage
	}
	if err != nil {
		return id, fmt.Errorf("look up vantage point: %w", err)
	}
	return id, nil
}

func recordReport(ctx context.Context, tx store.Tx, id uuid.UUID, r Report, offset time.Duration, now time.Time) error {
	// Rounded away from zero, so that an offset just beyond ClockBound does not look as if it were within.
	milliseconds := offset.Milliseconds()
	switch rest := offset % time.Millisecond; {
	case rest > 0:
		milliseconds++
	case rest < 0:
		milliseconds--
	}
	families := r.Families
	if families == nil {
		families = []string{}
	}
	tag, err := tx.Exec(ctx, `
		update public.vantages set last_seen_at = $2, agent_version = $3, address_families = $4, clock_offset_ms = $5,
			clock_right_at = case when $6 then $2 else clock_right_at end
		where id = $1 and revoked_at is null`, id, now, r.AgentVersion, families, milliseconds, offset.Abs() <= ClockBound)
	if err != nil {
		return fmt.Errorf("record report of vantage point: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUnknownVantage
	}
	return nil
}

func organizationsWithJobs(ctx context.Context, tx store.Tx, vantageID uuid.UUID, now time.Time) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `select org_id from public.organizations_with_jobs($1, $2)`, vantageID, now)
	if err != nil {
		return nil, fmt.Errorf("look for jobs: %w", err)
	}
	orgs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("look for jobs: %w", err)
	}
	return orgs, nil
}

// run is a row of runs.
type run struct {
	ID uuid.UUID
	Request
	NotBefore, CreatedAt, Deadline time.Time

	// The conclusion.
	ConcludedAt      *time.Time
	EligibleVantages *int
	Verdict          *evidence.Outcome
	Reason           *evidence.QuorumReason
	Netguard         *evidence.Netguard
	Applied          *bool
	EntrySeq         *uint64
	CleanStreak      *int
}

func insertRun(ctx context.Context, tx store.Tx, orgID uuid.UUID, r run) error {
	if _, err := tx.Exec(ctx, `
		insert into public.runs (id, org_id, purpose, target, recipe, recipe_version, params, domain_id, case_id, attempt,
			answers_state, answers_seq, not_before, quorum_m, quorum_n, created_at, deadline)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
		r.ID, orgID, string(r.Purpose), r.Target, r.Recipe.ID, r.Recipe.Version, string(r.Params), orNull(r.DomainID), orNull(r.CaseID),
		orNull(r.Attempt), r.AnswersState, r.AnswersSeq, r.NotBefore, r.Quorum.M, r.Quorum.N, r.CreatedAt, r.Deadline); err != nil {
		return fmt.Errorf("create run: %w", err)
	}
	return nil
}

func orNull[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

func orZero[T any](v *T) (value T) {
	if v != nil {
		value = *v
	}
	return value
}

// getRun returns pgx.ErrNoRows, wrapped, if there is no such run. suffix may add a locking clause.
func getRun(ctx context.Context, tx store.Tx, orgID, id uuid.UUID, suffix string) (r run, err error) {
	var params string
	var domainID, caseID *uuid.UUID
	var attempt *int
	err = tx.QueryRow(ctx, `
		select id, purpose, target, recipe, recipe_version, params, domain_id, case_id, attempt, answers_state, answers_seq,
			not_before, quorum_m, quorum_n, created_at, deadline,
			concluded_at, eligible_vantages, verdict, reason, netguard, applied, entry_seq, clean_streak
		from public.runs where org_id = $1 and id = $2 `+suffix, orgID, id).Scan(
		&r.ID, &r.Purpose, &r.Target, &r.Recipe.ID, &r.Recipe.Version, &params, &domainID, &caseID, &attempt, &r.AnswersState, &r.AnswersSeq,
		&r.NotBefore, &r.Quorum.M, &r.Quorum.N, &r.CreatedAt, &r.Deadline,
		&r.ConcludedAt, &r.EligibleVantages, &r.Verdict, &r.Reason, &r.Netguard, &r.Applied, &r.EntrySeq, &r.CleanStreak)
	if err != nil {
		return run{}, fmt.Errorf("read run: %w", err)
	}
	r.Params, r.DomainID, r.CaseID, r.Attempt = []byte(params), orZero(domainID), orZero(caseID), orZero(attempt)
	return r, nil
}

func isRunning(ctx context.Context, tx store.Tx, orgID uuid.UUID, s Subject) (running bool, err error) {
	if err := tx.QueryRow(ctx, `
		select exists (select from public.runs
			where org_id = $1 and concluded_at is null and (domain_id = $2 or case_id = $3))`,
		orgID, orNull(s.DomainID), orNull(s.CaseID)).Scan(&running); err != nil {
		return false, fmt.Errorf("look for a run under way: %w", err)
	}
	return running, nil
}

// lastRunOf returns when the last run with the target was created, or nil.
func lastRunOf(ctx context.Context, tx store.Tx, orgID uuid.UUID, s Subject) (at *time.Time, err error) {
	if err := tx.QueryRow(ctx, `
		select max(created_at) from public.runs
		where org_id = $1 and target = $2 and (purpose = 'ownership') = $3`,
		orgID, s.Target, s.Purpose == evidence.PurposeOwnership).Scan(&at); err != nil {
		return nil, fmt.Errorf("look for the last run: %w", err)
	}
	return at, nil
}

func countOpenRuns(ctx context.Context, tx store.Tx, orgID uuid.UUID) (n int64, err error) {
	if err := tx.QueryRow(ctx, `select count(*) from public.runs where org_id = $1 and concluded_at is null`, orgID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count runs: %w", err)
	}
	return n, nil
}

// nthNewestRun returns when the n-th newest run was created, or nil if there are fewer after since.
func nthNewestRun(ctx context.Context, tx store.Tx, orgID uuid.UUID, n int64, since time.Time) (*time.Time, error) {
	var at time.Time
	err := tx.QueryRow(ctx, `
		select created_at from public.runs where org_id = $1 and created_at > $2 order by created_at desc offset $3 limit 1`,
		orgID, since, n-1).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("count runs: %w", err)
	}
	return &at, nil
}

// The states of a job. 0008_checks.sql says what they mean.
const (
	jobQueued    = "queued"
	jobLeased    = "leased"
	jobAnswered  = "answered"
	jobAbandoned = "abandoned"
	jobRevoked   = "revoked"
)

func insertJob(ctx context.Context, tx store.Tx, orgID, runID, vantageID uuid.UUID, available time.Time) error {
	if _, err := tx.Exec(ctx, `
		insert into public.jobs (id, org_id, run_id, vantage_id, state, available_at, attempts) values ($1, $2, $3, $4, 'queued', $5, 0)`,
		uuid.NewV7(), orgID, runID, vantageID, available); err != nil {
		return fmt.Errorf("create job: %w", err)
	}
	return nil
}

// lockNextJob returns the job that has waited longest among those that can be leased: the queued ones, and those whose
// lease has run out. Jobs that somebody else is leasing are passed over. Attempt is that of the last lease. Without a job it
// returns pgx.ErrNoRows, wrapped.
func lockNextJob(ctx context.Context, tx store.Tx, orgID, vantageID uuid.UUID, now time.Time) (j Job, s Subject, err error) {
	j.OrgID, j.VantageID = orgID, vantageID
	var params string
	var domainID, caseID *uuid.UUID
	err = tx.QueryRow(ctx, `
		select j.id, j.run_id, r.recipe, r.recipe_version, r.params, r.target, j.attempts, r.purpose, r.domain_id, r.case_id
		from public.jobs j
		join public.runs r on r.org_id = j.org_id and r.id = j.run_id
		where j.org_id = $1 and j.vantage_id = $2 and j.available_at <= $3
		  and (j.state = 'queued' or j.state = 'leased' and j.lease_expires_at <= $3 and j.attempts < $4)
		  and r.concluded_at is null and r.deadline > $3
		order by j.available_at, j.id
		limit 1
		for update of j skip locked`, orgID, vantageID, now, MaxAttempts).Scan(
		&j.ID, &j.RunID, &j.Recipe.ID, &j.Recipe.Version, &params, &j.Target, &j.Attempt, &s.Purpose, &domainID, &caseID)
	if err != nil {
		return Job{}, Subject{}, fmt.Errorf("look for a job: %w", err)
	}
	j.Params = []byte(params)
	s.Target, s.Params, s.DomainID, s.CaseID = j.Target, j.Params, orZero(domainID), orZero(caseID)
	return j, s, nil
}

func leaseJob(ctx context.Context, tx store.Tx, orgID, id uuid.UUID, now, expires time.Time) error {
	if _, err := tx.Exec(ctx, `
		update public.jobs set state = 'leased', attempts = attempts + 1, leased_at = $3, lease_expires_at = $4
		where org_id = $1 and id = $2`, orgID, id, now, expires); err != nil {
		return fmt.Errorf("lease job: %w", err)
	}
	return nil
}

// returnJob returns the run of the job, or pgx.ErrNoRows, wrapped, if the vantage point does not have this lease of it.
func returnJob(ctx context.Context, tx store.Tx, orgID, id, vantageID uuid.UUID, attempt int) (runID uuid.UUID, err error) {
	if err := tx.QueryRow(ctx, `
		update public.jobs set state = case when attempts < $4 then 'queued' else 'abandoned' end
		where org_id = $1 and id = $2 and vantage_id = $3 and state = 'leased' and attempts = $5
		returning run_id`, orgID, id, vantageID, MaxAttempts, attempt).Scan(&runID); err != nil {
		return runID, fmt.Errorf("return job: %w", err)
	}
	return runID, nil
}

func abandonJob(ctx context.Context, tx store.Tx, orgID, id uuid.UUID) error {
	if _, err := tx.Exec(ctx, `update public.jobs set state = 'abandoned' where org_id = $1 and id = $2`, orgID, id); err != nil {
		return fmt.Errorf("give up job: %w", err)
	}
	return nil
}

type leasedJob struct {
	State                    string
	LeasedAt, LeaseExpiresAt *time.Time
	// Digest is that of the stored observation, or nil.
	Digest []byte
}

func lockJob(ctx context.Context, tx store.Tx, orgID, runID, id, vantageID uuid.UUID) (j leasedJob, err error) {
	err = tx.QueryRow(ctx, `
		select state, leased_at, lease_expires_at from public.jobs
		where org_id = $1 and run_id = $2 and id = $3 and vantage_id = $4 for update`, orgID, runID, id, vantageID).
		Scan(&j.State, &j.LeasedAt, &j.LeaseExpiresAt)
	if err != nil {
		return j, fmt.Errorf("read job: %w", err)
	}
	// A new statement, so that it sees what a previous holder of the lock committed.
	err = tx.QueryRow(ctx, `select envelope_digest from public.observations where org_id = $1 and job_id = $2`, orgID, id).Scan(&j.Digest)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return j, fmt.Errorf("read job: %w", err)
	}
	return j, nil
}

func digestBytes(env *evidence.Envelope) []byte { d := env.Digest(); return d[:] }

func insertObservation(ctx context.Context, tx store.Tx, orgID uuid.UUID, o *evidence.Observation, env *evidence.Envelope, received time.Time) error {
	if _, err := tx.Exec(ctx, `
		insert into public.observations (job_id, org_id, run_id, vantage_id, envelope, envelope_digest, outcome, received_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8)`,
		uuid.UUID(o.JobID), orgID, uuid.UUID(o.RunID), uuid.UUID(o.VantageID), env.Bytes(), digestBytes(env), string(o.Outcome), received); err != nil {
		return fmt.Errorf("store observation: %w", err)
	}
	if _, err := tx.Exec(ctx, `update public.jobs set state = 'answered' where org_id = $1 and id = $2`, orgID, uuid.UUID(o.JobID)); err != nil {
		return fmt.Errorf("complete job: %w", err)
	}
	return nil
}

// closeHopelessJobs ends the jobs from which nothing can come any more: those of revoked vantage points, those that were
// leased as often as allowed, and those of vantage points that have not reported with a right clock for SilentAfter, so
// that they got no work. One report with a wrong clock does not count: the offset includes the time that a report travels,
// and the next one may be faster. It passes over jobs that somebody else has locked, so it never waits while it holds
// several of them.
func closeHopelessJobs(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time) error {
	if _, err := tx.Exec(ctx, `
		with hopeless as (
			select j.id, case when v.revoked_at is null then 'abandoned' else 'revoked' end as state
			from public.jobs j
			join public.vantages v on v.id = j.vantage_id
			where j.org_id = $1 and j.state in ('queued', 'leased')
			  and (v.revoked_at is not null
			    or j.state = 'leased' and j.lease_expires_at <= $2 and j.attempts >= $3
			    or (j.state = 'queued' or j.lease_expires_at <= $2) and j.available_at <= $4
			      and (v.clock_right_at is null or v.clock_right_at <= $4))
			for update of j skip locked)
		update public.jobs j set state = h.state from hopeless h where j.org_id = $1 and j.id = h.id`,
		orgID, now, MaxAttempts, now.Add(-SilentAfter)); err != nil {
		return fmt.Errorf("give up jobs: %w", err)
	}
	return nil
}

// A run can be concluded when none of its jobs is open, or its time is up.
const readyRun = ` concluded_at is null and (deadline <= $2 or not exists (
	select from public.jobs j where j.org_id = r.org_id and j.run_id = r.id and j.state in ('queued', 'leased')))`

func readyRuns(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `select id from public.runs r where org_id = $1 and `+readyRun+` order by created_at, id`, orgID, now)
	if err != nil {
		return nil, fmt.Errorf("look for runs to conclude: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("look for runs to conclude: %w", err)
	}
	return ids, nil
}

func isReady(ctx context.Context, tx store.Tx, orgID, runID uuid.UUID, now time.Time) (ready bool, err error) {
	if err := tx.QueryRow(ctx, `select exists (select from public.runs r where org_id = $1 and id = $3 and `+readyRun+`)`,
		orgID, now, runID).Scan(&ready); err != nil {
		return false, fmt.Errorf("look at run: %w", err)
	}
	return ready, nil
}

// result is one job of a run, with its observation if there is one.
type result struct {
	JobID    uuid.UUID
	State    string
	Vantage  Vantage
	Envelope []byte
	Digest   []byte
}

// listResults returns the jobs of a run by the name of the vantage point.
func listResults(ctx context.Context, tx store.Tx, orgID, runID uuid.UUID) ([]result, error) {
	rows, err := tx.Query(ctx, `
		select j.id, j.state, v.id, v.name, v.operator_class, v.public_key, v.revoked_at, o.envelope, o.envelope_digest
		from public.jobs j
		join public.vantages v on v.id = j.vantage_id
		left join public.observations o on o.org_id = j.org_id and o.job_id = j.id
		where j.org_id = $1 and j.run_id = $2
		order by v.name, v.id`, orgID, runID)
	if err != nil {
		return nil, fmt.Errorf("list results: %w", err)
	}
	results, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (r result, err error) {
		var key []byte
		err = row.Scan(&r.JobID, &r.State, &r.Vantage.ID, &r.Vantage.Name, &r.Vantage.Class, &key, &r.Vantage.RevokedAt, &r.Envelope, &r.Digest)
		r.Vantage.PublicKey = key
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("list results: %w", err)
	}
	return results, nil
}

func concludeRun(ctx context.Context, tx store.Tx, orgID uuid.UUID, r run, counted []uuid.UUID) error {
	tag, err := tx.Exec(ctx, `
		update public.runs set concluded_at = $3, eligible_vantages = $4, verdict = $5, reason = $6, netguard = $7, applied = $8,
			entry_seq = $9, clean_streak = $10
		where org_id = $1 and id = $2 and concluded_at is null`,
		orgID, r.ID, r.ConcludedAt, r.EligibleVantages, r.Verdict, r.Reason, r.Netguard, r.Applied, r.EntrySeq, r.CleanStreak)
	if err != nil {
		return fmt.Errorf("conclude run: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("conclude run: run %s has been concluded already", r.ID)
	}
	// What did not count is either from a vantage point that has been revoked, or never came.
	if _, err := tx.Exec(ctx, `
		update public.jobs j set state = case when j.state = 'answered' or v.revoked_at is not null then 'revoked' else 'abandoned' end
		from public.vantages v
		where v.id = j.vantage_id and j.org_id = $1 and j.run_id = $2 and j.state in ('queued', 'leased', 'answered') and j.id <> all ($3)`,
		orgID, r.ID, counted); err != nil {
		return fmt.Errorf("close jobs: %w", err)
	}
	return nil
}

// OwnershipRuns returns the runs of each domain that has any.
func OwnershipRuns(ctx context.Context, tx store.Tx, orgID uuid.UUID, domains []uuid.UUID) (map[uuid.UUID]DomainRuns, error) {
	rows, err := tx.Query(ctx, `
		select distinct on (domain_id, concluded_at is null)
			domain_id, id, created_at, concluded_at, quorum_m, quorum_n, coalesce(verdict, ''), coalesce(reason, ''), coalesce(entry_seq, 0)
		from public.runs
		where org_id = $1 and domain_id = any ($2)
		order by domain_id, concluded_at is null, created_at desc, id desc`, orgID, domains)
	if err != nil {
		return nil, fmt.Errorf("list ownership runs: %w", err)
	}
	defer rows.Close()
	all := map[uuid.UUID]DomainRuns{}
	for rows.Next() {
		var domainID uuid.UUID
		var s Summary
		var created time.Time
		var concluded *time.Time
		if err := rows.Scan(&domainID, &s.RunID, &created, &concluded, &s.Policy.M, &s.Policy.N, &s.Verdict, &s.Reason, &s.Entry); err != nil {
			return nil, fmt.Errorf("list ownership runs: %w", err)
		}
		runs := all[domainID]
		if concluded == nil {
			runs.Running = &RunningRun{RunID: s.RunID, StartedAt: created.UTC()}
		} else {
			s.CheckedAt = concluded.UTC()
			runs.Last = &s
		}
		all[domainID] = runs
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list ownership runs: %w", err)
	}
	return all, nil
}

// LastChecked returns when each of the targets was last checked by a run of a case, which excludes ownership runs. A target
// that never was is not in the map.
func LastChecked(ctx context.Context, tx store.Tx, orgID uuid.UUID, targets []string) (map[string]time.Time, error) {
	rows, err := tx.Query(ctx, `
		select target, max(concluded_at) from public.runs
		where org_id = $1 and target = any ($2) and purpose <> 'ownership' and concluded_at is not null
		group by target`, orgID, targets)
	if err != nil {
		return nil, fmt.Errorf("look for the last checks: %w", err)
	}
	defer rows.Close()
	last := map[string]time.Time{}
	for rows.Next() {
		var target string
		var at time.Time
		if err := rows.Scan(&target, &at); err != nil {
			return nil, fmt.Errorf("look for the last checks: %w", err)
		}
		last[target] = at.UTC()
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("look for the last checks: %w", err)
	}
	return last, nil
}

// readEnvelope returns pgx.ErrNoRows, wrapped, if there is no such observation.
func readEnvelope(ctx context.Context, tx store.Tx, orgID, jobID uuid.UUID) (envelope []byte, err error) {
	err = tx.QueryRow(ctx, `select envelope from public.observations where org_id = $1 and job_id = $2`, orgID, jobID).Scan(&envelope)
	if err != nil {
		return nil, fmt.Errorf("read observation: %w", err)
	}
	return envelope, nil
}
