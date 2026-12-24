// Package evidencetest builds ledgers and evidence packs in memory for tests. Keys, identifiers and times
// are derived from names, so the same calls always give the same bytes. Only tests may import it.
//
// The builder writes what an honest server would write. To produce evidence that breaks a rule, set the
// hooks: they change a statement just before it is signed, so that everything after it is built on the
// change and only the intended rule is broken.
package evidencetest

import (
	"crypto/ed25519"
	"encoding/json/jsontext"
	"fmt"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

// Key derives a signing key from a name.
func Key(name string) ed25519.PrivateKey {
	seed := evidence.DigestOf([]byte("evidencetest key " + name))
	return ed25519.NewKeyFromSeed(seed[:])
}

// Public returns the public half of a signing key.
func Public(key ed25519.PrivateKey) ed25519.PublicKey { return key.Public().(ed25519.PublicKey) }

// ID derives an identifier from a name.
func ID(name string) evidence.ID {
	d := evidence.DigestOf([]byte("evidencetest id " + name))
	id := evidence.ID(d[:16])
	id[6] = id[6]&0x0f | 0x80 // UUID version 8: content chosen by the application
	id[8] = id[8]&0x3f | 0x80
	return id
}

// DefaultPolicy asks for two of three vantage points and three clean runs spanning an hour.
func DefaultPolicy() evidence.Policy {
	return evidence.Policy{
		QuorumM: 2, QuorumN: 3, ClosureK: 3, ClosureMinIntervalSeconds: 3600,
		VerificationWindowSeconds: 7 * 24 * 3600, RecheckIntervalSeconds: 24 * 3600,
		ProofValiditySeconds: evidence.MaxProofValiditySeconds, FourEyes: true,
		SLADays: evidence.SLADays{Critical: 7, High: 14, Medium: 30, Low: 90},
	}
}

// Vantage is an enrolled vantage point.
type Vantage struct {
	ID    evidence.ID
	Class evidence.OperatorClass
	Key   ed25519.PrivateKey
}

// Ledger is a ledger under construction.
type Ledger struct {
	TB    testing.TB
	Name  string
	OrgID evidence.ID
	// Now is the time of the next statement. Every statement advances it by a minute.
	Now      time.Time
	Key      ed25519.PrivateKey
	Policy   evidence.Policy
	Vantages []*Vantage
	Entries  []*evidence.Envelope
	// Observations holds envelope bytes by digest.
	Observations map[evidence.Digest][]byte

	// OnEntry, when set, may change an entry before it is signed. It returns the keys to sign with.
	OnEntry func(p evidence.LedgerPredicate, keys []ed25519.PrivateKey) []ed25519.PrivateKey
	// OnObservation, when set, may change an observation before it is signed. It returns the key to sign with.
	OnObservation func(o *evidence.Observation, key ed25519.PrivateKey) ed25519.PrivateKey

	head  evidence.Digest
	names int
}

// New returns an empty ledger.
func New(tb testing.TB, name string) *Ledger {
	return &Ledger{
		TB: tb, Name: name, OrgID: ID(name),
		Now:          time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC),
		Key:          Key(name + " ledger 1"),
		Observations: map[evidence.Digest][]byte{},
	}
}

// NewReady returns a ledger with a genesis entry, the default policy and three enrolled vantage points.
// It has five entries.
func NewReady(tb testing.TB, name string) *Ledger {
	l := New(tb, name)
	l.Genesis()
	l.SetPolicy(DefaultPolicy())
	l.Enrol("a", evidence.BuiltIn)
	l.Enrol("b", evidence.Operator)
	l.Enrol("c", evidence.Operator)
	return l
}

func (l *Ledger) nextName(kind string) evidence.ID {
	l.names++
	return ID(fmt.Sprintf("%s %s %d", l.Name, kind, l.names))
}

// Head returns the seq and hash of the last entry.
func (l *Ledger) Head() (uint64, evidence.Digest) { return uint64(len(l.Entries)), l.head }

// Append signs p as the next entry with the current ledger key, or with keys when given, and returns its
// seq. It fills in the chain position, the time and, when it is not set, the system as the actor.
func (l *Ledger) Append(p evidence.LedgerPredicate, keys ...ed25519.PrivateKey) uint64 {
	l.TB.Helper()
	if len(keys) == 0 {
		keys = []ed25519.PrivateKey{l.Key}
	}
	seq := uint64(len(l.Entries) + 1)
	h := p.Header()
	h.Ledger = evidence.Position{OrgID: l.OrgID, Seq: seq, PrevEntryHash: l.head}
	h.RecordedAt = evidence.At(l.Now)
	if h.Actor == (evidence.Actor{}) {
		h.Actor = evidence.SystemActor()
	}
	if l.OnEntry != nil {
		keys = l.OnEntry(p, keys)
	}
	env, err := evidence.Sign(p, keys...)
	if err != nil {
		l.TB.Fatalf("entry %d: %v", seq, err)
	}
	l.AppendEnvelope(env)
	return seq
}

// AppendEnvelope adds an envelope as it is.
func (l *Ledger) AppendEnvelope(env *evidence.Envelope) {
	l.Entries = append(l.Entries, env)
	l.head = evidence.EntryHash(l.OrgID, uint64(len(l.Entries)), l.head, env.Digest())
	l.Now = l.Now.Add(time.Minute)
}

// Genesis appends entry 1.
func (l *Ledger) Genesis() uint64 {
	l.TB.Helper()
	return l.Append(&evidence.KeyEvent{Event: evidence.KeyGenesis, Key: evidence.LedgerKey(Public(l.Key))})
}

// Rotate replaces the ledger key.
func (l *Ledger) Rotate() uint64 {
	l.TB.Helper()
	l.names++
	incoming := Key(fmt.Sprintf("%s ledger after rotation %d", l.Name, l.names))
	seq := l.Append(&evidence.KeyEvent{Event: evidence.KeyLedgerKeyRotated, Key: evidence.LedgerKey(Public(incoming))}, l.Key, incoming)
	l.Key = incoming
	return seq
}

// SetPolicy puts a policy in force.
func (l *Ledger) SetPolicy(p evidence.Policy) uint64 {
	l.TB.Helper()
	l.Policy = p
	return l.Append(&evidence.PolicyEvent{Event: evidence.PolicySet, Policy: p})
}

// NewVantage returns a vantage point that is not enrolled.
func (l *Ledger) NewVantage(name string, class evidence.OperatorClass) *Vantage {
	return &Vantage{ID: ID(l.Name + " vantage " + name), Class: class, Key: Key(l.Name + " vantage " + name)}
}

// Enrol adds a vantage point that takes part in every later run.
func (l *Ledger) Enrol(name string, class evidence.OperatorClass) *Vantage {
	l.TB.Helper()
	v := l.NewVantage(name, class)
	l.Append(&evidence.KeyEvent{Event: evidence.KeyVantageEnrolled, Key: evidence.VantageKey(Public(v.Key), v.ID, v.Class)})
	l.Vantages = append(l.Vantages, v)
	return v
}

// Revoke revokes the key of a vantage point. The vantage point stays in Vantages.
func (l *Ledger) Revoke(v *Vantage) uint64 {
	l.TB.Helper()
	return l.Append(&evidence.KeyEvent{Event: evidence.KeyVantageRevoked, Key: evidence.VantageKey(Public(v.Key), v.ID, v.Class)})
}

// Run makes one observation per outcome, by the first vantage points, and concludes a verdict from them.
func (l *Ledger) Run(purpose evidence.Purpose, check rules.Check, outcomes ...evidence.Outcome) (*evidence.Verdict, rules.Run) {
	l.TB.Helper()
	verdict := &evidence.Verdict{
		RunID: l.nextName("run"), Purpose: purpose, Policy: l.Policy.Quorum(), EligibleVantages: len(l.Vantages),
		Observations: []evidence.ObservationRef{},
	}
	run := rules.Run{ID: verdict.RunID}
	var votes []rules.Vote
	for i, outcome := range outcomes {
		v := l.Vantages[i]
		o := &evidence.Observation{
			OrgID: l.OrgID, RunID: verdict.RunID, JobID: l.nextName("job"), VantageID: v.ID,
			Recipe: check.Recipe, Params: check.Params, Target: check.Target,
			StartedAt: evidence.At(l.Now), FinishedAt: evidence.At(l.Now.Add(2 * time.Second)),
			Outcome: outcome, OutcomeReason: outcomeReasons[outcome],
			Control:  evidence.Control{Resolver: "192.0.2.53:53", Resolved: true},
			Facts:    jsontext.Value(`{"addresses":["198.51.100.7"]}`),
			Netguard: evidence.NetguardEnforced, AgentVersion: "test",
		}
		key := v.Key
		if l.OnObservation != nil {
			key = l.OnObservation(o, key)
		}
		env, err := evidence.Sign(o, key)
		if err != nil {
			l.TB.Fatalf("observation: %v", err)
		}
		l.Observations[env.Digest()] = env.Bytes()
		verdict.Observations = append(verdict.Observations, evidence.ObservationRef{
			EnvelopeDigest: env.Digest(), VantageID: o.VantageID, OperatorClass: v.Class, Outcome: o.Outcome,
		})
		votes = append(votes, rules.Vote{Vantage: o.VantageID, Outcome: o.Outcome})
		run.Observations = append(run.Observations, rules.Observation{
			Digest: env.Digest(), JobID: o.JobID, Outcome: o.Outcome,
			StartedAt: o.StartedAt.Time(), FinishedAt: o.FinishedAt.Time(),
			Check: rules.Check{Recipe: o.Recipe, Params: o.Params, Target: o.Target},
		})
	}
	l.Now = l.Now.Add(5 * time.Second)
	var err error
	verdict.Verdict, verdict.Reason, err = rules.Quorum(verdict.Policy, verdict.EligibleVantages, votes)
	if err != nil && l.OnObservation == nil {
		l.TB.Fatalf("verdict: %v", err)
	} else if err != nil {
		// A hook made an impossible run. Claim what a dishonest server would.
		verdict.Verdict, verdict.Reason = outcomes[0], evidence.ReasonQuorum
	}
	run.Verdict = verdict.Verdict
	return verdict, run
}

var outcomeReasons = map[evidence.Outcome]string{
	evidence.Exposed: "connection_accepted", evidence.NotExposed: "connection_refused", evidence.Inconclusive: "host_unreachable",
}

// Checkpoint signs a checkpoint for the head with the ledger key that would sign the next entry.
func (l *Ledger) Checkpoint() *evidence.Envelope {
	l.TB.Helper()
	seq, head := l.Head()
	env, err := evidence.Sign(&evidence.Checkpoint{HeadHash: head, OrgID: l.OrgID, Seq: seq, IssuedAt: evidence.At(l.Now)}, l.Key)
	if err != nil {
		l.TB.Fatalf("checkpoint: %v", err)
	}
	return env
}

// Pack builds the pack for a range; to = 0 means the head.
func (l *Ledger) Pack(from, to uint64) *evidence.Pack {
	l.TB.Helper()
	if to == 0 {
		to = uint64(len(l.Entries))
	}
	pack, err := evidence.BuildPack(evidence.PackSource{
		OrgID: l.OrgID, Ledger: l.Entries, FromSeq: from, ToSeq: to, Checkpoint: l.Checkpoint(),
		Observation: func(d evidence.Digest) ([]byte, error) {
			if raw, ok := l.Observations[d]; ok {
				return raw, nil
			}
			return nil, fmt.Errorf("unknown observation")
		},
		Info: evidence.PackInfo{GeneratedAt: evidence.At(l.Now).String(), Generator: "evidencetest"},
	})
	if err != nil {
		l.TB.Fatalf("build pack: %v", err)
	}
	return pack
}

// Fingerprint returns the fingerprint of the current ledger key.
func (l *Ledger) Fingerprint() evidence.Digest { return evidence.Fingerprint(Public(l.Key)) }
