package ledger

import (
	"fmt"
	"strings"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Describe says in plain words what an entry records, and names its event. It is made from the signed content each
// time, so it cannot say anything else.
func Describe(p evidence.LedgerPredicate) (event, summary string) {
	switch e := p.(type) {
	case *evidence.KeyEvent:
		key := evidence.FormatFingerprint(e.Key.Fingerprint)
		switch e.Event {
		case evidence.KeyGenesis:
			summary = "Ledger opened with key " + key
		case evidence.KeyLedgerKeyRotated:
			summary = "Ledger key replaced; from the next entry on the key is " + key
		case evidence.KeyVantageEnrolled:
			summary = "Vantage point enrolled with key " + key
		case evidence.KeyVantageRevoked:
			summary = "Vantage point revoked, whose key was " + key
		}
		return string(e.Event), summary
	case *evidence.PolicyEvent:
		p := e.Policy
		fourEyes := "off"
		if p.FourEyes {
			fourEyes = "on"
		}
		return string(e.Event), fmt.Sprintf(
			"Policy set: quorum %d of %d; %d clean runs over at least %s; verification window %s; re-check every %s; ownership proofs valid for %s; "+
				"four eyes %s; days to close: critical %d, high %d, medium %d, low %d",
			p.QuorumM, p.QuorumN, p.ClosureK, span(p.ClosureMinIntervalSeconds), span(p.VerificationWindowSeconds),
			span(p.RecheckIntervalSeconds), span(p.ProofValiditySeconds), fourEyes,
			p.SLADays.Critical, p.SLADays.High, p.SLADays.Medium, p.SLADays.Low)
	case *evidence.OwnershipProof:
		if e.Event == evidence.OwnershipIssued {
			return string(e.Event), "Challenge issued for " + e.Domain
		}
		return string(e.Event), fmt.Sprintf("Proof of %s %s", e.Domain, words(e.Event))
	case *evidence.CaseEvent:
		return string(e.Event), describeCase(e)
	case *evidence.ActionEvent:
		return string(e.Event), fmt.Sprintf("Action %s on %s: %s", e.ActionID, e.Hostname, words(e.Event))
	}
	return "", ""
}

// describeCase names the host, because a person knows it and not the id of the case. The statement has the id.
func describeCase(e *evidence.CaseEvent) string {
	verdict := func(exposed, notExposed, undecided string) string {
		text := undecided
		if e.Verdict != nil && e.Verdict.Verdict == evidence.Exposed {
			text = exposed
		} else if e.Verdict != nil && e.Verdict.Verdict == evidence.NotExposed {
			text = notExposed
		}
		return fmt.Sprintf(text, e.Hostname)
	}
	switch e.Event {
	case evidence.CaseCreated:
		return "Case opened for " + e.Hostname
	case evidence.CaseFindingAdded:
		return "Another finding joined the case for " + e.Hostname
	case evidence.CaseReproductionVerdict:
		return verdict("Exposure on %s reproduced", "Exposure on %s not reproduced", "Reproduction run for %s could not tell")
	case evidence.CaseStateChanged:
		return fmt.Sprintf("Case for %s is now %s", e.Hostname, words(e.To))
	case evidence.CaseFixClaimed:
		return "Fix claimed for " + e.Hostname
	case evidence.CaseVerificationRun:
		return verdict("Verification run for %s still saw the exposure", "Verification run for %s was clean", "Verification run for %s could not tell")
	case evidence.CaseClosedVerified:
		return fmt.Sprintf("Case for %s closed as verified", e.Hostname)
	case evidence.CaseRecheckClean:
		return fmt.Sprintf("Re-check of %s was clean", e.Hostname)
	case evidence.CaseRegression:
		return fmt.Sprintf("Exposure on %s is back, and its case is open again", e.Hostname)
	case evidence.CaseWatchSuspended:
		return fmt.Sprintf("Checks of the closed case for %s stopped", e.Hostname)
	case evidence.CaseWatchResumed:
		return fmt.Sprintf("Checks of the closed case for %s go on", e.Hostname)
	}
	return fmt.Sprintf("Case for %s: %s", e.Hostname, words(e.Event))
}

func words[T ~string](code T) string { return strings.ReplaceAll(string(code), "_", " ") }

// span writes a duration in the largest unit that leaves no rest.
func span(seconds int64) string {
	for _, unit := range []struct {
		name    string
		seconds int64
	}{{"d", 24 * 60 * 60}, {"h", 60 * 60}, {"min", 60}} {
		if seconds >= unit.seconds && seconds%unit.seconds == 0 {
			return fmt.Sprintf("%d %s", seconds/unit.seconds, unit.name)
		}
	}
	return fmt.Sprintf("%d s", seconds)
}
