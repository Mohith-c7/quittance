package verifier

import (
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

// caseTrack replays the events of one case.
type caseTrack struct {
	id          evidence.ID
	hostname    string
	fingerprint evidence.Digest
	lastSeq     uint64
	state       evidence.State // empty when the disclosed entries do not show it
	created     bool           // whether the created event is disclosed
	check       *rules.Check   // from the created event; nil if that names no recipe or is not disclosed
	newAt       time.Time      // when the case last became new, as far as disclosed

	// The attempts to reproduce the case since newSeq, the entry that last made it new; 0 if that is not disclosed or an
	// attestation has used them. newGap is set when the pack leaves out entries since.
	newSeq        uint64
	newGap        bool
	reproductions []evidence.Outcome
	attestedFrom  evidence.State // where the closure that is in effect was attested, if disclosed

	// The highest severity stated so far. severityGap is set when entries that may state another are not disclosed.
	severity    evidence.Severity
	severityGap bool

	// The current verification. gap is set when the pack leaves out entries since the fix was claimed.
	snapshot      *evidence.PolicySnapshot
	fixSeq        uint64
	fixAt         time.Time
	runs          []rules.Run // those that count toward closure, as far as disclosed
	streak        int
	gap           bool
	streakUnknown bool // set by a gap until the next run states the streak
	mustReturn    bool // a verdict of exposed has to be followed by the return to confirmed
	confirmedBy   *rules.Run
	closure       *ClosureSummary // the closure in effect
	watchedAt     time.Time       // when the closure or its latest clean re-check was recorded
	eventsInRange int
}

// actionTrack replays the events of one action.
type actionTrack struct {
	first     *evidence.ActionEvent // the first disclosed event; what it states never changes
	last      evidence.ActionEventType
	expiresAt evidence.Time // of the approval, when stated
}

// Step 8.
func (v *verification) checkRules() error {
	var last entry
	runStart := uint64(1) // first entry of the unbroken run of disclosed entries that contains e
	for _, e := range v.entries {
		if last.predicate != nil {
			before, now := last.predicate.Header().RecordedAt.Time(), e.predicate.Header().RecordedAt.Time()
			if now.Before(before) {
				return v.fail(e.seq, RuleTimeOrder, "recordedAt is earlier than that of entry %d", last.seq)
			}
		}
		if e.seq != last.seq+1 {
			runStart = e.seq
		}
		last = e
		var err error
		switch p := e.predicate.(type) {
		case *evidence.PolicyEvent:
			v.policy = &p.Policy
			v.quorums[p.Policy.Quorum()] = true
		case *evidence.OwnershipProof:
			err = v.checkOwnership(e.seq, p)
			if p.Event == evidence.OwnershipIssued || p.Verdict != nil {
				v.proofs[p.Domain] = p.RecordedAt.Time()
			}
		case *evidence.CaseEvent:
			err = v.checkCaseEvent(e.seq, p, runStart)
		case *evidence.ActionEvent:
			err = v.checkAction(e.seq, p, runStart)
		}
		if err != nil {
			return err
		}
	}
	return v.checkSingleUse()
}

// checkSingleUse requires that every run is concluded by one entry and every observation used once.
// Otherwise old observations could be presented as new ones. Both are identified by what the vantage point
// signed, because anybody can change the digest of an envelope. This comes after the replay, so that a closure that
// counts a run twice is reported as such.
func (v *verification) checkSingleUse() error {
	runs, jobs := map[evidence.ID]uint64{}, map[evidence.ID]uint64{}
	for _, e := range v.entries {
		verdict := evidence.VerdictOf(e.predicate)
		if verdict == nil {
			continue
		}
		if seq, used := runs[verdict.RunID]; used {
			return v.fail(e.seq, RuleObservationReused, "run %s was already concluded by entry %d", verdict.RunID, seq)
		}
		runs[verdict.RunID] = e.seq
		for _, ref := range verdict.Observations {
			job := v.observations[ref.EnvelopeDigest].JobID
			if seq, used := jobs[job]; used {
				return v.failObservation(e.seq, ref.EnvelopeDigest, RuleObservationReused, "the observation of job %s was already used by entry %d", job, seq)
			}
			jobs[job] = e.seq
		}
	}
	return nil
}

func (v *verification) checkAction(seq uint64, p *evidence.ActionEvent, runStart uint64) error {
	track, known := v.actions[p.ActionID]
	if known {
		first := track.first
		switch {
		case first.IntentDigest != p.IntentDigest:
			return v.fail(seq, RuleIntent, "the intent digest of action %s changed", p.ActionID)
		case p.Event == evidence.ActionProposed:
			return v.fail(seq, RuleIntent, "action %s was proposed twice", p.ActionID)
		case first.CaseID != p.CaseID || first.Hostname != p.Hostname || first.Connector != p.Connector:
			return v.fail(seq, RuleAction, "the case, hostname or connector of action %s changed", p.ActionID)
		}
	} else {
		if v.cases[p.CaseID] == nil && runStart == 1 {
			return v.fail(seq, RuleAction, "case %s of the action does not exist", p.CaseID)
		}
		track = &actionTrack{first: p}
		v.actions[p.ActionID] = track
	}
	if hostname, stated := v.hostnames[p.CaseID]; stated && hostname != p.Hostname {
		return v.fail(seq, RuleAction, "the action is on %q, but its case %s is about %q", p.Hostname, p.CaseID, hostname)
	}
	v.hostnames[p.CaseID] = p.Hostname

	// Action events are disclosed only within the range, so nothing is missing between two of them. What came
	// before the first one is known only when every entry before it is disclosed.
	if known || runStart == 1 {
		if err := rules.CheckActionStep(track.last, p.Event); err != nil {
			return v.broken(seq, err)
		}
	} else if p.Event == evidence.ActionExecuting || p.Event == evidence.ActionSucceeded || p.Event == evidence.ActionFailed {
		v.result.UnseenApprovals = append(v.result.UnseenApprovals, p.ActionID)
	}
	track.last = p.Event
	switch p.Event {
	case evidence.ActionApproved:
		track.expiresAt = p.ApprovalExpiresAt
		return v.checkPerson(seq, p.Actor, "an approval")
	case evidence.ActionExecuting:
		if !track.expiresAt.IsZero() && !p.RecordedAt.Time().Before(track.expiresAt.Time()) {
			return v.fail(seq, RuleAction, "the approval expired at %s, before the action was executed", track.expiresAt)
		}
	}
	return nil
}

func (v *verification) checkPerson(seq uint64, actor evidence.Actor, what string) error {
	if actor.Type != evidence.ActorUser || actor.AuthMethod != evidence.AuthSession {
		return v.fail(seq, RuleActor, "%s must be made by a user with a session, not by %s with %s", what, actor.Type, actor.AuthMethod)
	}
	return nil
}

// checkVerdict recomputes a verdict from its observations, which must not be older than since. A zero since
// means that the entry the run has to follow is not disclosed.
func (v *verification) checkVerdict(seq uint64, recordedAt evidence.Time, verdict *evidence.Verdict, purpose evidence.Purpose, target string, since time.Time) (rules.Run, error) {
	run := rules.Run{Seq: seq, ID: verdict.RunID, Verdict: verdict.Verdict}
	if verdict.Purpose != purpose {
		return run, v.fail(seq, RuleVerdict, "the run was made for the purpose %s, not %s", verdict.Purpose, purpose)
	}
	if !v.quorums[verdict.Policy] {
		return run, v.fail(seq, RulePolicy, "no policy of the organisation has asked for a quorum of %d of %d", verdict.Policy.M, verdict.Policy.N)
	}
	if enrolled := v.enrolledAt(seq); verdict.EligibleVantages > enrolled {
		return run, v.fail(seq, RuleVerdict, "the entry says that %d vantage points were eligible, but only %d are enrolled", verdict.EligibleVantages, enrolled)
	}
	var votes []rules.Vote
	for _, ref := range verdict.Observations {
		o := v.observations[ref.EnvelopeDigest]
		fail := func(rule Rule, format string, args ...any) error {
			return v.failObservation(seq, ref.EnvelopeDigest, rule, format, args...)
		}
		switch {
		case o.OrgID != v.pack.OrgID:
			return run, fail(RuleObservationContent, "the observation was made for organisation %s", o.OrgID)
		case o.RunID != verdict.RunID:
			return run, fail(RuleObservationContent, "the observation belongs to run %s, not %s", o.RunID, verdict.RunID)
		case o.Outcome != ref.Outcome:
			return run, fail(RuleObservationContent, "the vantage point reported %s, but the entry says %s", o.Outcome, ref.Outcome)
		case o.Target != target:
			return run, fail(RuleObservationContent, "the observation is of %q, but the entry is about %q", o.Target, target)
		case len(run.Observations) > 0 && !o.check.Equal(run.Observations[0].Check):
			return run, fail(RuleObservationContent, "the observations of the run were not made with one check")
		case o.firstRef == seq && o.FinishedAt.Time().After(recordedAt.Time()):
			return run, fail(RuleObservationTime, "the observation finished after the entry was recorded")
		}
		votes = append(votes, rules.Vote{Vantage: ref.VantageID, Outcome: o.Outcome})
		run.Observations = append(run.Observations, rules.Observation{
			Digest: ref.EnvelopeDigest, JobID: o.JobID, Check: o.check, Outcome: o.Outcome,
			StartedAt: o.StartedAt.Time(), FinishedAt: o.FinishedAt.Time(),
		})
	}
	if err := rules.CheckObservedSince(run, since); err != nil {
		return run, v.broken(seq, err)
	}
	outcome, reason, err := rules.Quorum(verdict.Policy, verdict.EligibleVantages, votes)
	if err != nil {
		return run, v.broken(seq, err)
	}
	if outcome != verdict.Verdict || reason != verdict.Reason {
		return run, v.fail(seq, RuleVerdict, "the entry says %s (%s), but its observations give %s (%s)", verdict.Verdict, verdict.Reason, outcome, reason)
	}
	return run, nil
}

func (v *verification) checkOwnership(seq uint64, p *evidence.OwnershipProof) error {
	if p.Verdict == nil {
		return nil
	}
	run, err := v.checkVerdict(seq, p.RecordedAt, p.Verdict, evidence.PurposeOwnership, p.Domain, v.proofs[p.Domain])
	if err != nil {
		return err
	}
	for _, o := range run.Observations {
		if o.Check.Recipe.ID != evidence.OwnershipRecipe {
			return v.failObservation(seq, o.Digest, RuleOwnership, "recipe %s cannot prove ownership", o.Check.Recipe.ID)
		}
		if domain, challenge := v.observations[o.Digest].challenged(); domain != p.Domain || challenge != p.ChallengeDigest {
			return v.failObservation(seq, o.Digest, RuleOwnership, "the observation looked for another domain or challenge than the entry names")
		}
	}
	proven := p.Event != evidence.OwnershipFailed
	if proven != (p.Verdict.Verdict == evidence.Exposed) {
		return v.fail(seq, RuleOwnership, "event %s contradicts the verdict %s", p.Event, p.Verdict.Verdict)
	}
	if !proven {
		return nil
	}
	if validity := p.ValidUntil.Time().Sub(p.RecordedAt.Time()); validity <= 0 || validity > evidence.MaxProofValiditySeconds*time.Second {
		return v.fail(seq, RuleOwnership, "the proof is valid for %s, which is not between 0 and 90 days", validity)
	}
	return nil
}

// challenged returns the domain and the digest of the value that an ownership check looked for. The domain is
// empty when the parameters are not those of such a check.
func (o *observation) challenged() (string, evidence.Digest) {
	if o.challenge == nil {
		var params struct {
			Domain   string `json:"domain"`
			Expected string `json:"expected"`
		}
		o.challenge = &challenge{}
		if err := json.Unmarshal(o.Params, &params); err == nil {
			*o.challenge = challenge{params.Domain, evidence.DigestOf([]byte(params.Expected))}
		}
	}
	return o.challenge.domain, o.challenge.expected
}

func (v *verification) checkCaseEvent(seq uint64, e *evidence.CaseEvent, runStart uint64) error {
	c := v.cases[e.CaseID]
	created := e.Event == evidence.CaseCreated
	switch {
	case c != nil && created:
		return v.fail(seq, RuleCaseHistory, "case %s was created twice", e.CaseID)
	case c != nil && (c.hostname != e.Hostname || c.fingerprint != e.Fingerprint):
		return v.fail(seq, RuleCaseHistory, "the hostname or fingerprint of case %s changed", e.CaseID)
	case c == nil && !created && runStart == 1:
		return v.fail(seq, RuleCaseHistory, "case %s has no created event", e.CaseID)
	case c == nil && created && v.hostnames[e.CaseID] != "":
		return v.fail(seq, RuleCaseHistory, "case %s was created after an earlier action on it", e.CaseID)
	case c == nil:
		if hostname, stated := v.hostnames[e.CaseID]; stated && hostname != e.Hostname {
			return v.fail(seq, RuleCaseHistory, "case %s is about %q, but an earlier action on it names %q", e.CaseID, e.Hostname, hostname)
		}
		v.hostnames[e.CaseID] = e.Hostname
		c = &caseTrack{id: e.CaseID, hostname: e.Hostname, fingerprint: e.Fingerprint, severityGap: !created}
		v.cases[e.CaseID] = c
		v.caseOrder = append(v.caseOrder, e.CaseID)
	case c.lastSeq < runStart:
		// Entries in between are not disclosed and may belong to this case.
		c.state, c.gap, c.streakUnknown, c.mustReturn = "", true, true, false
		c.newGap, c.attestedFrom, c.severityGap = true, "", true
	}
	c.lastSeq = seq
	if created {
		c.created = true
		if e.Recipe != nil {
			check := rules.Check{Recipe: *e.Recipe, Params: e.Params, Target: e.Hostname}.Prepared()
			c.check = &check
		}
	}

	if err := v.checkRecipe(seq, e, c); err != nil {
		return err
	}
	if err := v.applyTransition(seq, e, c); err != nil {
		return err
	}
	if err := v.applyCaseEvent(seq, e, c); err != nil {
		return err
	}
	if e.BecomesNew() {
		c.newAt = e.RecordedAt.Time()
		c.newSeq, c.newGap, c.reproductions = seq, false, nil
	}
	c.severity = rules.HighestSeverity(c.severity, e.Severity) // only created and finding_added state one
	// A verification and a closure end when the case leaves their state. A later event that needs one must not
	// be judged by the previous one when the entry that started its own is withheld.
	if c.state != "" && c.state != evidence.StateVerifying {
		c.snapshot = nil
	}
	if c.state != "" && c.state != evidence.StateClosedVerified {
		c.closure = nil
	}
	if seq >= v.pack.FromSeq {
		c.eventsInRange++
	}
	return nil
}

// checkRecipe holds the event to what the created event decided for good: whether the case has a recipe. Which one it is
// matters only to runs and is compared by checkCaseVerdict.
func (v *verification) checkRecipe(seq uint64, e *evidence.CaseEvent, c *caseTrack) error {
	var err error
	switch {
	case !c.created && e.NeedsCreated():
		return v.fail(seq, RuleEntryMissing, "the created entry of case %s, which says whether and how the case can be checked, was left out", c.id)
	case !c.created:
		return nil // The result reports the case in UnseenRecipes.
	case c.check == nil:
		err = rules.CheckWithoutRecipe(e.Event, e.From, e.To)
	default:
		err = rules.CheckRecipe(true, e.From, e.To)
	}
	if err != nil {
		return v.broken(seq, err)
	}
	return nil
}

func (v *verification) applyTransition(seq uint64, e *evidence.CaseEvent, c *caseTrack) error {
	required, changes := e.From, e.To != ""
	if !changes {
		var constrained bool
		if required, constrained = rules.RequiredState(e.Event); !constrained {
			return nil
		}
	}
	if c.state != "" && c.state != required {
		return v.fail(seq, rulesIllegal, "event %s needs a case that is %q, but the case is %q", e.Event, required, c.state)
	}
	if !changes {
		c.state = required
		return nil
	}
	if err := rules.CheckTransition(e.Event, e.From, e.To); err != nil {
		return v.broken(seq, err)
	}
	c.state = e.To
	return nil
}

const rulesIllegal = Rule(rules.IllegalTransition)

func (v *verification) applyCaseEvent(seq uint64, e *evidence.CaseEvent, c *caseTrack) error {
	if c.mustReturn && (e.Event == evidence.CaseVerificationRun || e.Event == evidence.CaseClosedVerified) {
		return v.fail(seq, RuleCaseHistory, "the verification went on after a run with the verdict exposed")
	}
	c.mustReturn = c.mustReturn && e.To == ""

	switch e.Event {
	case evidence.CaseReproductionVerdict:
		run, err := v.checkCaseVerdict(seq, e, c, evidence.PurposeReproduce, c.newAt)
		if err != nil {
			return err
		}
		if want := rules.StateAfterReproduction(run.Verdict); e.To != want {
			return v.fail(seq, rulesIllegal, "a reproduction verdict of %s moves the case to %s, not %s", run.Verdict, want, e.To)
		}
		if e.Confirms() {
			c.confirmedBy = &run
		}
		c.reproductions = append(c.reproductions, run.Verdict)

	case evidence.CaseFixClaimed:
		if v.policy == nil || *e.PolicySnapshot != v.policy.Snapshot() {
			return v.fail(seq, RulePolicy, "the policy snapshot is not the policy in force")
		}
		c.snapshot, c.fixSeq, c.runs, c.streak = e.PolicySnapshot, seq, nil, 0
		c.fixAt = e.RecordedAt.Time()
		c.gap, c.streakUnknown = false, false

	case evidence.CaseVerificationRun:
		return v.checkVerificationRun(seq, e, c)

	case evidence.CaseClosedVerified:
		return v.checkClosure(seq, e, c)

	case evidence.CaseRecheckClean:
		run, err := v.checkWatchVerdict(seq, e, c)
		if err != nil {
			return err
		}
		if run.Verdict != evidence.NotExposed {
			return v.fail(seq, RuleVerdict, "event %s contradicts the verdict %s", e.Event, run.Verdict)
		}
		if !e.NextRecheckDueAt.Time().After(e.RecordedAt.Time()) {
			return v.fail(seq, RuleEventContent, "nextRecheckDueAt is not after recordedAt")
		}
		c.closure.NextRecheckDueAt = e.NextRecheckDueAt.Time()
		c.closure.Rechecks++
		c.watchedAt = e.RecordedAt.Time()

	case evidence.CaseRegression:
		run, err := v.checkWatchVerdict(seq, e, c)
		if err != nil {
			return err
		}
		if run.Verdict != evidence.Exposed {
			return v.fail(seq, RuleVerdict, "event %s contradicts the verdict %s", e.Event, run.Verdict)
		}
		c.confirmedBy = &run
		if c.closure != nil {
			c.closure.ReopenedBySeq = seq
		}

	case evidence.CaseRiskAccepted:
		if !e.ExpiresAt.Time().After(e.RecordedAt.Time()) {
			return v.fail(seq, RuleEventContent, "expiresAt is not after recordedAt")
		}
		return v.checkPerson(seq, e.Actor, "a risk acceptance")

	case evidence.CaseClosureAttested:
		return v.checkAttestation(seq, e, c)

	case evidence.CaseRecurrence:
		if c.attestedFrom == "" {
			return nil // The attestation is not disclosed. The signed state is taken over, like any other.
		}
		if err := rules.CheckRecurrence(c.attestedFrom, e.To); err != nil {
			return v.broken(seq, err)
		}
	}
	return nil
}

func (v *verification) checkAttestation(seq uint64, e *evidence.CaseEvent, c *caseTrack) error {
	if e.From == evidence.StateNew {
		if c.newSeq == 0 {
			return v.fail(seq, RuleEntryMissing, "the entry that last made the case new was left out")
		}
		if err := rules.CheckAttestation(e.From, c.reproductions); err != nil {
			return v.broken(seq, err)
		}
		if c.newGap && seq >= v.pack.FromSeq {
			v.result.UnseenReproductions = append(v.result.UnseenReproductions, c.id)
		}
	}
	c.attestedFrom = e.From
	c.newSeq, c.reproductions = 0, nil // Another attestation needs its own attempts.
	return v.checkPerson(seq, e.Actor, "a closure attestation")
}

// checkWatchVerdict checks the verdict of a re-check of a closed case, which means nothing without the closure.
func (v *verification) checkWatchVerdict(seq uint64, e *evidence.CaseEvent, c *caseTrack) (rules.Run, error) {
	if c.closure == nil {
		// A regression before the range is where the history of the next verification starts.
		if e.Event == evidence.CaseRegression && seq < v.pack.FromSeq {
			return v.checkCaseVerdict(seq, e, c, evidence.PurposeRegression, time.Time{})
		}
		return rules.Run{}, v.fail(seq, RuleEntryMissing, "the closed_verified entry that the re-check is about was left out")
	}
	return v.checkCaseVerdict(seq, e, c, evidence.PurposeRegression, c.watchedAt)
}

// checkCaseVerdict checks the verdict of a run of the case. checkRecipe has made sure that the case has a check.
func (v *verification) checkCaseVerdict(seq uint64, e *evidence.CaseEvent, c *caseTrack, purpose evidence.Purpose, since time.Time) (rules.Run, error) {
	run, err := v.checkVerdict(seq, e.RecordedAt, e.Verdict, purpose, e.Hostname, since)
	if err != nil {
		return run, err
	}
	if err := rules.CheckRun(*c.check, run); err != nil {
		return run, v.broken(seq, err)
	}
	return run, nil
}

func (v *verification) checkVerificationRun(seq uint64, e *evidence.CaseEvent, c *caseTrack) error {
	if c.snapshot == nil {
		return v.fail(seq, RuleEntryMissing, "the fix_claimed entry that started the verification was left out")
	}
	if c.confirmedBy == nil {
		return v.fail(seq, RuleEntryMissing, "the entry that confirmed the exposure was left out")
	}
	if e.Verdict.Policy != c.snapshot.Quorum() {
		return v.fail(seq, RulePolicy, "the run used a quorum of %d of %d, but the policy snapshot of entry %d asks for %d of %d",
			e.Verdict.Policy.M, e.Verdict.Policy.N, c.fixSeq, c.snapshot.M, c.snapshot.N)
	}
	run, err := v.checkCaseVerdict(seq, e, c, evidence.PurposeVerifyFix, c.fixAt)
	if err != nil {
		return err
	}
	c.runs = rules.CountRun(c.runs, run)
	streak := *e.CleanStreak
	if c.streakUnknown && rules.NextStreak(1, run) != 0 {
		// Runs that are not disclosed may have raised or reset the streak. The signed value is taken over; it
		// cannot be less than what this run alone gives, and it says how many earlier runs still count.
		if least := rules.NextStreak(0, run); streak < least {
			return v.fail(seq, RuleStreak, "the entry says the clean streak is %d, but it is at least %d", streak, least)
		}
		if len(c.runs) > streak {
			c.runs = c.runs[len(c.runs)-streak:]
		}
	} else if want := rules.NextStreak(c.streak, run); streak != want {
		return v.fail(seq, RuleStreak, "the entry says the clean streak is %d, but it is %d", streak, want)
	}
	c.streak, c.streakUnknown = streak, false
	c.mustReturn = run.Verdict == evidence.Exposed
	return nil
}

func (v *verification) checkClosure(seq uint64, e *evidence.CaseEvent, c *caseTrack) error {
	if c.snapshot == nil {
		return v.fail(seq, RuleEntryMissing, "the fix_claimed entry that started the verification was left out")
	}
	got := e.Closure
	for _, ref := range append([]evidence.EntryRef{got.ReproducedBy}, got.Runs...) {
		if _, ok := v.disclosed[ref.Seq]; !ok {
			return v.fail(seq, RuleEntryMissing, "the closure refers to entry %d, which is not in the pack", ref.Seq)
		}
	}
	if got.Policy != c.snapshot.Closure() {
		return v.fail(seq, RulePolicy, "the policy of the closure is not the policy snapshot of entry %d", c.fixSeq)
	}
	if c.confirmedBy == nil || got.ReproducedBy.Seq != c.confirmedBy.Seq {
		return v.fail(seq, RuleClosure, "entry %d is not the entry that most recently confirmed the exposure", got.ReproducedBy.Seq)
	}
	want, err := rules.EvaluateClosure(*c.snapshot, *c.confirmedBy, c.runs)
	if err != nil {
		return v.broken(seq, err)
	}
	if !slices.Equal(got.Runs, want.Runs) || len(want.Runs) != c.streak {
		return v.fail(seq, RuleClosure, "the closure lists the runs %s, but the runs that count are %s and the clean streak is %d",
			seqList(got.Runs), seqList(want.Runs), c.streak)
	}
	if !got.FirstCleanAt.Time().Equal(want.FirstCleanAt.Time()) || !got.LastCleanAt.Time().Equal(want.LastCleanAt.Time()) {
		return v.fail(seq, RuleClosure, "firstCleanAt and lastCleanAt are not the times of the first and last run that count: %s and %s",
			want.FirstCleanAt, want.LastCleanAt)
	}
	if !e.NextRecheckDueAt.Time().After(e.RecordedAt.Time()) {
		return v.fail(seq, RuleEventContent, "nextRecheckDueAt is not after recordedAt")
	}
	summary := &ClosureSummary{
		CaseID: c.id, Hostname: c.hostname, Seq: seq, Policy: got.Policy,
		ReproducedBySeq: got.ReproducedBy.Seq, FirstCleanAt: got.FirstCleanAt.Time(), LastCleanAt: got.LastCleanAt.Time(),
		NextRecheckDueAt: e.NextRecheckDueAt.Time(), HistoryIncomplete: c.gap, LastRunsUnknown: c.streakUnknown,
	}
	for _, ref := range got.Runs {
		summary.RunSeqs = append(summary.RunSeqs, ref.Seq)
		run := v.entries[v.disclosed[ref.Seq]].predicate.(*evidence.CaseEvent)
		for _, o := range run.Verdict.Observations {
			if !slices.Contains(summary.OperatorClasses, o.OperatorClass) {
				summary.OperatorClasses = append(summary.OperatorClasses, o.OperatorClass)
			}
		}
	}
	slices.Sort(summary.OperatorClasses)
	c.closure, c.watchedAt = summary, e.RecordedAt.Time()
	if seq >= v.pack.FromSeq {
		v.result.closures = append(v.result.closures, summary)
	}
	return nil
}
