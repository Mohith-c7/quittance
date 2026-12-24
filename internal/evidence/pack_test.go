package evidence_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
)

func seqs(p *evidence.Pack) []uint64 {
	var out []uint64
	for _, e := range p.Entries {
		out = append(out, e.Seq)
	}
	return out
}

func span(from, to uint64) []uint64 {
	var out []uint64
	for s := from; s <= to; s++ {
		out = append(out, s)
	}
	return out
}

func TestPackRoundTrip(t *testing.T) {
	l, _ := evidencetest.FullScenario(t)
	pack := l.Pack(1, 0)
	data, err := pack.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := evidence.ParsePack(data)
	if err != nil {
		t.Fatal(err)
	}
	again, err := got.Marshal()
	if err != nil || string(again) != string(data) {
		t.Errorf("the pack changed in a round trip: %v", err)
	}
	if len(got.Observations) != len(l.Observations) || len(got.Entries) != len(l.Entries) {
		t.Errorf("%d observations and %d entries, want %d and %d", len(got.Observations), len(got.Entries), len(l.Observations), len(l.Entries))
	}
}

func TestBuildPackSelectsWhatTheRangeNeeds(t *testing.T) {
	l, m := evidencetest.FullScenario(t)
	head, _ := l.Head()
	keysAndPolicy := []uint64{1, 2, 3, 4, 5}
	caseOf := func(seq uint64) evidence.ID {
		p, err := l.Entries[seq-1].Statement()
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := p.(*evidence.CaseEvent); ok {
			return e.CaseID
		}
		return evidence.ID{}
	}
	db := caseOf(m.Reproduced)
	historyFrom := func(from, to uint64) []uint64 {
		var out []uint64
		for _, s := range span(from, to) {
			if caseOf(s) == db {
				out = append(out, s)
			}
		}
		return out
	}
	created := historyFrom(1, m.Reproduced-1) // needed with every run and closure
	if len(created) != 1 {
		t.Fatalf("the case has the entries %v before it was reproduced", created)
	}
	tests := []struct {
		name     string
		from, to uint64
		want     []uint64
	}{
		{"everything", 1, head, span(1, head)},
		{"no case event in the range", 6, 7, slices.Concat(span(1, 7), []uint64{m.Rotation})},
		{"closure only", m.FirstClosure, m.FirstClosure,
			slices.Concat(keysAndPolicy, created, historyFrom(m.Reproduced, m.FirstClosure), []uint64{m.Rotation})},
		{"re-check only", m.Recheck, m.Recheck,
			slices.Concat(keysAndPolicy, created, historyFrom(m.Reproduced, m.Recheck), []uint64{m.Rotation})},
		{"fix claim only", m.FixClaimed, m.FixClaimed, slices.Concat(keysAndPolicy, []uint64{m.FixClaimed, m.Rotation})},
		{"reproduction only", m.Reproduced, m.Reproduced, slices.Concat(keysAndPolicy, created, []uint64{m.Reproduced, m.Rotation})},
		{"second closure only", m.SecondClosure, m.SecondClosure,
			slices.Concat(keysAndPolicy, created, span(m.Regression, m.SecondClosure))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pack := l.Pack(tt.from, tt.to)
			if got := seqs(pack); !slices.Equal(got, tt.want) {
				t.Errorf("entries = %v, want %v", got, tt.want)
			}
			if uint64(len(pack.Chain)) != head || pack.HeadSeq != head {
				t.Errorf("chain has %d digests for head %d, want %d", len(pack.Chain), pack.HeadSeq, head)
			}
		})
	}
}

// A server that has only the outlines of the entries, and the envelopes of those that they select, makes the same pack.
func TestBuildPackFromPartOfTheLedger(t *testing.T) {
	l, _ := evidencetest.FullScenario(t)
	var chain []evidence.Digest
	var outlines []evidence.Predicate
	for _, env := range l.Entries {
		p, err := env.Statement()
		if err != nil {
			t.Fatal(err)
		}
		chain, outlines = append(chain, env.Digest()), append(outlines, evidence.Outline(p))
	}
	source := func(from, to uint64) evidence.PackSource {
		src := evidence.PackSource{
			OrgID: l.OrgID, Ledger: make([]*evidence.Envelope, len(chain)), Chain: slices.Clone(chain), FromSeq: from, ToSeq: to,
			Checkpoint: l.Checkpoint(), Observation: func(d evidence.Digest) ([]byte, error) { return l.Observations[d], nil },
			Info: evidence.PackInfo{GeneratedAt: evidence.At(l.Now).String(), Generator: "evidencetest"},
		}
		for i, ok := range evidence.SelectEntries(outlines, from, to) {
			if ok {
				src.Ledger[i] = l.Entries[i]
			}
		}
		return src
	}
	head := uint64(len(chain))
	for from := uint64(1); from <= head; from++ {
		for _, to := range []uint64{from, min(from+3, head), head} {
			src := source(from, to)
			got, err := evidence.BuildPack(src)
			if err != nil {
				t.Fatalf("%d to %d: %v", from, to, err)
			}
			a, err1 := got.Marshal()
			b, err2 := l.Pack(from, to).Marshal()
			if err1 != nil || err2 != nil || string(a) != string(b) {
				t.Errorf("%d to %d: the pack differs from that of the whole ledger (%v, %v)", from, to, err1, err2)
			}
		}
	}
	for name, spoil := range map[string]func(*evidence.PackSource){
		"entry of the range missing":   func(s *evidence.PackSource) { s.Ledger[6] = nil },
		"entry missing without chain":  func(s *evidence.PackSource) { s.Chain = nil },
		"chain too short":              func(s *evidence.PackSource) { s.Chain = s.Chain[1:] },
		"another digest in the chain":  func(s *evidence.PackSource) { s.Chain[6] = evidence.Digest{} },
		"another entry than the chain": func(s *evidence.PackSource) { s.Ledger[6] = s.Ledger[5] },
	} {
		src := source(6, 7)
		spoil(&src)
		if _, err := evidence.BuildPack(src); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// An attestation rests on the created entry, and that of a case that is new also on the attempts to reproduce it since it
// last became so.
func TestBuildPackDisclosesWhatAnAttestationRestsOn(t *testing.T) {
	l := evidencetest.NewReady(t, "attested")
	c := l.NewCase(evidencetest.PortCheck("db.example.com", `{"port":5432}`)) // 6
	c.Reproduce(evidencetest.C, evidencetest.C, evidencetest.C)
	becameNew := c.Change(evidence.StateNew, "new_finding") // 8
	c.Reproduce(evidencetest.I, evidencetest.I, evidencetest.I)
	other := l.NewUnverifiableCase("old.example.com") // 10
	c.Reproduce()
	c.Attest() // 12
	other.Attest()
	c.Recur()
	for _, tt := range []struct {
		name     string
		from, to uint64
		want     []uint64
	}{
		{"attestation of a new case", 12, 12, slices.Concat(span(1, 5), []uint64{6, becameNew, 9, 11, 12})},
		{"range that begins at an attempt", 11, 13, slices.Concat(span(1, 5), []uint64{6, becameNew, 9, 10, 11, 12, 13})},
		{"attestation of an unverifiable case", 13, 13, slices.Concat(span(1, 5), []uint64{10, 13})},
		{"recurrence", 14, 14, slices.Concat(span(1, 5), []uint64{14})},
	} {
		if got := seqs(l.Pack(tt.from, tt.to)); !slices.Equal(got, tt.want) {
			t.Errorf("%s: entries = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestBuildPackRejects(t *testing.T) {
	l, _ := evidencetest.FullScenario(t)
	head, _ := l.Head()
	source := func() evidence.PackSource {
		return evidence.PackSource{
			OrgID: l.OrgID, Ledger: l.Entries, FromSeq: 1, ToSeq: head, Checkpoint: l.Checkpoint(),
			Observation: func(d evidence.Digest) ([]byte, error) { return l.Observations[d], nil },
		}
	}
	for name, change := range map[string]func(*evidence.PackSource){
		"from zero":     func(s *evidence.PackSource) { s.FromSeq = 0 },
		"empty range":   func(s *evidence.PackSource) { s.FromSeq, s.ToSeq = 5, 4 },
		"past the head": func(s *evidence.PackSource) { s.ToSeq = head + 1 },
		"no checkpoint": func(s *evidence.PackSource) { s.Checkpoint = nil },
		"lost observation": func(s *evidence.PackSource) {
			s.Observation = func(evidence.Digest) ([]byte, error) { return nil, fmt.Errorf("lost") }
		},
	} {
		src := source()
		change(&src)
		if _, err := evidence.BuildPack(src); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := evidence.BuildPack(source()); err != nil {
		t.Errorf("control case: %v", err)
	}
}

func TestParsePackRejects(t *testing.T) {
	l := evidencetest.NewReady(t, "pack")
	data, err := l.Pack(1, 0).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(p object){
		"format":               func(p object) { p["format"] = "quittance-pack/v2" },
		"range missing":        func(p object) { delete(p, "range") },
		"range from zero":      func(p object) { p["range"] = object{"fromSeq": 0, "toSeq": 5} },
		"range reversed":       func(p object) { p["range"] = object{"fromSeq": 3, "toSeq": 2} },
		"range past the head":  func(p object) { p["range"] = object{"fromSeq": 1, "toSeq": 6} },
		"range not an integer": func(p object) { p["range"] = object{"fromSeq": 1, "toSeq": 1e300} },
		"head past the chain":  func(p object) { p["head"] = object{"seq": 6} },
		"head before the end":  func(p object) { p["head"] = object{"seq": 4}; p["range"] = object{"fromSeq": 1, "toSeq": 4} },
		"chain missing":        func(p object) { delete(p, "chain") },
		"chain in capitals":    func(p object) { p["chain"].([]any)[0] = strings.Repeat("AB", 32) },
		"checkpoint missing":   func(p object) { delete(p, "checkpoint") },
		"entry seq missing":    func(p object) { delete(p["entries"].([]any)[0].(object), "seq") },
		"entry twice":          func(p object) { e := p["entries"].([]any); p["entries"] = append(e, e[4]) },
		"entries reordered":    func(p object) { e := p["entries"].([]any); e[1], e[2] = e[2], e[1] },
		"entry past the head":  func(p object) { p["entries"].([]any)[4].(object)["seq"] = 6 },
		"observations missing": func(p object) { delete(p, "observations") },
	} {
		var p object
		if err := json.Unmarshal(data, &p); err != nil {
			t.Fatal(err)
		}
		change(p)
		changed, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := evidence.ParsePack(changed); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, raw := range map[string]string{
		"empty": "", "not JSON": "PK\x03\x04", "truncated": string(data[:len(data)-10]), "trailing data": string(data) + "{}",
		"deep nesting":      `{"info":` + strings.Repeat(`[`, 1<<20),
		"too many elements": `{"observations":[` + strings.Repeat(`"",`, evidence.MaxLedgerEntries) + `""]}`,
	} {
		if _, err := evidence.ParsePack([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func FuzzParseEnvelope(f *testing.F) {
	l := evidencetest.NewReady(f, "fuzz")
	for _, env := range l.Entries {
		f.Add(env.Bytes())
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		env, err := evidence.ParseEnvelope(raw)
		if err != nil {
			return
		}
		if string(env.Bytes()) != string(raw) {
			t.Error("the bytes changed")
		}
		if p, err := env.Statement(); err == nil {
			if _, err := evidence.MarshalStatement(p); err != nil {
				t.Errorf("a statement that was accepted cannot be written: %v", err)
			}
		}
	})
}
