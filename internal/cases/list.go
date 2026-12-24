package cases

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
)

// filter selects cases. Zero values select everything, except that View is always set. No domain has the zero id, and
// parseFilter refuses it.
type filter struct {
	View       View
	States     []string
	Severities []string
	NextActor  NextActor
	DomainID   uuid.UUID
	Blocked    *bool
	Search     string
}

// sortOrder is a value of CaseSort.
type sortOrder string

const defaultSort sortOrder = "next"

// caseStates are the states in the order in which lists sort them, which is that of CaseState in the API.
var caseStates = []evidence.State{
	evidence.StateNew, evidence.StateConfirmed, evidence.StateNotReproduced, evidence.StateUnverifiable, evidence.StateRemediating,
	evidence.StateVerifying, evidence.StateClosedVerified, evidence.StateClosedAttested, evidence.StateRiskAccepted,
}

// rank is an SQL expression with the position of a column in values.
func rank[T ~string](column string, values []T) string {
	return `array_position(array['` + strings.Join(names(values), `', '`) + `'], ` + column + `)`
}

// sorting says how a list is sorted: by up to three numbers, the smallest first, and then by the id. A list by title is
// sorted by the first number, which puts cases without a title last, and by the title.
type sorting struct {
	keys  [3]string
	title string // "", "asc" or "desc"
}

const last = `9223372036854775807` // It sorts what has no value to the end.

func micros(column string) string { return `(extract(epoch from ` + column + `) * 1000000)::bigint` }

var sorts = func() map[sortOrder]sorting {
	severity, state := rank("severity", evidence.Severities()), rank("state", caseStates)
	one := func(expression string) sorting { return sorting{keys: [3]string{expression, "0", "0"}} }
	or := func(expression string) string { return `coalesce(` + expression + `, ` + last + `)` }
	return map[sortOrder]sorting{
		"next":      {keys: [3]string{rank("actor", NextActors()), or(micros("due_at")), "-" + severity}},
		"severity":  one(severity),
		"-severity": one("-" + severity),
		"title":     {keys: [3]string{`(title_key = '')::int`, "0", "0"}, title: "asc"},
		"-title":    {keys: [3]string{`(title_key = '')::int`, "0", "0"}, title: "desc"},
		"state":     one(state),
		"-state":    one("-" + state),
		"due":       one(or(micros("due_at"))),
		"-due":      one(or("-" + micros("due_at"))),
		"last_run":  one(or(micros("last_run_at"))),
		"-last_run": one(or("-" + micros("last_run_at"))),
	}
}()

// judged has every case of an organisation with what depends on the time, the proofs and the caller. It says the same as
// Look, which TestListsAgreeWithLook checks. Its parameters are those of asked.arguments.
var judged = `(
	select c.id, c.state, c.severity, c.due_at, c.title_key, c.last_run_at, c.hostname, c.domain_name, c.domain_id, j.blocked, n.actor,
		c.state in ` + openStatesSQL + ` as open, coalesce(c.due_at < $2, false) as overdue
	from public.cases c ` + joinProof + `
	cross join lateral (select ` + needsCheckSQL + ` as needed, ` + allowedSQL + ` as allowed) i
	cross join lateral (select i.needed and not i.allowed as blocked) j
	cross join lateral (select case
		when j.blocked then case when $3 then 'you' else 'other' end
		when i.needed and $4 < case when c.state = 'verifying' then c.claim_m else $5 end then case when $6 then 'you' else 'other' end
		when c.state = 'new' and c.recipe is not null and c.running_run_id is null and c.undecided >= ` + strconv.Itoa(ReproduceAttempts) + `
			or c.state = 'confirmed' then case when $7 then 'you' else 'other' end
		when c.state in ('new', 'verifying', 'closed_verified') and c.recipe is not null then 'check'
		when c.state = 'remediating' then case when $7 and c.work_by_type = $8 and c.work_by_id = $9 then 'you' else 'other' end
		else 'nobody' end as actor) n
	where c.org_id = $1) x`

// inView is the condition of the view in parameter $10.
const inView = `case $10 when 'open' then open when 'yours' then open and actor = 'you' when 'overdue' then overdue
	when 'on_watch' then state = 'closed_verified' else true end`

// matches is the condition of all filters.
const matches = `(` + inView + ` and ($11::text[] is null or state = any ($11)) and ($12::text[] is null or severity = any ($12))
	and ($13 = '' or actor = $13) and ($14::uuid is null or domain_id = $14) and ($15::boolean is null or blocked = $15)
	and ($16 = '' or strpos(title_key || E'\n' || hostname || E'\n' || domain_name, $16) > 0))`

func arguments(orgID uuid.UUID, now time.Time, quorumM, available int, who Caller, f filter) []any {
	return []any{
		orgID, now, who.MayProve, available, quorumM, who.Operator, who.MayWork, string(who.Actor.Type), who.Actor.ID,
		string(f.View), f.States, f.Severities, string(f.NextActor), orNull(f.DomainID), f.Blocked, strings.ToLower(f.Search),
	}
}

// position is the place of a case in a sorted list.
type position struct {
	ID    uuid.UUID
	Keys  [3]int64
	Title string
}

// binding identifies a sort order with its filters. A cursor contains it, because it means nothing in another list.
func binding(order sortOrder, f filter) string {
	blocked := ""
	if f.Blocked != nil {
		blocked = strconv.FormatBool(*f.Blocked)
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%q", []string{
		string(order), string(f.View), strings.Join(slices.Sorted(slices.Values(f.States)), ","), strings.Join(slices.Sorted(slices.Values(f.Severities)), ","),
		string(f.NextActor), f.DomainID.String(), blocked, f.Search,
	}))
	return hex.EncodeToString(sum[:8])
}

func (p position) cursor(binding string) string {
	return fmt.Sprintf("%s %s %d %d %d %s", binding, p.ID, p.Keys[0], p.Keys[1], p.Keys[2], p.Title)
}

func parseCursor(s, binding string) (p position, ok bool) {
	parts := strings.SplitN(s, " ", 6)
	if len(parts) != 6 || parts[0] != binding {
		return p, false
	}
	var err error
	if p.ID, err = uuid.Parse(parts[1]); err != nil {
		return p, false
	}
	for i := range p.Keys {
		if p.Keys[i], err = strconv.ParseInt(parts[2+i], 10, 64); err != nil {
			return p, false
		}
	}
	p.Title = parts[5]
	return p, true
}

// listSQL returns the statement for a page. The parameters after those of judged are the position and the limit.
func listSQL(order sortOrder) string {
	by := sorts[order]
	keys := `k1, k2, k3, id`
	after := `(k1, k2, k3, id) > ($18, $19, $20, $21)`
	if by.title != "" {
		keys = `k1, title_key collate "C" ` + by.title + `, id`
		than := map[string]string{"asc": ">", "desc": "<"}[by.title]
		after = `(k1 > $18 or k1 = $18 and (title_key collate "C" ` + than + ` $22 or title_key = $22 and id > $21))`
	}
	return `select id, k1, k2, k3, title_key from (
		select id, title_key, ` + by.keys[0] + `::bigint as k1, ` + by.keys[1] + `::bigint as k2, ` + by.keys[2] + `::bigint as k3 from ` + judged + ` where ` + matches + `) y
		where not $17 or ($19::bigint is not null and $20::bigint is not null and $22::text is not null and ` + after + `)
		order by ` + keys + ` limit $23`
}

// counts are the numbers of CaseCounts.
type counts struct {
	Matching   int            `json:"matching"`
	Views      map[string]int `json:"views"`
	States     map[string]int `json:"states"`
	Severities map[string]int `json:"severities"`
	NextActors map[string]int `json:"nextActors"`
}

// countSQL goes through the cases once, whatever the filters are.
var countSQL = `
	select state, severity, actor, open, overdue, in_view, matching, count(*)
	from (select state, severity, actor, open, overdue, ` + inView + ` as in_view, ` + matches + ` as matching from ` + judged + `) y
	group by state, severity, actor, open, overdue, in_view, matching`

func zeros[T ~string](keys []T) map[string]int {
	m := map[string]int{}
	for _, k := range keys {
		m[string(k)] = 0
	}
	return m
}

// parseFilter reads the parameters that the list and the counts have in common. It removes those that may be repeated from
// q, because the parser for the rest refuses repetitions.
func parseFilter(v *httpx.Validator, q map[string][]string) filter {
	f := filter{View: ViewOpen}
	one := func(name string) (string, bool) {
		values := q[name]
		v.Check(len(values) <= 1, name, "Must be given once.")
		if len(values) == 0 {
			return "", false
		}
		return values[0], true
	}
	several := func(name string, known []string) []string {
		values, given := q[name]
		delete(q, name)
		if !given {
			return nil
		}
		for i, s := range values {
			v.Check(slices.Contains(known, s), name, "Must be one of "+strings.Join(known, ", ")+".")
			v.Check(!slices.Contains(values[:i], s), name, "Must not have the same value twice.")
		}
		return values
	}
	if s, ok := one("view"); ok {
		f.View = View(s)
		v.Check(slices.Contains([]View{ViewOpen, ViewYours, ViewOverdue, ViewOnWatch, ViewAll}, f.View), "view", "Must be open, yours, overdue, on_watch or all.")
	}
	f.States, f.Severities = several("state", names(caseStates)), several("severity", names(evidence.Severities()))
	if s, ok := one("nextActor"); ok {
		f.NextActor = NextActor(s)
		v.Check(slices.Contains(NextActors(), f.NextActor), "nextActor", "Must be you, check, other or nobody.")
	}
	if s, ok := one("domainId"); ok {
		id, err := uuid.Parse(s)
		v.Check(err == nil && id != uuid.Nil(), "domainId", "Must be the id of a domain.")
		f.DomainID = id
	}
	if s, ok := one("blocked"); ok {
		f.Blocked = new(s == "true")
		v.Check(s == "true" || s == "false", "blocked", "Must be true or false.")
	}
	if s, ok := one("q"); ok {
		f.Search = s
		v.Text(s, "q", 200)
	}
	return f
}

var filterNames = []string{"view", "nextActor", "domainId", "blocked", "q"}
