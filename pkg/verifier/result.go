package verifier

import (
	"crypto/ed25519"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Status is how much a successful run establishes.
type Status string

const (
	// Verified means that every check passed and the ledger belongs to the trusted key.
	Verified Status = "verified"
	// SelfConsistentOnly means that no trusted key was given: anybody could have made the pack.
	SelfConsistentOnly Status = "self-consistent only"
)

// Result is what a verification established. It holds only values from verified content.
type Result struct {
	Status Status
	OrgID  evidence.ID

	// Lineage is the ledger keys in order of use. TrustedKey is the index of the trusted one, or -1.
	Lineage    []LedgerKey
	TrustedKey int

	FromSeq, ToSeq, HeadSeq uint64
	// Undisclosed is the number of entries outside the range of which the pack carries only the digest.
	Undisclosed uint64

	Checkpoint        CheckpointInfo
	EarlierCheckpoint *CheckpointInfo

	// The members below are empty when Status is SelfConsistentOnly.

	Cases    []CaseSummary
	Closures []ClosureSummary
	// StaleClosures are closures in effect as far as disclosed (see MayHaveEnded), of cases with events in the
	// range, whose re-check was overdue at Options.AsOf. The closure itself may have been recorded before the range.
	StaleClosures []ClosureSummary
	AsOf          *time.Time
	// UnseenApprovals are actions executed in the range whose approval, if any, is not disclosed.
	UnseenApprovals []evidence.ID
	// UnseenReproductions are cases whose closure was attested in the range after attempts to reproduce them, where the
	// pack leaves out entries between those attempts. One of them may be a run that decided.
	UnseenReproductions []evidence.ID
	// UnseenRecipes are cases with events in the range whose created entry is not disclosed, so that nothing shows whether
	// they have a recipe. None of these events is a run, a verified closure or an attestation: those need that entry.
	UnseenRecipes []evidence.ID

	Observations int
	// RelaxedObservations were made with address-range checks loosened for development.
	RelaxedObservations []evidence.Digest
	Observers           []Observer
	// NoIndependentObserver is true when there are observations and every one of them was made by a vantage
	// point run by the installation that keeps the ledger. A self-hosted installation is run by the subject
	// organisation itself. No operator class of format v0.1 stands for a third party.
	NoIndependentObserver bool

	closures []*ClosureSummary
}

// LedgerKey is a key of the lineage. It signs the entries FromSeq to ToSeq; ToSeq is 0 for the last key.
type LedgerKey struct {
	Fingerprint    evidence.Digest
	FromSeq, ToSeq uint64
	public         ed25519.PublicKey
}

// CheckpointInfo describes a verified checkpoint.
type CheckpointInfo struct {
	Seq      uint64
	IssuedAt time.Time
}

// CaseSummary is a case with events in the range. State is empty when those events do not show it.
type CaseSummary struct {
	ID       evidence.ID
	Hostname string
	State    evidence.State
	// Severity is the highest that the disclosed events of the case state, or empty if they state none.
	// SeverityMayBeHigher is true when undisclosed entries may state a higher one.
	Severity            evidence.Severity
	SeverityMayBeHigher bool
	LastSeq             uint64
	// MayHaveLaterEvents is true when entries after LastSeq are undisclosed. State is then the last disclosed
	// state, not necessarily the current one.
	MayHaveLaterEvents bool
}

// ClosureSummary is a verified closure.
type ClosureSummary struct {
	CaseID                    evidence.ID
	Hostname                  string
	Seq                       uint64
	Policy                    evidence.ClosurePolicy
	OperatorClasses           []evidence.OperatorClass
	ReproducedBySeq           uint64
	RunSeqs                   []uint64
	FirstCleanAt, LastCleanAt time.Time
	// NextRecheckDueAt is the due time set by the closure or by the latest clean re-check after it.
	NextRecheckDueAt time.Time
	Rechecks         int
	// ReopenedBySeq is the regression that ended the closure, or 0.
	ReopenedBySeq uint64
	// HistoryIncomplete is true when the pack leaves out entries between the fix claim and the closure.
	HistoryIncomplete bool
	// LastRunsUnknown is true when some of those entries lie after the last disclosed run. No signed clean streak
	// covers them.
	LastRunsUnknown bool
	// MayHaveEnded is true when no disclosed event ended the closure, but undisclosed entries follow the last
	// disclosed event of the case. One of them may have reopened the case or be a later re-check.
	MayHaveEnded bool
}

// Observer is a vantage point that made at least one observation in the pack.
type Observer struct {
	VantageID     evidence.ID
	OperatorClass evidence.OperatorClass
	Observations  int
}

func (v *verification) summarise() *Result {
	r := v.result
	r.Status, r.OrgID, r.Lineage, r.TrustedKey = SelfConsistentOnly, v.pack.OrgID, v.lineage, -1
	r.FromSeq, r.ToSeq, r.HeadSeq = v.pack.FromSeq, v.pack.ToSeq, v.pack.HeadSeq
	r.Undisclosed = v.pack.HeadSeq - uint64(len(v.entries))
	if v.opts.TrustedKey == nil {
		return r
	}
	r.Status = Verified
	r.TrustedKey = slices.IndexFunc(v.lineage, func(k LedgerKey) bool { return k.Fingerprint == *v.opts.TrustedKey })
	lastUndisclosed := v.lastUndisclosed()
	for _, id := range v.caseOrder {
		c := v.cases[id]
		if c.eventsInRange == 0 {
			continue
		}
		if !c.created {
			r.UnseenRecipes = append(r.UnseenRecipes, id)
		}
		later := lastUndisclosed > c.lastSeq
		if c.closure != nil {
			c.closure.MayHaveEnded = later
		}
		r.Cases = append(r.Cases, CaseSummary{
			ID: id, Hostname: c.hostname, State: c.state, Severity: c.severity, SeverityMayBeHigher: c.severityGap || later,
			LastSeq: c.lastSeq, MayHaveLaterEvents: later,
		})
		if v.opts.AsOf != nil && c.closure != nil && c.closure.NextRecheckDueAt.Before(*v.opts.AsOf) {
			r.StaleClosures = append(r.StaleClosures, *c.closure)
		}
	}
	r.AsOf = v.opts.AsOf
	for _, c := range r.closures {
		r.Closures = append(r.Closures, *c)
	}
	r.Observations = len(v.pack.Observations)
	observers := map[evidence.ID]int{} // indexes in r.Observers
	for _, raw := range v.pack.Observations {
		digest := evidence.DigestOf(raw)
		o := v.observations[digest]
		if o.Netguard == evidence.NetguardRelaxed {
			r.RelaxedObservations = append(r.RelaxedObservations, digest)
		}
		i, ok := observers[o.VantageID]
		if !ok {
			i = len(r.Observers)
			observers[o.VantageID] = i
			r.Observers = append(r.Observers, Observer{VantageID: o.VantageID, OperatorClass: o.signer.key.OperatorClass})
		}
		r.Observers[i].Observations++
	}
	r.NoIndependentObserver = len(r.Observers) > 0 && !slices.ContainsFunc(r.Observers, func(o Observer) bool {
		return o.OperatorClass != evidence.BuiltIn && o.OperatorClass != evidence.Operator
	})
	return r
}

// lastUndisclosed returns the seq of the last entry of which the pack carries only the digest, or 0.
func (v *verification) lastUndisclosed() uint64 {
	for seq := v.pack.HeadSeq; seq > 0; seq-- {
		if _, ok := v.disclosed[seq]; !ok {
			return seq
		}
	}
	return 0
}

// NotEstablished lists, for people, what the verification leaves open.
func (r *Result) NotEstablished() []string {
	var out []string
	if r.Status == SelfConsistentOnly {
		out = append(out,
			"Who signed the ledger. Anybody can make a pack that passes these checks. Get the ledger-key fingerprint from the organisation through a channel you trust and pass it with --trusted-key.",
			"Observations, verdicts, closures and case states. They are not checked without a trusted key.")
	}
	if r.Undisclosed > 0 {
		out = append(out, fmt.Sprintf("What the %d undisclosed entries say. The pack has only their digests. It should disclose every key and policy event, but a withheld one, such as the revocation of a vantage point, cannot be detected. Nor can an entry of a case in the range, or an earlier use of an observation, that is among them.", r.Undisclosed))
	}
	for _, c := range r.Closures {
		if !c.HistoryIncomplete {
			continue
		}
		s := fmt.Sprintf("That no run between the fix claim and the closure at entry %d was left out of the pack.", c.Seq)
		if c.LastRunsUnknown {
			s += " Undisclosed entries lie between the last disclosed run and the closure. One of them may be a run that saw the exposure, which would make the closure invalid."
		} else {
			s += " The signed clean streak says that none of them saw the exposure after the first run that counts."
		}
		out = append(out, s)
	}
	for _, id := range r.UnseenApprovals {
		out = append(out, fmt.Sprintf("That action %s was approved before it was executed. Its earlier entries are before the range and not disclosed.", id))
	}
	for _, id := range r.UnseenReproductions {
		out = append(out, fmt.Sprintf("That no run decided case %s between the time it last became new and the attestation of its closure. The pack leaves out entries in between.", id))
	}
	for _, id := range r.UnseenRecipes {
		out = append(out, fmt.Sprintf("Whether case %s was created with a recipe, and so whether it can have been in the states that its entries name. The entry that created it is not disclosed.", id))
	}
	return append(out,
		"That the holder of the ledger key did not rewrite the ledger before the checkpoint was handed over.",
		"That any time is true. All times are asserted by the signer.",
		"That vantage points reported honestly, that every observation made was recorded, or that a named person really performed an act attributed to them.",
		"That no other exposure exists. Exposures absent from the ledger are not covered.")
}

// WriteText writes the result for people. Every string from the pack that is printed was restricted to a
// harmless character set when it was parsed.
func (r *Result) WriteText(w io.Writer) error {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	if r.Status == Verified {
		line("VERIFIED")
	} else {
		line("SELF-CONSISTENT ONLY — signer not authenticated")
	}
	line("")
	line("Organisation:  %s", r.OrgID)
	line("Ledger keys:")
	for i, k := range r.Lineage {
		to, mark := "head", ""
		if k.ToSeq != 0 {
			to = fmt.Sprint(k.ToSeq)
		}
		if i == r.TrustedKey {
			mark = "  <- your trusted key"
		}
		line("  %d of %d  %s  signs entries %d to %s%s", i+1, len(r.Lineage), evidence.FormatFingerprint(k.Fingerprint), k.FromSeq, to, mark)
	}
	line("Range:         entries %d to %d, all disclosed and linked to the checkpoint", r.FromSeq, r.ToSeq)
	line("Ledger head:   entry %d; %d entries exist after the range", r.HeadSeq, r.HeadSeq-r.ToSeq)
	line("Checkpoint:    entry %d, issued %s", r.Checkpoint.Seq, stamp(r.Checkpoint.IssuedAt))
	if c := r.EarlierCheckpoint; c != nil {
		line("Earlier checkpoint: entry %d, issued %s; the ledger in the pack continues from it", c.Seq, stamp(c.IssuedAt))
	}
	if r.Status == Verified {
		r.writeConclusions(line)
	}
	line("")
	line("Not established:")
	for _, s := range r.NotEstablished() {
		line("  - %s", s)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func (r *Result) writeConclusions(line func(string, ...any)) {
	line("Observations:  %d, each signed by an enrolled vantage point", r.Observations)
	for _, o := range r.Observers {
		line("  vantage point %s (%s): %d", o.VantageID, o.OperatorClass, o.Observations)
	}
	if r.NoIndependentObserver {
		line("  WARNING: no independent observer. Every vantage point was run by the installation that keeps this")
		line("  ledger. If the organisation hosts Quittance itself, every observer was run by the organisation.")
	}
	if len(r.RelaxedObservations) > 0 {
		line("  WARNING: %d made with relaxed address checks (netguard: relaxed), as in development:", len(r.RelaxedObservations))
		for _, d := range r.RelaxedObservations {
			line("    %s", d)
		}
	}
	line("")
	line("Cases with events in the range: %d", len(r.Cases))
	for _, c := range r.Cases {
		state := string(c.State)
		switch c.State {
		case "":
			state = "state not shown by the entries in the range"
		case evidence.StateClosedAttested:
			state += " (closed on the statement of a person, not verified)"
		case evidence.StateRiskAccepted:
			state += " (exposure accepted, not fixed)"
		}
		line("  %s  %s  %s", c.ID, c.Hostname, state)
		switch {
		case c.Severity == "":
			line("    severity: not shown by the disclosed entries")
		case c.SeverityMayBeHigher:
			line("    severity: at least %s, as far as disclosed", c.Severity)
		default:
			line("    severity: %s", c.Severity)
		}
		if c.MayHaveLaterEvents {
			line("    Later events of this case may exist: the pack leaves out entries after entry %d.", c.LastSeq)
			if c.State != "" {
				line("    The state shown is the last disclosed state, not necessarily the current one.")
			}
		}
	}
	line("Verified closures in the range: %d", len(r.Closures))
	for _, c := range r.Closures {
		line("  entry %d: case %s, %s", c.Seq, c.CaseID, c.Hostname)
		line("    policy: %d clean runs spanning at least %d s, each with a quorum of %d of %d", c.Policy.K, c.Policy.MinIntervalSeconds, c.Policy.M, c.Policy.N)
		line("    runs:   %s, from %s to %s; exposure confirmed by entry %d", refList(c.RunSeqs), stamp(c.FirstCleanAt), stamp(c.LastCleanAt), c.ReproducedBySeq)
		line("    observed by vantage points of class: %s", classList(c.OperatorClasses))
		if c.ReopenedBySeq != 0 {
			line("    REOPENED by the regression at entry %d", c.ReopenedBySeq)
		} else {
			line("    clean re-checks since: %d; next re-check due %s", c.Rechecks, stamp(c.NextRecheckDueAt))
		}
		if c.MayHaveEnded {
			line("    %s", mayHaveEnded)
		}
	}
	if r.AsOf != nil {
		line("Closures with an overdue re-check as of %s: %d", stamp(*r.AsOf), len(r.StaleClosures))
		for _, c := range r.StaleClosures {
			line("  entry %d: case %s, due %s, no later re-check in the pack", c.Seq, c.CaseID, stamp(c.NextRecheckDueAt))
			if c.MayHaveEnded {
				line("    %s", mayHaveEnded)
			}
		}
	}
}

const mayHaveEnded = "Not necessarily in effect: undisclosed entries may have reopened the case or re-checked it since."

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func refList(seqs []uint64) string {
	parts := make([]string, len(seqs))
	for i, s := range seqs {
		parts[i] = fmt.Sprint(s)
	}
	return "entries " + strings.Join(parts, ", ")
}

func seqList(refs []evidence.EntryRef) string {
	seqs := make([]uint64, len(refs))
	for i, r := range refs {
		seqs[i] = r.Seq
	}
	return fmt.Sprint(seqs)
}

func classList(classes []evidence.OperatorClass) string {
	parts := make([]string, len(classes))
	for i, c := range classes {
		parts[i] = string(c)
	}
	return strings.Join(parts, ", ")
}
