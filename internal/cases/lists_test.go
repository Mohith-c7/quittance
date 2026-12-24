package cases

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/internal/testutil/ledgertest"
)

func TestMain(m *testing.M) { testutil.Main(m) }

// generated is an organisation whose cases have been through a random life by the decisions of this package, on a ledger that
// evidencetest has signed, and were then written into the database with everything that belongs to them.
type generated struct {
	db      *testutil.DB
	org     uuid.UUID
	domains [2]uuid.UUID // proven, and not proven
	now     time.Time
	cases   []*stored
	// numbers of rows
	runs, observations, entries int
}

// keeper writes down what a world does to its cases.
type keeper struct {
	w       *world
	records []*record
	links   []linked
	finds   []finding
	runs    []runRow
	jobs    []jobRow
}

type runRow struct {
	ID               uuid.UUID        `json:"id"`
	OrgID            uuid.UUID        `json:"org_id"`
	Purpose          evidence.Purpose `json:"purpose"`
	Target           string           `json:"target"`
	Recipe           string           `json:"recipe"`
	RecipeVersion    int              `json:"recipe_version"`
	Params           string           `json:"params"`
	CaseID           uuid.UUID        `json:"case_id"`
	Attempt          int              `json:"attempt"`
	AnswersState     evidence.State   `json:"answers_state"`
	AnswersSeq       uint64           `json:"answers_seq"`
	NotBefore        time.Time        `json:"not_before"`
	QuorumM          int              `json:"quorum_m"`
	QuorumN          int              `json:"quorum_n"`
	CreatedAt        time.Time        `json:"created_at"`
	Deadline         time.Time        `json:"deadline"`
	ConcludedAt      *time.Time       `json:"concluded_at"`
	EligibleVantages *int             `json:"eligible_vantages"`
	Verdict          *string          `json:"verdict"`
	Reason           *string          `json:"reason"`
	Netguard         *string          `json:"netguard"`
	Applied          *bool            `json:"applied"`
	EntrySeq         *uint64          `json:"entry_seq"`
	CleanStreak      *int             `json:"clean_streak"`
}

type jobRow struct {
	id, run, vantage uuid.UUID
	at               time.Time
	outcome          evidence.Outcome
	envelope         []byte
}

var generatedParams = []string{`{"port":5432,"controlPorts":[80,443]}`, `{"port":6379,"controlPorts":[80,443]}`, `{"port":22,"controlPorts":[80,443]}`}

// live lets one case live for some steps.
func (k *keeper) live(rnd *rand.Rand, i, steps int, domains [2]uuid.UUID) {
	w := k.w
	severity := evidence.Severities()[rnd.IntN(5)]
	domain, domainID := "example.com", domains[0]
	if rnd.IntN(10) == 0 {
		domain, domainID = "example.org", domains[1]
	}
	r := &record{
		ID: uuid.NewV7(), OrgID: uuid.UUID(w.l.OrgID), Fingerprint: rowDigest(sha256.Sum256(strconv.AppendInt(nil, int64(i), 10))),
		Hostname: fmt.Sprintf("h%d.%s", i/3, domain), DomainID: &domainID, DomainName: domain, ObservedReasons: []string{},
	}
	if r.Title = fmt.Sprintf("Claim %c %d", 'A'+rune(rnd.IntN(26)), i); rnd.IntN(20) == 0 {
		r.Title = ""
	}
	r.TitleKey = titleKey(r.Title)
	mapping := unverifiable(CauseNoMapping)
	if rnd.IntN(12) != 0 {
		mapping = Mapping{Version: MappingVersion, Recipe: portRecipe, Params: jsontext.Value(generatedParams[i%len(generatedParams)])}
	}
	r.setCheck(mapping)
	user := evidencetest.User([]string{"analyst", "other"}[rnd.IntN(2)])
	var f Facts
	var all []entry
	runs := map[evidence.ID]*runRow{}
	put := func(c Change, actor evidence.Actor, runID *uuid.UUID) uint64 {
		next := w.next()
		for _, e := range c.Events {
			e.Hostname, e.CaseID, e.Fingerprint, e.Actor = r.Hostname, evidence.ID(r.ID), evidence.Digest(r.Fingerprint), actor
			w.l.Now = w.now
			w.l.Append(e)
		}
		if run := c.After.Running; run != nil && run.ID.IsZero() {
			run.ID = evidence.ID(uuid.NewV7())
			row := &runRow{
				ID: uuid.UUID(run.ID), OrgID: r.OrgID, Purpose: run.Purpose, Target: r.Hostname, Recipe: portRecipe.ID, RecipeVersion: 1,
				Params: string(mapping.Params), CaseID: r.ID, AnswersState: run.State, AnswersSeq: run.Entered, NotBefore: f.Entered.At,
				QuorumM: run.Quorum.M, QuorumN: run.Quorum.N, CreatedAt: run.CreatedAt, Deadline: run.CreatedAt.Add(checks.RunTime),
				Attempt: map[evidence.Purpose]int{evidence.PurposeReproduce: r.Reproductions, evidence.PurposeVerifyFix: r.FixAttempts, evidence.PurposeRegression: r.Watches}[run.Purpose],
			}
			runs[run.ID] = row
		}
		all = append(all, r.apply(c, next, runID)...)
		f = c.After
		return next.Seq
	}
	found := func(seq uint64) {
		r.addSource(SourceManual)
		k.finds = append(k.finds, finding{
			ID: uuid.NewV7(), CaseID: r.ID, ReceivedAt: w.now, Entry: seq, Number: r.Findings, ReceivedBy: evidence.Actor{Type: evidence.ActorUser, ID: uuid.NewV7().String()},
			Finding: Finding{Source: SourceManual, Title: r.Title, Severity: severity},
		})
	}
	opened, err := Opened(mapping, r.Hostname, SourceManual, severity, w.next())
	if err != nil {
		w.t.Fatal(err)
	}
	found(put(opened, user, nil))
	c := w.cond
	for range steps {
		w.pass(time.Second)
		switch plan := Next(f, c, w.now); {
		case f.Running != nil:
			outcomes := []evidence.Outcome{exposed, exposed, exposed}
			switch n := rnd.IntN(10); {
			case n == 0:
				outcomes = []evidence.Outcome{undecided, exposed, undecided}
			case n < 3:
				outcomes = []evidence.Outcome{undecided, undecided, undecided}
			case f.State != evidence.StateNew && n < 9:
				outcomes = []evidence.Outcome{clean, clean, clean}
			}
			t := &tracked{w: w, f: f, hostname: r.Hostname}
			before := len(w.l.Observations)
			ended := t.observe(outcomes...)
			if len(w.l.Observations) != before+3 {
				w.t.Fatal("a run without three observations")
			}
			w.pass(5 * time.Second)
			change, applied, err := Conclude(f, c, ended, w.next())
			if err != nil || !applied {
				w.t.Fatalf("applied %t, %v", applied, err)
			}
			row := runs[ended.Run.ID]
			at := w.now
			row.ConcludedAt, row.EligibleVantages, row.Applied, row.Netguard = &at, new(3), new(true), new("enforced")
			row.Verdict, row.Reason = new(string(ended.Verdict.Verdict)), new(string(ended.Verdict.Reason))
			for j, e := range change.Events {
				if e.Verdict != nil {
					row.EntrySeq, row.CleanStreak = new(w.next().Seq+uint64(j)), e.CleanStreak
				}
			}
			for j, o := range ended.Observations {
				k.jobs = append(k.jobs, jobRow{uuid.UUID(o.JobID), row.ID, uuid.UUID(o.VantageID), o.StartedAt, ended.Verdict.Observations[j].Outcome, w.l.Observations[o.Digest]})
			}
			r.LastRunID, r.LastRunAt = &row.ID, &at
			put(change, evidence.SystemActor(), &row.ID)
		case (f.State == evidence.StateConfirmed || f.State == evidence.StateRemediating) && rnd.IntN(4) != 0:
			action := ActionClaimFix
			if f.State == evidence.StateConfirmed && rnd.IntN(2) == 0 {
				action = ActionStartWork
			}
			change, err := Act(action, f, c, Caller{Actor: user, MayWork: true}, f.Version, w.next())
			if err != nil {
				w.t.Fatal(err)
			}
			put(change, user, nil)
		case plan.Do == DoRun:
			w.now = later(w.now, plan.At)
			change, err := Carry(plan, f, c, w.next())
			if err != nil {
				w.t.Fatal(err)
			}
			put(change, evidence.SystemActor(), nil)
		}
	}
	k.records, k.links = append(k.records, r), append(k.links, linked{caseID: r.ID, entries: all})
	for _, row := range runs {
		k.runs = append(k.runs, *row)
	}
}

// generate makes an organisation with n cases.
func generate(t testing.TB, n, steps int) *generated {
	t.Helper()
	g := &generated{db: testutil.NewDB(t), domains: [2]uuid.UUID{uuid.NewV7(), uuid.NewV7()}}
	k := &keeper{w: newWorld(t)}
	proven := k.w.cond.Proof.Entry.Seq
	rnd := rand.New(rand.NewPCG(1, 2))
	start := k.w.now
	for i := range n {
		// The cases live side by side: the ledger only needs its time not to go back.
		k.live(rnd, i, 1+rnd.IntN(steps), g.domains)
	}
	g.now = k.w.now.Add(time.Minute)
	t.Logf("the cases lived from %s to %s", start, g.now)
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	if err != nil {
		t.Fatal(err)
	}
	g.org = ledgertest.Store(t, g.db.Store, master, "acme", k.w.l)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := g.db.Store.TenantTx(ctx, g.org, func(ctx context.Context, tx store.Tx) error {
		exec := func(sql string, args ...any) {
			if err == nil {
				_, err = tx.Exec(ctx, sql, args...)
			}
		}
		for i, v := range k.w.l.Vantages {
			exec(`insert into vantages (id, name, operator_class, public_key, credential_hash, enrolled_at, last_seen_at, clock_offset_ms, agent_version, address_families)
				values ($1, $2, $3, $4, $5, $6, $7, 0, 'v0', '{ipv4}')`, uuid.UUID(v.ID), fmt.Sprint("vp-", i), string(v.Class), []byte(evidencetest.Public(v.Key)),
				map[bool][]byte{true: evidencetest.Key(fmt.Sprint(i)).Seed()}[v.Class == evidence.Operator], start, g.now)
		}
		for i, name := range []string{"example.com", "example.org"} {
			exec(`insert into domains (id, org_id, name, added_by_type, added_by_id, added_at) values ($1, $2, $3, 'user', $1, $4)`, g.domains[i], g.org, name, start)
			exec(`insert into ownership_proofs (domain_id, org_id, challenge, state, verified_at, expires_at, consecutive_misses, issued_seq, decided_seq, answers_seq, next_check_at)
				values ($1, $2, 'quittance-challenge=' || repeat($3, 43), $4, $5, $6, 0, 1, $7, 1, $8)`, g.domains[i], g.org, strconv.Itoa(i),
				[]string{"valid", "pending"}[i], []*time.Time{&g.now, nil}[i], []*time.Time{new(g.now.Add(time.Hour)), nil}[i], []*uint64{&proven, nil}[i], g.now)
		}
		if err != nil {
			return err
		}
		insert := func(table string, rows any) error {
			all := reflect.ValueOf(rows)
			for i := 0; i < all.Len(); i += batch {
				encoded, err := json.Marshal(all.Slice(i, min(i+batch, all.Len())).Interface())
				if err != nil {
					return err
				}
				columns := list("", columnsOf(all.Type().Elem()))
				if _, err := tx.Exec(ctx, `insert into `+table+` (`+columns+`) select `+columns+` from jsonb_populate_recordset(null::public.`+table+`, $1::jsonb)`, string(encoded)); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			return nil
		}
		if err := insert("runs", k.runs); err != nil {
			return err
		}
		for part := range slices.Chunk(k.jobs, batch) {
			var ids, runs, vantages []uuid.UUID
			var times []time.Time
			var outcomes []string
			var envelopes [][]byte
			for _, j := range part {
				ids, runs, vantages, times = append(ids, j.id), append(runs, j.run), append(vantages, j.vantage), append(times, j.at)
				outcomes, envelopes = append(outcomes, string(j.outcome)), append(envelopes, j.envelope)
			}
			if _, err := tx.Exec(ctx, `
				insert into jobs (id, org_id, run_id, vantage_id, state, available_at, attempts, leased_at, lease_expires_at)
				select id, $1, run, vantage, 'answered', at, 1, at, at + interval '90 seconds' from unnest($2::uuid[], $3::uuid[], $4::uuid[], $5::timestamptz[]) x (id, run, vantage, at)`,
				g.org, ids, runs, vantages, times); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				insert into observations (job_id, org_id, run_id, vantage_id, envelope, envelope_digest, outcome, received_at)
				select id, $1, run, vantage, envelope, sha256(envelope), outcome, at
				from unnest($2::uuid[], $3::uuid[], $4::uuid[], $5::timestamptz[], $6::text[], $7::bytea[]) x (id, run, vantage, at, outcome, envelope)`,
				g.org, ids, runs, vantages, times, outcomes, envelopes); err != nil {
				return err
			}
		}
		if err := addCases(ctx, tx, k.records); err != nil {
			return err
		}
		if err := addEntries(ctx, tx, g.org, k.links); err != nil {
			return err
		}
		if err := addFindings(ctx, tx, g.org, k.finds); err != nil {
			return err
		}
		g.cases, err = queryCases(ctx, tx, g.org, `order by c.id`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	g.db.ExecAdmin(t, `analyze`)
	g.runs, g.observations, g.entries = len(k.runs), len(k.jobs), len(k.w.l.Entries)
	return g
}

func (g *generated) read(t testing.TB, fn func(context.Context, store.Tx) error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := g.db.Store.TenantTx(ctx, g.org, fn); err != nil {
		t.Fatal(err)
	}
}

// The database works out for a list what Look works out for one case. Every person has to get the same from both, with every
// order and through every page.
func TestListsAgreeWithLook(t *testing.T) {
	g := generate(t, 400, 24)
	seen := map[evidence.State]int{}
	groups := map[NextActor]int{}
	for _, who := range []Caller{
		{Actor: evidencetest.User("analyst"), MayWork: true, MayProve: true},
		{Actor: evidencetest.User("other"), MayWork: true},
		{Actor: evidencetest.User("viewer"), Operator: true},
		{Actor: evidencetest.User("analyst")}, // Somebody who started work and lost the role since.
	} {
		for _, available := range []int{3, 1} {
			g.read(t, func(ctx context.Context, tx store.Tx) error {
				now := g.now
				for _, r := range g.cases { // Some cases are overdue when it is their time.
					if r.DueAt != nil && available == 1 {
						now = r.DueAt.Add(time.Second)
						break
					}
				}
				a, err := around(ctx, tx, g.org, now, g.cases)
				if err != nil {
					return err
				}
				a.available = available
				type judgement struct {
					r *stored
					s Shown
				}
				all := map[uuid.UUID]judgement{}
				want := counts{Views: map[string]int{}, States: zeros(caseStates), Severities: zeros(evidence.Severities()), NextActors: zeros(NextActors())}
				for _, r := range g.cases {
					s := Look(r.facts(), a.conditions(&r.record), who, now)
					all[r.ID] = judgement{r, s}
					seen[r.State]++
					groups[s.NextStep.Actor]++
					for _, v := range []View{ViewOpen, ViewYours, ViewOverdue, ViewOnWatch, ViewAll} {
						if in := slices.Contains(s.Views, v); in {
							want.Views[string(v)]++
						} else {
							want.Views[string(v)] += 0
						}
					}
					want.States[string(r.State)]++
					want.Severities[string(r.Severity)]++
					want.NextActors[string(s.NextStep.Actor)]++
					want.Matching++
				}
				of := func(f filter) []any { return arguments(g.org, now, a.policy.Policy.QuorumM, available, who, f) }
				got, err := countCases(ctx, tx, of(filter{View: ViewAll}))
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("counts = %+v\nwant %+v", got, want)
				}
				yes, no := true, false
				for _, f := range []filter{
					{View: ViewOpen}, {View: ViewYours}, {View: ViewOverdue}, {View: ViewOnWatch}, {View: ViewAll, NextActor: ActorOther}, {View: ViewAll, Blocked: &yes},
					{View: ViewOpen, Blocked: &no, Severities: []string{"high", "low"}}, {View: ViewAll, States: []string{"new", "confirmed"}, Search: "Claim B"},
					{View: ViewAll, DomainID: g.domains[1]}, {View: ViewAll, Search: "EXAMPLE.ORG"},
				} {
					matching := map[uuid.UUID]bool{}
					for id, j := range all {
						r, s := j.r, j.s
						if slices.Contains(s.Views, f.View) && (f.NextActor == "" || s.NextStep.Actor == f.NextActor) && (f.Blocked == nil || *f.Blocked == !s.BlockedSince.IsZero()) &&
							(f.Severities == nil || slices.Contains(f.Severities, string(r.Severity))) && (f.States == nil || slices.Contains(f.States, string(r.State))) &&
							(f.DomainID == uuid.Nil() || *r.DomainID == f.DomainID) && containsText(r, f.Search) {
							matching[id] = true
						}
					}
					for order := range sorts {
						listed := pages(t, ctx, tx, of(f), order, 37)
						if len(listed) != len(matching) {
							t.Errorf("%+v by %s: %d cases, want %d", f, order, len(listed), len(matching))
						}
						for i, p := range listed {
							if !matching[p.ID] {
								t.Errorf("%+v by %s has a case that does not match", f, order)
							}
							if i > 0 && inOrder(order, all[listed[i-1].ID].r, all[p.ID].r, all[listed[i-1].ID].s, all[p.ID].s) > 0 {
								t.Errorf("%+v by %s: %d and %d are the wrong way round", f, order, i-1, i)
							}
						}
					}
					if n, err := countCases(ctx, tx, of(f)); err != nil || n.Matching != len(matching) {
						t.Errorf("%+v: matching = %d, %v, want %d", f, n.Matching, err, len(matching))
					}
				}
				return nil
			})
		}
	}
	for _, state := range caseStates[:7] {
		if seen[state] == 0 && state != evidence.StateNotReproduced {
			t.Errorf("no case is %s, so nothing was compared", state)
		}
	}
	for _, actor := range NextActors() {
		if groups[actor] == 0 {
			t.Errorf("no case waits for %s, so nothing was compared", actor)
		}
	}
}

func containsText(r *stored, search string) bool {
	return search == "" || slices.ContainsFunc([]string{r.TitleKey, r.Hostname, r.DomainName}, func(s string) bool { return containsFold(s, search) })
}

func containsFold(s, search string) bool {
	needle := titleKey(search)
	for i := 0; i+len(needle) <= len(s); i++ {
		if s[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

// pages goes through a list page by page.
func pages(t *testing.T, ctx context.Context, tx store.Tx, arguments []any, order sortOrder, limit int) (all []position) {
	t.Helper()
	var after *position
	for {
		page, err := listCases(ctx, tx, slices.Clone(arguments), order, after, limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) <= limit {
			return append(all, page...)
		}
		all = append(all, page[:limit]...)
		p, ok := parseCursor(page[limit-1].cursor("x"), "x")
		if !ok || p != page[limit-1] {
			t.Fatalf("cursor of %+v gives %+v", page[limit-1], p)
		}
		after = &p
	}
}

// inOrder compares two cases as the contract describes the sort orders, without looking at the keys of the database.
func inOrder(order sortOrder, a, b *stored, sa, sb Shown) int {
	times := func(x, y *time.Time, sign int) int {
		switch {
		case x == nil && y == nil:
			return 0
		case x == nil:
			return 1
		case y == nil:
			return -1
		}
		return sign * x.Compare(*y)
	}
	severity := cmp.Compare(slices.Index(evidence.Severities(), a.Severity), slices.Index(evidence.Severities(), b.Severity))
	titles := func(sign int) int {
		if (a.Title == "") != (b.Title == "") {
			return map[bool]int{true: 1, false: -1}[a.Title == ""]
		}
		return sign * cmp.Compare(a.TitleKey, b.TitleKey)
	}
	switch order {
	case "next":
		return cmp.Or(cmp.Compare(slices.Index(NextActors(), sa.NextStep.Actor), slices.Index(NextActors(), sb.NextStep.Actor)), times(a.DueAt, b.DueAt, 1), -severity)
	case "severity":
		return severity
	case "-severity":
		return -severity
	case "title":
		return titles(1)
	case "-title":
		return titles(-1)
	case "state":
		return cmp.Compare(slices.Index(caseStates, a.State), slices.Index(caseStates, b.State))
	case "-state":
		return -cmp.Compare(slices.Index(caseStates, a.State), slices.Index(caseStates, b.State))
	case "due":
		return times(a.DueAt, b.DueAt, 1)
	case "-due":
		return times(a.DueAt, b.DueAt, -1)
	case "last_run":
		return times(a.LastRunAt, b.LastRunAt, 1)
	}
	return times(a.LastRunAt, b.LastRunAt, -1)
}

// What is stored gives back the facts that the decisions made, also those about the runs that a closure rests on.
func TestStoredFactsAreThoseOfTheDecisions(t *testing.T) {
	g := generate(t, 120, 24)
	counted := 0
	g.read(t, func(ctx context.Context, tx store.Tx) error {
		for _, r := range g.cases {
			f := r.facts()
			again := *r
			again.apply(Change{After: f}, Entry{}, nil)
			again.WatchSeq = r.WatchSeq
			if x, y := normal(&r.record), normal(&again.record); !reflect.DeepEqual(x, y) {
				t.Errorf("a case changes when it is read and stored:\n%+v\n%+v", x, y)
			}
			if r.State != evidence.StateVerifying {
				continue
			}
			runs, err := checks.VerdictRuns(ctx, tx, g.org, r.ID, f.Confirmed.Seq, r.FixAttempts)
			if err != nil {
				return err
			}
			full, err := f.withRuns(runs)
			if err != nil {
				return err
			}
			if len(full.Confirmed.Observations) != 3 {
				t.Errorf("the run that confirmed case %s has %d observations", r.ID, len(full.Confirmed.Observations))
			}
			if n := len(full.Claim.Counted); n > 0 {
				counted++
				if !full.Claim.Counted[0].Time().Equal(f.Claim.Counted[0].Time()) || rules.CheckRun(*f.Check, full.Claim.Counted[0]) != nil {
					t.Errorf("the first clean run of case %s is another one", r.ID)
				}
			}
		}
		return nil
	})
	if counted == 0 {
		t.Error("no case has clean runs, so nothing was compared")
	}
}

// normal returns a record with its times in UTC, as text.
func normal(r *record) string {
	c := *r
	v := reflect.ValueOf(&c).Elem()
	for i := range v.NumField() {
		switch at := v.Field(i).Interface().(type) {
		case time.Time:
			v.Field(i).Set(reflect.ValueOf(at.UTC()))
		case *time.Time:
			v.Field(i).Set(reflect.ValueOf(timeOrNull(utc(at))))
		}
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err.Error()
	}
	return string(b)
}
