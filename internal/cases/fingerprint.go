package cases

import (
	"encoding/binary"
	"strconv"
	"strings"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Fingerprint identifies the case that a finding belongs to (finding-mapping.md, section 5). Findings that lead to
// the same check of the same host name share a case, whatever their sources call them. Those that cannot be checked
// share one if source, rule, title and port agree: another port is another service, and a statement by a person about
// one of them must not cover the other.
func Fingerprint(org evidence.ID, f Finding, m Mapping) evidence.Digest {
	if m.Verifiable() {
		return mappedFingerprint(org.String(), f.Target.Hostname, m.Recipe.ID, m.Recipe.Version, string(m.Params))
	}
	return unverifiableFingerprint(org.String(), f.Target.Hostname, f.Source, f.SourceRuleID, f.Title, f.MatchedAt.Port)
}

func mappedFingerprint(org, hostname, recipe string, version int, params string) evidence.Digest {
	return digestFields("v1", org, hostname, recipe, strconv.Itoa(version), params)
}

func unverifiableFingerprint(org, hostname, source, rule, title string, port int) evidence.Digest {
	title = strings.Join(strings.Fields(strings.ToLower(title)), " ")
	return digestFields("v1u", org, hostname, source, rule, title, strconv.Itoa(port))
}

// digestFields prefixes each field with its length, so that fields cannot run into each other.
func digestFields(fields ...string) evidence.Digest {
	var b []byte
	for _, f := range fields {
		b = append(binary.BigEndian.AppendUint32(b, uint32(len(f))), f...)
	}
	return evidence.DigestOf(b)
}
