package main

import (
	"fmt"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/packs"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// verifyPack is `quittance verify --trusted-key`, with which the server checks every pack before it keeps it and before it
// gives it out.
func verifyPack(pack []byte, trusted evidence.Digest) (packs.Contents, error) {
	result, err := verifier.Verify(pack, verifier.Options{TrustedKey: &trusted})
	if err != nil {
		return packs.Contents{}, err
	}
	if result.Status != verifier.Verified {
		return packs.Contents{}, fmt.Errorf("the result is %q", result.Status)
	}
	return packs.Contents{OrgID: result.OrgID, FromSeq: result.FromSeq, ToSeq: result.ToSeq, HeadSeq: result.HeadSeq}, nil
}
