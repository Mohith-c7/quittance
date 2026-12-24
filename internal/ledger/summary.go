package ledger

import (
	"fmt"
	"strings"
	"time"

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
			summary = "Ledger started with key " + key
		case evidence.KeyLedgerKeyRotated:
			summary = "Ledger key replaced; from the next entry on the key is " + key
		case evidence.KeyVantageEnrolled:
			summary = fmt.Sprintf("Vantage point %s (%s) enrolled with key %s", e.Key.VantageID, e.Key.OperatorClass, key)
		case evidence.KeyVantageRevoked:
			summary = fmt.Sprintf("Key %s of vantage point %s revoked", key, e.Key.VantageID)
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
		return string(e.Event), fmt.Sprintf("Ownership proof of %s: %s", e.Domain, words(e.Event))
	case *evidence.CaseEvent:
		summary = fmt.Sprintf("Case %s, %s: %s", e.CaseID, e.Hostname, words(e.Event))
		if e.To != "" {
			summary += "; now " + words(e.To)
		}
		return string(e.Event), summary
	case *evidence.ActionEvent:
		return string(e.Event), fmt.Sprintf("Action %s on %s: %s", e.ActionID, e.Hostname, words(e.Event))
	}
	return "", ""
}

func words[T ~string](code T) string { return strings.ReplaceAll(string(code), "_", " ") }

// span writes a whole number of days as days, and anything else as hours, minutes and seconds.
func span(seconds int64) string {
	const day = 24 * 60 * 60
	if seconds >= day && seconds%day == 0 {
		return fmt.Sprintf("%d d", seconds/day)
	}
	return (time.Duration(seconds) * time.Second).String()
}
