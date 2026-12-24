package evidence

import (
	"crypto/sha256"
	"encoding/binary"
)

const entryHashDomain = "quittance-ledger-entry-v1\x00"

// EntryHash is the hash of the ledger entry at seq. prev is the hash of the entry before it, or the zero
// Digest for the first entry. It covers the digest of the envelope, not the envelope, so that a chain can be
// recomputed from digests alone.
func EntryHash(orgID ID, seq uint64, prev, envelope Digest) Digest {
	b := make([]byte, 0, len(entryHashDomain)+16+8+2*sha256.Size)
	b = append(b, entryHashDomain...)
	b = append(b, orgID[:]...)
	b = binary.BigEndian.AppendUint64(b, seq)
	b = append(b, prev[:]...)
	b = append(b, envelope[:]...)
	return sha256.Sum256(b)
}
