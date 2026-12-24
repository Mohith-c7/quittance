package cases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/assets"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
)

// The columns of a record, and those of them that change.
var (
	columns = columnsOf(reflect.TypeFor[record]())
	mutable = slices.DeleteFunc(slices.Clone(columns), func(c string) bool {
		return slices.Contains([]string{"id", "org_id", "fingerprint", "hostname", "title", "title_key", "mapping_version", "recipe", "recipe_version",
			"params", "cause", "created_seq", "created_at"}, c)
	})
)

func columnsOf(t reflect.Type) []string {
	var names []string
	for i := range t.NumField() {
		names = append(names, t.Field(i).Tag.Get("json"))
	}
	return names
}

func list(prefix string, names []string) string { return prefix + strings.Join(names, ", "+prefix) }

var (
	selectCase = `
	select ` + list("c.", columns) + `, r.quorum_m as running_m, r.quorum_n as running_n, r.created_at as running_since
	from public.cases c
	left join public.runs r on r.org_id = c.org_id and r.id = c.running_run_id
	where c.org_id = $1 `
	insertCases = `
	insert into public.cases (` + list("", columns) + `)
	select ` + list("x.", columns) + ` from jsonb_populate_recordset(null::public.cases, $1::jsonb) x`
	updateCases = `
	update public.cases c set (` + list("", mutable) + `) = (` + list("x.", mutable) + `)
	from jsonb_populate_recordset(null::public.cases, $2::jsonb) x where c.org_id = $1 and c.id = x.id`
)

func queryCases(ctx context.Context, tx store.Tx, orgID uuid.UUID, where string, args ...any) ([]*stored, error) {
	rows, err := tx.Query(ctx, selectCase+where, append([]any{orgID}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("read cases: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[stored])
	if err != nil {
		return nil, fmt.Errorf("read cases: %w", err)
	}
	return found, nil
}

// getCase returns pgx.ErrNoRows, wrapped, if there is no such case.
func getCase(ctx context.Context, tx store.Tx, orgID, id uuid.UUID) (*stored, error) {
	found, err := queryCases(ctx, tx, orgID, `and c.id = $2`, id)
	if err == nil && len(found) == 0 {
		err = fmt.Errorf("read case %s: %w", id, pgx.ErrNoRows)
	}
	if err != nil {
		return nil, err
	}
	return found[0], nil
}

// casesByFingerprint returns those that exist.
func casesByFingerprint(ctx context.Context, tx store.Tx, orgID uuid.UUID, fingerprints [][]byte) (map[rowDigest]*stored, error) {
	found, err := queryCases(ctx, tx, orgID, `and c.fingerprint = any ($2::bytea[])`, fingerprints)
	byFingerprint := map[rowDigest]*stored{}
	for _, r := range found {
		byFingerprint[r.Fingerprint] = r
	}
	return byFingerprint, err
}

// batch bounds how many rows one statement writes.
const batch = 1000

func writeCases(ctx context.Context, tx store.Tx, sql string, args []any, records []*record) error {
	for part := range slices.Chunk(records, batch) {
		rows, err := json.Marshal(part)
		if err != nil {
			return fmt.Errorf("encode cases: %w", err)
		}
		tag, err := tx.Exec(ctx, sql, append(slices.Clone(args), string(rows))...)
		if err != nil {
			return fmt.Errorf("store cases: %w", err)
		}
		if tag.RowsAffected() != int64(len(part)) {
			return fmt.Errorf("store cases: %d of %d rows were written", tag.RowsAffected(), len(part))
		}
	}
	return nil
}

func addCases(ctx context.Context, tx store.Tx, records []*record) error {
	return writeCases(ctx, tx, insertCases, nil, records)
}

func saveCases(ctx context.Context, tx store.Tx, orgID uuid.UUID, records ...*record) error {
	return writeCases(ctx, tx, updateCases, []any{orgID}, records)
}

// linked are the entries of a case.
type linked struct {
	caseID  uuid.UUID
	entries []entry
	// actedAt is set if a person or an API key acted on the case.
	actedAt *time.Time
}

func addEntries(ctx context.Context, tx store.Tx, orgID uuid.UUID, all []linked) error {
	var cases []uuid.UUID
	var seqs []uint64
	var moved []*string
	var acted []*time.Time
	for _, l := range all {
		for _, e := range l.entries {
			cases, seqs, moved, acted = append(cases, l.caseID), append(seqs, e.Seq), append(moved, orNull(string(e.MovedTo))), append(acted, l.actedAt)
		}
	}
	if _, err := tx.Exec(ctx, `
		insert into public.case_entries (org_id, seq, case_id, moved_to, acted_at)
		select $1, * from unnest($2::bigint[], $3::uuid[], $4::text[], $5::timestamptz[])`, orgID, seqs, cases, moved, acted); err != nil {
		return fmt.Errorf("store the entries of cases: %w", err)
	}
	return nil
}

// roomForActions returns the time after which people and keys have had fewer than limit entries for what they did to cases since
// then, or the zero time if that is so already.
func roomForActions(ctx context.Context, tx store.Tx, orgID uuid.UUID, since time.Time, limit int) (time.Time, error) {
	var at time.Time
	err := tx.QueryRow(ctx, `
		select acted_at from public.case_entries where org_id = $1 and acted_at > $2 order by acted_at desc limit 1 offset $3`,
		orgID, since, limit-1).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("count what was done to cases: %w", err)
	}
	return at, nil
}

// openStatesSQL is the view open.
var openStatesSQL = "('" + strings.Join(names(openStates), "', '") + "')"

func names[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

func countOpenCases(ctx context.Context, tx store.Tx, orgID uuid.UUID) (n int64, err error) {
	if err := tx.QueryRow(ctx, `select count(*) from public.cases where org_id = $1 and state in `+openStatesSQL, orgID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count open cases: %w", err)
	}
	return n, nil
}

// finding is a row of findings.
type finding struct {
	ID     uuid.UUID
	CaseID uuid.UUID
	Finding
	ReceivedAt time.Time
	ReceivedBy evidence.Actor
	FileSHA256 *evidence.Digest
	// Entry recorded the finding, or, if it is Repeated, is the last that stated a finding of the case.
	Entry    uint64
	Repeated bool
	// Number says which finding of its case it is, from 1.
	Number int
}

// arrived is how much the findings of an organisation have brought since a time.
type arrived struct {
	findings int
	entries  int // recorded a finding
}

func countArrived(ctx context.Context, tx store.Tx, orgID uuid.UUID, since time.Time) (a arrived, err error) {
	if err := tx.QueryRow(ctx, `
		select count(*), count(*) filter (where not repeated) from public.findings where org_id = $1 and received_at > $2`, orgID, since).Scan(&a.findings, &a.entries); err != nil {
		return a, fmt.Errorf("count findings: %w", err)
	}
	return a, nil
}

// nthArrived returns when the nth finding after since arrived, from 1.
func nthArrived(ctx context.Context, tx store.Tx, orgID uuid.UUID, since time.Time, n int) (at time.Time, err error) {
	if err := tx.QueryRow(ctx, `
		select received_at from public.findings where org_id = $1 and received_at > $2 order by received_at offset $3 limit 1`, orgID, since, n-1).Scan(&at); err != nil {
		return at, fmt.Errorf("look for an earlier finding: %w", err)
	}
	return at.UTC(), nil
}

func addFindings(ctx context.Context, tx store.Tx, orgID uuid.UUID, all []finding) error {
	for part := range slices.Chunk(all, batch) {
		type row struct {
			ID                uuid.UUID          `json:"id"`
			OrgID             uuid.UUID          `json:"org_id"`
			CaseID            uuid.UUID          `json:"case_id"`
			Source            string             `json:"source"`
			SourceRuleID      *string            `json:"source_rule_id"`
			Type              *string            `json:"type"`
			Title             string             `json:"title"`
			Severity          evidence.Severity  `json:"severity"`
			Matched           bool               `json:"matched"`
			MatchedScheme     *string            `json:"matched_scheme"`
			MatchedPort       *int               `json:"matched_port"`
			MatchedPath       *string            `json:"matched_path"`
			QueryRemoved      bool               `json:"query_removed"`
			ParametersRemoved bool               `json:"parameters_removed"`
			PathCut           bool               `json:"path_cut"`
			ObservedAt        *time.Time         `json:"observed_at"`
			ReceivedAt        time.Time          `json:"received_at"`
			ReceivedByType    evidence.ActorType `json:"received_by_type"`
			ReceivedByID      string             `json:"received_by_id"`
			FileSHA256        *rowDigest         `json:"file_sha256"`
			Entry             uint64             `json:"entry_seq"`
			Repeated          bool               `json:"repeated"`
			Number            int                `json:"number"`
		}
		rows := make([]row, len(part))
		for i, f := range part {
			at := f.MatchedAt
			// The database keeps microseconds. It would round the rest, which could lead into the year 10000, which no JSON can contain.
			observed := f.ObservedAt.Truncate(time.Microsecond)
			rows[i] = row{
				ID: f.ID, OrgID: orgID, CaseID: f.CaseID, Source: f.Source, SourceRuleID: orNull(f.SourceRuleID), Type: orNull(f.Type), Title: f.Title,
				Severity: f.Severity, Matched: !at.IsZero(), MatchedScheme: orNull(at.Scheme), MatchedPort: orNull(at.Port), MatchedPath: orNull(at.Path),
				QueryRemoved: at.QueryRemoved, ParametersRemoved: at.ParametersRemoved, PathCut: at.PathTruncated, ObservedAt: timeOrNull(observed),
				ReceivedAt: f.ReceivedAt, ReceivedByType: f.ReceivedBy.Type, ReceivedByID: f.ReceivedBy.ID, FileSHA256: (*rowDigest)(f.FileSHA256), Entry: f.Entry,
				Repeated: f.Repeated, Number: f.Number,
			}
		}
		encoded, err := json.Marshal(rows)
		if err != nil {
			return fmt.Errorf("encode findings: %w", err)
		}
		if _, err := tx.Exec(ctx, `insert into public.findings select * from jsonb_populate_recordset(null::public.findings, $1::jsonb)`, string(encoded)); err != nil {
			return fmt.Errorf("store findings: %w", err)
		}
	}
	return nil
}

// listFindings returns the findings of a case, the newest first, and one more than the page holds if there are more.
func listFindings(ctx context.Context, tx store.Tx, orgID, caseID uuid.UUID, page httpx.SeqPage) ([]finding, error) {
	rows, err := tx.Query(ctx, `
		select f.id, f.source, coalesce(f.source_rule_id, ''), coalesce(f.type, ''), f.title, f.severity, f.matched, c.hostname,
			coalesce(f.matched_scheme, ''), coalesce(f.matched_port, 0), coalesce(f.matched_path, ''), f.query_removed, f.parameters_removed, f.path_cut,
			f.observed_at, f.received_at, f.received_by_type, f.received_by_id::text, f.file_sha256, f.entry_seq, f.repeated, f.number
		from public.findings f
		join public.cases c on c.org_id = f.org_id and c.id = f.case_id
		where f.org_id = $1 and f.case_id = $2 and ($3::bigint = 0 or f.number < $3)
		order by f.number desc limit $4`, orgID, caseID, page.Before, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list findings: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (f finding, err error) {
		var matched bool
		var at Location
		var observed *time.Time
		var file []byte
		f.CaseID = caseID
		if err := row.Scan(&f.ID, &f.Source, &f.SourceRuleID, &f.Type, &f.Title, &f.Severity, &matched, &at.Host,
			&at.Scheme, &at.Port, &at.Path, &at.QueryRemoved, &at.ParametersRemoved, &at.PathTruncated,
			&observed, &f.ReceivedAt, &f.ReceivedBy.Type, &f.ReceivedBy.ID, &file, &f.Entry, &f.Repeated, &f.Number); err != nil {
			return f, err
		}
		if matched {
			f.MatchedAt = at
		}
		if len(file) > 0 {
			f.FileSHA256 = new(evidence.Digest(file))
		}
		if f.ReceivedAt = f.ReceivedAt.UTC(); observed != nil {
			f.ObservedAt = observed.UTC()
		}
		return f, nil
	})
	if err != nil {
		return nil, fmt.Errorf("list findings: %w", err)
	}
	return found, nil
}

// entriesOfCase returns the numbers of the entries about a case up to version, the newest first, and one more than the page
// holds if there are more.
func entriesOfCase(ctx context.Context, tx store.Tx, orgID, caseID uuid.UUID, version uint64, page httpx.SeqPage) ([]uint64, error) {
	rows, err := tx.Query(ctx, `
		select seq from public.case_entries where org_id = $1 and case_id = $2 and seq <= $3 and ($4::bigint = 0 or seq < $4)
		order by seq desc limit $5`, orgID, caseID, version, page.Before, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list the entries of a case: %w", err)
	}
	seqs, err := pgx.CollectRows(rows, pgx.RowTo[uint64])
	if err != nil {
		return nil, fmt.Errorf("list the entries of a case: %w", err)
	}
	return seqs, nil
}

// movesOfCase returns the entries that moved a case, the oldest first.
func movesOfCase(ctx context.Context, tx store.Tx, orgID, caseID uuid.UUID, version uint64) ([]entry, error) {
	rows, err := tx.Query(ctx, `
		select seq, moved_to from public.case_entries where org_id = $1 and case_id = $2 and seq <= $3 and moved_to is not null order by seq`,
		orgID, caseID, version)
	if err != nil {
		return nil, fmt.Errorf("list the states of a case: %w", err)
	}
	moves, err := pgx.CollectRows(rows, pgx.RowToStructByPos[entry])
	if err != nil {
		return nil, fmt.Errorf("list the states of a case: %w", err)
	}
	return moves, nil
}

// actorNames returns the names that the installation has now for people and keys.
func actorNames(ctx context.Context, tx store.Tx, orgID uuid.UUID, actors []evidence.Actor) (map[string]string, error) {
	var ids []uuid.UUID
	for _, a := range actors {
		if a.Type != evidence.ActorUser && a.Type != evidence.ActorAPIKey {
			continue
		}
		id, err := uuid.Parse(a.ID)
		if err != nil {
			return nil, fmt.Errorf("actor %q: %w", a.ID, err)
		}
		ids = append(ids, id)
	}
	found := map[string]string{}
	if len(ids) == 0 {
		return found, nil
	}
	rows, err := tx.Query(ctx, `
		select id::text, display_name from public.users where id = any ($2)
		union all
		select id::text, name from public.api_keys where org_id = $1 and id = any ($2)`, orgID, ids)
	if err != nil {
		return nil, fmt.Errorf("look for names: %w", err)
	}
	var id, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		found[id] = name
		return nil
	}); err != nil {
		return nil, fmt.Errorf("look for names: %w", err)
	}
	return found, nil
}

func isNotFound(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func hasDueCases(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, policyVersion uint64) (found bool, err error) {
	if err := tx.QueryRow(ctx, `select exists (select from public.cases c where c.org_id = $1 and `+isDue+`)`, orgID, now, policyVersion).Scan(&found); err != nil {
		return false, fmt.Errorf("look for due cases: %w", err)
	}
	return found, nil
}

// replan stores when to look at cases again.
func replan(ctx context.Context, tx store.Tx, orgID uuid.UUID, cases []*record) error {
	if len(cases) == 0 {
		return nil
	}
	ids, times := make([]uuid.UUID, len(cases)), make([]*time.Time, len(cases))
	for i, r := range cases {
		ids[i], times[i] = r.ID, r.NextAt
	}
	if _, err := tx.Exec(ctx, `
		update public.cases c set next_at = x.next_at, planned_seq = $2
		from unnest($3::uuid[], $4::timestamptz[]) x (id, next_at) where c.org_id = $1 and c.id = x.id`, orgID, cases[0].PlannedSeq, ids, times); err != nil {
		return fmt.Errorf("plan cases: %w", err)
	}
	return nil
}

// postponeCase lets a case wait that is due by isDue, unless somebody else has dealt with it meanwhile.
func postponeCase(ctx context.Context, tx store.Tx, orgID, id uuid.UUID, now time.Time, policyVersion uint64) error {
	if _, err := tx.Exec(ctx, `update public.cases c set next_at = $5, planned_seq = $3 where c.org_id = $1 and c.id = $4 and `+isDue,
		orgID, now, policyVersion, id, now.Add(pollEvery)); err != nil {
		return fmt.Errorf("postpone case %s: %w", id, err)
	}
	return nil
}

// ProofChanged implements assets.Cases.
func (s *Service) ProofChanged(ctx context.Context, tx store.Tx, orgID, domainID uuid.UUID, now time.Time) error {
	if _, err := tx.Exec(ctx, lookNow, orgID, domainID, now); err != nil {
		return fmt.Errorf("tell cases about a proof: %w", err)
	}
	return nil
}

// DomainRemoved implements assets.Cases. The cases stay, with the time from which there are no checks.
func (s *Service) DomainRemoved(ctx context.Context, tx store.Tx, orgID uuid.UUID, p assets.Proof, e ledger.Entry) error {
	ended := timeOrNull(p.EndedAt)
	if p.ChecksAllowed {
		ended = &e.RecordedAt
	}
	if _, err := tx.Exec(ctx, lookNow, orgID, p.DomainID, e.RecordedAt); err != nil {
		return fmt.Errorf("tell cases that a domain was removed: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		update public.cases set proof_ended_at = coalesce($3, proof_ended_at), removed_seq = $4, removed_at = $5
		where org_id = $1 and domain_id = $2`, orgID, p.DomainID, ended, e.Seq, e.RecordedAt); err != nil {
		return fmt.Errorf("tell cases that a domain was removed: %w", err)
	}
	return nil
}

// LostHostnames implements assets.Cases.
func (s *Service) LostHostnames(ctx context.Context, tx store.Tx, orgID uuid.UUID, domain string, limit int64) ([]string, error) {
	rows, err := tx.Query(ctx, `
		select distinct hostname from public.cases
		where org_id = $1 and domain_id is null and (hostname = $2 or right(hostname, length($2) + 1) = '.' || $2)
		  and not exists (select from public.hostnames h where h.org_id = $1 and h.name = hostname)
		order by hostname limit $3`, orgID, domain, limit)
	if err != nil {
		return nil, fmt.Errorf("look for host names of cases: %w", err)
	}
	lost, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("look for host names of cases: %w", err)
	}
	return lost, nil
}

// HostnamesAdded implements assets.Cases.
func (s *Service) HostnamesAdded(ctx context.Context, tx store.Tx, orgID, domainID uuid.UUID, domain string, hostnames []string, now time.Time) error {
	if _, err := tx.Exec(ctx, `
		update public.cases set domain_id = $2, domain_name = $3,
			next_at = case when state in ('new', 'verifying', 'closed_verified') and recipe is not null then $4 else next_at end
		where org_id = $1 and hostname = any ($5) and domain_id is null`, orgID, domainID, domain, now, hostnames); err != nil {
		return fmt.Errorf("give cases their domain back: %w", err)
	}
	return nil
}

// BlockedCases implements assets.Cases.
func (s *Service) BlockedCases(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, domains []uuid.UUID) (map[uuid.UUID]int, error) {
	rows, err := tx.Query(ctx, `
		select c.domain_id, count(*) from public.cases c `+joinProof+`
		where c.org_id = $1 and c.domain_id = any ($3) and `+needsCheckSQL+` and not `+allowedSQL+` group by c.domain_id`, orgID, now, domains)
	return collectCounts[uuid.UUID](rows, err)
}

// OpenCases implements assets.Cases.
func (s *Service) OpenCases(ctx context.Context, tx store.Tx, orgID uuid.UUID, hostnames []string) (map[string]int, error) {
	rows, err := tx.Query(ctx, `
		select hostname, count(*) from public.cases where org_id = $1 and hostname = any ($2) and state in `+openStatesSQL+` group by hostname`, orgID, hostnames)
	return collectCounts[string](rows, err)
}

// HasCase implements assets.Cases.
func (s *Service) HasCase(ctx context.Context, tx store.Tx, orgID uuid.UUID, hostname string) (found bool, err error) {
	if err := tx.QueryRow(ctx, `select exists (select from public.cases where org_id = $1 and hostname = $2)`, orgID, hostname).Scan(&found); err != nil {
		return false, fmt.Errorf("look for a case: %w", err)
	}
	return found, nil
}

// listCases returns the places of the cases on a page, and one more than it holds if there are more.
func listCases(ctx context.Context, tx store.Tx, arguments []any, order sortOrder, after *position, limit int) ([]position, error) {
	from := value(after)
	rows, err := tx.Query(ctx, listSQL(order), append(arguments, after != nil, from.Keys[0], from.Keys[1], from.Keys[2], from.ID, from.Title, limit+1)...)
	if err != nil {
		return nil, fmt.Errorf("list cases: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p position, err error) {
		return p, row.Scan(&p.ID, &p.Keys[0], &p.Keys[1], &p.Keys[2], &p.Title)
	})
	if err != nil {
		return nil, fmt.Errorf("list cases: %w", err)
	}
	return found, nil
}

func countCases(ctx context.Context, tx store.Tx, arguments []any) (counts, error) {
	c := counts{
		Views: zeros([]View{ViewOpen, ViewYours, ViewOverdue, ViewOnWatch, ViewAll}), States: zeros(caseStates),
		Severities: zeros(evidence.Severities()), NextActors: zeros(NextActors()),
	}
	rows, err := tx.Query(ctx, countSQL, arguments...)
	if err != nil {
		return c, fmt.Errorf("count cases: %w", err)
	}
	var state, severity, actor string
	var open, overdue, inView, matching bool
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&state, &severity, &actor, &open, &overdue, &inView, &matching, &n}, func() error {
		add := func(m map[string]int, key string, when bool) {
			if when {
				m[key] += n
			}
		}
		add(c.Views, string(ViewAll), true)
		add(c.Views, string(ViewOpen), open)
		add(c.Views, string(ViewYours), open && actor == string(ActorYou))
		add(c.Views, string(ViewOverdue), overdue)
		add(c.Views, string(ViewOnWatch), state == string(evidence.StateClosedVerified))
		add(c.States, state, inView)
		add(c.Severities, severity, inView)
		add(c.NextActors, actor, matching)
		if matching {
			c.Matching += n
		}
		return nil
	}); err != nil {
		return c, fmt.Errorf("count cases: %w", err)
	}
	return c, nil
}
