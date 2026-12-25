package ledger

import (
	"testing"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// The web app shows these sentences as they are, and web/src/test/ledger-answers.ts invents entries with the same ones.
func TestSentencesOfEntries(t *testing.T) {
	const host = "shop.example.com"
	verdict := func(outcome evidence.Outcome) *evidence.Verdict { return &evidence.Verdict{Verdict: outcome} }
	run := func(event evidence.CaseEventType, outcome evidence.Outcome) *evidence.CaseEvent {
		return &evidence.CaseEvent{Hostname: host, Event: event, Verdict: verdict(outcome)}
	}
	policy := &evidence.PolicyEvent{Event: "policy_set"}
	policy.Policy.QuorumM, policy.Policy.QuorumN, policy.Policy.ClosureK, policy.Policy.FourEyes = 2, 3, 3, true
	policy.Policy.ClosureMinIntervalSeconds, policy.Policy.VerificationWindowSeconds = 48*60*60, 7*24*60*60
	policy.Policy.RecheckIntervalSeconds, policy.Policy.ProofValiditySeconds = 90*60, 90
	policy.Policy.SLADays.Critical, policy.Policy.SLADays.High, policy.Policy.SLADays.Medium, policy.Policy.SLADays.Low = 7, 14, 30, 90
	for want, p := range map[string]evidence.LedgerPredicate{
		"Challenge issued for example.com":                                 &evidence.OwnershipProof{Domain: "example.com", Event: evidence.OwnershipIssued},
		"Proof of example.com verified":                                    &evidence.OwnershipProof{Domain: "example.com", Event: evidence.OwnershipVerified},
		"Proof of example.com renewed":                                     &evidence.OwnershipProof{Domain: "example.com", Event: evidence.OwnershipRenewed},
		"Proof of example.com failed":                                      &evidence.OwnershipProof{Domain: "example.com", Event: evidence.OwnershipFailed},
		"Case opened for shop.example.com":                                 &evidence.CaseEvent{Hostname: host, Event: evidence.CaseCreated, To: evidence.StateNew},
		"Another finding joined the case for shop.example.com":             &evidence.CaseEvent{Hostname: host, Event: evidence.CaseFindingAdded},
		"Exposure on shop.example.com reproduced":                          run(evidence.CaseReproductionVerdict, evidence.Exposed),
		"Exposure on shop.example.com not reproduced":                      run(evidence.CaseReproductionVerdict, evidence.NotExposed),
		"Reproduction run for shop.example.com could not tell":             run(evidence.CaseReproductionVerdict, evidence.Inconclusive),
		"Case for shop.example.com is now remediating":                     &evidence.CaseEvent{Hostname: host, Event: evidence.CaseStateChanged, To: evidence.StateRemediating},
		"Fix claimed for shop.example.com":                                 &evidence.CaseEvent{Hostname: host, Event: evidence.CaseFixClaimed, To: evidence.StateVerifying},
		"Verification run for shop.example.com still saw the exposure":     run(evidence.CaseVerificationRun, evidence.Exposed),
		"Verification run for shop.example.com was clean":                  run(evidence.CaseVerificationRun, evidence.NotExposed),
		"Verification run for shop.example.com could not tell":             run(evidence.CaseVerificationRun, evidence.Inconclusive),
		"Case for shop.example.com closed as verified":                     &evidence.CaseEvent{Hostname: host, Event: evidence.CaseClosedVerified, To: evidence.StateClosedVerified},
		"Re-check of shop.example.com was clean":                           run(evidence.CaseRecheckClean, evidence.NotExposed),
		"Exposure on shop.example.com is back, and its case is open again": run(evidence.CaseRegression, evidence.Exposed),
		"Checks of the closed case for shop.example.com stopped":           &evidence.CaseEvent{Hostname: host, Event: evidence.CaseWatchSuspended},
		"Policy set: quorum 2 of 3; 3 clean runs over at least 2 d; verification window 7 d; re-check every 90 min; ownership proofs valid for 90 s; " +
			"four eyes on; days to close: critical 7, high 14, medium 30, low 90": policy,
	} {
		if _, got := Describe(p); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
