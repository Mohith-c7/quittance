package cases

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/assets"
	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
)

// This file has the answers of the API. docs/api/openapi.yaml describes them.

type actorBody struct {
	Type evidence.ActorType `json:"type"`
	ID   string             `json:"id"`
	Name string             `json:"name,omitempty"`
}

func newActorBody(a evidence.Actor, names map[string]string) actorBody {
	return actorBody{a.Type, a.ID, names[a.ID]}
}

type stateChangeBody struct {
	Entry  uint64                 `json:"entry"`
	At     time.Time              `json:"at"`
	Event  evidence.CaseEventType `json:"event"`
	Reason string                 `json:"reason,omitempty"`
	RunID  *uuid.UUID             `json:"runId,omitempty"`
}

type checkBody struct {
	Recipe  string         `json:"recipe"`
	Version int            `json:"version"`
	Target  string         `json:"target"`
	Params  jsontext.Value `json:"params"`
}

type mappingBody struct {
	Verifiable     bool       `json:"verifiable"`
	MappingVersion int        `json:"mappingVersion"`
	Check          *checkBody `json:"check,omitempty"`
	Cause          Cause      `json:"cause,omitempty"`
}

func newMappingBody(m Mapping, hostname string) mappingBody {
	b := mappingBody{Verifiable: m.Verifiable(), MappingVersion: m.Version, Cause: m.Cause}
	if m.Verifiable() {
		b.Check = &checkBody{m.Recipe.ID, m.Recipe.Version, hostname, m.Params}
	}
	return b
}

type ownershipBody struct {
	DomainID      *uuid.UUID `json:"domainId,omitempty"`
	Domain        string     `json:"domain"`
	State         string     `json:"state"`
	ChecksAllowed bool       `json:"checksAllowed"`
	ValidUntil    *time.Time `json:"validUntil,omitempty"`
	Entry         uint64     `json:"entry,omitempty"`
}

func newOwnershipBody(p assets.Proof) ownershipBody {
	return ownershipBody{
		DomainID: orNull(p.DomainID), Domain: p.Domain, State: p.State, ChecksAllowed: p.ChecksAllowed, ValidUntil: timeOrNull(p.ValidUntil), Entry: p.Entry,
	}
}

type blockBody struct {
	Reason    string        `json:"reason"`
	Since     time.Time     `json:"since"`
	Ownership ownershipBody `json:"ownership"`
}

type linkBody struct {
	Link  LinkName   `json:"link"`
	State LinkState  `json:"state"`
	Holds bool       `json:"holds"`
	Entry uint64     `json:"entry,omitempty"`
	At    *time.Time `json:"at,omitempty"`
}

type progressBody struct {
	Attempt             int                     `json:"attempt"`
	ClaimEntry          uint64                  `json:"claimEntry"`
	ClaimedAt           time.Time               `json:"claimedAt"`
	Rule                evidence.PolicySnapshot `json:"rule"`
	CleanRuns           int                     `json:"cleanRuns"`
	FirstCleanAt        *time.Time              `json:"firstCleanAt,omitempty"`
	NextRunAt           *time.Time              `json:"nextRunAt,omitempty"`
	ClosesIfNextIsClean bool                    `json:"closesIfNextIsClean"`
	EndsAt              time.Time               `json:"endsAt"`
}

type nextStepBody struct {
	Actor   NextActor        `json:"actor"`
	Move    Move             `json:"move,omitempty"`
	Who     Who              `json:"who,omitempty"`
	Person  *actorBody       `json:"person,omitempty"`
	Roles   []auth.Role      `json:"roles,omitempty"`
	Purpose evidence.Purpose `json:"purpose,omitempty"`
	Running *bool            `json:"running,omitempty"`
	At      *time.Time       `json:"at,omitempty"`
	Reason  string           `json:"reason,omitempty"`
}

// permissionFor says what a move needs.
var permissionFor = map[Move]auth.Permission{MoveProveDomain: auth.DomainManage, MoveCheckAgain: auth.CaseWork, MoveClaimFix: auth.CaseWork}

func newNextStepBody(n NextStep, names map[string]string) nextStepBody {
	b := nextStepBody{Actor: n.Actor, Move: n.Move, Who: n.Who, Purpose: n.Purpose, At: timeOrNull(n.At), Reason: n.Reason}
	if n.Actor == ActorCheck {
		b.Running = &n.Running
	}
	switch n.Who {
	case WhoPerson:
		b.Person = new(newActorBody(n.Person, names))
	case WhoRole:
		b.Roles = auth.RolesWith(permissionFor[n.Move])
	}
	return b
}

type actionBody struct {
	Action  Action     `json:"action"`
	Allowed bool       `json:"allowed"`
	Reason  Why        `json:"reason,omitempty"`
	RetryAt *time.Time `json:"retryAt,omitempty"`
}

type caseBody struct {
	ID              uuid.UUID         `json:"id"`
	Version         uint64            `json:"version"`
	Title           string            `json:"title"`
	Severity        evidence.Severity `json:"severity"`
	State           evidence.State    `json:"state"`
	StateChange     stateChangeBody   `json:"stateChange"`
	Hostname        string            `json:"hostname"`
	DomainID        *uuid.UUID        `json:"domainId,omitempty"`
	Sources         []string          `json:"sources"`
	Findings        int               `json:"findings"`
	Mapping         mappingBody       `json:"mapping"`
	ReproduceStatus ReproduceStatus   `json:"reproduceStatus,omitempty"`
	Block           *blockBody        `json:"block,omitempty"`
	DueAt           *time.Time        `json:"dueAt,omitempty"`
	Overdue         bool              `json:"overdue"`
	CreatedAt       time.Time         `json:"createdAt"`
	Chain           []linkBody        `json:"chain"`
	LastRun         *checks.RunBody   `json:"lastRun,omitempty"`
	Verification    *progressBody     `json:"verification,omitempty"`
	FixAttempts     int               `json:"fixAttempts"`
	NextStep        nextStepBody      `json:"nextStep"`
	Actions         []actionBody      `json:"actions"`
}

func newCaseBody(r *stored, a *surroundings, who Caller, now time.Time, runs map[uuid.UUID]checks.RunBody, names map[string]string) caseBody {
	s := Look(r.facts(), a.conditions(&r.record), who, now)
	b := caseBody{
		ID: r.ID, Version: r.Version, Title: r.Title, Severity: r.Severity, State: r.State, Hostname: r.Hostname, DomainID: r.DomainID,
		StateChange: stateChangeBody{r.EnteredSeq, r.EnteredAt.UTC(), r.EnteredEvent, value(r.EnteredReason), r.EnteredRunID},
		Sources:     r.Sources, Findings: r.Findings, Mapping: newMappingBody(r.mapping(), r.Hostname), ReproduceStatus: s.Reproduce,
		DueAt: timeOrNull(s.DueAt), Overdue: s.Overdue, CreatedAt: r.CreatedAt.UTC(), FixAttempts: r.FixAttempts, NextStep: newNextStepBody(s.NextStep, names),
	}
	if !s.BlockedSince.IsZero() {
		b.Block = &blockBody{ReasonNoOwnershipProof, s.BlockedSince, newOwnershipBody(a.ownership(&r.record))}
	}
	for _, l := range s.Chain {
		b.Chain = append(b.Chain, linkBody{l.Name, l.State, l.Holds, l.Entry.Seq, timeOrNull(l.Entry.At)})
	}
	if r.LastRunID != nil {
		if run, ok := runs[*r.LastRunID]; ok {
			b.LastRun = &run
		}
	}
	if p := s.Progress; p != nil {
		b.Verification = &progressBody{
			Attempt: r.FixAttempts, ClaimEntry: p.Claim.Seq, ClaimedAt: p.Claim.At, Rule: p.Rule, CleanRuns: p.CleanRuns, FirstCleanAt: timeOrNull(p.FirstCleanAt),
			NextRunAt: timeOrNull(p.NextRunAt), ClosesIfNextIsClean: p.ClosesIfNextIsClean, EndsAt: p.EndsAt,
		}
	}
	for _, action := range s.Actions {
		b.Actions = append(b.Actions, actionBody{action.Action, action.Refusal.Allowed(), action.Refusal.Why, timeOrNull(action.Refusal.RetryAt)})
	}
	return b
}

// caseBodies returns the cases as the caller sees them.
func caseBodies(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, who Caller, cases []*stored) ([]caseBody, *surroundings, error) {
	a, err := around(ctx, tx, orgID, now, cases)
	if err != nil {
		return nil, nil, err
	}
	var ids []uuid.UUID
	var people []evidence.Actor
	for _, r := range cases {
		if r.LastRunID != nil {
			ids = append(ids, *r.LastRunID)
		}
		if r.WorkByType != nil {
			people = append(people, evidence.Actor{Type: *r.WorkByType, ID: value(r.WorkByID)})
		}
	}
	runs, err := checks.Runs(ctx, tx, orgID, ids)
	if err != nil {
		return nil, nil, err
	}
	names, err := actorNames(ctx, tx, orgID, people)
	if err != nil {
		return nil, nil, err
	}
	bodies := make([]caseBody, 0, len(cases))
	for _, r := range cases {
		bodies = append(bodies, newCaseBody(r, a, who, now, runs, names))
	}
	return bodies, a, nil
}

type matchedBody struct {
	Scheme            string `json:"scheme,omitempty"`
	Host              string `json:"host"`
	Port              int    `json:"port,omitempty"`
	Path              string `json:"path,omitempty"`
	QueryRemoved      bool   `json:"queryRemoved,omitempty"`
	ParametersRemoved bool   `json:"parametersRemoved,omitempty"`
	PathCut           bool   `json:"pathCut,omitempty"`
}

type findingBody struct {
	ID           uuid.UUID         `json:"id"`
	Source       string            `json:"source"`
	SourceRuleID string            `json:"sourceRuleId,omitempty"`
	Type         string            `json:"type,omitempty"`
	Title        string            `json:"title"`
	Severity     evidence.Severity `json:"severity"`
	MatchedAt    *matchedBody      `json:"matchedAt,omitempty"`
	ObservedAt   *time.Time        `json:"observedAt,omitempty"`
	ReceivedAt   time.Time         `json:"receivedAt"`
	ReceivedBy   actorBody         `json:"receivedBy"`
	FileSHA256   *evidence.Digest  `json:"fileSha256,omitempty"`
	Entry        uint64            `json:"entry"`
}

func newFindingBody(f finding, names map[string]string) findingBody {
	b := findingBody{
		ID: f.ID, Source: f.Source, SourceRuleID: f.SourceRuleID, Type: f.Type, Title: f.Title, Severity: f.Severity,
		ObservedAt: timeOrNull(f.ObservedAt), ReceivedAt: f.ReceivedAt, ReceivedBy: newActorBody(f.ReceivedBy, names), FileSHA256: f.FileSHA256, Entry: f.Entry,
	}
	if at := f.MatchedAt; !at.IsZero() {
		b.MatchedAt = &matchedBody{at.Scheme, at.Host, at.Port, at.Path, at.QueryRemoved, at.ParametersRemoved, at.PathTruncated}
	}
	return b
}

func findingBodies(ctx context.Context, tx store.Tx, orgID, caseID uuid.UUID, page httpx.SeqPage) (httpx.List[findingBody], error) {
	var none httpx.List[findingBody]
	found, err := listFindings(ctx, tx, orgID, caseID, page)
	if err != nil {
		return none, err
	}
	var people []evidence.Actor
	for _, f := range found {
		people = append(people, f.ReceivedBy)
	}
	names, err := actorNames(ctx, tx, orgID, people)
	if err != nil {
		return none, err
	}
	shown := httpx.NewSeqList(found, page.Limit, func(f finding) uint64 { return uint64(f.Number) })
	list := httpx.List[findingBody]{Items: []findingBody{}, NextCursor: shown.NextCursor}
	for _, f := range shown.Items {
		list.Items = append(list.Items, newFindingBody(f, names))
	}
	return list, nil
}

type outcomesBody struct {
	Exposed      int `json:"exposed"`
	NotExposed   int `json:"not_exposed"`
	Inconclusive int `json:"inconclusive"`
}

type recordedRunBody struct {
	ID          evidence.ID           `json:"id"`
	Policy      evidence.QuorumPolicy `json:"policy"`
	Verdict     evidence.Outcome      `json:"verdict"`
	Reason      evidence.QuorumReason `json:"reason"`
	Outcomes    outcomesBody          `json:"outcomes"`
	CleanStreak *int                  `json:"cleanStreak,omitempty"`
}

type timelineBody struct {
	Entry         uint64                   `json:"entry"`
	Event         evidence.CaseEventType   `json:"event"`
	At            time.Time                `json:"at"`
	Actor         actorBody                `json:"actor"`
	EntryHash     evidence.Digest          `json:"entryHash"`
	From          evidence.State           `json:"from,omitempty"`
	To            evidence.State           `json:"to,omitempty"`
	Reason        string                   `json:"reason,omitempty"`
	Source        string                   `json:"source,omitempty"`
	Severity      evidence.Severity        `json:"severity,omitempty"`
	Run           *recordedRunBody         `json:"run,omitempty"`
	Rule          *evidence.PolicySnapshot `json:"rule,omitempty"`
	NextRecheckAt *time.Time               `json:"nextRecheckAt,omitempty"`
}

// caseEvent is an entry about a case, with the signed statement that it was read from.
type caseEvent struct {
	ledger.Entry
	*evidence.CaseEvent
}

// readEvents returns the entries with these numbers.
func readEvents(ctx context.Context, tx store.Tx, orgID, caseID uuid.UUID, seqs []uint64) (map[uint64]caseEvent, error) {
	slices.Sort(seqs)
	events := map[uint64]caseEvent{}
	err := ledger.ReadEntries(ctx, tx, orgID, slices.Compact(seqs), func(e ledger.Entry) error {
		event, ok := e.Predicate.(*evidence.CaseEvent)
		if !ok || event.CaseID != evidence.ID(caseID) {
			return fmt.Errorf("ledger entry %d is not about case %s", e.Seq, caseID)
		}
		events[e.Seq] = caseEvent{e, event}
		return nil
	})
	return events, err
}

// claimBefore returns the entry of the fix claim that an entry rests on, or 0.
func claimBefore(moves []entry, seq uint64) (claim uint64) {
	for _, m := range moves {
		if m.Seq < seq && m.MovedTo == evidence.StateVerifying {
			claim = m.Seq
		}
	}
	return claim
}

// timeline returns a page of the entries of a case. moves are the entries that moved it.
func timeline(ctx context.Context, tx store.Tx, orgID uuid.UUID, r *record, moves []entry, page httpx.SeqPage) (httpx.List[timelineBody], error) {
	var none httpx.List[timelineBody]
	seqs, err := entriesOfCase(ctx, tx, orgID, r.ID, r.Version, page)
	if err != nil {
		return none, err
	}
	wanted := slices.Clone(seqs)
	for _, m := range moves {
		if m.MovedTo == evidence.StateVerifying {
			wanted = append(wanted, m.Seq) // For the window of a closure, which the entry of the closure does not repeat.
		}
	}
	events, err := readEvents(ctx, tx, orgID, r.ID, wanted)
	if err != nil {
		return none, err
	}
	var people []evidence.Actor
	for _, seq := range seqs {
		people = append(people, events[seq].Actor)
	}
	names, err := actorNames(ctx, tx, orgID, people)
	if err != nil {
		return none, err
	}
	var bodies []timelineBody
	for _, seq := range seqs {
		e := events[seq]
		b := timelineBody{
			Entry: seq, Event: e.Event, At: e.Entry.RecordedAt, Actor: newActorBody(e.Actor, names), EntryHash: e.Hash,
			From: e.From, To: e.To, Reason: e.Reason, Source: e.Source, Severity: e.Severity, Rule: e.PolicySnapshot, NextRecheckAt: timeOrNull(e.NextRecheckDueAt.Time()),
		}
		if v := e.Verdict; v != nil {
			b.Run = &recordedRunBody{ID: v.RunID, Policy: v.Policy, Verdict: v.Verdict, Reason: v.Reason, CleanStreak: e.CleanStreak}
			for _, o := range v.Observations {
				switch o.Outcome {
				case evidence.Exposed:
					b.Run.Outcomes.Exposed++
				case evidence.NotExposed:
					b.Run.Outcomes.NotExposed++
				default:
					b.Run.Outcomes.Inconclusive++
				}
			}
		}
		if e.Event == evidence.CaseClosedVerified {
			b.Rule = events[claimBefore(moves, seq)].PolicySnapshot
		}
		bodies = append(bodies, b)
	}
	return httpx.NewSeqList(bodies, page.Limit, func(b timelineBody) uint64 { return b.Entry }), nil
}

type fixClaimBody struct {
	Entry  uint64                  `json:"entry"`
	At     time.Time               `json:"at"`
	Actor  actorBody               `json:"actor"`
	Rule   evidence.PolicySnapshot `json:"rule"`
	EndsAt time.Time               `json:"endsAt"`
}

type runGroupBody struct {
	Purpose evidence.Purpose `json:"purpose"`
	Attempt int              `json:"attempt"`
	Claim   *fixClaimBody    `json:"claim,omitempty"`
	End     *stateChangeBody `json:"end,omitempty"`
	Runs    []checks.RunBody `json:"runs"`
}

// attemptOf says in which state the runs of a purpose are made. The n-th attempt begins with the n-th entry that moved the
// case there, and ends with the next that moves it.
var attemptOf = map[evidence.Purpose]evidence.State{
	evidence.PurposeReproduce: evidence.StateNew, evidence.PurposeVerifyFix: evidence.StateVerifying, evidence.PurposeRegression: evidence.StateClosedVerified,
}

// runGroups returns the runs, which are the oldest first, by attempt. A new attempt to verify a fix has a group before its first
// run, because there is a claim to show.
func runGroups(ctx context.Context, tx store.Tx, orgID uuid.UUID, r *record, moves []entry, runs []checks.RunBody) ([]runGroupBody, error) {
	groups := []runGroupBody{}
	for _, run := range runs {
		if n := len(groups); n == 0 || groups[n-1].Purpose != run.Purpose || groups[n-1].Attempt != run.Attempt {
			groups = append(groups, runGroupBody{Purpose: run.Purpose, Attempt: run.Attempt})
		}
		g := &groups[len(groups)-1]
		g.Runs = append(g.Runs, run)
	}
	if n := len(groups); r.State == evidence.StateVerifying && (n == 0 || groups[n-1].Purpose != evidence.PurposeVerifyFix || groups[n-1].Attempt != r.FixAttempts) {
		groups = append(groups, runGroupBody{Purpose: evidence.PurposeVerifyFix, Attempt: r.FixAttempts, Runs: []checks.RunBody{}})
	}
	type span struct{ begin, end uint64 }
	spans, wanted := make([]span, len(groups)), []uint64{}
	for i, g := range groups {
		n := 0
		for j, m := range moves {
			if m.MovedTo != attemptOf[g.Purpose] {
				continue
			}
			if n++; n == g.Attempt {
				spans[i].begin = m.Seq
				if wanted = append(wanted, m.Seq); j+1 < len(moves) {
					spans[i].end = moves[j+1].Seq
					wanted = append(wanted, moves[j+1].Seq)
				}
			}
		}
	}
	events, err := readEvents(ctx, tx, orgID, r.ID, wanted)
	if err != nil {
		return nil, err
	}
	var people []evidence.Actor
	for _, s := range spans {
		if s.begin != 0 {
			people = append(people, events[s.begin].Actor)
		}
	}
	names, err := actorNames(ctx, tx, orgID, people)
	if err != nil {
		return nil, err
	}
	for i, s := range spans {
		g := &groups[i]
		if begin, ok := events[s.begin]; ok && begin.PolicySnapshot != nil {
			at := Entry{s.begin, begin.Entry.RecordedAt}
			g.Claim = &fixClaimBody{s.begin, at.At, newActorBody(begin.Actor, names), *begin.PolicySnapshot, Claim{Entry: at, Policy: *begin.PolicySnapshot}.EndsAt()}
		}
		if end, ok := events[s.end]; ok {
			g.End = &stateChangeBody{Entry: s.end, At: end.Entry.RecordedAt, Event: end.Event, Reason: end.Reason}
			// The entry of a run that decides, or the one that follows from it at once.
			if n := len(g.Runs); n > 0 && end.Reason != evidence.ReasonVerificationStalled {
				if last := g.Runs[n-1]; last.Entry != nil && (*last.Entry == s.end || *last.Entry == s.end-1) && end.Actor.Type == evidence.ActorSystem {
					g.End.RunID = &last.ID
				}
			}
		}
	}
	return groups, nil
}

type closureBody struct {
	Entry             uint64                  `json:"entry"`
	At                time.Time               `json:"at"`
	Rule              evidence.PolicySnapshot `json:"rule"`
	ReproducedByEntry uint64                  `json:"reproducedByEntry"`
	RunEntries        []uint64                `json:"runEntries"`
	FirstCleanAt      time.Time               `json:"firstCleanAt"`
	LastCleanAt       time.Time               `json:"lastCleanAt"`
}

// closure returns what the closure of a case rests on, as its entry says.
func closure(ctx context.Context, tx store.Tx, orgID uuid.UUID, r *stored) (*closureBody, error) {
	if r.State != evidence.StateClosedVerified {
		return nil, nil
	}
	events, err := readEvents(ctx, tx, orgID, r.ID, []uint64{r.EnteredSeq})
	if err != nil {
		return nil, err
	}
	e := events[r.EnteredSeq]
	if e.Closure == nil {
		return nil, fmt.Errorf("ledger entry %d does not close case %s", r.EnteredSeq, r.ID)
	}
	b := &closureBody{
		Entry: e.Entry.Seq, At: e.Entry.RecordedAt, Rule: r.facts().Claim.Policy, ReproducedByEntry: e.Closure.ReproducedBy.Seq,
		FirstCleanAt: e.Closure.FirstCleanAt.Time(), LastCleanAt: e.Closure.LastCleanAt.Time(),
	}
	for _, run := range e.Closure.Runs {
		b.RunEntries = append(b.RunEntries, run.Seq)
	}
	return b, nil
}

type detailBody struct {
	Case        caseBody                 `json:"case"`
	Fingerprint evidence.Digest          `json:"fingerprint"`
	Ownership   ownershipBody            `json:"ownership"`
	Findings    httpx.List[findingBody]  `json:"findings"`
	RunGroups   []runGroupBody           `json:"runGroups"`
	EarlierRuns int                      `json:"earlierRuns"`
	Closure     *closureBody             `json:"closure,omitempty"`
	Limits      []Limit                  `json:"limits"`
	Timeline    httpx.List[timelineBody] `json:"timeline"`
}

// shownRuns is how many runs the page of a case has.
const shownRuns = 7

// detail returns pgx.ErrNoRows, wrapped, if there is no such case.
func detail(ctx context.Context, tx store.Tx, orgID uuid.UUID, now time.Time, who Caller, id uuid.UUID) (d detailBody, err error) {
	r, err := getCase(ctx, tx, orgID, id)
	if err != nil {
		return d, err
	}
	bodies, a, err := caseBodies(ctx, tx, orgID, now, who, []*stored{r})
	if err != nil {
		return d, err
	}
	d.Case, d.Fingerprint, d.Ownership = bodies[0], evidence.Digest(r.Fingerprint), newOwnershipBody(a.ownership(&r.record))
	first := httpx.SeqPage{Limit: httpx.DefaultPageSize}
	if d.Findings, err = findingBodies(ctx, tx, orgID, id, first); err != nil {
		return d, err
	}
	moves, err := movesOfCase(ctx, tx, orgID, id, r.Version)
	if err != nil {
		return d, err
	}
	runs, err := checks.RunsOfCase(ctx, tx, orgID, id, httpx.Page{Limit: shownRuns - 1}) // It returns one more.
	if err != nil {
		return d, err
	}
	slices.Reverse(runs)
	if d.RunGroups, err = runGroups(ctx, tx, orgID, &r.record, moves, runs); err != nil {
		return d, err
	}
	all, err := checks.CountRunsOfCase(ctx, tx, orgID, id)
	if err != nil {
		return d, err
	}
	d.EarlierRuns = max(0, all-len(runs))
	if d.Closure, err = closure(ctx, tx, orgID, r); err != nil {
		return d, err
	}
	d.Limits = Limits(r.facts(), r.observed())
	d.Timeline, err = timeline(ctx, tx, orgID, &r.record, moves, first)
	return d, err
}
