package vantage

import (
	"crypto/ed25519"
	"encoding/json"
	"slices"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// The protocol under /vantage/v1. docs/api/openapi.yaml documents it. A signed observation is sent as the envelope itself.

const (
	pathChallenges   = "/vantage/v1/enrolment-challenges"
	pathEnrolments   = "/vantage/v1/enrolments"
	pathLeases       = "/vantage/v1/leases"
	pathLeaseReturns = "/vantage/v1/lease-returns"
	pathObservations = "/vantage/v1/observations"
)

// Problem codes that the program of a vantage point acts on. Those of a refused observation are checks.RefusalCode.
const (
	codeTokenInvalid = "enrolment_token_invalid"
	codeProofInvalid = "enrolment_proof_invalid"
	codeKeyUsed      = "vantage_key_used"
	codeNameTaken    = "vantage_name_taken"
	codeBuiltIn      = "built_in_vantage"
	codeClock        = "clock_out_of_bounds"
)

type challengeRequest struct {
	Token string `json:"token"`
}

type challengeResponse struct {
	Challenge evidence.Base64 `json:"challenge"`
	ExpiresAt time.Time       `json:"expiresAt"`
}

type enrolmentRequest struct {
	Token     string          `json:"token"`
	PublicKey evidence.Base64 `json:"publicKey"`
	Signature evidence.Base64 `json:"signature"`
}

type enrolmentResponse struct {
	VantageID  uuid.UUID `json:"vantageId"`
	Name       string    `json:"name"`
	Credential string    `json:"credential"`
}

type leaseRequest struct {
	Clock           time.Time `json:"clock"`
	AgentVersion    string    `json:"agentVersion"`
	AddressFamilies []string  `json:"addressFamilies"`
	Busy            bool      `json:"busy,omitempty"`
}

type leaseResponse struct {
	Job *leasedJob `json:"job,omitempty"`
}

type leasedJob struct {
	ID             uuid.UUID       `json:"id"`
	RunID          uuid.UUID       `json:"runId"`
	OrganizationID uuid.UUID       `json:"organizationId"`
	VantageID      uuid.UUID       `json:"vantageId"`
	Recipe         evidence.Recipe `json:"recipe"`
	Params         json.RawMessage `json:"params"`
	Target         string          `json:"target"`
	Attempt        int             `json:"attempt"`
	LeaseExpiresAt time.Time       `json:"leaseExpiresAt"`
}

type leaseReturn struct {
	OrganizationID uuid.UUID `json:"organizationId"`
	JobID          uuid.UUID `json:"jobId"`
	Attempt        int       `json:"attempt"`
}

// enrolmentMessage is what a new vantage point signs to show that it has the private key. It begins with a text of its own, so
// the signature is good for nothing else: an observation is signed as "DSSEv1 ...". The hash ties it to one token.
func enrolmentMessage(challenge []byte, token string, key ed25519.PublicKey) []byte {
	return slices.Concat([]byte("quittance-vantage-enrolment-v1\x00"), challenge, hashSecret(token), key)
}
