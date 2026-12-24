package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strings"
)

const (
	secretBytes = 32 // 256 bits.

	// apiKeyPrefix lets people and secret scanners recognise a key.
	apiKeyPrefix = "qtn_"
	// visiblePrefixLength is how much of a key stays readable. The rest still has 208 random bits.
	visiblePrefixLength = len(apiKeyPrefix) + 8
)

// NewToken returns 256 random bits in URL-safe base64.
func NewToken() string { return encodeToken(randomBytes()) }

func randomBytes() []byte {
	b := make([]byte, secretBytes)
	rand.Read(b) // Never fails: it ends the program instead.
	return b
}

func encodeToken(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// isToken reports whether s has the form of a value from NewToken.
func isToken(s string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil && len(b) == secretBytes && encodeToken(b) == s
}

// hashToken is what the database keeps of a token. A fast hash is enough for 256 random bits.
func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// EqualSecrets compares two secrets in a time that does not depend on their content or length.
func EqualSecrets(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func newAPIKeySecret() string { return apiKeyPrefix + NewToken() }

func isAPIKeySecret(s string) bool {
	token, ok := strings.CutPrefix(s, apiKeyPrefix)
	return ok && isToken(token)
}
