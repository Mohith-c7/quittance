package evidence_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	intoto "github.com/in-toto/attestation/go/v1"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"github.com/secure-systems-lab/go-securesystemslib/signerverifier"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
)

// The test vector of the DSSE protocol document, version 1.0.2.
func TestPAEKnownAnswer(t *testing.T) {
	got := evidence.PAE("http://example.com/HelloWorld", []byte("hello world"))
	if want := "DSSEv1 29 http://example.com/HelloWorld 11 hello world"; string(got) != want {
		t.Errorf("PAE = %q, want %q", got, want)
	}
	// Lengths count bytes, not characters, and zero is written as 0.
	if got, want := string(evidence.PAE("é", nil)), "DSSEv1 2 é 0 "; got != want {
		t.Errorf("PAE = %q, want %q", got, want)
	}
}

// The envelope of the same document. It has no keyid, which must be accepted.
func TestParseEnvelopeOfTheSpecification(t *testing.T) {
	env, err := evidence.ParseEnvelope([]byte(`{"payload": "aGVsbG8gd29ybGQ=",
 "payloadType": "http://example.com/HelloWorld",
 "signatures": [{"sig": "A3JqsQGtVsJ2O2xqrI5IcnXip5GToJ3F+FnZ+O88SjtR6rDAajabZKciJTfUiHqJPcIAriEGAHTVeCUjW2JIZA=="}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if env.PayloadType() != "http://example.com/HelloWorld" || string(env.Payload()) != "hello world" {
		t.Errorf("envelope = %q %q", env.PayloadType(), env.Payload())
	}
	if _, err := env.Statement(); err == nil {
		t.Error("a payload that is not an in-toto Statement was accepted")
	}
}

func TestSignedByNeedsEveryDistinctKey(t *testing.T) {
	a, b, c := evidencetest.Key("a"), evidencetest.Key("b"), evidencetest.Key("c")
	pub := evidencetest.Public
	one, err := evidence.SignEnvelope("t", []byte("x"), a)
	if err != nil {
		t.Fatal(err)
	}
	two, err := evidence.SignEnvelope("t", []byte("x"), a, b)
	if err != nil {
		t.Fatal(err)
	}
	twice, err := evidence.SignEnvelope("t", []byte("x"), a, a)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		env  *evidence.Envelope
		keys []ed25519.PublicKey
		want bool
	}{
		{"one of one", one, []ed25519.PublicKey{pub(a)}, true},
		{"other key", one, []ed25519.PublicKey{pub(b)}, false},
		{"both", two, []ed25519.PublicKey{pub(b), pub(a)}, true},
		{"one of two present", two, []ed25519.PublicKey{pub(b)}, true},
		{"second missing", one, []ed25519.PublicKey{pub(a), pub(b)}, false},
		{"foreign key among two", two, []ed25519.PublicKey{pub(a), pub(c)}, false},
		{"same key asked for twice", two, []ed25519.PublicKey{pub(a), pub(a)}, false},
		{"two signatures by one key", twice, []ed25519.PublicKey{pub(a), pub(b)}, false},
		{"no key", two, nil, false},
		{"malformed key", two, []ed25519.PublicKey{{1, 2, 3}}, false},
	} {
		if got := tt.env.SignedBy(tt.keys...); got != tt.want {
			t.Errorf("%s: SignedBy = %t, want %t", tt.name, got, tt.want)
		}
	}
	if _, err := evidence.SignEnvelope("t", nil); err == nil {
		t.Error("an envelope without a signature was made")
	}
}

// A keyid that names another key, or nonsense, changes nothing.
func TestKeyIDIsIgnored(t *testing.T) {
	key := evidencetest.Key("a")
	env, err := evidence.SignEnvelope("t", []byte("x"), key)
	if err != nil {
		t.Fatal(err)
	}
	own := evidence.Fingerprint(evidencetest.Public(key)).String()
	other := evidence.Fingerprint(evidencetest.Public(evidencetest.Key("b"))).String()
	for _, id := range []string{other, "nonsense", ""} {
		changed, err := evidence.ParseEnvelope(bytes.ReplaceAll(env.Bytes(), []byte(own), []byte(id)))
		if err != nil {
			t.Fatal(err)
		}
		if !changed.SignedBy(evidencetest.Public(key)) || changed.SignedBy(evidencetest.Public(evidencetest.Key("b"))) {
			t.Errorf("keyid %q changed the verification", id)
		}
	}
}

// Envelopes that another signer laid out differently keep their exact bytes, and so their digest, through
// parsing and a pack.
func TestEnvelopeRoundTripKeepsBytes(t *testing.T) {
	l := evidencetest.NewReady(t, "round trip")
	standard, err := evidence.Sign(&evidence.KeyEvent{
		EntryHeader: header(l, 6), Event: evidence.KeyVantageEnrolled,
		Key: evidence.VantageKey(evidencetest.Public(evidencetest.Key("v")), evidencetest.ID("v"), evidence.Operator),
	}, l.Key)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Payload    string
		Signatures []struct{ Sig string }
	}
	if err := json.Unmarshal(standard.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	urlSafe := strings.NewReplacer("+", "-", "/", "_")
	payload, sig := urlSafe.Replace(wire.Payload), urlSafe.Replace(wire.Signatures[0].Sig)
	if payload+sig == wire.Payload+wire.Signatures[0].Sig {
		t.Fatal("the fixture has no character that differs between the base64 alphabets")
	}
	for name, raw := range map[string]string{
		"padded":   "{\n  \"signatures\" : [ {\"sig\":\"" + sig + "\", \"extra\": [1]} ],\r\n\t\"payload\": \"" + payload + "\" , \"future\":{}, \"payloadType\":\"application\\/vnd.in-toto+json\"\n}\n",
		"unpadded": `{"signatures":[{"keyid":"","sig":"` + strings.TrimRight(sig, "=") + `"}],"payload":"` + strings.TrimRight(payload, "=") + `","payloadType":"application/vnd.in-toto+json"}`,
	} {
		t.Run(name, func(t *testing.T) {
			env, err := evidence.ParseEnvelope([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(env.Payload(), standard.Payload()) || !env.SignedBy(evidencetest.Public(l.Key)) {
				t.Error("the envelope is read differently from its standard form")
			}
			if string(env.Bytes()) != raw || env.Digest() != evidence.DigestOf([]byte(raw)) || env.Digest() == standard.Digest() {
				t.Error("the envelope bytes were not kept")
			}
			// Callers cannot reach the stored bytes.
			env.Bytes()[0], env.Payload()[0] = 'x', 'x'

			copied := *l
			copied.AppendEnvelope(env)
			data, err := copied.Pack(1, 0).Marshal()
			if err != nil {
				t.Fatal(err)
			}
			pack, err := evidence.ParsePack(data)
			if err != nil {
				t.Fatal(err)
			}
			if got := pack.Entries[5].Envelope; string(got) != raw || pack.Chain[5] != evidence.DigestOf([]byte(raw)) {
				t.Errorf("the pack carries %q", got)
			}
		})
	}
}

func header(l *evidencetest.Ledger, seq uint64) evidence.EntryHeader {
	_, prev := l.Head()
	return evidence.EntryHeader{
		Ledger:     evidence.Position{OrgID: l.OrgID, Seq: seq, PrevEntryHash: prev},
		RecordedAt: evidence.At(l.Now), Actor: evidence.SystemActor(),
	}
}

func TestParseEnvelopeRejects(t *testing.T) {
	deep := strings.Repeat("[", 200) + strings.Repeat("]", 200)
	var members strings.Builder
	for n := range 3000 {
		fmt.Fprintf(&members, `,"m%d":0`, n)
	}
	const sig = `"signatures":[{"sig":"AA=="}]`
	for name, raw := range map[string]string{
		"empty":                   ``,
		"not an object":           `[]`,
		"null":                    `null`,
		"trailing data":           `{"payload":"","payloadType":"t",` + sig + `} {}`,
		"payload missing":         `{"payloadType":"t",` + sig + `}`,
		"payload null":            `{"payload":null,"payloadType":"t",` + sig + `}`,
		"payloadType missing":     `{"payload":"",` + sig + `}`,
		"signatures missing":      `{"payload":"","payloadType":"t"}`,
		"no signature":            `{"payload":"","payloadType":"t","signatures":[]}`,
		"sig missing":             `{"payload":"","payloadType":"t","signatures":[{"keyid":"x"}]}`,
		"too many signatures":     `{"payload":"","payloadType":"t","signatures":[` + strings.Repeat(`{"sig":""},`, 16) + `{"sig":""}]}`,
		"member name in capitals": `{"Payload":"","payloadType":"t",` + sig + `}`,
		"payload twice":           `{"payload":"","payload":"","payloadType":"t",` + sig + `}`,
		"mixed base64 alphabets":  `{"payload":"-_+/","payloadType":"t",` + sig + `}`,
		"line break in base64":    `{"payload":"AA\nAA","payloadType":"t",` + sig + `}`,
		"invalid base64":          `{"payload":"A","payloadType":"t",` + sig + `}`,
		"invalid UTF-8":           "{\"payload\":\"\",\"payloadType\":\"\xff\"," + sig + `}`,
		"deep nesting":            `{"x":` + deep + `,"payload":"","payloadType":"t",` + sig + `}`,
		"very many members":       `{"payload":"","payloadType":"t",` + sig + members.String() + `}`,
		"too large":               `{"payload":"` + strings.Repeat("A", evidence.MaxEnvelopeBytes) + `","payloadType":"t",` + sig + `}`,
	} {
		if _, err := evidence.ParseEnvelope([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := evidence.ParseEnvelope([]byte(`{"payload":"","payloadType":"t",` + sig + `}`)); err != nil {
		t.Errorf("the control case was rejected: %v", err)
	}
}

// Every envelope of the full scenario, statements of every type included, is accepted by the DSSE
// implementation of the DSSE authors, and its payload by the Go module of the in-toto attestation project.
func TestInteroperability(t *testing.T) {
	l, m := evidencetest.FullScenario(t)
	verifierFor := func(key ed25519.PrivateKey) dsse.Verifier {
		pub := evidencetest.Public(key)
		v, err := signerverifier.NewED25519SignerVerifierFromSSLibKey(&signerverifier.SSLibKey{
			KeyID: evidence.Fingerprint(pub).String(), KeyType: "ed25519", Scheme: "ed25519",
			KeyVal: signerverifier.KeyVal{Public: hex.EncodeToString(pub)},
		})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	types := map[string]bool{}
	accept := func(what string, raw []byte, keys ...ed25519.PrivateKey) {
		t.Helper()
		var env dsse.Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		var verifiers []dsse.Verifier
		for _, k := range keys {
			verifiers = append(verifiers, verifierFor(k))
		}
		ev, err := dsse.NewMultiEnvelopeVerifier(len(keys), verifiers...)
		if err != nil {
			t.Fatal(err)
		}
		_, payload, err := ev.VerifyAndDecode(context.Background(), &env)
		if err != nil {
			t.Fatalf("%s: go-securesystemslib rejects the envelope: %v", what, err)
		}
		if env.PayloadType != "application/vnd.in-toto+json" {
			t.Errorf("%s: payload type %q", what, env.PayloadType)
		}
		var statement intoto.Statement
		if err := protojson.Unmarshal(payload, &statement); err != nil {
			t.Fatalf("%s: the in-toto module cannot read the statement: %v", what, err)
		}
		if err := statement.Validate(); err != nil {
			t.Errorf("%s: the in-toto module rejects the statement: %v", what, err)
		}
		if statement.GetType() != intoto.StatementTypeUri {
			t.Errorf("%s: statement type %q", what, statement.GetType())
		}
		types[statement.GetPredicateType()] = true
	}
	first := evidencetest.Key("acme ledger 1")
	for i, env := range l.Entries {
		seq := uint64(i + 1)
		switch what := fmt.Sprintf("entry %d", seq); {
		case seq < m.Rotation:
			accept(what, env.Bytes(), first)
		case seq == m.Rotation:
			accept(what, env.Bytes(), first, l.Key)
		default:
			accept(what, env.Bytes(), l.Key)
		}
	}
	accept("checkpoint", l.Checkpoint().Bytes(), l.Key)
	for d, raw := range l.Observations {
		p, err := evidence.ParseEnvelope(raw)
		if err != nil {
			t.Fatal(err)
		}
		s, err := p.Statement()
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range l.Vantages {
			if v.ID == s.(*evidence.Observation).VantageID {
				accept("observation "+d.String(), raw, v.Key)
			}
		}
	}
	if len(types) != 7 {
		t.Errorf("%d predicate types were tried, want all 7: %v", len(types), types)
	}

	// The other direction: we accept what their signer makes.
	signer, err := signerverifier.NewED25519SignerVerifierFromSSLibKey(&signerverifier.SSLibKey{
		KeyID:  "any",
		KeyVal: signerverifier.KeyVal{Public: hex.EncodeToString(evidencetest.Public(first)), Private: hex.EncodeToString(first)},
	})
	if err != nil {
		t.Fatal(err)
	}
	es, err := dsse.NewEnvelopeSigner(signer)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := es.SignPayload(context.Background(), evidence.PayloadType, l.Entries[0].Payload())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(theirs)
	if err != nil {
		t.Fatal(err)
	}
	env, err := evidence.ParseEnvelope(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.Statement(); err != nil || !env.SignedBy(evidencetest.Public(first)) {
		t.Errorf("an envelope made by go-securesystemslib is rejected: %v", err)
	}
}

func TestSignedEnvelopeHasTheDocumentedForm(t *testing.T) {
	key := evidencetest.Key("a")
	env, err := evidence.SignEnvelope(evidence.PayloadType, []byte("{}"), key)
	if err != nil {
		t.Fatal(err)
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte("DSSEv1 28 application/vnd.in-toto+json 2 {}")))
	want := `{"payloadType":"application/vnd.in-toto+json","payload":"e30=","signatures":[{"keyid":"` +
		evidence.DigestOf(evidencetest.Public(key)).String() + `","sig":"` + sig + `"}]}`
	if got := string(env.Bytes()); got != want {
		t.Errorf("envelope = %s\nwant       %s", got, want)
	}
}
