// Package verifier checks an evidence pack offline. It implements section 9 of
// docs/architecture/evidence-spec.md. It uses no network and no database, and it trusts nothing in the pack:
// every key is derived from signed ledger entries, starting from a key fingerprint that the caller got
// from a trusted channel.
package verifier

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

// Options are the inputs of a verification besides the pack.
type Options struct {
	// TrustedKey is the fingerprint of a ledger key, from a channel other than the pack. Without it the
	// result can only be SelfConsistentOnly.
	TrustedKey *evidence.Digest
	// EarlierCheckpoint is the envelope of a checkpoint that was obtained before the pack.
	EarlierCheckpoint []byte
	// AsOf is the time to report overdue re-checks for.
	AsOf *time.Time
}

// Rule names what a Failure is about. The rules of package rules appear with their own codes.
type Rule string

const (
	RulePackFormat         Rule = "pack-format"
	RuleEntryDigest        Rule = "entry-digest"
	RuleEntryMissing       Rule = "entry-missing"
	RuleEntryNotAllowed    Rule = "entry-not-allowed"
	RuleStatement          Rule = "statement"
	RuleChainPosition      Rule = "chain-position"
	RuleGenesis            Rule = "genesis"
	RuleRotation           Rule = "rotation-signatures"
	RuleKeyEvent           Rule = "key-event"
	RuleTrustedKey         Rule = "trusted-key-not-in-lineage"
	RuleSignature          Rule = "signature"
	RuleKeyRole            Rule = "key-role"
	RuleKeyNotActive       Rule = "key-not-active"
	RuleCheckpoint         Rule = "checkpoint"
	RuleEarlierCheckpoint  Rule = "earlier-checkpoint"
	RuleObservationMissing Rule = "observation-missing"
	RuleObservationUnused  Rule = "observation-unreferenced"
	RuleObservationContent Rule = Rule(rules.ObservationMismatch)
	RuleObservationTime    Rule = "observation-time"
	RuleVerdict            Rule = "verdict-mismatch"
	RulePolicy             Rule = "policy-mismatch"
	RuleStreak             Rule = "clean-streak"
	RuleClosure            Rule = "closure-mismatch"
	RuleCaseHistory        Rule = "case-history"
	RuleActor              Rule = "actor"
	RuleIntent             Rule = "action-intent"
	RuleOwnership          Rule = "ownership-proof"
	RuleAction             Rule = "action-mismatch"
	RuleObservationReused  Rule = "observation-reused"
	RuleTimeOrder          Rule = "time-order"
	RuleEventContent       Rule = "event-content"
)

// maxDetail is the number of characters of Failure.Detail that Error prints.
const maxDetail = 500

// Failure is the first thing that did not check out.
type Failure struct {
	// Step is the step of the algorithm in section 9 of the specification.
	Step int
	Rule Rule
	// Seq is the ledger entry concerned, or 0.
	Seq uint64
	// Observation is the digest of the observation concerned, or zero.
	Observation evidence.Digest
	Detail      string
}

func (f *Failure) Error() string {
	where := "pack"
	switch {
	case f.Seq != 0 && !f.Observation.IsZero():
		where = fmt.Sprintf("ledger entry %d, observation %s", f.Seq, f.Observation)
	case f.Seq != 0:
		where = fmt.Sprintf("ledger entry %d", f.Seq)
	case !f.Observation.IsZero():
		where = fmt.Sprintf("observation %s", f.Observation)
	}
	// The detail can quote the pack. It must not be able to send control sequences to a terminal.
	detail := strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return unicode.ReplacementChar
	}, f.Detail)
	if cut := []rune(detail); len(cut) > maxDetail {
		detail = string(cut[:maxDetail]) + " [cut]" // a quoted value would bury the reason
	}
	return fmt.Sprintf("%s: %s (step %d): %s", where, f.Rule, f.Step, detail)
}

type entry struct {
	seq       uint64
	envelope  *evidence.Envelope
	predicate evidence.LedgerPredicate
}

type vantageKey struct {
	key      evidence.Key
	enrolled uint64
	revoked  uint64 // 0 while the key is not revoked
}

// activeAt reports whether an entry at seq may refer to observations signed by the key.
func (k *vantageKey) activeAt(seq uint64) bool {
	return k.enrolled < seq && (k.revoked == 0 || seq < k.revoked)
}

// eligibleCount is the number of vantage points with an active key for the entries after seq.
type eligibleCount struct {
	seq   uint64
	count int
}

// observation is an observation in the pack. Any number of entries can refer to it before that is found to be wrong
// (step 8), and its parameters can be large. What the checks need from them is therefore worked out once.
type observation struct {
	*evidence.Observation
	signer    *vantageKey // the vantage key whose signature on it was verified last
	envelope  *evidence.Envelope
	firstRef  uint64
	check     rules.Check
	challenge *challenge // set by challenged
}

// challenge is what an ownership check looked for.
type challenge struct {
	domain   string
	expected evidence.Digest
}

type verification struct {
	opts Options
	step int
	pack *evidence.Pack

	hashes       []evidence.Digest // hashes[i] is the entry hash of seq i+1
	entries      []entry
	disclosed    map[uint64]int // seq to index in entries
	lineage      []LedgerKey
	vantages     map[evidence.ID][]*vantageKey  // the keys of each vantage point in order of enrolment; only the last can be active
	enrolled     []*vantageKey                  // every vantage key in order of enrolment
	eligible     []eligibleCount                // after each enrolment and revocation
	policy       *evidence.Policy               // in force; nil before the first
	quorums      map[evidence.QuorumPolicy]bool // of every policy so far
	observations map[evidence.Digest]*observation
	cases        map[evidence.ID]*caseTrack
	caseOrder    []evidence.ID
	hostnames    map[evidence.ID]string // of each case, as first stated by a case or action event
	actions      map[evidence.ID]*actionTrack
	proofs       map[string]time.Time // when the last challenge or verdict of each domain was recorded
	result       *Result
}

// fail makes a Failure for the current step.
func (v *verification) fail(seq uint64, rule Rule, format string, args ...any) error {
	return &Failure{Step: v.step, Rule: rule, Seq: seq, Detail: fmt.Sprintf(format, args...)}
}

func (v *verification) failObservation(seq uint64, digest evidence.Digest, rule Rule, format string, args ...any) error {
	return &Failure{Step: v.step, Rule: rule, Seq: seq, Observation: digest, Detail: fmt.Sprintf(format, args...)}
}

// broken turns a violation reported by package rules into a Failure.
func (v *verification) broken(seq uint64, err error) error {
	var violation *rules.Violation
	if errors.As(err, &violation) {
		return v.fail(seq, Rule(violation.Code), "%s", violation.Detail)
	}
	return v.fail(seq, RuleEventContent, "%v", err)
}

// Verify checks a pack. The error, if any, is a *Failure that names the first broken rule; there is no
// partial result, because nothing in a pack that fails can be relied on.
func Verify(pack []byte, opts Options) (*Result, error) {
	v := &verification{
		opts:         opts,
		disclosed:    map[uint64]int{},
		vantages:     map[evidence.ID][]*vantageKey{},
		quorums:      map[evidence.QuorumPolicy]bool{},
		observations: map[evidence.Digest]*observation{},
		cases:        map[evidence.ID]*caseTrack{},
		hostnames:    map[evidence.ID]string{},
		actions:      map[evidence.ID]*actionTrack{},
		proofs:       map[string]time.Time{},
	}
	steps := []func() error{
		func() error { return v.parsePack(pack) },
		v.recomputeChain,
		v.checkEntries,
		v.buildKeys,
		v.checkEntrySignatures,
		v.checkCheckpoints,
		v.checkObservations,
		v.checkRules,
	}
	for i, step := range steps {
		v.step = i + 1
		// The conclusions of steps 7 and 8 would mean nothing without a key to attribute them to.
		if v.step == 7 && opts.TrustedKey == nil {
			break
		}
		if err := step(); err != nil {
			return nil, err
		}
	}
	return v.summarise(), nil
}

// Step 1.
func (v *verification) parsePack(data []byte) error {
	pack, err := evidence.ParsePack(data)
	if err != nil {
		return v.fail(0, RulePackFormat, "%v", err)
	}
	v.pack = pack
	return nil
}

// Step 2.
func (v *verification) recomputeChain() error {
	var prev evidence.Digest
	for i, digest := range v.pack.Chain {
		prev = evidence.EntryHash(v.pack.OrgID, uint64(i+1), prev, digest)
		v.hashes = append(v.hashes, prev)
	}
	return nil
}

func (v *verification) prevHash(seq uint64) evidence.Digest {
	if seq == 1 {
		return evidence.Digest{}
	}
	return v.hashes[seq-2]
}

// Step 3. The payload has to be read before its signature can be checked, because the keys are in signed
// entries. Each envelope is decoded once, the signature check of step 5 covers the very bytes read here,
// and nothing read here is reported unless every step succeeds.
func (v *verification) checkEntries() error {
	for _, e := range v.pack.Entries {
		if evidence.DigestOf(e.Envelope) != v.pack.Chain[e.Seq-1] {
			return v.fail(e.Seq, RuleEntryDigest, "the envelope is not the one that the chain commits to")
		}
		env, err := evidence.ParseEnvelope(e.Envelope)
		if err != nil {
			return v.fail(e.Seq, RuleStatement, "%v", err)
		}
		statement, err := env.Statement()
		if err != nil {
			return v.fail(e.Seq, RuleStatement, "%v", err)
		}
		predicate, ok := statement.(evidence.LedgerPredicate)
		if !ok {
			return v.fail(e.Seq, RuleStatement, "a statement of type %s is not a ledger entry", statement.PredicateType())
		}
		switch at := predicate.Header().Ledger; {
		case at.OrgID != v.pack.OrgID:
			return v.fail(e.Seq, RuleChainPosition, "the entry was signed for organisation %s", at.OrgID)
		case at.Seq != e.Seq:
			return v.fail(e.Seq, RuleChainPosition, "the entry was signed for position %d", at.Seq)
		case at.PrevEntryHash != v.prevHash(e.Seq):
			return v.fail(e.Seq, RuleChainPosition, "the signed hash of the previous entry differs from the recomputed one")
		}
		switch predicate.(type) {
		case *evidence.KeyEvent, *evidence.PolicyEvent:
		case *evidence.CaseEvent:
			if e.Seq > v.pack.ToSeq {
				return v.fail(e.Seq, RuleEntryNotAllowed, "a case event after the range of the pack")
			}
		default:
			if e.Seq < v.pack.FromSeq || e.Seq > v.pack.ToSeq {
				return v.fail(e.Seq, RuleEntryNotAllowed, "an entry of this type outside the range of the pack")
			}
		}
		v.disclosed[e.Seq] = len(v.entries)
		v.entries = append(v.entries, entry{e.Seq, env, predicate})
	}
	for seq := v.pack.FromSeq; seq <= v.pack.ToSeq; seq++ {
		if _, ok := v.disclosed[seq]; !ok {
			return v.fail(seq, RuleEntryMissing, "the entry is in the range of the pack but was left out")
		}
	}
	predicates := make([]evidence.Predicate, v.pack.HeadSeq)
	for _, e := range v.entries {
		predicates[e.seq-1] = e.predicate
	}
	allowed := evidence.SelectEntries(predicates, v.pack.FromSeq, v.pack.ToSeq)
	for _, e := range v.entries {
		if !allowed[e.seq-1] {
			return v.fail(e.seq, RuleEntryNotAllowed, "a case event before the range of the pack that nothing in the range needs")
		}
	}
	return nil
}

// Step 4.
func (v *verification) buildKeys() error {
	if _, ok := v.disclosed[1]; !ok {
		return v.fail(1, RuleEntryMissing, "the genesis entry was left out")
	}
	known := map[evidence.Digest]*vantageKey{} // every key so far; nil for ledger keys
	eligible := 0
	for _, e := range v.entries {
		event, ok := e.predicate.(*evidence.KeyEvent)
		if isGenesis := ok && event.Event == evidence.KeyGenesis; isGenesis != (e.seq == 1) {
			return v.fail(e.seq, RuleGenesis, "entry 1, and only entry 1, must be the genesis key event")
		}
		if !ok {
			continue
		}
		fingerprint, public := event.Key.Fingerprint, event.Key.Public()
		vantage, used := known[fingerprint]
		if used && event.Event != evidence.KeyVantageRevoked {
			return v.fail(e.seq, RuleKeyEvent, "key %s was already introduced by an earlier entry", evidence.FormatFingerprint(fingerprint))
		}
		switch event.Event {
		case evidence.KeyGenesis:
			if !e.envelope.SignedBy(public) {
				return v.fail(e.seq, RuleGenesis, "the genesis entry is not signed by the key it names")
			}
			v.lineage = append(v.lineage, LedgerKey{Fingerprint: fingerprint, FromSeq: 1, public: public})
		case evidence.KeyLedgerKeyRotated:
			outgoing := &v.lineage[len(v.lineage)-1]
			if !e.envelope.SignedBy(outgoing.public) {
				return v.fail(e.seq, RuleRotation, "the rotation is not signed by the outgoing key %s", evidence.FormatFingerprint(outgoing.Fingerprint))
			}
			if !e.envelope.SignedBy(public) {
				return v.fail(e.seq, RuleRotation, "the rotation is not signed by the incoming key %s", evidence.FormatFingerprint(fingerprint))
			}
			outgoing.ToSeq = e.seq
			v.lineage = append(v.lineage, LedgerKey{Fingerprint: fingerprint, FromSeq: e.seq + 1, public: public})
		case evidence.KeyVantageEnrolled:
			id := event.Key.VantageID
			// One key at a time, so that an observation has to be checked against one key and not against as many
			// as the holder of the ledger key cares to enrol.
			if keys := v.vantages[id]; len(keys) > 0 && keys[len(keys)-1].revoked == 0 {
				return v.fail(e.seq, RuleKeyEvent, "vantage point %s already has a key that is not revoked, %s",
					id, evidence.FormatFingerprint(keys[len(keys)-1].key.Fingerprint))
			}
			vantage = &vantageKey{key: event.Key, enrolled: e.seq}
			v.vantages[id] = append(v.vantages[id], vantage)
			v.enrolled = append(v.enrolled, vantage)
			eligible++
			v.eligible = append(v.eligible, eligibleCount{e.seq, eligible})
		case evidence.KeyVantageRevoked:
			if vantage == nil || vantage.revoked != 0 || vantage.key.VantageID != event.Key.VantageID {
				return v.fail(e.seq, RuleKeyEvent, "the entry revokes key %s, which is not an enrolled key of vantage point %s",
					evidence.FormatFingerprint(fingerprint), event.Key.VantageID)
			}
			vantage.revoked = e.seq
			eligible--
			v.eligible = append(v.eligible, eligibleCount{e.seq, eligible})
		}
		known[fingerprint] = vantage
	}
	if trusted := v.opts.TrustedKey; trusted != nil && !v.isLedgerKey(*trusted) {
		return v.fail(0, RuleTrustedKey, "the ledger was not signed by the trusted key %s or a key it leads to or from",
			evidence.FormatFingerprint(*trusted))
	}
	return nil
}

func (v *verification) isLedgerKey(fingerprint evidence.Digest) bool {
	return slices.ContainsFunc(v.lineage, func(k LedgerKey) bool { return k.Fingerprint == fingerprint })
}

// ledgerKeyAt returns the ledger key active at seq.
func (v *verification) ledgerKeyAt(seq uint64) LedgerKey {
	later := sort.Search(len(v.lineage), func(i int) bool { return v.lineage[i].FromSeq > seq })
	return v.lineage[later-1]
}

// maxExplained is how many keys of a kind before the one that should have signed, and how many from it on, are tried
// to find out who did sign. The search only makes a failure clearer. A pack can have any number of keys, and trying
// each of them on the 16 signatures of a large envelope would keep the verifier busy for as long as its maker likes.
const maxExplained = 32

// near returns the elements of keys that are at most maxExplained places from place i.
func near[K any](keys []K, i int) []K {
	return keys[max(0, i-maxExplained):min(len(keys), i+maxExplained)]
}

// checkLedgerSignature requires the ledger key active at seq. When the signature is by another known key
// near it, the failure says so.
func (v *verification) checkLedgerSignature(env *evidence.Envelope, seq uint64) (Rule, string) {
	active := v.ledgerKeyAt(seq)
	if env.SignedBy(active.public) {
		return "", ""
	}
	for _, k := range v.lineageNear(seq) {
		if env.SignedBy(k.public) {
			return RuleKeyNotActive, fmt.Sprintf("signed by ledger key %s, but the key for entry %d is %s",
				evidence.FormatFingerprint(k.Fingerprint), seq, evidence.FormatFingerprint(active.Fingerprint))
		}
	}
	enrolled := sort.Search(len(v.enrolled), func(i int) bool { return v.enrolled[i].enrolled >= seq })
	if k := signerAmong(near(v.enrolled, enrolled), env); k != nil {
		return RuleKeyRole, fmt.Sprintf("signed by the key of vantage point %s, which must not sign for the ledger", k.key.VantageID)
	}
	return RuleSignature, fmt.Sprintf("no valid signature by ledger key %s", evidence.FormatFingerprint(active.Fingerprint))
}

// lineageNear returns the ledger keys around the one active at seq.
func (v *verification) lineageNear(seq uint64) []LedgerKey {
	return near(v.lineage, sort.Search(len(v.lineage), func(i int) bool { return v.lineage[i].FromSeq > seq }))
}

// signerAmong returns the first of keys that signed the envelope, or nil. It is only for explaining a failure,
// which ends the verification.
func signerAmong(keys []*vantageKey, env *evidence.Envelope) *vantageKey {
	for _, k := range keys {
		if env.SignedBy(k.key.Public()) {
			return k
		}
	}
	return nil
}

// Step 5.
func (v *verification) checkEntrySignatures() error {
	for _, e := range v.entries {
		if rule, detail := v.checkLedgerSignature(e.envelope, e.seq); rule != "" {
			return v.fail(e.seq, rule, "%s", detail)
		}
	}
	return nil
}

// Step 6.
func (v *verification) checkCheckpoints() error {
	embedded, err := v.checkCheckpoint(v.pack.Checkpoint, RuleCheckpoint, "the checkpoint in the pack")
	if err != nil {
		return err
	}
	if embedded.Seq != v.pack.HeadSeq {
		return v.fail(0, RuleCheckpoint, "the checkpoint in the pack is for entry %d, but the head is entry %d", embedded.Seq, v.pack.HeadSeq)
	}
	v.result = &Result{Checkpoint: *embedded}
	if v.opts.EarlierCheckpoint != nil {
		if v.result.EarlierCheckpoint, err = v.checkCheckpoint(v.opts.EarlierCheckpoint, RuleEarlierCheckpoint, "the earlier checkpoint"); err != nil {
			return err
		}
	}
	return nil
}

func (v *verification) checkCheckpoint(raw []byte, rule Rule, name string) (*CheckpointInfo, error) {
	env, err := evidence.ParseEnvelope(raw)
	if err != nil {
		return nil, v.fail(0, rule, "%s: %v", name, err)
	}
	statement, err := env.Statement()
	if err != nil {
		return nil, v.fail(0, rule, "%s: %v", name, err)
	}
	cp, ok := statement.(*evidence.Checkpoint)
	switch {
	case !ok:
		return nil, v.fail(0, rule, "%s is a statement of type %s", name, statement.PredicateType())
	case cp.OrgID != v.pack.OrgID:
		return nil, v.fail(0, rule, "%s is for organisation %s", name, cp.OrgID)
	case cp.Seq > v.pack.HeadSeq:
		return nil, v.fail(0, rule, "%s is for entry %d, but the ledger in the pack ends at entry %d", name, cp.Seq, v.pack.HeadSeq)
	}
	// The key that signs the next entry signs the checkpoint. After a rotation that is the incoming key, so
	// nobody needs the retired one again.
	if signatureRule, detail := v.checkLedgerSignature(env, cp.Seq+1); signatureRule != "" {
		return nil, v.fail(0, rule, "%s: %s", name, detail)
	}
	if cp.HeadHash != v.hashes[cp.Seq-1] {
		return nil, v.fail(0, rule, "%s commits to another entry %d than the ledger in the pack", name, cp.Seq)
	}
	return &CheckpointInfo{Seq: cp.Seq, IssuedAt: cp.IssuedAt.Time()}, nil
}

// enrolledAt counts the vantage points that have an enrolled key, not revoked, for an entry at seq.
func (v *verification) enrolledAt(seq uint64) int {
	later := sort.Search(len(v.eligible), func(i int) bool { return v.eligible[i].seq >= seq })
	if later == 0 {
		return 0
	}
	return v.eligible[later-1].count
}

// vantageKeyAt returns the key of a vantage point that is active for an entry at seq, or nil.
func (v *verification) vantageKeyAt(id evidence.ID, seq uint64) *vantageKey {
	keys := v.vantages[id]
	later := sort.Search(len(keys), func(i int) bool { return keys[i].enrolled >= seq })
	if later == 0 || !keys[later-1].activeAt(seq) {
		return nil
	}
	return keys[later-1]
}

// Step 7.
func (v *verification) checkObservations() error {
	for _, raw := range v.pack.Observations {
		digest := evidence.DigestOf(raw)
		if _, ok := v.observations[digest]; ok {
			return v.failObservation(0, digest, RulePackFormat, "the observation is in the pack twice")
		}
		env, err := evidence.ParseEnvelope(raw)
		if err != nil {
			return v.failObservation(0, digest, RuleStatement, "%v", err)
		}
		statement, err := env.Statement()
		if err != nil {
			return v.failObservation(0, digest, RuleStatement, "%v", err)
		}
		o, ok := statement.(*evidence.Observation)
		if !ok {
			return v.failObservation(0, digest, RuleStatement, "a statement of type %s is not an observation", statement.PredicateType())
		}
		check := rules.Check{Recipe: o.Recipe, Params: o.Params, Target: o.Target}.Prepared()
		v.observations[digest] = &observation{Observation: o, envelope: env, check: check}
	}
	for _, e := range v.entries {
		verdict := evidence.VerdictOf(e.predicate)
		if verdict == nil {
			continue
		}
		for _, ref := range verdict.Observations {
			o, ok := v.observations[ref.EnvelopeDigest]
			if !ok {
				return v.failObservation(e.seq, ref.EnvelopeDigest, RuleObservationMissing,
					"the entry rests on an observation that is not in the pack")
			}
			if err := v.checkObservationSignature(e.seq, ref, o); err != nil {
				return err
			}
			if o.firstRef == 0 {
				o.firstRef = e.seq
			}
		}
	}
	for _, raw := range v.pack.Observations {
		if digest := evidence.DigestOf(raw); v.observations[digest].firstRef == 0 {
			return v.failObservation(0, digest, RuleObservationUnused, "no entry in the pack refers to the observation")
		}
	}
	return nil
}

func (v *verification) checkObservationSignature(seq uint64, ref evidence.ObservationRef, o *observation) error {
	fail := func(rule Rule, format string, args ...any) error {
		return v.failObservation(seq, ref.EnvelopeDigest, rule, format, args...)
	}
	signer := v.vantageKeyAt(o.VantageID, seq)
	active := signer != nil && (signer == o.signer || o.envelope.SignedBy(signer.key.Public()))
	if !active {
		keys := v.vantages[o.VantageID]
		signer = signerAmong(near(keys, sort.Search(len(keys), func(i int) bool { return keys[i].enrolled >= seq })), o.envelope)
	}
	if signer == nil {
		for _, k := range v.lineageNear(seq) {
			if o.envelope.SignedBy(k.public) {
				return fail(RuleKeyRole, "signed by a ledger key, which must not sign observations")
			}
		}
		return fail(RuleSignature, "no valid signature by a key of vantage point %s", o.VantageID)
	}
	switch {
	case ref.VantageID != o.VantageID:
		return fail(RuleObservationContent, "made by vantage point %s, but the entry attributes it to %s", o.VantageID, ref.VantageID)
	case !active && seq < signer.enrolled:
		return fail(RuleKeyNotActive, "the key of vantage point %s was enrolled later, by entry %d", o.VantageID, signer.enrolled)
	case !active:
		return fail(RuleKeyNotActive, "the key of vantage point %s was revoked by entry %d", o.VantageID, signer.revoked)
	case signer.key.OperatorClass != ref.OperatorClass:
		return fail(RuleObservationContent, "vantage point %s was enrolled with operator class %s, not %s",
			o.VantageID, signer.key.OperatorClass, ref.OperatorClass)
	}
	o.signer = signer
	return nil
}
