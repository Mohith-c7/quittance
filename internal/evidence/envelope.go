package evidence

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// PayloadType is the DSSE payload type of an in-toto Statement in JSON.
const PayloadType = "application/vnd.in-toto+json"

// PAE is the DSSE pre-authentication encoding: the bytes that a signature covers.
func PAE(payloadType string, payload []byte) []byte {
	b := make([]byte, 0, len(payloadType)+len(payload)+48)
	b = append(b, "DSSEv1 "...)
	b = strconv.AppendInt(b, int64(len(payloadType)), 10)
	b = append(b, ' ')
	b = append(b, payloadType...)
	b = append(b, ' ')
	b = strconv.AppendInt(b, int64(len(payload)), 10)
	b = append(b, ' ')
	return append(b, payload...)
}

// Fingerprint identifies a public key: the SHA-256 of its 32 raw bytes.
func Fingerprint(key ed25519.PublicKey) Digest { return DigestOf(key) }

// FormatFingerprint returns the form shown to people.
func FormatFingerprint(d Digest) string { return fingerprintPrefix + d.String() }

// ParseFingerprint reads that form, and also the 64 hexadecimal characters alone.
func ParseFingerprint(s string) (Digest, error) {
	return ParseDigest(strings.TrimPrefix(s, fingerprintPrefix))
}

const fingerprintPrefix = "ed25519:"

// Envelope is a DSSE envelope together with the exact bytes it was read from. The bytes are what is
// stored, exported and hashed; they are never produced again from the parsed members.
type Envelope struct {
	raw         []byte
	payloadType string
	payload     []byte
	signatures  [][]byte
}

type wireEnvelope struct {
	PayloadType string          `json:"payloadType"`
	Payload     Base64          `json:"payload"`
	Signatures  []wireSignature `json:"signatures"`
}

// wireSignature has no use for keyid when reading: it is an unauthenticated hint.
type wireSignature struct {
	KeyID string `json:"keyid,omitzero"`
	Sig   Base64 `json:"sig"`
}

// SignEnvelope signs payload with every key and returns the new envelope.
func SignEnvelope(payloadType string, payload []byte, keys ...ed25519.PrivateKey) (*Envelope, error) {
	if len(keys) == 0 {
		return nil, errors.New("an envelope needs at least one signing key")
	}
	wire := wireEnvelope{PayloadType: payloadType, Payload: payload}
	message := PAE(payloadType, payload)
	for _, key := range keys {
		if len(key) != ed25519.PrivateKeySize {
			return nil, errors.New("signing key has the wrong length")
		}
		wire.Signatures = append(wire.Signatures, wireSignature{
			KeyID: Fingerprint(key.Public().(ed25519.PublicKey)).String(),
			Sig:   ed25519.Sign(key, message),
		})
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, fmt.Errorf("encode envelope: %w", err)
	}
	return ParseEnvelope(raw)
}

// ParseEnvelope decodes an envelope and keeps a copy of its exact bytes. It verifies no signature.
func ParseEnvelope(raw []byte) (*Envelope, error) {
	if len(raw) > MaxEnvelopeBytes {
		return nil, fmt.Errorf("envelope is larger than %d bytes", MaxEnvelopeBytes)
	}
	var wire wireEnvelope
	if err := decode(raw, &wire, maxArrayElements); err != nil {
		return nil, fmt.Errorf("envelope: %w", err)
	}
	if n := len(wire.Signatures); n == 0 || n > maxSignatures {
		return nil, fmt.Errorf("envelope has %d signatures, want 1 to %d", n, maxSignatures)
	}
	env := &Envelope{raw: bytes.Clone(raw), payloadType: wire.PayloadType, payload: wire.Payload}
	for _, s := range wire.Signatures {
		env.signatures = append(env.signatures, s.Sig)
	}
	return env, nil
}

// Bytes returns the exact bytes of the envelope.
func (e *Envelope) Bytes() []byte { return bytes.Clone(e.raw) }

// Digest returns the SHA-256 of the exact bytes of the envelope.
func (e *Envelope) Digest() Digest { return DigestOf(e.raw) }

// PayloadType returns the payload type, which every signature covers.
func (e *Envelope) PayloadType() string { return e.payloadType }

// Payload returns the decoded payload: the same bytes that SignedBy verifies.
func (e *Envelope) Payload() []byte { return bytes.Clone(e.payload) }

// SignedBy reports whether every one of keys made a valid signature on the envelope. The keys must be
// distinct: two signatures by one key count once. Signatures by other keys are ignored, as DSSE specifies.
func (e *Envelope) SignedBy(keys ...ed25519.PublicKey) bool {
	message := PAE(e.payloadType, e.payload)
	seen := map[string]bool{}
	for _, key := range keys {
		if len(key) != ed25519.PublicKeySize || seen[string(key)] {
			return false
		}
		seen[string(key)] = true
		valid := false
		for _, sig := range e.signatures {
			valid = valid || ed25519.Verify(key, message, sig)
		}
		if !valid {
			return false
		}
	}
	return len(keys) > 0
}

// Statement parses the payload as an in-toto Statement with one of the predicates of this package. The
// result is only as trustworthy as the signature that the caller verifies on the same envelope.
func (e *Envelope) Statement() (Predicate, error) {
	if e.payloadType != PayloadType {
		return nil, fmt.Errorf("payload type is %q, want %q", e.payloadType, PayloadType)
	}
	return ParseStatement(e.payload)
}
