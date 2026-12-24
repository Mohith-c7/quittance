// Package secrets encrypts values at rest with AES-256-GCM under the installation's master key
// (ARCHITECTURE.md, section 5).
//
// Ciphertext format, version 1:
//
//	"v1" (2 bytes) || key id (8 bytes) || nonce (12 bytes, random) || AES-256-GCM ciphertext and 16-byte tag
//
// The associated data is the text "table|column|org_id|row_id". It binds a ciphertext to its place in the
// database: moved to another row, column or organisation, it no longer decrypts.
package secrets

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"uuid"
)

const (
	version    = "v1"
	keyIDSize  = 8
	headerSize = len(version) + keyIDSize
	keySize    = 32
)

// ErrWrongKey means that a value was encrypted under another master key.
var ErrWrongKey = errors.New("the value was encrypted under another master key")

// ErrDecrypt means that a value was changed, or does not belong to the given location.
var ErrDecrypt = errors.New("the value is damaged or belongs to another location")

// MasterKey encrypts and decrypts. It never shows the key when it is printed or logged.
type MasterKey struct {
	aead cipher.AEAD
	id   [keyIDSize]byte
}

// ParseMasterKey reads a key from standard base64. Surrounding white space is ignored, because a key read
// from a file usually ends with a line break. Errors do not repeat the value.
func ParseMasterKey(encoded string) (*MasterKey, error) {
	raw, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, errors.New("the master key is not valid base64")
	}
	if len(raw) != keySize {
		return nil, fmt.Errorf("the master key has %d bytes, need %d", len(raw), keySize)
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, fmt.Errorf("master key: %w", err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("master key: %w", err)
	}
	k := &MasterKey{aead: aead}
	// A one-way identifier: it tells keys apart and reveals nothing useful about a random key.
	sum := sha256.Sum256(append([]byte("quittance-master-key-id-v1\x00"), raw...))
	copy(k.id[:], sum[:])
	return k, nil
}

func (*MasterKey) String() string       { return "[master key]" }
func (*MasterKey) GoString() string     { return "[master key]" }
func (*MasterKey) LogValue() slog.Value { return slog.StringValue("[master key]") }

// Location is where a ciphertext is stored.
type Location struct {
	Table, Column string
	OrgID, RowID  uuid.UUID
}

func (l Location) associatedData() ([]byte, error) {
	for _, name := range []string{l.Table, l.Column} {
		// The separator cannot occur in a name, so two locations never give the same text.
		if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" {
			return nil, fmt.Errorf("%q is not a table or column name", name)
		}
	}
	return []byte(l.Table + "|" + l.Column + "|" + l.OrgID.String() + "|" + l.RowID.String()), nil
}

// Encrypt encrypts plaintext for the given location.
func (k *MasterKey) Encrypt(plaintext []byte, at Location) ([]byte, error) {
	ad, err := at.associatedData()
	if err != nil {
		return nil, err
	}
	out := append([]byte(version), k.id[:]...)
	return append(out, k.aead.Seal(nil, nil, plaintext, ad)...), nil
}

// Decrypt reverses Encrypt. It fails with ErrWrongKey or ErrDecrypt.
func (k *MasterKey) Decrypt(ciphertext []byte, at Location) ([]byte, error) {
	ad, err := at.associatedData()
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < headerSize+k.aead.Overhead() || !bytes.HasPrefix(ciphertext, []byte(version)) {
		return nil, ErrDecrypt
	}
	if !bytes.Equal(ciphertext[len(version):headerSize], k.id[:]) {
		return nil, ErrWrongKey
	}
	plaintext, err := k.aead.Open(nil, nil, ciphertext[headerSize:], ad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plaintext, nil
}
