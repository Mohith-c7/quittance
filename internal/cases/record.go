package cases

import (
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

// record is a row of cases. The JSON names are those of the columns: rows are written with jsonb_populate_recordset.
type record struct {
	ID          uuid.UUID `json:"id"`
	OrgID       uuid.UUID `json:"org_id"`
	Fingerprint rowDigest `json:"fingerprint"`
	Hostname    string    `json:"hostname"`

	DomainID     *uuid.UUID `json:"domain_id"`
	DomainName   string     `json:"domain_name"`
	ProofEndedAt *time.Time `json:"proof_ended_at"`
	RemovedSeq   *uint64    `json:"removed_seq"`
	RemovedAt    *time.Time `json:"removed_at"`

	Title    string            `json:"title"`
	TitleKey string            `json:"title_key"`
	Severity evidence.Severity `json:"severity"`
	Sources  []string          `json:"sources"`
	Findings int               `json:"findings"`

	MappingVersion int     `json:"mapping_version"`
	Recipe         *string `json:"recipe"`
	RecipeVersion  *int    `json:"recipe_version"`
	Params         *string `json:"params"`
	Cause          *Cause  `json:"cause"`

	State         evidence.State         `json:"state"`
	Version       uint64                 `json:"version"`
	CreatedSeq    uint64                 `json:"created_seq"`
	CreatedAt     time.Time              `json:"created_at"`
	EnteredSeq    uint64                 `json:"entered_seq"`
	EnteredAt     time.Time              `json:"entered_at"`
	EnteredEvent  evidence.CaseEventType `json:"entered_event"`
	EnteredReason *string                `json:"entered_reason"`
	EnteredRunID  *uuid.UUID             `json:"entered_run_id"`

	RunningRunID        *uuid.UUID `json:"running_run_id"`
	AttemptRunCreatedAt *time.Time `json:"attempt_run_created_at"`
	AttemptRunEndedAt   *time.Time `json:"attempt_run_ended_at"`
	AttemptRunExposed   *bool      `json:"attempt_run_exposed"`
	AttemptRunSeq       *uint64    `json:"attempt_run_seq"`
	Undecided           int        `json:"undecided"`
	SuspendedSeq        *uint64    `json:"suspended_seq"`
	SuspendedAt         *time.Time `json:"suspended_at"`

	ConfirmedSeq *uint64             `json:"confirmed_seq"`
	ConfirmedAt  *time.Time          `json:"confirmed_at"`
	DueAt        *time.Time          `json:"due_at"`
	WorkByType   *evidence.ActorType `json:"work_by_type"`
	WorkByID     *string             `json:"work_by_id"`

	ClaimSeq                *uint64    `json:"claim_seq"`
	ClaimedAt               *time.Time `json:"claimed_at"`
	ClaimM                  *int       `json:"claim_m"`
	ClaimN                  *int       `json:"claim_n"`
	ClaimK                  *int       `json:"claim_k"`
	ClaimMinIntervalSeconds *int64     `json:"claim_min_interval_seconds"`
	ClaimWindowSeconds      *int64     `json:"claim_window_seconds"`
	ClaimRunSeq             *uint64    `json:"claim_run_seq"`
	ClaimRunAt              *time.Time `json:"claim_run_at"`
	CleanRuns               *int       `json:"clean_runs"`
	FirstCleanAt            *time.Time `json:"first_clean_at"`

	WatchSeq       *uint64    `json:"watch_seq"`
	WatchSince     *time.Time `json:"watch_since"`
	WatchDueAt     *time.Time `json:"watch_due_at"`
	WatchFindingAt *time.Time `json:"watch_finding_at"`

	Reproductions int `json:"reproductions"`
	FixAttempts   int `json:"fix_attempts"`
	Watches       int `json:"watches"`

	LastRunID          *uuid.UUID `json:"last_run_id"`
	LastRunAt          *time.Time `json:"last_run_at"`
	ObservedReasons    []string   `json:"observed_reasons"`
	SingleVantagePoint bool       `json:"single_vantage_point"`
	RelaxedNetwork     bool       `json:"relaxed_network"`

	FindingSeq uint64     `json:"finding_seq"`
	NextAt     *time.Time `json:"next_at"`
	PlannedSeq uint64     `json:"planned_seq"`
}

// stored is a record with what the table of runs says about the run under way.
type stored struct {
	record
	RunningM, RunningN *int
	RunningSince       *time.Time
}

// rowDigest is a digest in a column of type bytea.
type rowDigest evidence.Digest

func (d rowDigest) MarshalText() ([]byte, error) { return []byte(`\x` + hex.EncodeToString(d[:])), nil }

// ScanBytes implements pgtype.BytesScanner.
func (d *rowDigest) ScanBytes(b []byte) error {
	if len(b) != len(d) {
		return errors.New("a fingerprint must have 32 bytes")
	}
	copy(d[:], b)
	return nil
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

func orNull[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

func utc(t *time.Time) time.Time { return value(t).UTC() }

func timeOrNull(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return new(t.UTC())
}

func entryOf(seq *uint64, at *time.Time) Entry {
	if seq == nil {
		return Entry{}
	}
	return Entry{Seq: *seq, At: utc(at)}
}

func (r *record) setCheck(m Mapping) {
	r.MappingVersion = m.Version
	if !m.Verifiable() {
		r.Cause = &m.Cause
		return
	}
	r.Recipe, r.RecipeVersion, r.Params = &m.Recipe.ID, &m.Recipe.Version, new(string(m.Params))
}

func (r *record) mapping() Mapping {
	if r.Recipe == nil {
		return Mapping{Version: r.MappingVersion, Cause: value(r.Cause)}
	}
	return Mapping{
		Version: r.MappingVersion, Recipe: evidence.Recipe{ID: *r.Recipe, Version: value(r.RecipeVersion)}, Params: jsontext.Value(value(r.Params)),
	}
}

// facts returns the facts of the decisions. The runs that count are not complete: Claim.Counted has their number and when
// the first ended, and Confirmed the entry. That is enough for everything but Conclude, for which withRuns adds the rest.
func (r *stored) facts() Facts {
	f := Facts{
		State: r.State, Entered: Entry{r.EnteredSeq, r.EnteredAt.UTC()}, Version: r.Version, Created: Entry{r.CreatedSeq, r.CreatedAt.UTC()},
		Severity: r.Severity, Undecided: r.Undecided, Suspended: entryOf(r.SuspendedSeq, r.SuspendedAt),
		Confirmed: rules.Run{Seq: value(r.ConfirmedSeq)}, ConfirmedAt: utc(r.ConfirmedAt), DueAt: utc(r.DueAt),
	}
	if m := r.mapping(); m.Verifiable() {
		check := rules.Check{Recipe: m.Recipe, Params: m.Params, Target: r.Hostname}.Prepared()
		f.Check = &check
		if purpose, ok := f.purpose(); ok && r.RunningRunID != nil {
			// A case that leaves its state forgets its run, so the run was made for the present stay.
			f.Running = &Run{
				ID: evidence.ID(*r.RunningRunID), Purpose: purpose, State: r.State, Entered: r.EnteredSeq,
				Quorum: evidence.QuorumPolicy{M: value(r.RunningM), N: value(r.RunningN)}, CreatedAt: utc(r.RunningSince),
			}
		}
	}
	if r.AttemptRunEndedAt != nil {
		f.Last = &LastRun{
			CreatedAt: utc(r.AttemptRunCreatedAt), EndedAt: utc(r.AttemptRunEndedAt), SawExposure: value(r.AttemptRunExposed),
			Entry: entryOf(r.AttemptRunSeq, r.AttemptRunEndedAt),
		}
	}
	if r.WorkByType != nil {
		f.WorkBy = evidence.Actor{Type: *r.WorkByType, ID: value(r.WorkByID)}
	}
	if r.ClaimSeq != nil {
		f.Claim = &Claim{
			Entry: entryOf(r.ClaimSeq, r.ClaimedAt), LastRun: entryOf(r.ClaimRunSeq, r.ClaimRunAt),
			Policy: evidence.PolicySnapshot{
				M: value(r.ClaimM), N: value(r.ClaimN), K: value(r.ClaimK),
				MinIntervalSeconds: value(r.ClaimMinIntervalSeconds), WindowSeconds: value(r.ClaimWindowSeconds),
			},
			Counted: make([]rules.Run, value(r.CleanRuns)),
		}
		if len(f.Claim.Counted) > 0 {
			f.Claim.Counted[0].Observations = []rules.Observation{{FinishedAt: utc(r.FirstCleanAt)}}
		}
	}
	if r.WatchSince != nil {
		f.Watch = &Watch{Since: utc(r.WatchSince), DueAt: utc(r.WatchDueAt), FindingAt: utc(r.WatchFindingAt)}
	}
	return f
}

// withRuns completes the facts of a case that is being verified with the runs that its closure would rest on.
func (f Facts) withRuns(runs []rules.Run) (Facts, error) {
	i := slices.IndexFunc(runs, func(r rules.Run) bool { return r.Seq == f.Confirmed.Seq })
	if i < 0 {
		return Facts{}, fmt.Errorf("cases: there is no run for entry %d, which confirmed the exposure", f.Confirmed.Seq)
	}
	f.Confirmed = runs[i]
	counted := rules.CountedRuns(slices.Delete(slices.Clone(runs), i, i+1))
	if len(counted) != len(f.Claim.Counted) {
		return Facts{}, fmt.Errorf("cases: %d stored runs count, but the case has %d", len(counted), len(f.Claim.Counted))
	}
	claim := *f.Claim
	claim.Counted = counted
	f.Claim = &claim
	return f, nil
}

// entry is a row of case_entries.
type entry struct {
	Seq     uint64
	MovedTo evidence.State
}

// apply stores what a decision has changed. next is the first of its entries, and runID the run that decided, or nil.
func (r *record) apply(c Change, next Entry, runID *uuid.UUID) []entry {
	var entries []entry
	for i, e := range c.Events {
		at := entry{Seq: next.Seq + uint64(i)}
		if e.To != "" && e.To != e.From {
			at.MovedTo = e.To
			r.EnteredEvent, r.EnteredReason, r.EnteredRunID = e.Event, orNull(e.Reason), runID
			switch e.To {
			case evidence.StateNew:
				r.Reproductions++
			case evidence.StateVerifying:
				r.FixAttempts++
			case evidence.StateClosedVerified:
				r.Watches++
			}
		}
		if e.Event == evidence.CaseCreated || e.Event == evidence.CaseFindingAdded {
			r.FindingSeq = at.Seq
		}
		if e.Event == evidence.CaseClosedVerified || e.Event == evidence.CaseRecheckClean {
			r.WatchSeq = &at.Seq
		}
		entries = append(entries, at)
	}
	f := c.After
	r.State, r.Severity, r.Version = f.State, f.Severity, f.Version
	r.CreatedSeq, r.CreatedAt, r.EnteredSeq, r.EnteredAt = f.Created.Seq, f.Created.At, f.Entered.Seq, f.Entered.At
	r.Undecided, r.DueAt = f.Undecided, timeOrNull(f.DueAt)
	r.SuspendedSeq, r.SuspendedAt = orNull(f.Suspended.Seq), timeOrNull(f.Suspended.At)
	r.ConfirmedSeq, r.ConfirmedAt = orNull(f.Confirmed.Seq), timeOrNull(f.ConfirmedAt)
	r.WorkByType, r.WorkByID = orNull(f.WorkBy.Type), orNull(f.WorkBy.ID)
	r.RunningRunID = nil
	if f.Running != nil {
		r.RunningRunID = new(uuid.UUID(f.Running.ID))
	}
	r.AttemptRunCreatedAt, r.AttemptRunEndedAt, r.AttemptRunExposed, r.AttemptRunSeq = nil, nil, nil, nil
	if l := f.Last; l != nil {
		r.AttemptRunCreatedAt, r.AttemptRunEndedAt, r.AttemptRunExposed, r.AttemptRunSeq = &l.CreatedAt, &l.EndedAt, &l.SawExposure, orNull(l.Entry.Seq)
	}
	r.ClaimSeq, r.ClaimedAt, r.ClaimM, r.ClaimN, r.ClaimK, r.ClaimMinIntervalSeconds, r.ClaimWindowSeconds = nil, nil, nil, nil, nil, nil, nil
	r.ClaimRunSeq, r.ClaimRunAt, r.CleanRuns, r.FirstCleanAt = nil, nil, nil, nil
	if l := f.Claim; l != nil {
		p := l.Policy
		r.ClaimSeq, r.ClaimedAt, r.ClaimRunSeq, r.ClaimRunAt = &l.Entry.Seq, &l.Entry.At, orNull(l.LastRun.Seq), timeOrNull(l.LastRun.At)
		r.ClaimM, r.ClaimN, r.ClaimK, r.ClaimMinIntervalSeconds, r.ClaimWindowSeconds = &p.M, &p.N, &p.K, &p.MinIntervalSeconds, &p.WindowSeconds
		r.CleanRuns = new(len(l.Counted))
		if len(l.Counted) > 0 {
			r.FirstCleanAt = timeOrNull(l.Counted[0].Time())
		}
	}
	r.WatchSince, r.WatchDueAt, r.WatchFindingAt = nil, nil, nil
	if w := f.Watch; w != nil {
		r.WatchSince, r.WatchDueAt, r.WatchFindingAt = &w.Since, &w.DueAt, timeOrNull(w.FindingAt)
	} else {
		r.WatchSeq = nil
	}
	return entries
}

// addSource notes a further finding.
func (r *record) addSource(source string) {
	r.Findings++
	if !slices.Contains(r.Sources, source) {
		r.Sources = append(r.Sources, source)
	}
}

// titleKey is the form of a title by which lists sort and search. The database would lower the case by the rules of its own
// locale.
func titleKey(title string) string { return strings.ToLower(title) }

// pollEvery is how often a case is looked at that waits for something that ends without telling: vantage points that begin to
// report, and quotas.
const pollEvery = time.Minute

// plan notes when the scheduler has to look at the case again. A case that waits for a run, a proof or a person is looked at
// when that changes.
func (r *record) plan(f Facts, c Conditions, policyVersion uint64, now time.Time) Plan {
	p := Next(f, c, now)
	at := p.At
	if p.Wait == WaitVantagePoints || p.Wait == WaitQuota {
		if poll := now.Add(pollEvery); at.IsZero() || poll.Before(at) {
			at = poll
		}
	}
	r.NextAt, r.PlannedSeq = timeOrNull(at), policyVersion
	return p
}

func (r *record) observed() Observed {
	o := Observed{SingleVantagePoint: r.SingleVantagePoint, Relaxed: r.RelaxedNetwork}
	for _, reason := range r.ObservedReasons {
		o.Reasons = append(o.Reasons, recipes.Reason(reason))
	}
	return o
}
