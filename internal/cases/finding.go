// Package cases turns findings of outside sources into exposure cases. docs/architecture/finding-mapping.md is the
// specification. The files that read, normalise, map and fingerprint findings, and decide what a finding does to a
// case, are pure: internal/architecture_test.go lists them and what they may import.
package cases

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Sources of findings. A finding from the generic API has the source "api:<name>".
const (
	SourceManual = "manual"
	SourceNuclei = "nuclei"
)

// maxTextLength bounds the title, the rule id and the type of a finding, in characters.
const maxTextLength = 200

// Finding is all that is kept from a claim of an outside source.
type Finding struct {
	Source       string
	SourceRuleID string // nuclei: the template id; empty for manual findings
	Title        string
	Severity     evidence.Severity
	Target       Target
	// MatchedAt is the zero Location if the source did not say where it matched. A manual finding has one if the
	// analyst entered more than a host name.
	MatchedAt Location
	// ObservedAt is when the source says it saw the condition, or zero. Nothing relies on it.
	ObservedAt time.Time
	Type       string // nuclei: the protocol of the template
}

// NewManualFinding returns the finding that an analyst entered. The reason is empty if the target is accepted.
func NewManualFinding(target, title string, severity evidence.Severity, domains []string) (Finding, Reason) {
	location, reason := parseLocation(target)
	if reason != "" {
		return Finding{}, reason
	}
	owned, reason := ownedTarget(location.Host, domains)
	if reason != "" {
		return Finding{}, reason
	}
	if location.Scheme == "" && location.Port == 0 {
		location = Location{} // The target says it all.
	}
	return Finding{
		Source: SourceManual, Title: cleanText(title), Severity: ParseSeverity(string(severity)), Target: owned, MatchedAt: location,
	}, ""
}

// cleanText makes text of a source storable and shows it as what it is. PostgreSQL has no NUL in text, control
// characters and line separators have no business in a title, and invisible characters can reorder it on the screen
// or make two titles differ that look the same.
func cleanText(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), unicode.In(r, unicode.Zl, unicode.Zp):
			return ' '
		case isInvisible(r):
			return -1
		}
		return r
	}, s))
	count := 0
	for i := range s {
		if count == maxTextLength {
			return strings.TrimSpace(s[:i])
		}
		count++
	}
	return s
}

// severities is in ascending order.
var severities = []evidence.Severity{
	evidence.SeverityInfo, evidence.SeverityLow, evidence.SeverityMedium, evidence.SeverityHigh, evidence.SeverityCritical,
}

// ParseSeverity reads the severity that a source gives. Values it does not know become info.
func ParseSeverity(s string) evidence.Severity {
	if severity := evidence.Severity(strings.ToLower(strings.TrimSpace(s))); slices.Contains(severities, severity) {
		return severity
	}
	return evidence.SeverityInfo
}

// HighestSeverity returns the severity of a case whose findings have the given ones. Severity orders cases and sets
// their due date; it never affects verification.
func HighestSeverity(first evidence.Severity, others ...evidence.Severity) evidence.Severity {
	highest := ParseSeverity(string(first))
	for _, s := range others {
		if s = ParseSeverity(string(s)); slices.Index(severities, s) > slices.Index(severities, highest) {
			highest = s
		}
	}
	return highest
}
