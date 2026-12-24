package checks

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// encodeFacts is the one way to write facts. The members of recipes.Facts that are absent if empty rely on the rules of
// encoding/json, which leave out a zero number too.
func encodeFacts(f recipes.Facts) (jsontext.Value, error) {
	b, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("encode facts: %w", err)
	}
	return b, nil
}

// ParseFacts reads the facts of a stored observation.
func ParseFacts(raw jsontext.Value) (recipes.Facts, error) {
	var f recipes.Facts
	if err := json.Unmarshal(raw, &f); err != nil {
		return f, fmt.Errorf("decode facts: %w", err)
	}
	return f, nil
}

// The bounds of recipes.md.
const (
	maxAddresses    = 16
	maxControlFacts = 64 // Four ports for each address.
	maxNameServers  = 32
	maxAliases      = 16
	maxDNSName      = 1020 // 255 bytes, each escaped with four characters.
	maxHeader       = 200
)

var errFacts = errors.New("the facts are not such as recipes record")

// checkFacts requires that facts are what encodeFacts writes for some recipes.Facts within the bounds of recipes.md. The error
// does not quote them, because nobody knows what is in there.
func checkFacts(raw jsontext.Value) error {
	var f recipes.Facts
	if jsonv2.Unmarshal(raw, &f, jsonv2.RejectUnknownMembers(true)) != nil {
		return errFacts
	}
	// Whatever does not survive this, such as null, is not from encodeFacts.
	again, err := encodeFacts(f)
	if err != nil {
		return errFacts
	}
	got := raw.Clone()
	if got.Canonicalize() != nil || again.Canonicalize() != nil || string(got) != string(again) {
		return errFacts
	}
	ok := len(f.Addresses) <= maxAddresses && len(f.DeniedAddresses) <= maxAddresses && len(f.PerAddress) <= maxAddresses &&
		len(f.ControlPorts) <= maxControlFacts && len(f.NameServers) <= maxNameServers && f.UncheckedAddresses >= 0 &&
		allAddresses(f.Addresses) && allAddresses(f.DeniedAddresses) &&
		aliases(f.Aliases) && aliases(f.OtherAliases) && len(f.MissingName) <= maxDNSName &&
		(f.MissingDomain == "" || strings.Contains(f.MissingDomain, ".") && netguard.ValidHostname(f.MissingDomain)) && len(f.Zone) <= 253 &&
		slices.Contains([]string{"", "aws-s3", "aws-elastic-beanstalk", "azure-app-service"}, f.Service)
	for _, n := range f.NameServers {
		ok = ok && n.Name != "" && len(n.Name) <= 253 && address(n.Address) && n.TXTRecords >= 0 &&
			slices.Contains([]string{"match", "no_match", "alias", "not_authoritative", "no_answer"}, n.Result)
	}
	for _, c := range f.ControlPorts {
		ok = ok && address(c.Address) && c.Port > 0 && slices.Contains([]string{"accepted", "refused", "no_answer"}, c.Result)
	}
	for _, a := range f.PerAddress {
		outcome, known := recipes.OutcomeOf(a.Reason)
		ok = ok && address(a.Address) && known && outcome == a.Outcome && httpFacts(a.HTTP) && certificateFacts(a.Certificate)
	}
	if !ok {
		return errFacts
	}
	return nil
}

// resolver reports whether s is what recipes write for the resolver that answered, or empty if none did.
func resolver(s string) bool {
	if s == "" {
		return true
	}
	a, err := netip.ParseAddrPort(s)
	return err == nil && a.Port() != 0 && address(a.Addr()) && a.String() == s
}

func address(a netip.Addr) bool { return a.IsValid() && a.Zone() == "" }

func allAddresses(list []netip.Addr) bool {
	return !slices.ContainsFunc(list, func(a netip.Addr) bool { return !address(a) })
}

func aliases(names []string) bool {
	return len(names) <= maxAliases && !slices.ContainsFunc(names, func(n string) bool { return n == "" || len(n) > maxDNSName })
}

func sha256Text(s string) bool {
	_, err := evidence.ParseDigest(s)
	return err == nil
}

func httpFacts(h *recipes.HTTPFacts) bool {
	if h == nil {
		return true
	}
	ok := h.Status >= 100 && h.Status <= 999 && slices.Contains([]string{"", "http", "https"}, h.LocationScheme) &&
		max(len(h.ContentType), len(h.ContentLength), len(h.Server), len(h.LocationHost)) <= maxHeader
	if b := h.Body; b != nil {
		ok = ok && b.Length >= 0 && sha256Text(b.SHA256) && matcherID(b.MatcherID)
	}
	if t := h.TLS; t != nil {
		ok = ok && t.Version != "" && len(t.Version) <= 20 && sha256Text(t.LeafSHA256)
	}
	return ok
}

func matcherID(id string) bool {
	return id != "" && len(id) <= 64 && strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789._-") == ""
}

func certificateFacts(c *recipes.CertificateFacts) bool {
	if c == nil {
		return true
	}
	return c.TLSVersion != "" && len(c.TLSVersion) <= 20 && sha256Text(c.LeafSHA256) && (c.RootSHA256 == "" || sha256Text(c.RootSHA256)) &&
		c.SentCertificates >= 1 && !c.JudgedAt.IsZero() && defects(c.Defects) && defects(c.UncertainDefects)
}

func defects(list []recipes.CertificateDefect) bool {
	known := []recipes.CertificateDefect{recipes.DefectExpired, recipes.DefectNameMismatch, recipes.DefectNotYetValid, recipes.DefectUntrustedChain}
	for i, d := range list {
		if !slices.Contains(known, d) || slices.Contains(list[:i], d) {
			return false
		}
	}
	return list != nil
}
