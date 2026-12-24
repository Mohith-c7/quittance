package verifier_test

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

type keyT = ed25519.PrivateKey

// failure verifies a pack that must fail and returns the failure.
func failure(t *testing.T, p *evidence.Pack, opts verifier.Options) *verifier.Failure {
	t.Helper()
	r, err := verifier.Verify(marshal(t, p), opts)
	var f *verifier.Failure
	if !errors.As(err, &f) {
		t.Fatalf("result = %+v, error = %v, want a failure", r, err)
	}
	if r != nil {
		t.Errorf("a failed verification returned a result")
	}
	return f
}

func wantFailure(t *testing.T, p *evidence.Pack, opts verifier.Options, rule verifier.Rule, seq uint64) {
	t.Helper()
	if f := failure(t, p, opts); f.Rule != rule || f.Seq != seq {
		t.Errorf("failure = %v\nwant rule %s at entry %d", f, rule, seq)
	}
}

// parts gives access to the decoded payload and signature of an envelope.
type parts struct {
	PayloadType string `json:"payloadType"`
	Payload     []byte `json:"payload"`
	Signatures  []struct {
		KeyID string `json:"keyid"`
		Sig   []byte `json:"sig"`
	} `json:"signatures"`
}

func open(t *testing.T, raw []byte) parts {
	t.Helper()
	var p parts
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p parts) bytes(t *testing.T) []byte {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// flips returns copies of an envelope in which one byte of the payload or of a signature is changed.
func flips(t *testing.T, raw []byte, step int) [][]byte {
	t.Helper()
	var out [][]byte
	for i := 0; i < len(open(t, raw).Payload); i += step {
		p := open(t, raw)
		p.Payload[i] ^= 0x01
		out = append(out, p.bytes(t))
	}
	for s := range open(t, raw).Signatures {
		for i := 0; i < ed25519.SignatureSize; i += step {
			p := open(t, raw)
			p.Signatures[s].Sig[i] ^= 0x01
			out = append(out, p.bytes(t))
		}
	}
	return out
}

func TestFlippedBytesInEveryEnvelope(t *testing.T) {
	t.Parallel()
	l, _ := evidencetest.FullScenario(t)
	opts := trust(l)
	const step = 211 // a few bytes of the payload and one of the signature of every envelope
	pack := l.Pack(1, 0)
	inParallel(t, "entry", len(l.Entries), func(t *testing.T, i int) {
		for _, changed := range flips(t, l.Entries[i].Bytes(), step) {
			p := clone(pack)
			p.Entries[i].Envelope = changed
			wantFailure(t, p, opts, verifier.RuleEntryDigest, uint64(i+1))

			// The same with the unsigned chain list made to agree. The next entry gives it away; for the
			// last entry it is the entry itself.
			p.Chain[i] = evidence.DigestOf(changed)
			if f := failure(t, p, opts); f.Step != 3 && f.Step != 5 || f.Seq != uint64(i+1) && f.Seq != uint64(i+2) {
				t.Errorf("entry %d with the chain recomputed: %v", i+1, f)
			}
		}
	})
	inParallel(t, "observation", len(pack.Observations), func(t *testing.T, i int) {
		for _, changed := range flips(t, pack.Observations[i], step) {
			p := clone(pack)
			p.Observations[i] = changed
			f := failure(t, p, opts)
			if f.Rule != verifier.RuleObservationMissing && f.Rule != verifier.RuleStatement || f.Step != 7 {
				t.Errorf("observation %d: %v", i, f)
			}
		}
	})
}

// Every single byte, in the places where nothing after the envelope could reveal the change.
func TestEveryFlippedByteOfTheLastEntryAndTheCheckpoint(t *testing.T) {
	t.Parallel()
	l := evidencetest.NewReady(t, "flip")
	opts := trust(l)
	last := len(l.Entries) - 1
	pack := l.Pack(1, 0)
	entries := flips(t, l.Entries[last].Bytes(), 1)
	inParallel(t, "last entry", len(entries), func(t *testing.T, n int) {
		p := clone(pack)
		p.Entries[last].Envelope, p.Chain[last] = entries[n], evidence.DigestOf(entries[n])
		if f := failure(t, p, opts); f.Seq != uint64(last+1) || f.Step > 5 {
			t.Errorf("change %d of the last entry: %v", n, f)
		}
	})
	checkpoints := flips(t, l.Checkpoint().Bytes(), 1)
	inParallel(t, "checkpoint", len(checkpoints), func(t *testing.T, n int) {
		p := clone(pack)
		p.Checkpoint = checkpoints[n]
		if f := failure(t, p, opts); f.Rule != verifier.RuleCheckpoint {
			t.Errorf("change %d of the checkpoint: %v", n, f)
		}
	})
	early := flips(t, l.Checkpoint().Bytes(), 7)
	l.SetPolicy(evidencetest.DefaultPolicy())
	pack = l.Pack(1, 0)
	inParallel(t, "earlier checkpoint", len(early), func(t *testing.T, n int) {
		opts := opts
		opts.EarlierCheckpoint = early[n]
		if f := failure(t, pack, opts); f.Rule != verifier.RuleEarlierCheckpoint {
			t.Errorf("change %d of the earlier checkpoint: %v", n, f)
		}
	})
}

func TestStructuralMutations(t *testing.T) {
	t.Parallel()
	l, m := evidencetest.FullScenario(t)
	genesis := evidence.Fingerprint(evidencetest.Public(evidencetest.Key("acme ledger 1")))
	opts := verifier.Options{TrustedKey: &genesis} // known also when the rotation is cut off
	head, _ := l.Head()
	at := m.FixClaimed // an entry in the middle
	i := int(at - 1)
	foreign := evidencetest.Key("attacker")

	// remove deletes entry i as an attacker without keys would: the list of digests and the numbers follow.
	remove := func(p *evidence.Pack, i int) {
		p.Chain = slices.Delete(p.Chain, i, i+1)
		p.Entries = slices.Delete(p.Entries, i, i+1)
		for j := i; j < len(p.Entries); j++ {
			p.Entries[j].Seq--
		}
		p.HeadSeq--
		p.ToSeq--
	}
	// forge signs a policy entry with a key of the attacker for the position after the first i entries.
	forge := func(p *evidence.Pack, i int) []byte {
		var prev evidence.Digest
		for j := range i {
			prev = evidence.EntryHash(p.OrgID, uint64(j+1), prev, p.Chain[j])
		}
		env, err := evidence.Sign(&evidence.PolicyEvent{
			EntryHeader: evidence.EntryHeader{
				Ledger:     evidence.Position{OrgID: p.OrgID, Seq: uint64(i + 1), PrevEntryHash: prev},
				RecordedAt: evidence.At(l.Now), Actor: evidence.SystemActor(),
			},
			Event: evidence.PolicySet, Policy: evidencetest.DefaultPolicy(),
		}, foreign)
		if err != nil {
			t.Fatal(err)
		}
		return env.Bytes()
	}
	truncate := func(p *evidence.Pack, n uint64) {
		p.Chain, p.Entries, p.HeadSeq, p.ToSeq = p.Chain[:n], p.Entries[:n], n, n
		used := map[evidence.Digest]bool{}
		for _, e := range l.Entries[:n] {
			s, err := e.Statement()
			if err != nil {
				t.Fatal(err)
			}
			if v := evidence.VerdictOf(s); v != nil {
				for _, ref := range v.Observations {
					used[ref.EnvelopeDigest] = true
				}
			}
		}
		p.Observations = slices.DeleteFunc(p.Observations, func(raw []byte) bool { return !used[evidence.DigestOf(raw)] })
	}
	checkpointAt := func(n uint64, key keyT) []byte {
		var hash evidence.Digest
		for j := range n {
			hash = evidence.EntryHash(l.OrgID, j+1, hash, l.Entries[j].Digest())
		}
		env, err := evidence.Sign(&evidence.Checkpoint{HeadHash: hash, OrgID: l.OrgID, Seq: n, IssuedAt: evidence.At(l.Now)}, key)
		if err != nil {
			t.Fatal(err)
		}
		return env.Bytes()
	}

	tests := []struct {
		name   string
		change func(p *evidence.Pack)
		rule   verifier.Rule
		seq    uint64
	}{
		{"entry dropped", func(p *evidence.Pack) { p.Entries = slices.Delete(p.Entries, i, i+1) }, verifier.RuleEntryMissing, at},
		{"entry dropped and everything unsigned recomputed", func(p *evidence.Pack) { remove(p, i) }, verifier.RuleChainPosition, at},
		{"genesis left out", func(p *evidence.Pack) { p.Entries, p.FromSeq = p.Entries[1:], 2 }, verifier.RuleEntryMissing, 1},
		{"entries listed in another order", func(p *evidence.Pack) { p.Entries[i], p.Entries[i+1] = p.Entries[i+1], p.Entries[i] }, verifier.RulePackFormat, 0},
		{"entries swapped", func(p *evidence.Pack) {
			p.Entries[i].Envelope, p.Entries[i+1].Envelope = p.Entries[i+1].Envelope, p.Entries[i].Envelope
		}, verifier.RuleEntryDigest, at},
		{"entries swapped and the chain recomputed", func(p *evidence.Pack) {
			p.Entries[i].Envelope, p.Entries[i+1].Envelope = p.Entries[i+1].Envelope, p.Entries[i].Envelope
			p.Chain[i], p.Chain[i+1] = p.Chain[i+1], p.Chain[i]
		}, verifier.RuleChainPosition, at},
		{"entry replaced and the chain recomputed", func(p *evidence.Pack) {
			forged := forge(p, i)
			p.Entries[i].Envelope, p.Chain[i] = forged, evidence.DigestOf(forged)
		}, verifier.RuleChainPosition, at + 1},
		{"entry inserted and everything unsigned recomputed", func(p *evidence.Pack) {
			forged := forge(p, i)
			p.Chain = slices.Insert(p.Chain, i, evidence.DigestOf(forged))
			for j := i; j < len(p.Entries); j++ {
				p.Entries[j].Seq++
			}
			p.Entries = slices.Insert(p.Entries, i, evidence.PackEntry{Seq: at, Envelope: forged})
			p.HeadSeq++
			p.ToSeq++
		}, verifier.RuleChainPosition, at + 1},
		{"entry appended", func(p *evidence.Pack) {
			forged := forge(p, int(head))
			p.Chain = append(p.Chain, evidence.DigestOf(forged))
			p.Entries = append(p.Entries, evidence.PackEntry{Seq: head + 1, Envelope: forged})
			p.HeadSeq++
			p.ToSeq++
		}, verifier.RuleSignature, head + 1},
		{"digest changed outside what is disclosed", func(p *evidence.Pack) {
			*p = *l.Pack(1, at)
			p.Chain[head-1][0] ^= 1
		}, verifier.RuleCheckpoint, 0},
		{"other organisation", func(p *evidence.Pack) { p.OrgID = evidencetest.ID("other") }, verifier.RuleChainPosition, 1},

		{"tail cut, checkpoint kept", func(p *evidence.Pack) { truncate(p, m.FirstClosure) }, verifier.RuleCheckpoint, 0},
		{"tail cut, checkpoint edited", func(p *evidence.Pack) {
			truncate(p, m.FirstClosure)
			genuine := open(t, checkpointAt(m.FirstClosure, foreign))
			genuine.Signatures = open(t, p.Checkpoint).Signatures
			p.Checkpoint = genuine.bytes(t)
		}, verifier.RuleCheckpoint, 0},
		{"tail cut, checkpoint signed by a foreign key", func(p *evidence.Pack) {
			truncate(p, m.FirstClosure)
			p.Checkpoint = checkpointAt(m.FirstClosure, foreign)
		}, verifier.RuleCheckpoint, 0},
		{"checkpoint signed by a vantage point", func(p *evidence.Pack) { p.Checkpoint = checkpointAt(head, l.Vantages[0].Key) }, verifier.RuleCheckpoint, 0},
		{"checkpoint signed by a retired ledger key", func(p *evidence.Pack) { p.Checkpoint = checkpointAt(head, evidencetest.Key("acme ledger 1")) }, verifier.RuleCheckpoint, 0},
		{"checkpoint for an earlier entry", func(p *evidence.Pack) { p.Checkpoint = checkpointAt(5, evidencetest.Key("acme ledger 1")) }, verifier.RuleCheckpoint, 0},
		{"checkpoint replaced by a ledger entry", func(p *evidence.Pack) { p.Checkpoint = p.Entries[head-1].Envelope }, verifier.RuleCheckpoint, 0},
		{"checkpoint appended as an entry", func(p *evidence.Pack) {
			p.Entries[head-1].Envelope, p.Chain[head-1] = p.Checkpoint, evidence.DigestOf(p.Checkpoint)
		}, verifier.RuleStatement, head},

		{"observation missing", func(p *evidence.Pack) { p.Observations = p.Observations[:len(p.Observations)-1] }, verifier.RuleObservationMissing, m.SecondClosure - 1},
		{"observation listed twice", func(p *evidence.Pack) { p.Observations = append(p.Observations, p.Observations[0]) }, verifier.RulePackFormat, 0},
		{"observation replaced by a ledger entry", func(p *evidence.Pack) { p.Observations = append(p.Observations, p.Entries[0].Envelope) }, verifier.RuleStatement, 0},
		{"case history withheld", func(p *evidence.Pack) {
			*p = *l.Pack(m.FirstClosure, m.FirstClosure)
			p.Entries = slices.DeleteFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq == m.FixClaimed })
		}, verifier.RuleEntryMissing, m.FixClaimed + 1},
	}
	pack := l.Pack(1, 0)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := clone(pack)
			tt.change(p)
			wantFailure(t, p, opts, tt.rule, tt.seq)
		})
	}

	// The holder of the ledger key can cut the tail and sign a new checkpoint. Only a checkpoint handed out
	// before reveals it, which is why the option exists.
	t.Run("tail cut by the key holder", func(t *testing.T) {
		p := l.Pack(1, 0)
		truncate(p, m.FirstClosure)
		first := evidencetest.Key("acme ledger 1")
		p.Checkpoint = checkpointAt(m.FirstClosure, first)
		fingerprint := evidence.Fingerprint(evidencetest.Public(first))
		opts := verifier.Options{TrustedKey: &fingerprint}
		if _, err := verifier.Verify(marshal(t, p), opts); err != nil {
			t.Fatalf("control case: %v", err)
		}
		opts.EarlierCheckpoint = l.Checkpoint().Bytes()
		wantFailure(t, p, opts, verifier.RuleEarlierCheckpoint, 0)
	})
	t.Run("history rewritten by the key holder", func(t *testing.T) {
		honest, rewritten := evidencetest.NewReady(t, "rewrite"), evidencetest.NewReady(t, "rewrite")
		honest.ProveDomain("example.com")
		rewritten.ProveDomain("example.org")
		opts := trust(rewritten)
		if _, err := verifier.Verify(marshal(t, rewritten.Pack(1, 0)), opts); err != nil {
			t.Fatalf("control case: %v", err)
		}
		opts.EarlierCheckpoint = honest.Checkpoint().Bytes()
		wantFailure(t, rewritten.Pack(1, 0), opts, verifier.RuleEarlierCheckpoint, 0)
	})
	t.Run("checkpoint of another organisation", func(t *testing.T) {
		opts := opts
		opts.EarlierCheckpoint = evidencetest.NewReady(t, "someone else").Checkpoint().Bytes()
		wantFailure(t, l.Pack(1, 0), opts, verifier.RuleEarlierCheckpoint, 0)
	})
}

// A pack that somebody else made, with every signature valid under their own keys.
func TestForeignKey(t *testing.T) {
	genuine, _ := evidencetest.FullScenario(t)
	l := evidencetest.New(t, "acme")
	l.Key = evidencetest.Key("attacker")
	l.Genesis()
	l.SetPolicy(evidencetest.DefaultPolicy())
	if l.OrgID != genuine.OrgID {
		t.Fatal("the forgery is for another organisation")
	}
	if _, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l)); err != nil {
		t.Fatalf("control case: %v", err)
	}
	wantFailure(t, l.Pack(1, 0), trust(genuine), verifier.RuleTrustedKey, 0)

	// The attacker cannot adopt the genuine key as a successor either: it did not sign the rotation.
	l.Append(&evidence.KeyEvent{Event: evidence.KeyLedgerKeyRotated, Key: evidence.LedgerKey(evidencetest.Public(genuine.Key))}, l.Key)
	wantFailure(t, l.Pack(1, 0), trust(genuine), verifier.RuleRotation, 3)
}

func TestKeyMutations(t *testing.T) {
	t.Parallel()
	is := func(p evidence.LedgerPredicate, event evidence.KeyEventType) bool {
		k, ok := p.(*evidence.KeyEvent)
		return ok && k.Event == event
	}
	check := evidencetest.PortCheck("db.example.com", `{"port":5432}`)
	tests := []struct {
		name  string
		build func(l *evidencetest.Ledger) uint64 // returns the seq at which the failure is expected
		rule  verifier.Rule
	}{
		{"rotation without the outgoing signature", func(l *evidencetest.Ledger) uint64 {
			l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
				if is(p, evidence.KeyLedgerKeyRotated) {
					return keys[1:]
				}
				return keys
			}
			return l.Rotate()
		}, verifier.RuleRotation},
		{"rotation without the incoming signature", func(l *evidencetest.Ledger) uint64 {
			l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
				if is(p, evidence.KeyLedgerKeyRotated) {
					return keys[:1]
				}
				return keys
			}
			return l.Rotate()
		}, verifier.RuleRotation},
		{"rotation signed twice by the outgoing key", func(l *evidencetest.Ledger) uint64 {
			l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
				if is(p, evidence.KeyLedgerKeyRotated) {
					return []keyT{keys[0], keys[0]}
				}
				return keys
			}
			return l.Rotate()
		}, verifier.RuleRotation},
		{"retired ledger key used again", func(l *evidencetest.Ledger) uint64 {
			old := l.Key
			l.Rotate()
			current := l.Key
			l.Key = old
			seq := l.SetPolicy(evidencetest.DefaultPolicy())
			l.Key = current
			return seq
		}, verifier.RuleKeyNotActive},
		{"new ledger key used before its rotation", func(l *evidencetest.Ledger) uint64 {
			next := *l
			next.Entries = nil
			next.Rotate()
			seq := l.Append(&evidence.PolicyEvent{Event: evidence.PolicySet, Policy: l.Policy}, next.Key)
			l.Rotate()
			return seq
		}, verifier.RuleKeyNotActive},
		{"rotation back to a retired key", func(l *evidencetest.Ledger) uint64 {
			old := l.Key
			l.Rotate()
			seq := l.Append(&evidence.KeyEvent{Event: evidence.KeyLedgerKeyRotated, Key: evidence.LedgerKey(evidencetest.Public(old))}, l.Key, old)
			l.Key = old
			return seq
		}, verifier.RuleKeyEvent},
		{"vantage key made a ledger key", func(l *evidencetest.Ledger) uint64 {
			v := l.Vantages[0].Key
			seq := l.Append(&evidence.KeyEvent{Event: evidence.KeyLedgerKeyRotated, Key: evidence.LedgerKey(evidencetest.Public(v))}, l.Key, v)
			l.Key = v
			return seq
		}, verifier.RuleKeyEvent},
		{"ledger key enrolled as a vantage point", func(l *evidencetest.Ledger) uint64 {
			return l.Append(&evidence.KeyEvent{Event: evidence.KeyVantageEnrolled, Key: evidence.VantageKey(evidencetest.Public(l.Key), evidencetest.ID("x"), evidence.Operator)})
		}, verifier.RuleKeyEvent},
		{"second genesis", func(l *evidencetest.Ledger) uint64 {
			return l.Append(&evidence.KeyEvent{Event: evidence.KeyGenesis, Key: evidence.LedgerKey(evidencetest.Public(evidencetest.Key("x")))})
		}, verifier.RuleGenesis},
		{"second key for a vantage point that has one", func(l *evidencetest.Ledger) uint64 {
			v := l.Vantages[0]
			return l.Append(&evidence.KeyEvent{Event: evidence.KeyVantageEnrolled, Key: evidence.VantageKey(evidencetest.Public(evidencetest.Key("x")), v.ID, v.Class)})
		}, verifier.RuleKeyEvent},
		{"unknown key revoked", func(l *evidencetest.Ledger) uint64 {
			return l.Revoke(l.NewVantage("never enrolled", evidence.Operator))
		}, verifier.RuleKeyEvent},
		{"key revoked twice", func(l *evidencetest.Ledger) uint64 {
			l.Revoke(l.Vantages[0])
			return l.Revoke(l.Vantages[0])
		}, verifier.RuleKeyEvent},
		{"ledger entry signed by a vantage key", func(l *evidencetest.Ledger) uint64 {
			return l.Append(&evidence.PolicyEvent{Event: evidence.PolicySet, Policy: l.Policy}, l.Vantages[1].Key)
		}, verifier.RuleKeyRole},
		{"ledger entry signed by an unknown key", func(l *evidencetest.Ledger) uint64 {
			return l.Append(&evidence.PolicyEvent{Event: evidence.PolicySet, Policy: l.Policy}, evidencetest.Key("x"))
		}, verifier.RuleSignature},
		{"observation signed by a ledger key", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(_ *evidence.Observation, _ keyT) keyT { return l.Key }
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleKeyRole},
		{"observation signed by an unknown key", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(_ *evidence.Observation, _ keyT) keyT { return evidencetest.Key("x") }
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleSignature},
		{"observation signed by another vantage point", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(_ *evidence.Observation, _ keyT) keyT { return l.Vantages[2].Key }
			return l.NewCase(check).Reproduce(E, E)
		}, verifier.RuleSignature},
		{"vantage key used before enrolment", func(l *evidencetest.Ledger) uint64 {
			late := l.NewVantage("late", evidence.Operator)
			l.Vantages[0] = late
			seq := l.NewCase(check).Reproduce(E, E, E)
			l.Vantages = l.Vantages[1:]
			l.Enrol("late", evidence.Operator)
			return seq
		}, verifier.RuleKeyNotActive},
		{"vantage key used after revocation", func(l *evidencetest.Ledger) uint64 {
			l.Revoke(l.Vantages[2])
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleKeyNotActive},
		{"vantage key never enrolled", func(l *evidencetest.Ledger) uint64 {
			l.Vantages[0] = l.NewVantage("ghost", evidence.Operator)
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleSignature},
		{"operator class misreported", func(l *evidencetest.Ledger) uint64 {
			l.Vantages[0].Class = evidence.Operator
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleObservationContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := evidencetest.NewReady(t, "keys")
			seq := tt.build(l)
			wantFailure(t, l.Pack(1, 0), trust(l), tt.rule, seq)
		})
	}
	t.Run("genesis signed by another key", func(t *testing.T) {
		l := evidencetest.New(t, "keys")
		l.Append(&evidence.KeyEvent{Event: evidence.KeyGenesis, Key: evidence.LedgerKey(evidencetest.Public(l.Key))}, evidencetest.Key("x"))
		wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleGenesis, 1)
	})
	t.Run("ledger does not start with a genesis entry", func(t *testing.T) {
		l := evidencetest.New(t, "keys")
		l.SetPolicy(evidencetest.DefaultPolicy())
		wantFailure(t, l.Pack(1, 0), trust(l), verifier.RuleGenesis, 1)
	})
	t.Run("observation made before a revocation stays valid", func(t *testing.T) {
		l := evidencetest.NewReady(t, "keys")
		l.NewCase(check).Reproduce(E, E, E)
		l.Revoke(l.Vantages[2])
		if _, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l)); err != nil {
			t.Error(err)
		}
	})
}

// onCase changes the case events of one kind before they are signed.
func onCase(l *evidencetest.Ledger, event evidence.CaseEventType, f func(e *evidence.CaseEvent)) {
	l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
		if e, ok := p.(*evidence.CaseEvent); ok && e.Event == event {
			f(e)
		}
		return keys
	}
}

// Conclusions that the evidence does not support, signed by the genuine keys: what a faulty or dishonest
// server would produce.
func TestUnsupportedConclusions(t *testing.T) {
	t.Parallel()
	check := evidencetest.PortCheck("db.example.com", `{"port":5432}`)
	confirmed := func(l *evidencetest.Ledger) *evidencetest.Case {
		c := l.NewCase(check)
		c.Reproduce(E, E, E)
		return c
	}
	verifying := func(l *evidencetest.Ledger) *evidencetest.Case {
		c := confirmed(l)
		c.ClaimFix()
		return c
	}
	closed := func(l *evidencetest.Ledger) uint64 {
		c := verifying(l)
		c.VerifyClean(3)
		return c.Close()
	}
	// onVerifyRun changes the observations of the second run of the verification.
	onVerifyRun := func(l *evidencetest.Ledger, c *evidencetest.Case, f func(o *evidence.Observation)) uint64 {
		c.VerifyClean(1)
		l.OnObservation = func(o *evidence.Observation, key keyT) keyT {
			f(o)
			return key
		}
		c.VerifyClean(1)
		seq, _ := l.Head()
		l.OnObservation = nil
		c.VerifyClean(1)
		return seq
	}
	const illegal = verifier.Rule(rules.IllegalTransition)

	tests := []struct {
		name  string
		build func(l *evidencetest.Ledger) uint64
		rule  verifier.Rule
	}{
		{"verdict contradicts the observations", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseVerificationRun, func(e *evidence.CaseEvent) { e.Verdict.Verdict, e.Verdict.Reason = C, evidence.ReasonQuorum })
			return verifying(l).Verify(C, C, E)
		}, verifier.RuleVerdict},
		{"reason contradicts the observations", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseVerificationRun, func(e *evidence.CaseEvent) { e.Verdict.Reason = evidence.ReasonInsufficientResults })
			return verifying(l).Verify(C, C, E)
		}, verifier.RuleVerdict},
		{"entry misquotes an observation", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseVerificationRun, func(e *evidence.CaseEvent) {
				e.Verdict.Observations[2].Outcome, e.Verdict.Verdict, e.Verdict.Reason = C, C, evidence.ReasonQuorum
			})
			return verifying(l).Verify(C, C, E)
		}, verifier.RuleObservationContent},
		{"observation attributed to another vantage point", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseReproductionVerdict, func(e *evidence.CaseEvent) { e.Verdict.Observations[0].VantageID = l.Vantages[2].ID })
			return l.NewCase(check).Reproduce(E, E)
		}, verifier.RuleObservationContent},
		{"one vantage point counted twice", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(o *evidence.Observation, _ keyT) keyT {
				o.VantageID = l.Vantages[0].ID
				return l.Vantages[0].Key
			}
			l.Vantages[1].Class = evidence.BuiltIn
			return l.NewCase(check).Reproduce(E, E)
		}, verifier.Rule(rules.DuplicateVantage)},
		{"observation of another target", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(o *evidence.Observation, key keyT) keyT { o.Target = "db2.example.com"; return key }
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleObservationContent},
		{"observation of another run", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(o *evidence.Observation, key keyT) keyT { o.RunID = evidencetest.ID("x"); return key }
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleObservationContent},
		{"observation of another organisation", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(o *evidence.Observation, key keyT) keyT { o.OrgID = evidencetest.ID("x"); return key }
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleObservationContent},
		{"run made with two checks", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(o *evidence.Observation, key keyT) keyT {
				if o.VantageID == l.Vantages[1].ID {
					o.Params = []byte(`{"port":1}`)
				}
				return key
			}
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleObservationContent},
		{"case confirmed by another check than its own", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(o *evidence.Observation, key keyT) keyT { o.Params = []byte(`{"port":1}`); return key }
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleObservationContent},
		{"observation finished after the entry", func(l *evidencetest.Ledger) uint64 {
			l.OnObservation = func(o *evidence.Observation, key keyT) keyT {
				o.FinishedAt = evidence.At(l.Now.Add(time.Hour))
				return key
			}
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleObservationTime},
		{"verdict of another purpose", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseReproductionVerdict, func(e *evidence.CaseEvent) { e.Verdict.Purpose = evidence.PurposeOwnership })
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.RuleVerdict},
		{"more observations than eligible vantage points", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseReproductionVerdict, func(e *evidence.CaseEvent) { e.Verdict.EligibleVantages = 2 })
			return l.NewCase(check).Reproduce(E, E, E)
		}, verifier.Rule(rules.TooManyObservations)},
		{"quorum that no policy asked for", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseReproductionVerdict, func(e *evidence.CaseEvent) { e.Verdict.Policy = evidence.QuorumPolicy{M: 1, N: 1} })
			return l.NewCase(check).Reproduce(E)
		}, verifier.RulePolicy},

		{"closure with too few runs", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			c.VerifyClean(2)
			return c.Close()
		}, verifier.Rule(rules.ClosureTooFewRuns)},
		{"closure over an exposed observation", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			c.VerifyClean(2)
			c.Verify(C, C, E)
			c.VerifyClean(1)
			return c.Close()
		}, verifier.Rule(rules.ClosureTooFewRuns)},
		{"closure over too short an interval", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			for range 3 {
				c.Verify(C, C, C)
			}
			return c.Close()
		}, verifier.Rule(rules.ClosureInterval)},
		{"closure with overlapping observations", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			var first *evidence.Verdict
			onCase(l, evidence.CaseVerificationRun, func(e *evidence.CaseEvent) {
				if first == nil {
					first = e.Verdict
				} else {
					e.Verdict = first
				}
			})
			c.VerifyClean(3)
			return c.Close()
		}, verifier.Rule(rules.ClosureOverlap)},
		{"closure with another recipe", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			seq := onVerifyRun(l, c, func(o *evidence.Observation) { o.Recipe.ID = "http.path_exposed" })
			c.Close()
			return seq
		}, verifier.RuleObservationContent},
		{"closure with another recipe version", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			seq := onVerifyRun(l, c, func(o *evidence.Observation) { o.Recipe.Version = 2 })
			c.Close()
			return seq
		}, verifier.RuleObservationContent},
		{"closure with other parameters", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			seq := onVerifyRun(l, c, func(o *evidence.Observation) { o.Params = []byte(`{"port":5433}`) })
			c.Close()
			return seq
		}, verifier.RuleObservationContent},
		{"closure with another target", func(l *evidencetest.Ledger) uint64 {
			return onVerifyRun(l, verifying(l), func(o *evidence.Observation) { o.Target = "db2.example.com" })
		}, verifier.RuleObservationContent},
		{"closure omits a run", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseClosedVerified, func(e *evidence.CaseEvent) { e.Closure.Runs = e.Closure.Runs[1:] })
			return closed(l)
		}, verifier.RuleClosure},
		{"closure refers to an entry past the head", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseClosedVerified, func(e *evidence.CaseEvent) { e.Closure.Runs[2].Seq = 99 })
			return closed(l)
		}, verifier.RuleEntryMissing},
		{"closure names another confirmation", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseClosedVerified, func(e *evidence.CaseEvent) { e.Closure.ReproducedBy.Seq = 2 })
			return closed(l)
		}, verifier.RuleClosure},
		{"closure misstates its times", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseClosedVerified, func(e *evidence.CaseEvent) { e.Closure.FirstCleanAt = evidence.At(l.Now.Add(-100 * time.Hour)) })
			return closed(l)
		}, verifier.RuleClosure},
		{"closure under a weaker policy", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseClosedVerified, func(e *evidence.CaseEvent) { e.Closure.Policy.K = 1 })
			return closed(l)
		}, verifier.RulePolicy},
		{"snapshot differs from the policy in force", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseFixClaimed, func(e *evidence.CaseEvent) { e.PolicySnapshot.K = 1 })
			return confirmed(l).ClaimFix()
		}, verifier.RulePolicy},
		{"verification run under another quorum than the snapshot", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			weaker := evidencetest.DefaultPolicy()
			weaker.QuorumM, weaker.QuorumN = 1, 1
			l.SetPolicy(weaker)
			return c.Verify(C)
		}, verifier.RulePolicy},
		{"clean streak overstated", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseVerificationRun, func(e *evidence.CaseEvent) { *e.CleanStreak++ })
			return verifying(l).Verify(C, C, C)
		}, verifier.RuleStreak},
		{"verification goes on after an exposed verdict", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			onCase(l, evidence.CaseStateChanged, func(e *evidence.CaseEvent) {
				streak := 0
				e.Event, e.From, e.To, e.Reason, e.CleanStreak = evidence.CaseVerificationRun, "", "", "", &streak
				e.Verdict, _ = l.Run(evidence.PurposeVerifyFix, check, C, I, I)
				e.RecordedAt = evidence.At(l.Now)
			})
			return c.Verify(E, E, C) + 1
		}, verifier.RuleCaseHistory},
		{"next re-check in the past", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseClosedVerified, func(e *evidence.CaseEvent) { e.NextRecheckDueAt = e.RecordedAt })
			return closed(l)
		}, verifier.RuleEventContent},

		{"clean verdict recorded as confirmed", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseReproductionVerdict, func(e *evidence.CaseEvent) { e.To = evidence.StateConfirmed })
			return l.NewCase(check).Reproduce(C, C, C)
		}, illegal},
		{"closure recorded as a plain state change", func(l *evidencetest.Ledger) uint64 {
			return verifying(l).Change(evidence.StateClosedVerified, "trust me")
		}, illegal},
		{"transition from a state the case is not in", func(l *evidencetest.Ledger) uint64 {
			c := l.NewCase(check)
			c.State = evidence.StateConfirmed
			return c.Change(evidence.StateRemediating, "x")
		}, illegal},
		{"verification run outside a verification", func(l *evidencetest.Ledger) uint64 {
			return confirmed(l).Verify(C, C, C)
		}, illegal},
		{"re-check of an open case", func(l *evidencetest.Ledger) uint64 { return confirmed(l).Recheck() }, illegal},
		{"case attested although it can be checked", func(l *evidencetest.Ledger) uint64 { return confirmed(l).Attest() }, illegal},
		{"case without a created event", func(l *evidencetest.Ledger) uint64 {
			c := confirmed(l)
			c.ID = evidencetest.ID("x")
			return c.Change(evidence.StateRemediating, "x")
		}, verifier.RuleCaseHistory},
		{"case created twice", func(l *evidencetest.Ledger) uint64 {
			c := l.NewCase(check)
			return c.Append(&evidence.CaseEvent{Event: evidence.CaseCreated, To: evidence.StateUnverifiable, Source: "x", Severity: evidence.SeverityLow})
		}, verifier.RuleCaseHistory},
		{"case moved to another hostname", func(l *evidencetest.Ledger) uint64 {
			c := confirmed(l)
			c.Hostname = "db2.example.com"
			return c.Change(evidence.StateRemediating, "x")
		}, verifier.RuleCaseHistory},
		{"clean re-check without a clean verdict", func(l *evidencetest.Ledger) uint64 {
			return recheckWith(l, check, I)
		}, verifier.RuleVerdict},
		{"regression without an exposed verdict", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			c.VerifyClean(3)
			c.Close()
			onCase(l, evidence.CaseRegression, func(e *evidence.CaseEvent) {
				e.Verdict, _ = l.Run(evidence.PurposeRegression, check, E, C, C)
				e.RecordedAt = evidence.At(l.Now)
			})
			return c.Regress()
		}, verifier.RuleVerdict},

		{"risk accepted through an API key", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseRiskAccepted, func(e *evidence.CaseEvent) {
				e.Actor.Type, e.Actor.AuthMethod = evidence.ActorAPIKey, evidence.AuthAPIKey
			})
			return confirmed(l).AcceptRisk()
		}, verifier.RuleActor},
		{"risk accepted into the past", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseRiskAccepted, func(e *evidence.CaseEvent) { e.ExpiresAt = e.RecordedAt })
			return confirmed(l).AcceptRisk()
		}, verifier.RuleEventContent},
		{"closure attested by the system", func(l *evidencetest.Ledger) uint64 {
			onCase(l, evidence.CaseClosureAttested, func(e *evidence.CaseEvent) { e.Actor = evidence.SystemActor() })
			return l.NewUnverifiableCase("old.example.com").Attest()
		}, verifier.RuleActor},
		{"action approved without a session", func(l *evidencetest.Ledger) uint64 {
			c := confirmed(l)
			l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
				if a, ok := p.(*evidence.ActionEvent); ok && a.Event == evidence.ActionApproved {
					a.Actor.AuthMethod = evidence.AuthAPIKey
				}
				return keys
			}
			before, _ := l.Head()
			c.Act()
			return before + 2
		}, verifier.RuleActor},
		{"action changed after its approval", func(l *evidencetest.Ledger) uint64 {
			c := confirmed(l)
			l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
				if a, ok := p.(*evidence.ActionEvent); ok && a.Event == evidence.ActionExecuting {
					a.IntentDigest = evidence.DigestOf([]byte("something else"))
				}
				return keys
			}
			before, _ := l.Head()
			c.Act()
			return before + 3
		}, verifier.RuleIntent},

		{"action proposed twice", func(l *evidencetest.Ledger) uint64 {
			c := confirmed(l)
			l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
				if a, ok := p.(*evidence.ActionEvent); ok && a.Event == evidence.ActionApproved {
					a.Event = evidence.ActionProposed
				}
				return keys
			}
			before, _ := l.Head()
			c.Act()
			return before + 2
		}, verifier.RuleIntent},
		{"clean re-check without a next one", func(l *evidencetest.Ledger) uint64 {
			c := verifying(l)
			c.VerifyClean(3)
			c.Close()
			onCase(l, evidence.CaseRecheckClean, func(e *evidence.CaseEvent) { e.NextRecheckDueAt = e.RecordedAt })
			return c.Recheck()
		}, verifier.RuleEventContent},

		{"recordedAt goes back", func(l *evidencetest.Ledger) uint64 {
			l.Now = l.Now.Add(-time.Hour)
			return l.SetPolicy(evidencetest.DefaultPolicy())
		}, verifier.RuleTimeOrder},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := evidencetest.NewReady(t, "conclusions")
			seq := tt.build(l)
			wantFailure(t, l.Pack(1, 0), trust(l), tt.rule, seq)
		})
	}
	t.Run("control case", func(t *testing.T) {
		l := evidencetest.NewReady(t, "conclusions")
		closed(l)
		if _, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l)); err != nil {
			t.Error(err)
		}
	})
}

// recheckWith closes a new case and records a clean re-check whose run was inconclusive.
func recheckWith(l *evidencetest.Ledger, check rules.Check, outcome evidence.Outcome) uint64 {
	c := l.NewCase(check)
	c.Reproduce(E, E, E)
	c.ClaimFix()
	c.VerifyClean(3)
	c.Close()
	onCase(l, evidence.CaseRecheckClean, func(e *evidence.CaseEvent) {
		e.Verdict, _ = l.Run(evidence.PurposeRegression, check, outcome, outcome, outcome)
		e.RecordedAt = evidence.At(l.Now)
	})
	return c.Recheck()
}

func TestOwnershipMutations(t *testing.T) {
	for _, tt := range []struct {
		name        string
		rule        verifier.Rule
		entry       func(p *evidence.OwnershipProof)
		observation func(o *evidence.Observation)
	}{
		{"valid for too long", verifier.RuleOwnership, func(p *evidence.OwnershipProof) {
			p.ValidUntil = evidence.At(p.RecordedAt.Time().Add(90*24*time.Hour + time.Second))
		}, nil},
		{"expired at once", verifier.RuleOwnership, func(p *evidence.OwnershipProof) { p.ValidUntil = p.RecordedAt }, nil},
		{"failed although the value was seen", verifier.RuleOwnership, func(p *evidence.OwnershipProof) { p.Event = evidence.OwnershipFailed }, nil},
		{"another challenge", verifier.RuleOwnership, func(p *evidence.OwnershipProof) { p.ChallengeDigest = evidence.DigestOf([]byte("x")) }, nil},
		{"another recipe", verifier.RuleOwnership, nil, func(o *evidence.Observation) { o.Recipe.ID = "tcp.port_open" }},
		{"another domain in the parameters", verifier.RuleOwnership, nil, func(o *evidence.Observation) { o.Params = []byte(`{"domain":"example.org","expected":"x"}`) }},
		{"another target", verifier.RuleObservationContent, nil, func(o *evidence.Observation) { o.Target = "example.org" }},
		{"value not seen", verifier.RuleOwnership, nil, func(o *evidence.Observation) { o.Outcome = C }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := evidencetest.NewReady(t, "ownership")
			l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
				if e, ok := p.(*evidence.OwnershipProof); ok && e.Verdict != nil && tt.entry != nil {
					tt.entry(e)
				}
				return keys
			}
			l.OnObservation = func(o *evidence.Observation, key keyT) keyT {
				if tt.observation != nil {
					tt.observation(o)
				}
				return key
			}
			l.ProveDomain("example.com")
			wantFailure(t, l.Pack(1, 0), trust(l), tt.rule, 7)
		})
	}
}

// withhold removes a ledger entry and the observations that only it refers to.
func withhold(t *testing.T, l *evidencetest.Ledger, p *evidence.Pack, seq uint64) {
	t.Helper()
	entry, err := l.Entries[seq-1].Statement()
	if err != nil {
		t.Fatal(err)
	}
	p.Entries = slices.DeleteFunc(p.Entries, func(e evidence.PackEntry) bool { return e.Seq == seq })
	if v := evidence.VerdictOf(entry); v != nil {
		for _, ref := range v.Observations {
			p.Observations = slices.DeleteFunc(p.Observations, func(raw []byte) bool { return evidence.DigestOf(raw) == ref.EnvelopeDigest })
		}
	}
}

func TestWithheldEntriesBeforeTheRange(t *testing.T) {
	check := evidencetest.PortCheck("db.example.com", `{"port":5432}`)
	build := func(streakAfterReset func(*evidence.CaseEvent)) (l *evidencetest.Ledger, split, closure uint64) {
		l = evidencetest.NewReady(t, "withheld")
		c := l.NewCase(check)
		c.Reproduce(E, E, E)
		c.ClaimFix()
		c.VerifyClean(1)
		split = c.Verify(C, C, E)
		onCase(l, evidence.CaseVerificationRun, streakAfterReset)
		c.VerifyClean(1)
		l.OnEntry = nil
		c.VerifyClean(2)
		return l, split, c.Close()
	}

	// The signed streak shows that a run in the gap reset it, so the closure is still judged correctly.
	l, split, closure := build(func(*evidence.CaseEvent) {})
	p := l.Pack(closure, closure)
	withhold(t, l, p, split)
	r, err := verifier.Verify(marshal(t, p), trust(l))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Closures) != 1 || len(r.Closures[0].RunSeqs) != 3 || !r.Closures[0].HistoryIncomplete {
		t.Errorf("closures = %+v", r.Closures)
	}

	// A clean run cannot leave a streak of 0, whatever happened in the gap.
	l, split, closure = build(func(e *evidence.CaseEvent) { *e.CleanStreak = 0 })
	p = l.Pack(closure, closure)
	withhold(t, l, p, split)
	wantFailure(t, p, trust(l), verifier.RuleStreak, split+1)

	// Without the fix claim there is no policy to judge a closure by.
	l, split, closure = build(func(*evidence.CaseEvent) {})
	p = l.Pack(closure, closure)
	for seq := split - 2; seq < closure; seq++ {
		withhold(t, l, p, seq)
	}
	wantFailure(t, p, trust(l), verifier.RuleEntryMissing, closure)
}

func TestEntriesThatDoNotBelongInThePack(t *testing.T) {
	l, m := evidencetest.FullScenario(t)
	add := func(p *evidence.Pack, seq uint64) {
		p.Entries = append(p.Entries, evidence.PackEntry{Seq: seq, Envelope: l.Entries[seq-1].Bytes()})
		slices.SortFunc(p.Entries, func(a, b evidence.PackEntry) int { return int(a.Seq) - int(b.Seq) })
	}
	p := l.Pack(1, 5)
	add(p, m.Reproduced)
	wantFailure(t, p, trust(l), verifier.RuleEntryNotAllowed, m.Reproduced)
	p = l.Pack(1, 5)
	add(p, 6) // an ownership proof
	wantFailure(t, p, trust(l), verifier.RuleEntryNotAllowed, 6)
}

// Outcomes other than success are legitimate and must verify.
func TestUnsuccessfulRunsVerify(t *testing.T) {
	l := evidencetest.NewReady(t, "unsuccessful")
	l.OnEntry = func(p evidence.LedgerPredicate, keys []keyT) []keyT {
		if e, ok := p.(*evidence.OwnershipProof); ok && e.Verdict != nil {
			e.Event, e.ValidUntil = evidence.OwnershipFailed, evidence.Time{}
		}
		return keys
	}
	l.OnObservation = func(o *evidence.Observation, key keyT) keyT {
		if o.Recipe.ID == evidence.OwnershipRecipe {
			o.Outcome = C
		}
		return key
	}
	l.ProveDomain("example.com")
	check := evidencetest.PortCheck("db.example.com", `{"port":5432}`)
	c := l.NewCase(check)
	c.Reproduce(E, C, I)
	c.Reproduce(C, C, C)
	c.Change(evidence.StateNew, "new_finding")
	c.Reproduce()
	c.Reproduce(E, E, E)
	c.ClaimFix()
	c.Verify(E, E, E)
	c.ClaimFix()
	c.Verify(C, C, C)
	c.Change(evidence.StateConfirmed, evidence.ReasonVerificationStalled)
	r, err := verifier.Verify(marshal(t, l.Pack(1, 0)), trust(l))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Cases) != 1 || r.Cases[0].State != evidence.StateConfirmed || len(r.Closures) != 0 {
		t.Errorf("cases = %+v, closures = %+v", r.Cases, r.Closures)
	}
}
