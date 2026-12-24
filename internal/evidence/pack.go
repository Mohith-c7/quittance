package evidence

import (
	"encoding/json/v2"
	"errors"
	"fmt"
)

// PackFormat identifies the pack format.
const PackFormat = "quittance-pack/v1"

// Pack is an evidence pack. Everything in it is a claim until the verifier has checked it.
type Pack struct {
	OrgID        ID
	FromSeq      uint64
	ToSeq        uint64
	HeadSeq      uint64
	Chain        []Digest
	Entries      []PackEntry
	Observations [][]byte
	Checkpoint   []byte
	Info         PackInfo
}

// PackEntry is one disclosed ledger entry with the exact bytes of its envelope.
type PackEntry struct {
	Seq      uint64
	Envelope []byte
}

// PackInfo is informational and never verified.
type PackInfo struct {
	GeneratedAt string `json:"generatedAt,omitzero"`
	Generator   string `json:"generator,omitzero"`
}

type wirePack struct {
	Format string `json:"format"`
	OrgID  ID     `json:"orgId"`
	Range  struct {
		FromSeq uint64 `json:"fromSeq"`
		ToSeq   uint64 `json:"toSeq"`
	} `json:"range"`
	Head         EntryRef        `json:"head"`
	Chain        []Digest        `json:"chain"`
	Entries      []wirePackEntry `json:"entries"`
	Observations []Base64        `json:"observations"`
	Checkpoint   Base64          `json:"checkpoint"`
	Info         PackInfo        `json:"info,omitzero"`
}

type wirePackEntry struct {
	Seq      uint64 `json:"seq"`
	Envelope Base64 `json:"envelope"`
}

// Marshal encodes the pack as it is. BuildPack makes a pack that the verifier accepts.
func (p *Pack) Marshal() ([]byte, error) {
	w := wirePack{Format: PackFormat, OrgID: p.OrgID, Head: EntryRef{p.HeadSeq}, Chain: p.Chain, Checkpoint: p.Checkpoint, Info: p.Info}
	w.Range.FromSeq, w.Range.ToSeq = p.FromSeq, p.ToSeq
	for _, e := range p.Entries {
		w.Entries = append(w.Entries, wirePackEntry{e.Seq, e.Envelope})
	}
	for _, o := range p.Observations {
		w.Observations = append(w.Observations, o)
	}
	out, err := json.Marshal(w)
	if err != nil {
		return nil, fmt.Errorf("encode pack: %w", err)
	}
	if len(out) > MaxPackBytes {
		return nil, fmt.Errorf("pack is larger than %d bytes; choose a shorter range", MaxPackBytes)
	}
	return out, nil
}

// ParsePack decodes a pack and checks its form: the format, the range, the length of the chain, and that
// entries are in strictly ascending order. It checks no hash and no signature.
func ParsePack(data []byte) (*Pack, error) {
	if len(data) > MaxPackBytes {
		return nil, fmt.Errorf("pack is larger than %d bytes", MaxPackBytes)
	}
	var w wirePack
	if err := decode(data, &w, MaxLedgerEntries); err != nil {
		return nil, fmt.Errorf("pack: %w", err)
	}
	if w.Format != PackFormat {
		return nil, fmt.Errorf("pack format is %q, want %q", w.Format, PackFormat)
	}
	p := &Pack{
		OrgID: w.OrgID, FromSeq: w.Range.FromSeq, ToSeq: w.Range.ToSeq, HeadSeq: w.Head.Seq,
		Chain: w.Chain, Checkpoint: w.Checkpoint, Info: w.Info,
	}
	if p.FromSeq < 1 || p.FromSeq > p.ToSeq || p.ToSeq > p.HeadSeq {
		return nil, fmt.Errorf("pack range %d to %d is not valid for a ledger of %d entries", p.FromSeq, p.ToSeq, p.HeadSeq)
	}
	if uint64(len(p.Chain)) != p.HeadSeq {
		return nil, fmt.Errorf("the chain has %d digests, but the head is entry %d", len(p.Chain), p.HeadSeq)
	}
	last := uint64(0)
	for _, e := range w.Entries {
		if e.Seq <= last || e.Seq > p.HeadSeq {
			return nil, fmt.Errorf("entry %d is out of order: it follows entry %d in a ledger of %d entries", e.Seq, last, p.HeadSeq)
		}
		last = e.Seq
		p.Entries = append(p.Entries, PackEntry{e.Seq, e.Envelope})
	}
	for _, o := range w.Observations {
		p.Observations = append(p.Observations, o)
	}
	return p, nil
}

// PackSource is what BuildPack selects from.
type PackSource struct {
	OrgID ID
	// Ledger holds the envelope of every entry, starting with entry 1. With Chain it may have nil for those that
	// SelectEntries does not select, so that a pack for a short period does not need a long ledger in memory.
	Ledger []*Envelope
	// Chain is the envelope digest of every entry of Ledger. It may be left out if Ledger is complete.
	Chain []Digest
	// Observation returns the envelope bytes of an observation.
	Observation    func(Digest) ([]byte, error)
	FromSeq, ToSeq uint64
	// Checkpoint commits to the last entry of Ledger.
	Checkpoint *Envelope
	Info       PackInfo
}

// BuildPack selects everything that the pack format requires for the range and returns the pack. It does
// not verify the ledger; the verifier does.
func BuildPack(src PackSource) (*Pack, error) {
	head := uint64(len(src.Ledger))
	if src.FromSeq < 1 || src.FromSeq > src.ToSeq || src.ToSeq > head {
		return nil, fmt.Errorf("range %d to %d is not valid for a ledger of %d entries", src.FromSeq, src.ToSeq, head)
	}
	if src.Checkpoint == nil {
		return nil, errors.New("a pack needs a checkpoint")
	}
	p := &Pack{
		OrgID: src.OrgID, FromSeq: src.FromSeq, ToSeq: src.ToSeq, HeadSeq: head,
		Checkpoint: src.Checkpoint.Bytes(), Info: src.Info,
	}
	if src.Chain != nil && uint64(len(src.Chain)) != head {
		return nil, fmt.Errorf("%d digests for a ledger of %d entries", len(src.Chain), head)
	}
	predicates := make([]Predicate, head)
	for i, env := range src.Ledger {
		if env == nil && src.Chain != nil {
			p.Chain = append(p.Chain, src.Chain[i])
			continue
		}
		if env == nil {
			return nil, fmt.Errorf("ledger entry %d is missing", i+1)
		}
		p.Chain = append(p.Chain, env.Digest())
		if src.Chain != nil && src.Chain[i] != p.Chain[i] {
			return nil, fmt.Errorf("ledger entry %d has another digest than the chain says", i+1)
		}
		var err error
		if predicates[i], err = env.Statement(); err != nil {
			return nil, fmt.Errorf("ledger entry %d: %w", i+1, err)
		}
	}
	selected := SelectEntries(predicates, src.FromSeq, src.ToSeq)
	seen := map[Digest]bool{}
	for i, env := range src.Ledger {
		if !selected[i] {
			continue
		}
		if env == nil {
			return nil, fmt.Errorf("ledger entry %d is needed for the pack, but missing", i+1)
		}
		p.Entries = append(p.Entries, PackEntry{uint64(i + 1), env.Bytes()})
		verdict := VerdictOf(predicates[i])
		if verdict == nil {
			continue
		}
		for _, ref := range verdict.Observations {
			if seen[ref.EnvelopeDigest] {
				continue
			}
			seen[ref.EnvelopeDigest] = true
			raw, err := src.Observation(ref.EnvelopeDigest)
			if err != nil {
				return nil, fmt.Errorf("observation %s of ledger entry %d: %w", ref.EnvelopeDigest, i+1, err)
			}
			p.Observations = append(p.Observations, raw)
		}
	}
	return p, nil
}

// VerdictOf returns the verdict block of an entry, or nil when it has none.
func VerdictOf(p Predicate) *Verdict {
	switch e := p.(type) {
	case *CaseEvent:
		return e.Verdict
	case *OwnershipProof:
		return e.Verdict
	}
	return nil
}

// SelectEntries applies section 8 of the specification: the range, every key and policy event, and what is
// needed to check a run, a closure or an attestation in the range that rests on earlier entries.
// predicates[i] is entry i+1. The verifier passes nil for the entries that a pack does not disclose, and learns
// which of the others belong.
func SelectEntries(predicates []Predicate, from, to uint64) []bool {
	selected := make([]bool, len(predicates))
	history := map[ID][]int{} // indexes of the events of each case so far
	complete := map[ID]bool{}
	created := map[ID]int{} // index of the created event of each case
	for i, p := range predicates {
		seq := uint64(i + 1)
		inRange := seq >= from && seq <= to
		switch e := p.(type) {
		case *KeyEvent, *PolicyEvent:
			selected[i] = true
		case *CaseEvent:
			if e.Event == CaseCreated {
				created[e.CaseID] = i
			}
			if j, ok := created[e.CaseID]; ok && inRange && e.NeedsCreated() {
				selected[j] = true
			}
			if inRange && !complete[e.CaseID] {
				switch e.Event {
				case CaseClosedVerified, CaseVerificationRun, CaseRecheckClean, CaseRegression:
					// Entries after this one are in the range, so doing this once per case is enough.
					complete[e.CaseID] = true
					for _, j := range verificationHistory(predicates, history[e.CaseID]) {
						selected[j] = true
					}
				case CaseClosureAttested:
					if e.From == StateNew {
						complete[e.CaseID] = true
						for _, j := range historySinceNew(predicates, history[e.CaseID]) {
							selected[j] = true
						}
					}
				}
			}
			history[e.CaseID] = append(history[e.CaseID], i)
		}
		selected[i] = selected[i] || inRange
	}
	return selected
}

// Outline returns as much of an entry as SelectEntries looks at. The outlines of a whole ledger take far less memory than
// its entries. For an entry that is selected only if it is in the range, that is nil.
func Outline(p Predicate) Predicate {
	switch e := p.(type) {
	case *KeyEvent:
		return &KeyEvent{}
	case *PolicyEvent:
		return &PolicyEvent{}
	case *CaseEvent:
		outline := &CaseEvent{CaseID: e.CaseID, Event: e.Event, From: e.From, To: e.To}
		if e.Verdict != nil {
			outline.Verdict = &Verdict{}
		}
		return outline
	}
	return nil
}

// verificationHistory returns the events from the one that confirmed the case, before its latest fix
// claim, to the end of the given history.
func verificationHistory(predicates []Predicate, history []int) []int {
	fixClaimed := false
	for k := len(history) - 1; k >= 0; k-- {
		e := predicates[history[k]].(*CaseEvent)
		if e.Event == CaseFixClaimed {
			fixClaimed = true
		}
		if fixClaimed && e.Confirms() {
			return history[k:]
		}
	}
	return history
}

// historySinceNew returns the events from the one that last made the case new to the end of the given history. They
// show what an attestation of a case in this state rests on.
func historySinceNew(predicates []Predicate, history []int) []int {
	for k := len(history) - 1; k >= 0; k-- {
		if predicates[history[k]].(*CaseEvent).BecomesNew() {
			return history[k:]
		}
	}
	return history
}

// NeedsCreated reports whether the event can be judged only together with the created event of its case: a run, a
// verified closure and an attestation depend on whether the case has a recipe, and a run on which.
func (e *CaseEvent) NeedsCreated() bool {
	return e.Verdict != nil || e.Event == CaseClosedVerified || e.Event == CaseClosureAttested
}

// BecomesNew reports whether the event moves the case to new from another state, or creates it there.
func (e *CaseEvent) BecomesNew() bool { return e.To == StateNew && e.From != StateNew }

// Confirms reports whether the event is an observation-based step into the confirmed state: the kind of
// entry that a closure names as reproducedBy.
func (e *CaseEvent) Confirms() bool {
	return e.To == StateConfirmed && (e.Event == CaseReproductionVerdict || e.Event == CaseRegression)
}
