package checks

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/store"
)

// VantageReference names a vantage point.
type VantageReference struct {
	ID    uuid.UUID              `json:"id"`
	Name  string                 `json:"name"`
	Class evidence.OperatorClass `json:"class"`
}

// ResultState says whether a vantage point has a result.
type ResultState string

const (
	Observed ResultState = "observed"
	Waiting  ResultState = "waiting"
	NoAnswer ResultState = "no_answer"
	Revoked  ResultState = "revoked"
)

// Result is what became of one job of a run.
type Result struct {
	Vantage VantageReference
	State   ResultState
	// Observation is what the vantage point signed. It is set if and only if the state is Observed.
	Observation *evidence.Observation
	Digest      evidence.Digest
	// SignatureValid says whether the stored bytes have a valid signature of the key of the vantage point.
	SignatureValid bool
	KeyFingerprint evidence.Digest
}

// Summary is the conclusion of a run in short.
type Summary struct {
	RunID     uuid.UUID             `json:"runId"`
	CheckedAt time.Time             `json:"checkedAt"`
	Policy    evidence.QuorumPolicy `json:"policy"`
	Verdict   evidence.Outcome      `json:"verdict"`
	Reason    evidence.QuorumReason `json:"reason"`
	// Entry is the ledger entry with the verdict, or 0.
	Entry uint64 `json:"-"`
}

// DomainRuns are the last concluded ownership run of a domain and the one under way.
type DomainRuns struct {
	Last    *Summary
	Running *RunningRun
}

// RunningRun is a run without a verdict yet.
type RunningRun struct {
	RunID     uuid.UUID `json:"runId"`
	StartedAt time.Time `json:"startedAt"`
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

// Results returns what each vantage point of a run has said, by the name of the vantage point.
func Results(ctx context.Context, tx store.Tx, orgID, runID uuid.UUID) ([]Result, error) {
	rows, err := listResults(ctx, tx, orgID, runID)
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(rows))
	for _, row := range rows {
		r := Result{
			Vantage:        VantageReference{row.Vantage.ID, row.Vantage.Name, row.Vantage.Class},
			KeyFingerprint: evidence.Fingerprint(row.Vantage.PublicKey),
		}
		switch row.State {
		case jobQueued, jobLeased:
			r.State = Waiting
		case jobAnswered:
			r.State = Observed
		case jobAbandoned:
			r.State = NoAnswer
		case jobRevoked:
			r.State = Revoked
		default:
			return nil, fmt.Errorf("job %s has the unknown state %q", row.JobID, row.State)
		}
		if r.State == Observed {
			o, env, err := readObservation(row)
			if err != nil {
				return nil, err
			}
			r.Observation, r.Digest, r.SignatureValid = o, env.Digest(), env.SignedBy(row.Vantage.PublicKey)
		}
		out = append(out, r)
	}
	return out, nil
}

type checkBody struct {
	Recipe  string         `json:"recipe"`
	Version int            `json:"version"`
	Target  string         `json:"target"`
	Params  jsontext.Value `json:"params"`
}

type controlBody struct {
	Resolver          string   `json:"resolver,omitempty"`
	Resolved          bool     `json:"resolved"`
	EndpointReachable *bool    `json:"endpointReachable,omitempty"`
	EndpointFamilies  []string `json:"endpointFamilies,omitempty"`
}

type observationBody struct {
	ID             evidence.ID       `json:"id"`
	StartedAt      evidence.Time     `json:"startedAt"`
	FinishedAt     evidence.Time     `json:"finishedAt"`
	Control        controlBody       `json:"control"`
	Facts          jsontext.Value    `json:"facts"`
	Netguard       evidence.Netguard `json:"netguard"`
	AgentVersion   string            `json:"agentVersion"`
	EnvelopeDigest evidence.Digest   `json:"envelopeDigest"`
	Signature      string            `json:"signature"`
	KeyFingerprint string            `json:"keyFingerprint"`
}

type resultBody struct {
	Vantage       VantageReference `json:"vantage"`
	State         ResultState      `json:"state"`
	Outcome       evidence.Outcome `json:"outcome,omitempty"`
	OutcomeReason string           `json:"outcomeReason,omitempty"`
	Observation   *observationBody `json:"observation,omitempty"`
}

func newResultBody(r Result) resultBody {
	b := resultBody{Vantage: r.Vantage, State: r.State}
	if o := r.Observation; o != nil {
		signature := "invalid"
		if r.SignatureValid {
			signature = "valid"
		}
		b.Outcome, b.OutcomeReason = o.Outcome, o.OutcomeReason
		b.Observation = &observationBody{
			ID: o.JobID, StartedAt: o.StartedAt, FinishedAt: o.FinishedAt, Control: controlBody(o.Control), Facts: o.Facts, Netguard: o.Netguard,
			AgentVersion: o.AgentVersion, EnvelopeDigest: r.Digest, Signature: signature, KeyFingerprint: evidence.FormatFingerprint(r.KeyFingerprint),
		}
	}
	return b
}

type runBody struct {
	ID               uuid.UUID              `json:"id"`
	Purpose          evidence.Purpose       `json:"purpose"`
	Attempt          int                    `json:"attempt,omitempty"`
	State            string                 `json:"state"`
	CreatedAt        time.Time              `json:"createdAt"`
	ConcludedAt      *time.Time             `json:"concludedAt,omitempty"`
	Policy           evidence.QuorumPolicy  `json:"policy"`
	EligibleVantages *int                   `json:"eligibleVantages,omitempty"`
	Verdict          *evidence.Outcome      `json:"verdict,omitempty"`
	Reason           *evidence.QuorumReason `json:"reason,omitempty"`
	Applied          *bool                  `json:"applied,omitempty"`
	Entry            *uint64                `json:"entry,omitempty"`
	CleanStreak      *int                   `json:"cleanStreak,omitempty"`
	Netguard         *evidence.Netguard     `json:"netguard,omitempty"`
	Results          []resultBody           `json:"results"`
}

type runDetail struct {
	Run      runBody    `json:"run"`
	Check    checkBody  `json:"check"`
	CaseID   *uuid.UUID `json:"caseId,omitempty"`
	DomainID *uuid.UUID `json:"domainId,omitempty"`
}

// readRunDetail returns pgx.ErrNoRows, wrapped, if there is no such run.
func readRunDetail(ctx context.Context, tx store.Tx, orgID, runID uuid.UUID) (runDetail, error) {
	r, err := getRun(ctx, tx, orgID, runID, "")
	if err != nil {
		return runDetail{}, err
	}
	results, err := Results(ctx, tx, orgID, runID)
	if err != nil {
		return runDetail{}, err
	}
	d := runDetail{
		Run: runBody{
			ID: r.ID, Purpose: r.Purpose, Attempt: r.Attempt, State: "running", CreatedAt: r.CreatedAt.UTC(), Policy: r.Quorum,
			EligibleVantages: r.EligibleVantages, Verdict: r.Verdict, Reason: r.Reason, Applied: r.Applied, Entry: r.EntrySeq,
			CleanStreak: r.CleanStreak, Netguard: r.Netguard, Results: []resultBody{},
		},
		Check:  checkBody{r.Recipe.ID, r.Recipe.Version, r.Target, r.Params},
		CaseID: orNull(r.CaseID), DomainID: orNull(r.DomainID),
	}
	if r.ConcludedAt != nil {
		d.Run.State, d.Run.ConcludedAt = "concluded", new(r.ConcludedAt.UTC())
	}
	for _, result := range results {
		d.Run.Results = append(d.Run.Results, newResultBody(result))
	}
	return d, nil
}

// readEnvelope returns pgx.ErrNoRows, wrapped, if there is no such observation.
func readEnvelope(ctx context.Context, tx store.Tx, orgID, jobID uuid.UUID) (envelope []byte, err error) {
	err = tx.QueryRow(ctx, `select envelope from public.observations where org_id = $1 and job_id = $2`, orgID, jobID).Scan(&envelope)
	if err != nil {
		return nil, fmt.Errorf("read observation: %w", err)
	}
	return envelope, nil
}

func notFound(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
