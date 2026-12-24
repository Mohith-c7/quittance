package cases

import (
	"slices"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

// NextActor says whose move it is. The list of cases is grouped by it.
type NextActor string

const (
	ActorYou    NextActor = "you"
	ActorCheck  NextActor = "check"
	ActorOther  NextActor = "other"
	ActorNobody NextActor = "nobody"
)

// NextActors lists the groups in the order in which the list shows them.
func NextActors() []NextActor { return []NextActor{ActorYou, ActorCheck, ActorOther, ActorNobody} }

// Move is what a person has to do next.
type Move string

const (
	MoveProveDomain     Move = "prove_domain"
	MoveAddVantagePoint Move = "add_vantage_point"
	MoveCheckAgain      Move = "check_again"
	MoveClaimFix        Move = "claim_fix"
)

// Who names the others who can make a move.
type Who string

const (
	WhoPerson   Who = "person"
	WhoRole     Who = "role" // everybody with the permission for the move
	WhoOperator Who = "operator"
)

// Reasons why a case waits for nobody. Those of the two states that do not occur before phase 5 are not in the contract
// yet.
const (
	NobodyNoRecipe      = "no_recipe"
	NobodyNotReproduced = "not_reproduced"
	NobodyAttested      = "closed_attested"
	NobodyRiskAccepted  = "risk_accepted"
)

// NextStep is what a case waits for, as the caller sees it.
type NextStep struct {
	Actor NextActor

	Move   Move           // for you and other
	Who    Who            // for other
	Person evidence.Actor // for WhoPerson

	Purpose evidence.Purpose // for check
	Running bool             // for check: the run is under way
	// At is when the next run is planned. Zero while one is under way, and if none starts before the attempt ends.
	At time.Time

	Reason string // for nobody
}

// ReproduceStatus says how far the reproduction of a new case is.
type ReproduceStatus string

const (
	ReproduceRetrying  ReproduceStatus = "retrying"
	ReproduceExhausted ReproduceStatus = "exhausted"
	ReproduceBlocked   ReproduceStatus = "blocked_no_ownership_proof"
	ReproducePartially ReproduceStatus = "partially_observed"
)

// LinkName is one of the six links from a claim to its closure.
type LinkName string

const (
	LinkClaim        LinkName = "claim"
	LinkOwnership    LinkName = "ownership"
	LinkReproduction LinkName = "reproduction"
	LinkAction       LinkName = "action"
	LinkVerification LinkName = "verification"
	LinkClosure      LinkName = "closure"
)

// LinkState is how far a link is.
type LinkState string

const (
	LinkRecorded       LinkState = "recorded"
	LinkInProgress     LinkState = "in_progress"
	LinkExposed        LinkState = "exposed"
	LinkCounting       LinkState = "counting"
	LinkClosedVerified LinkState = "closed_verified"
	LinkUndecided      LinkState = "undecided"
	LinkBlocked        LinkState = "blocked"
	LinkNotReached     LinkState = "not_reached"
)

// Link is one link of the chain. A bar joins two neighbours if both hold.
type Link struct {
	Name  LinkName
	State LinkState
	Holds bool
	Entry Entry // zero if no entry shows it
}

// Progress is how far the verification of a fix is.
type Progress struct {
	Claim               Entry
	Rule                evidence.PolicySnapshot
	CleanRuns           int
	FirstCleanAt        time.Time // zero without a clean run
	NextRunAt           time.Time // as NextStep.At, and zero while the case is blocked
	ClosesIfNextIsClean bool
	EndsAt              time.Time
}

// View is a tab of the list of cases.
type View string

const (
	ViewOpen    View = "open"
	ViewYours   View = "yours"
	ViewOverdue View = "overdue"
	ViewOnWatch View = "on_watch"
	ViewAll     View = "all"
)

// ActionState is an action and whether the caller could do it now.
type ActionState struct {
	Action  Action
	Refusal Refusal
}

// Shown is what a person sees of a case. It is worked out for each caller and never stored.
type Shown struct {
	NextStep  NextStep
	Chain     [6]Link
	Reproduce ReproduceStatus // empty unless the case is new and has a recipe
	Progress  *Progress       // nil unless the case is verifying
	// BlockedSince is since when no check runs although the case needs one, because the proof does not hold, or zero.
	BlockedSince time.Time
	DueAt        time.Time // zero if there is no such time
	Overdue      bool
	Views        []View // the views that the case is in
	Actions      []ActionState
}

// Look returns what the caller sees of a case.
func Look(f Facts, c Conditions, who Caller, now time.Time) Shown {
	plan := Next(f, c, now)
	if plan.Do == DoResume {
		// The entry about it is the business of the scheduler. A person wants to know when the check comes after it.
		resumed := f
		resumed.Suspended = Entry{}
		plan = Next(resumed, c, now)
	}
	s := Shown{
		NextStep: nextStep(f, c, plan, who, now), Chain: chain(f, c), Reproduce: reproduceStatus(f, c), Progress: progress(f, c, plan, now),
		BlockedSince: blockedSince(f, c), DueAt: f.DueAt, Overdue: !f.DueAt.IsZero() && now.After(f.DueAt),
	}
	s.Views = views(f, s)
	for _, a := range Actions() {
		s.Actions = append(s.Actions, ActionState{a, Refuse(a, f, c, who, f.Version, now)})
	}
	return s
}

// nextStep is the table of ADR 0012, decision 18: the first row that applies.
func nextStep(f Facts, c Conditions, plan Plan, who Caller, now time.Time) NextStep {
	if f.needsCheck() {
		switch {
		case !c.Proof.ChecksAllowed:
			return move(MoveProveDomain, WhoRole, who.MayProve)
		case c.VantagePoints < f.quorum(c).M:
			return move(MoveAddVantagePoint, WhoOperator, who.Operator)
		}
	}
	switch f.State {
	case evidence.StateNew, evidence.StateVerifying, evidence.StateClosedVerified:
		if f.Check == nil {
			break
		}
		if plan.Wait == WaitPerson {
			return move(MoveCheckAgain, WhoRole, who.MayWork)
		}
		purpose, _ := f.purpose()
		return NextStep{Actor: ActorCheck, Purpose: purpose, Running: f.Running != nil, At: plan.runAt(now)}
	case evidence.StateConfirmed:
		return move(MoveClaimFix, WhoRole, who.MayWork)
	case evidence.StateRemediating:
		if isSame(f.WorkBy, who.Actor) {
			return move(MoveClaimFix, WhoRole, who.MayWork)
		}
		return NextStep{Actor: ActorOther, Move: MoveClaimFix, Who: WhoPerson, Person: f.WorkBy}
	case evidence.StateNotReproduced:
		return NextStep{Actor: ActorNobody, Reason: NobodyNotReproduced}
	case evidence.StateClosedAttested:
		return NextStep{Actor: ActorNobody, Reason: NobodyAttested}
	case evidence.StateRiskAccepted:
		return NextStep{Actor: ActorNobody, Reason: NobodyRiskAccepted}
	}
	return NextStep{Actor: ActorNobody, Reason: NobodyNoRecipe}
}

func move(m Move, others Who, allowed bool) NextStep {
	if allowed {
		return NextStep{Actor: ActorYou, Move: m}
	}
	return NextStep{Actor: ActorOther, Move: m, Who: others}
}

// isSame compares who somebody is and not how they signed in.
func isSame(a, b evidence.Actor) bool { return a.Type == b.Type && a.ID == b.ID }

// runAt is the time to show for the planned run. One that should have started already is planned for now.
func (p Plan) runAt(now time.Time) time.Time {
	if p.Do != DoRun {
		return time.Time{}
	}
	return later(p.At, now)
}

// reproduceStatus is blocked only as long as an automatic attempt waits for the proof.
func reproduceStatus(f Facts, c Conditions) ReproduceStatus {
	switch {
	case f.State != evidence.StateNew || f.Check == nil:
		return ""
	case f.Running != nil:
		return ReproduceRetrying
	case f.Undecided < ReproduceAttempts && !c.Proof.ChecksAllowed:
		return ReproduceBlocked
	case f.Undecided < ReproduceAttempts:
		return ReproduceRetrying
	case f.Last.SawExposure:
		return ReproducePartially
	default:
		return ReproduceExhausted
	}
}

func progress(f Facts, c Conditions, plan Plan, now time.Time) *Progress {
	if f.State != evidence.StateVerifying {
		return nil
	}
	claim := f.Claim
	p := &Progress{
		Claim: claim.Entry, Rule: claim.Policy, CleanRuns: len(claim.Counted), NextRunAt: plan.runAt(now), EndsAt: claim.EndsAt(),
	}
	at := p.NextRunAt
	if f.Running != nil {
		at = f.Running.CreatedAt
	}
	end := at.Add(runAllowance)
	if now.After(end) {
		end = now.Add(runAllowance) // It is slow already, for example because it was given to another vantage point.
	}
	interval := seconds(claim.Policy.MinIntervalSeconds)
	overInterval := interval == 0
	if p.CleanRuns > 0 {
		p.FirstCleanAt = claim.Counted[0].Time()
		overInterval = overInterval || at.Sub(p.FirstCleanAt) >= interval+runLead
	}
	// This allows for clocks that differ a little and for a slow run, so it is rather too careful than a promise that
	// does not come true.
	p.ClosesIfNextIsClean = !at.IsZero() && c.VantagePoints >= claim.Policy.M && p.CleanRuns+1 >= claim.Policy.K &&
		overInterval && !end.After(p.EndsAt)
	return p
}

// blockedSince counts from the end of the proof, or from when the case began to need a check if that was later.
func blockedSince(f Facts, c Conditions) time.Time {
	if !f.needsCheck() || c.Proof.ChecksAllowed {
		return time.Time{}
	}
	needed := f.Created.At
	if f.State == evidence.StateNew {
		needed = f.Entered.At // It may have come back from a state that needs none.
	}
	return later(needed, c.Proof.EndedAt)
}

func chain(f Facts, c Conditions) [6]Link {
	links := [6]Link{
		{LinkClaim, LinkRecorded, true, f.Created},
		{LinkOwnership, LinkNotReached, false, c.Proof.Entry},
		{Name: LinkReproduction, State: LinkNotReached},
		{Name: LinkAction, State: LinkNotReached},
		{Name: LinkVerification, State: LinkNotReached},
		{Name: LinkClosure, State: LinkNotReached},
	}
	ownership, reproduction, action, verification, closure := &links[1], &links[2], &links[3], &links[4], &links[5]
	switch {
	case c.Proof.ChecksAllowed:
		ownership.State, ownership.Holds = LinkRecorded, true
	case f.needsCheck():
		ownership.State = LinkBlocked
	}
	confirmed := Link{LinkReproduction, LinkExposed, true, Entry{f.Confirmed.Seq, f.ConfirmedAt}}
	switch f.State {
	case evidence.StateNew:
		if f.Last != nil {
			reproduction.State, reproduction.Entry = LinkUndecided, f.Last.Entry
		}
		if reproduceStatus(f, c) == ReproduceRetrying {
			reproduction.State = LinkInProgress
		}
	case evidence.StateNotReproduced:
		reproduction.State, reproduction.Entry = LinkRecorded, f.Entered // It does not hold: a quorum did not see it.
	case evidence.StateConfirmed:
		*reproduction = confirmed
	case evidence.StateRemediating:
		*reproduction = confirmed
		action.State, action.Entry = LinkInProgress, f.Entered
	case evidence.StateVerifying:
		*reproduction = confirmed
		*action = Link{LinkAction, LinkRecorded, true, f.Claim.Entry}
		verification.State = LinkInProgress
		if !f.Claim.LastRun.IsZero() {
			verification.State, verification.Entry = LinkCounting, f.Claim.LastRun
		}
	case evidence.StateClosedVerified:
		*reproduction = confirmed
		*action = Link{LinkAction, LinkRecorded, true, f.Claim.Entry}
		*verification = Link{LinkVerification, LinkRecorded, true, f.Claim.LastRun}
		*closure = Link{LinkClosure, LinkClosedVerified, true, f.Entered}
	case evidence.StateClosedAttested:
		// It never holds, because no check supports the statement (DESIGN.md, section 6.1).
		closure.State, closure.Entry = LinkRecorded, f.Entered
		if f.Check != nil {
			reproduction.State = LinkUndecided // Only a case that no run could decide is attested in spite of its recipe.
		}
	case evidence.StateRiskAccepted:
		if f.Check != nil {
			*reproduction = confirmed // One with a recipe can only come from confirmed or remediating.
		}
	}
	return links
}

// openStates are the states of the view open.
var openStates = []evidence.State{
	evidence.StateNew, evidence.StateConfirmed, evidence.StateRemediating, evidence.StateVerifying, evidence.StateUnverifiable,
}

func views(f Facts, s Shown) []View {
	var in []View
	if slices.Contains(openStates, f.State) {
		in = append(in, ViewOpen)
		if s.NextStep.Actor == ActorYou {
			in = append(in, ViewYours)
		}
	}
	if s.Overdue {
		in = append(in, ViewOverdue)
	}
	// Also while the watch is suspended, or nobody would find the case. Its next step says what is missing.
	if f.State == evidence.StateClosedVerified {
		in = append(in, ViewOnWatch)
	}
	return append(in, ViewAll)
}

// Limit is something that the evidence of a case cannot show.
type Limit string

const (
	LimitSingleVantagePoint  Limit = "single_vantage_point"
	LimitOwnVantagePoints    Limit = "vantage_points_of_installation"
	LimitRefusedHere         Limit = "refused_may_be_public_elsewhere"
	LimitFilteredHere        Limit = "filtered_may_be_open_elsewhere"
	LimitPortOnly            Limit = "port_only"
	LimitTakeoverNotTested   Limit = "takeover_not_tested"
	LimitAliasMayBeHidden    Limit = "alias_may_be_hidden"
	LimitNoCheck             Limit = "no_check"
	LimitRelaxedNetworkRules Limit = "relaxed_network_rules"
	LimitTimesFromSigner     Limit = "times_from_signer"
	LimitPeopleAttested      Limit = "people_attested_by_server"
)

// Observed summarises the observations in all applied runs of a case.
type Observed struct {
	Reasons []recipes.Reason // each that occurs; empty if there is no observation
	// SingleVantagePoint is set if a run was made with a quorum of one of one.
	SingleVantagePoint bool
	// Relaxed is set if an observation was made with the network rules of development.
	Relaxed bool
}

// Limits returns what the evidence of a case cannot show, in the order of the contract. It counts every run, also those
// before the last closure, so that it says too much rather than too little.
func Limits(f Facts, o Observed) []Limit {
	seen := len(o.Reasons) > 0
	recipe := func(want evidence.Recipe) bool { return seen && f.Check != nil && f.Check.Recipe.ID == want.ID }
	var limits []Limit
	for _, l := range []struct {
		limit   Limit
		applies bool
	}{
		{LimitSingleVantagePoint, o.SingleVantagePoint},
		// Both operator classes of this version belong to the installation.
		{LimitOwnVantagePoints, seen},
		{LimitRefusedHere, slices.Contains(o.Reasons, recipes.ReasonAccessDenied)},
		{LimitFilteredHere, slices.Contains(o.Reasons, recipes.ReasonFiltered)},
		{LimitPortOnly, recipe(portRecipe)},
		{LimitTakeoverNotTested, recipe(aliasRecipe)},
		{LimitAliasMayBeHidden, slices.Contains(o.Reasons, recipes.ReasonNoAlias)},
		{LimitNoCheck, f.Check == nil},
		{LimitRelaxedNetworkRules, o.Relaxed},
		{LimitTimesFromSigner, true},
		{LimitPeopleAttested, true},
	} {
		if l.applies {
			limits = append(limits, l.limit)
		}
	}
	return limits
}
