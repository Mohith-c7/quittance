package evidence

import (
	"crypto/ed25519"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
)

const (
	// StatementType is the _type of an in-toto Statement v1.
	StatementType = "https://in-toto.io/Statement/v1"

	predicateBase = "https://github.com/Mohith-c7/quittance/attestation/"

	TypeObservation    = predicateBase + "observation/v0.1"
	TypeOwnershipProof = predicateBase + "ownership-proof/v0.1"
	TypeCaseEvent      = predicateBase + "case-event/v0.1"
	TypeActionEvent    = predicateBase + "action-event/v0.1"
	TypeKeyEvent       = predicateBase + "key-event/v0.1"
	TypePolicyEvent    = predicateBase + "policy-event/v0.1"
	TypeCheckpoint     = predicateBase + "ledger-checkpoint/v0.1"
)

// Subject is what a Statement is about.
type Subject struct {
	Name   string
	Digest Digest
}

// Predicate is the typed content of a Statement. Validate checks the form of the content; whether it
// follows from the evidence is the business of the rules package.
type Predicate interface {
	PredicateType() string
	Subject() Subject
	Validate() error
}

// LedgerPredicate is a predicate that is recorded as a ledger entry.
type LedgerPredicate interface {
	Predicate
	Header() *EntryHeader
}

// subjectSetter is implemented by predicates that keep part of their content in the subject.
type subjectSetter interface{ setSubject(Subject) }

func nameSubject(name string) Subject { return Subject{Name: name, Digest: DigestOf([]byte(name))} }

type wireStatement struct {
	Type          string         `json:"_type"`
	Subject       []wireSubject  `json:"subject"`
	PredicateType string         `json:"predicateType"`
	Predicate     jsontext.Value `json:"predicate"`
}

type wireSubject struct {
	Name   string    `json:"name"`
	Digest digestSet `json:"digest"`
}

// digestSet is an in-toto DigestSet; other algorithms are allowed and ignored.
type digestSet struct {
	SHA256 Digest `json:"sha256"`
}

// MarshalStatement validates p and encodes it as a compact in-toto Statement.
func MarshalStatement(p Predicate) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", shortType(p.PredicateType()), err)
	}
	body, err := json.Marshal(p, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("encode predicate: %w", err)
	}
	s := p.Subject()
	out, err := json.Marshal(wireStatement{
		Type:          StatementType,
		Subject:       []wireSubject{{Name: s.Name, Digest: digestSet{s.Digest}}},
		PredicateType: p.PredicateType(),
		Predicate:     body,
	})
	if err != nil {
		return nil, fmt.Errorf("encode statement: %w", err)
	}
	return out, nil
}

// Sign makes the envelope for p. It is the only way this module creates evidence.
func Sign(p Predicate, keys ...ed25519.PrivateKey) (*Envelope, error) {
	payload, err := MarshalStatement(p)
	if err != nil {
		return nil, err
	}
	env, err := SignEnvelope(PayloadType, payload, keys...)
	if err != nil {
		return nil, err
	}
	// Whatever is signed must be readable again: a statement that no verifier accepts is worse than none.
	if _, err := env.Statement(); err != nil {
		return nil, fmt.Errorf("the new statement cannot be read back: %w", err)
	}
	return env, nil
}

// ParseStatement decodes and validates a Statement with one of the predicates of this package.
func ParseStatement(payload []byte) (Predicate, error) {
	if len(payload) > MaxEnvelopeBytes {
		return nil, fmt.Errorf("statement is larger than %d bytes", MaxEnvelopeBytes)
	}
	var wire wireStatement
	if err := decode(payload, &wire, maxArrayElements); err != nil {
		return nil, fmt.Errorf("statement: %w", err)
	}
	if wire.Type != StatementType {
		return nil, fmt.Errorf("statement type is %q, want %q", wire.Type, StatementType)
	}
	if len(wire.Subject) != 1 {
		return nil, fmt.Errorf("statement has %d subjects, want exactly one", len(wire.Subject))
	}
	var p Predicate
	switch wire.PredicateType {
	case TypeObservation:
		p = new(Observation)
	case TypeOwnershipProof:
		p = new(OwnershipProof)
	case TypeCaseEvent:
		p = new(CaseEvent)
	case TypeActionEvent:
		p = new(ActionEvent)
	case TypeKeyEvent:
		p = new(KeyEvent)
	case TypePolicyEvent:
		p = new(PolicyEvent)
	case TypeCheckpoint:
		p = new(Checkpoint)
	default:
		return nil, fmt.Errorf("unknown predicate type %q", wire.PredicateType)
	}
	short := shortType(wire.PredicateType)
	if err := decode(wire.Predicate, p, maxArrayElements); err != nil {
		return nil, fmt.Errorf("%s: %w", short, err)
	}
	subject := Subject{Name: wire.Subject[0].Name, Digest: wire.Subject[0].Digest.SHA256}
	if s, ok := p.(subjectSetter); ok {
		s.setSubject(subject)
	}
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", short, err)
	}
	if want := p.Subject(); subject != want {
		if subject.Name != want.Name {
			return nil, fmt.Errorf("%s: subject is %q, want %q", short, subject.Name, want.Name)
		}
		return nil, fmt.Errorf("%s: subject digest does not match the subject name", short)
	}
	return p, nil
}

func shortType(predicateType string) string {
	s := predicateType
	if len(s) > len(predicateBase) {
		s = s[len(predicateBase):]
	}
	return s
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func require(ok bool, message string) error {
	if ok {
		return nil
	}
	return errors.New(message)
}
