// Package policy owns the policy of each organisation: how verdicts and closures are decided, how long things may
// take, and how much traffic the organisation may cause. Every change is an entry of the ledger.
//
// Whoever needs the policy to decide something that the ledger records reads it with Get after taking the lock of the
// ledger. It is then the policy of the latest policy-event before the new entry, as the verifier demands.
package policy

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
)

// Quotas bound what an organisation can make the installation do. They are not evidence.
type Quotas struct {
	MaxHostnames    int64 `json:"maxHostnames"`
	MaxOpenCases    int64 `json:"maxOpenCases"`
	MaxPendingRuns  int64 `json:"maxPendingRuns"`
	MaxRunsPerHour  int64 `json:"maxRunsPerHour"`
	MinCheckSpacing int64 `json:"minCheckSpacingSeconds"`
}

// Settings is everything that an admin can set.
type Settings struct {
	// Policy is the part that is signed.
	Policy evidence.Policy
	Quotas Quotas
}

// Current is the policy in force.
type Current struct {
	Settings
	// Version is the ledger entry that put it in force.
	Version   uint64
	ChangedAt time.Time
}

const (
	hour = 60 * 60
	day  = 24 * hour
)

// Default is the policy of a new organisation. docs/decisions/0008-ledger-and-policy.md gives the reasons for each value.
func Default() Settings {
	return Settings{
		Policy: evidence.Policy{
			QuorumM: 2, QuorumN: 3,
			ClosureK: 3, ClosureMinIntervalSeconds: hour,
			VerificationWindowSeconds: 7 * day,
			RecheckIntervalSeconds:    day,
			ProofValiditySeconds:      30 * day,
			FourEyes:                  true,
			SLADays:                   evidence.SLADays{Critical: 7, High: 14, Medium: 30, Low: 90},
		},
		Quotas: Quotas{MaxHostnames: 500, MaxOpenCases: 10_000, MaxPendingRuns: 1_000, MaxRunsPerHour: 600, MinCheckSpacing: 60},
	}
}

// Problem says what is wrong with one setting. Field is its name in the API.
type Problem struct{ Field, Message string }

// setting describes a number that can be set, and its limits.
type setting struct {
	name             string
	value            int64
	minimum, maximum int64
}

// numbers lists every numeric setting. The limits are those of the server and narrower than what the verifier accepts.
// The upper limits of the quotas are fixed, because an admin sets the quotas of their own organisation, while others pay
// for the traffic.
func (s Settings) numbers() []setting {
	p, q := s.Policy, s.Quotas
	return []setting{
		{"policy.quorumM", int64(p.QuorumM), 1, 25},
		{"policy.quorumN", int64(p.QuorumN), 1, 25},
		{"policy.closureK", int64(p.ClosureK), 1, 100},
		{"policy.closureMinIntervalSeconds", p.ClosureMinIntervalSeconds, 0, 30 * day},
		{"policy.verificationWindowSeconds", p.VerificationWindowSeconds, hour, 365 * day},
		{"policy.recheckIntervalSeconds", p.RecheckIntervalSeconds, hour, 90 * day},
		{"policy.proofValiditySeconds", p.ProofValiditySeconds, 2 * day, evidence.MaxProofValiditySeconds},
		{"policy.slaDays.critical", int64(p.SLADays.Critical), 1, 3650},
		{"policy.slaDays.high", int64(p.SLADays.High), 1, 3650},
		{"policy.slaDays.medium", int64(p.SLADays.Medium), 1, 3650},
		{"policy.slaDays.low", int64(p.SLADays.Low), 1, 3650},
		{"quotas.maxHostnames", q.MaxHostnames, 1, 10_000},
		{"quotas.maxOpenCases", q.MaxOpenCases, 1, 100_000},
		{"quotas.maxPendingRuns", q.MaxPendingRuns, 1, 10_000},
		{"quotas.maxRunsPerHour", q.MaxRunsPerHour, 1, 6_000},
		{"quotas.minCheckSpacingSeconds", q.MinCheckSpacing, 10, day},
	}
}

// Validate returns everything that is wrong. evidence.Policy.Validate, which the verifier uses too, has the last word on
// the signed part.
func (s Settings) Validate() []Problem {
	var problems []Problem
	for _, n := range s.numbers() {
		if n.value < n.minimum || n.value > n.maximum {
			problems = append(problems, Problem{n.name, fmt.Sprintf("Must be a number from %d to %d.", n.minimum, n.maximum)})
		}
	}
	if len(problems) > 0 {
		return problems
	}
	p := s.Policy
	if err := p.Quorum().Validate(); err != nil {
		return []Problem{{"policy.quorumM", fmt.Sprintf("Must be more than half of quorumN and at most quorumN, which is %d.", p.QuorumN)}}
	}
	if p.ClosureMinIntervalSeconds >= p.VerificationWindowSeconds {
		return []Problem{{"policy.verificationWindowSeconds", "Must be longer than closureMinIntervalSeconds, or no fix could ever be verified."}}
	}
	// The clean runs are checks of one hostname, so the spacing lies between each two of them.
	if least := int64(p.ClosureK-1) * s.Quotas.MinCheckSpacing; least >= p.VerificationWindowSeconds {
		return []Problem{{"policy.verificationWindowSeconds", fmt.Sprintf(
			"Must be longer than %d seconds, which closureK runs with minCheckSpacingSeconds between them take, or no fix could ever be verified.", least)}}
	}
	if err := p.Validate(); err != nil {
		return []Problem{{"policy", "Is not valid: " + err.Error() + "."}}
	}
	return nil
}

// changes names every setting that differs, with the old and the new value.
func (s Settings) changes(next Settings) map[string]string {
	out := map[string]string{}
	after := next.numbers()
	for i, before := range s.numbers() {
		if before.value != after[i].value {
			out[before.name] = strconv.FormatInt(before.value, 10) + " -> " + strconv.FormatInt(after[i].value, 10)
		}
	}
	if s.Policy.FourEyes != next.Policy.FourEyes {
		out["policy.fourEyes"] = fmt.Sprintf("%t -> %t", s.Policy.FourEyes, next.Policy.FourEyes)
	}
	return out
}

// RunningWork says what a change applies to. The API returns it, and the packages that do this work follow it.
func RunningWork() []string {
	return []string{
		"A verification that has started keeps the quorum, the number of clean runs, the minimum interval and the window that were in force when the fix was claimed.",
		"A run that has been created keeps the quorum that it was created under.",
		"A closed case keeps the time of its next re-check; the new interval counts from that re-check on.",
		"An ownership proof keeps its end; the new validity applies when it is renewed.",
		"An action that has been proposed keeps the four-eyes setting that it was proposed under.",
		"A case keeps the due date that it has.",
		"Quotas apply at once to whatever is added or started. Nothing that exists is removed or stopped.",
	}
}

var (
	// ErrVersion means that somebody else has changed the policy since the caller read it.
	ErrVersion = errors.New("the policy has been changed since")
	// ErrInvalid means that the settings do not pass Validate.
	ErrInvalid = errors.New("the policy is not valid")
)

func event(s Settings) ledger.Build {
	return func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
		return &evidence.PolicyEvent{EntryHeader: h, Event: evidence.PolicySet, Policy: s.Policy}, nil
	}
}
