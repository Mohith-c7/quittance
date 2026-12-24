// Package evidence implements the formats of docs/architecture/evidence-spec.md: DSSE envelopes, in-toto
// Statements and their predicates, the ledger hash chain and the evidence pack. It is pure: it opens no
// network connection and no database. Everything it parses is treated as hostile.
package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
	"uuid"
)

// Limits on input. They bound the memory that a hostile document can make the parser allocate.
const (
	// MaxEnvelopeBytes is the largest envelope that is signed or accepted.
	MaxEnvelopeBytes = 1 << 20
	// MaxPackBytes is the largest pack that is built or accepted.
	MaxPackBytes = 256 << 20
	// MaxLedgerEntries is the longest chain a pack can carry; the same number bounds its observations.
	MaxLedgerEntries = 1 << 20

	maxDepth         = 32
	maxMembers       = 1024
	maxArrayElements = 4096
	maxSignatures    = 16
)

// Digest is a SHA-256 value, written as 64 lowercase hexadecimal characters.
type Digest [sha256.Size]byte

// DigestOf returns the SHA-256 of b.
func DigestOf(b []byte) Digest { return sha256.Sum256(b) }

// ParseDigest reads the canonical text form.
func ParseDigest(s string) (Digest, error) {
	var d Digest
	return d, d.UnmarshalText([]byte(s))
}

func (d Digest) String() string               { return hex.EncodeToString(d[:]) }
func (d Digest) IsZero() bool                 { return d == Digest{} }
func (d Digest) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Digest) UnmarshalText(b []byte) error {
	if len(b) != 2*len(d) || bytes.ContainsAny(b, "ABCDEF") {
		return errors.New("a SHA-256 value must be 64 lowercase hexadecimal characters")
	}
	if _, err := hex.Decode(d[:], b); err != nil {
		return errors.New("a SHA-256 value must be 64 lowercase hexadecimal characters")
	}
	return nil
}

// ID is a UUID that is read and written only in the canonical lowercase form.
type ID uuid.UUID

// ParseID reads the canonical text form.
func ParseID(s string) (ID, error) {
	var id ID
	return id, id.UnmarshalText([]byte(s))
}

func (id ID) String() string               { return uuid.UUID(id).String() }
func (id ID) IsZero() bool                 { return id == ID{} }
func (id ID) MarshalText() ([]byte, error) { return []byte(id.String()), nil }

func (id *ID) UnmarshalText(b []byte) error {
	u, err := uuid.Parse(string(b))
	if err != nil || u.String() != string(b) {
		return errors.New("an identifier must be a UUID in canonical lowercase form")
	}
	*id = ID(u)
	return nil
}

// Time is an instant that is read and written only as RFC 3339 in UTC with a Z suffix.
type Time struct{ t time.Time }

// At converts t to UTC and drops its monotonic clock reading.
func At(t time.Time) Time { return Time{t.Round(0).UTC()} }

// Time returns the instant in UTC.
func (t Time) Time() time.Time { return t.t }
func (t Time) IsZero() bool    { return t.t.IsZero() }
func (t Time) String() string  { return t.t.Format(time.RFC3339Nano) }

func (t Time) MarshalText() ([]byte, error) { return t.t.MarshalText() }

func (t *Time) UnmarshalText(b []byte) error {
	if !bytes.HasSuffix(b, []byte("Z")) {
		return errors.New("a time must be in UTC with a Z suffix")
	}
	return t.t.UnmarshalText(b)
}

// Base64 is binary data. It is written with the standard alphabet and padding; the URL-safe alphabet is
// accepted too, as DSSE requires of verifiers, and padding may be missing.
type Base64 []byte

func (b Base64) MarshalText() ([]byte, error) {
	return base64.StdEncoding.AppendEncode(nil, b), nil
}

func (b *Base64) UnmarshalText(text []byte) error {
	s := string(text)
	// Go's decoder skips line breaks; JSON base64 members have none.
	if strings.ContainsAny(s, "\r\n") {
		return errors.New("invalid base64: line break")
	}
	enc := base64.RawStdEncoding
	if strings.ContainsAny(s, "-_") {
		enc = base64.RawURLEncoding
	}
	if strings.HasSuffix(s, "=") {
		enc = enc.WithPadding(base64.StdPadding)
	}
	decoded, err := enc.DecodeString(s)
	if err != nil {
		return fmt.Errorf("invalid base64: %w", err)
	}
	*b = decoded
	return nil
}

// checkStructure rejects JSON that would be expensive to decode: deep nesting, objects with very many
// members, arrays with more than maxElements elements. It allocates nothing that grows with the input.
func checkStructure(data []byte, maxElements int64) error {
	// Duplicate names are found by the real decoder, which remembers names; the limit here comes first.
	dec := jsontext.NewDecoder(bytes.NewBuffer(data), jsontext.AllowDuplicateNames(true))
	for {
		if _, err := dec.ReadToken(); err != nil {
			return fmt.Errorf("invalid JSON: %w", err)
		}
		depth := dec.StackDepth()
		if depth == 0 {
			return nil // one complete value; the real decoder rejects anything after it
		}
		if depth > maxDepth {
			return fmt.Errorf("JSON is nested more than %d levels deep", maxDepth)
		}
		kind, n := dec.StackIndex(depth)
		if kind == jsontext.KindBeginObject && n > 2*maxMembers {
			return fmt.Errorf("a JSON object has more than %d members", maxMembers)
		}
		if kind == jsontext.KindBeginArray && n > maxElements {
			return fmt.Errorf("a JSON array has more than %d elements", maxElements)
		}
	}
}

// decode reads one JSON document into out, a pointer to a struct. Unknown members are ignored. Duplicate
// member names, invalid UTF-8, wrong types and missing members are errors. A member is required unless its
// field is marked omitzero.
func decode(data []byte, out any, maxElements int64) error {
	if err := checkStructure(data, maxElements); err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return checkPresent(data, reflect.TypeOf(out).Elem(), "")
}

var textMarshaler = reflect.TypeFor[interface{ MarshalText() ([]byte, error) }]()
var jsonMarshaler = reflect.TypeFor[interface{ MarshalJSON() ([]byte, error) }]()

func checkPresent(raw jsontext.Value, t reflect.Type, path string) error {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Implements(textMarshaler) || t.Implements(jsonMarshaler) {
		return nil
	}
	switch t.Kind() {
	case reflect.Slice:
		if elem := t.Elem(); elem.Kind() != reflect.Struct || elem.Implements(textMarshaler) {
			return nil
		}
		var elems []jsontext.Value
		if err := json.Unmarshal(raw, &elems); err != nil {
			return err
		}
		for i, e := range elems {
			if err := checkPresent(e, t.Elem(), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		var members map[string]jsontext.Value
		if err := json.Unmarshal(raw, &members); err != nil {
			return err
		}
		if path != "" {
			path += "."
		}
		return checkMembers(members, t, path)
	}
	return nil
}

func checkMembers(members map[string]jsontext.Value, t reflect.Type, prefix string) error {
	for f := range t.Fields() {
		if f.Anonymous {
			if err := checkMembers(members, f.Type, prefix); err != nil {
				return err
			}
			continue
		}
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		raw, ok := members[name]
		if !ok || raw.Kind() == jsontext.KindNull {
			if options != "omitzero" {
				return fmt.Errorf("member %s%s is missing", prefix, name)
			}
			continue
		}
		if err := checkPresent(raw, f.Type, prefix+name); err != nil {
			return err
		}
	}
	return nil
}
