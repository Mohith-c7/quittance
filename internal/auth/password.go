package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/Mohith-c7/quittance/internal/httpx"
)

// Length limits of a password in characters. There are no rules about its composition.
const (
	MinPasswordLength = 12
	MaxPasswordLength = 256
)

// CheckPassword records an error for field unless the password satisfies the policy.
func CheckPassword(v *httpx.Validator, field, password string) {
	n := utf8.RuneCountInString(password)
	v.Check(n >= MinPasswordLength && n <= MaxPasswordLength, field,
		fmt.Sprintf("Must have %d to %d characters.", MinPasswordLength, MaxPasswordLength))
}

// HashParams are the costs of Argon2id.
type HashParams struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
}

// ProductionHashParams exceed both Argon2id minimums of the OWASP Password Storage Cheat Sheet that they
// can be compared with: 46 MiB with one iteration, and 19 MiB with two.
var ProductionHashParams = HashParams{MemoryKiB: 46 * 1024, Iterations: 2, Parallelism: 1}

const (
	saltLength = 16
	hashLength = 32

	// maxConcurrentHashes bounds the memory that a burst of sign-ins can take.
	maxConcurrentHashes = 4
)

// Hasher hashes and verifies passwords.
type Hasher struct {
	params HashParams
	slots  chan struct{}
	// decoy is compared with when there is no account, so that the answer takes as long as with one.
	decoy string
}

// NewHasher returns a hasher. Only tests have a reason for parameters other than ProductionHashParams.
func NewHasher(p HashParams) *Hasher {
	h := &Hasher{params: p, slots: make(chan struct{}, maxConcurrentHashes)}
	h.decoy = h.encode(rand.Text())
	return h
}

// Hash returns the password's hash in the PHC string format.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()
	return h.encode(password), nil
}

func (h *Hasher) encode(password string) string {
	salt := make([]byte, saltLength)
	rand.Read(salt) // Never fails: it ends the program instead.
	key := argon2.IDKey([]byte(password), salt, h.params.Iterations, h.params.MemoryKiB, h.params.Parallelism, hashLength)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		h.params.MemoryKiB, h.params.Iterations, h.params.Parallelism, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// Verify reports whether the password belongs to the hash. An empty hash stands for an account that does
// not exist: the work is done all the same and the result is false.
func (h *Hasher) Verify(ctx context.Context, password, encoded string) (bool, error) {
	exists := encoded != ""
	if !exists {
		encoded = h.decoy
	}
	p, salt, want, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}
	if err := h.acquire(ctx); err != nil {
		return false, err
	}
	defer h.release()
	got := argon2.IDKey([]byte(password), salt, p.Iterations, p.MemoryKiB, p.Parallelism, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1 && exists, nil
}

func (h *Hasher) acquire(ctx context.Context) error {
	select {
	case h.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait to hash a password: %w", ctx.Err())
	}
}

func (h *Hasher) release() { <-h.slots }

var errBadHash = errors.New("stored password hash is not a supported Argon2id hash")

// decodeHash reads a PHC string. The bounds keep a damaged row from exhausting the server or making the
// argon2 package panic.
func decodeHash(encoded string) (p HashParams, salt, key []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return p, nil, nil, errBadHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.MemoryKiB, &p.Iterations, &p.Parallelism); err != nil ||
		parts[3] != fmt.Sprintf("m=%d,t=%d,p=%d", p.MemoryKiB, p.Iterations, p.Parallelism) {
		return p, nil, nil, errBadHash
	}
	salt, saltErr := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	key, keyErr := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if saltErr != nil || keyErr != nil ||
		p.MemoryKiB < 8 || p.MemoryKiB > 1<<20 || p.Iterations < 1 || p.Iterations > 64 || p.Parallelism < 1 ||
		len(salt) < 8 || len(salt) > 64 || len(key) < 16 || len(key) > 64 {
		return p, nil, nil, errBadHash
	}
	return p, salt, key, nil
}
