package cases

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

// MappingVersion is the version of the tables in finding-mapping.md, section 4, that this package implements. A
// change to a table is a new version. Each case stores the version it was created under.
const MappingVersion = 1

// The versions of the recipes that mapping version 1 leads to.
var (
	portRecipe        = evidence.Recipe{ID: "tcp.port_open", Version: 1}
	pathRecipe        = evidence.Recipe{ID: "http.path_exposed", Version: 1}
	aliasRecipe       = evidence.Recipe{ID: "dns.dangling_cname", Version: 1}
	certificateRecipe = evidence.Recipe{ID: "tls.certificate", Version: 1}
)

// Cause says why a finding cannot be checked. The list is closed.
type Cause string

const (
	CauseDeclared      Cause = "declared_unverifiable" // the analyst said so
	CauseNoMapping     Cause = "no_mapping"            // the table has no row for the type or the template
	CauseNoPort        Cause = "no_port"               // a tcp or ssl finding without a port
	CausePathMismatch  Cause = "path_mismatch"         // the path is not one that the template requests
	CausePathTooLong   Cause = "path_too_long"         // only the start of the path is stored
	CauseQueryRequired Cause = "query_required"        // matched with a query, which no recipe sends
	// CauseParametersRequired is for a match with path parameters. They can be a session id and are not kept.
	CauseParametersRequired Cause = "path_parameters_required"
	CauseMatcher            Cause = "unknown_matcher"   // there is no named matcher with this id
	CauseRecipe             Cause = "refused_by_recipe" // Detail says what the recipe refused
	// CauseNotOffered is for a finding that has a row in the table, but no jobs may be created for the recipe yet.
	// Detail names the recipe.
	CauseNotOffered Cause = "recipe_not_offered"
)

// Mapping says how to check a finding. Either Recipe and Params are set, or Cause is.
type Mapping struct {
	Version int
	Recipe  evidence.Recipe
	Params  jsontext.Value // canonical
	Cause   Cause
	// Detail is the parameter and the rule it breaks, in the words of the recipe, if the recipe refused, and the
	// recipe if it is not offered.
	Detail string
}

// Verifiable reports whether a recipe can check the finding.
func (m Mapping) Verifiable() bool { return m.Cause == "" }

func unverifiable(cause Cause) Mapping { return Mapping{Version: MappingVersion, Cause: cause} }

// Unverifiable is the mapping of a manual finding that the analyst declares impossible to check.
func Unverifiable() Mapping { return unverifiable(CauseDeclared) }

type httpMatcher struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
}

// namedMatcher is a row of finding-mapping.md, section 4.3.
type namedMatcher struct {
	matcher    httpMatcher
	templateID string
	pathRule   func(path string) bool
}

var namedMatchers = []namedMatcher{
	{httpMatcher{"git-config", "regex", `\[(core|credentials)\]`}, "git-config", hasSuffix("/.git/config")},
	{httpMatcher{"dotenv", "regex", `(?mi)^(APP_(NAME|ENV|KEY|DEBUG|URL|PASSWORD)|DB_(HOST|PASSWORD|DATABASE))=`}, "laravel-env",
		func(path string) bool { return strings.HasPrefix(path[strings.LastIndexByte(path, '/')+1:], ".env") }},
	{httpMatcher{"phpinfo", "regex", `PHP Version`}, "phpinfo-files", hasSuffix(".php")},
	{httpMatcher{"apache-server-status", "regex", `Apache Server (Status|Information)`}, "apache-server-status",
		func(path string) bool { return path == "/server-status" || path == "/server-info" }},
	{httpMatcher{"ds-store", "regex", `Bud1|DSDB`}, "ds-store-file", hasSuffix("/.DS_Store")},
}

func hasSuffix(suffix string) func(string) bool {
	return func(path string) bool { return strings.HasSuffix(path, suffix) }
}

// reachabilityTemplates is finding-mapping.md, section 4.7: the network templates of nuclei that claim no more than
// that a service can be reached on the port. That is what a check of the port tests. Any other template, such as one
// that claims access without a password, must not be added: the open port would confirm what nobody looked at.
var reachabilityTemplates = []string{
	// Databases.
	"mysql-detect", "mongodb-detect", "redis-detect", "cql-native-transport",
	// Remote administration.
	"rdp-detection", "vnc-service-detect", "telnet-detect", "famatech-radmin-detect", "mikrotik-routeros-winbox", "mikrotik-routeros-api",
	// File sharing.
	"rsyncd-service-detect", "afp-server-detect",
}

// certificateTemplates is finding-mapping.md, section 4.4. Each finding watches only the defect it claims.
var certificateTemplates = map[string]recipes.CertificateDefect{
	"expired-ssl":                recipes.DefectExpired,
	"mismatched-ssl-certificate": recipes.DefectNameMismatch,
	"self-signed-ssl":            recipes.DefectUntrustedChain,
	"untrusted-root-certificate": recipes.DefectUntrustedChain,
}

// aliasTemplates is finding-mapping.md, section 4.5.
var aliasTemplates = []string{"detect-dangling-cname", "elasticbeanstalk-takeover", "azure-takeover-detection"}

// customMatcherID is the matcher id of a pattern that an analyst entered.
const customMatcherID = "custom"

// NamedMatchers returns the ids of the matchers that an analyst can choose.
func NamedMatchers() []string {
	var ids []string
	for _, m := range namedMatchers {
		ids = append(ids, m.matcher.ID)
	}
	return ids
}

// Mapper turns findings into checks. It is safe for concurrent use.
type Mapper struct {
	port, path, alias recipes.Recipe
	certificate       recipes.Recipe // nil as long as it is not offered
}

// NewMapper returns a mapper that lets the recipes in the registry validate the parameters. The registry has the
// recipes for which jobs may be created. Only tls.certificate may be missing (recipes.md, section 5.3); findings that
// need it are then unverifiable.
func NewMapper(registry *recipes.Registry) (*Mapper, error) {
	m := &Mapper{}
	for _, r := range []struct {
		recipe   evidence.Recipe
		into     *recipes.Recipe
		optional bool
	}{{portRecipe, &m.port, false}, {pathRecipe, &m.path, false}, {aliasRecipe, &m.alias, false}, {certificateRecipe, &m.certificate, true}} {
		recipe, offered := registry.Lookup(r.recipe.ID, r.recipe.Version)
		if !offered && !r.optional {
			return nil, fmt.Errorf("cases: the recipe registry lacks %s version %d of the mapping table", r.recipe.ID, r.recipe.Version)
		}
		*r.into = recipe
	}
	return m, nil
}

// Nuclei maps a finding of nuclei by finding-mapping.md, section 4.2.
func (m *Mapper) Nuclei(f Finding) (Mapping, error) {
	at := f.MatchedAt
	switch f.Type {
	case "tcp":
		switch {
		case !slices.Contains(reachabilityTemplates, f.SourceRuleID):
			return unverifiable(CauseNoMapping), nil
		case at.Port == 0:
			return unverifiable(CauseNoPort), nil
		}
		return m.Port(at.Port)
	case "ssl":
		defect, mapped := certificateTemplates[f.SourceRuleID]
		switch {
		case !mapped:
			return unverifiable(CauseNoMapping), nil
		case at.Port == 0:
			return unverifiable(CauseNoPort), nil
		}
		return m.Certificate(at.Port, defect)
	case "dns":
		if !slices.Contains(aliasTemplates, f.SourceRuleID) {
			return unverifiable(CauseNoMapping), nil
		}
		return m.DanglingAlias()
	case "http":
		for _, named := range namedMatchers {
			switch {
			case named.templateID != f.SourceRuleID:
				continue
			case at.PathTruncated: // The rules look at the end.
				return unverifiable(CausePathTooLong), nil
			case !named.pathRule(at.Path):
				return unverifiable(CausePathMismatch), nil
			case at.ParametersRemoved:
				return unverifiable(CauseParametersRequired), nil
			case at.QueryRemoved:
				return unverifiable(CauseQueryRequired), nil
			}
			return m.checkPath(HTTPPath{at.Scheme, at.Port, at.Path}, named.matcher)
		}
	}
	return unverifiable(CauseNoMapping), nil
}

// Port maps a manual finding to a check of a TCP port.
func (m *Mapper) Port(port int) (Mapping, error) {
	return validate(m.port, struct {
		Port int `json:"port"`
	}{port})
}

// Certificate maps a manual finding to a check of the certificate on a port for the given defects. While the recipe is
// not offered, the finding is unverifiable whatever the parameters are.
func (m *Mapper) Certificate(port int, defects ...recipes.CertificateDefect) (Mapping, error) {
	if m.certificate == nil {
		mapping := unverifiable(CauseNotOffered)
		mapping.Detail = fmt.Sprintf("%s version %d", certificateRecipe.ID, certificateRecipe.Version)
		return mapping, nil
	}
	return validate(m.certificate, struct {
		Port    int                         `json:"port"`
		Defects []recipes.CertificateDefect `json:"defects"`
	}{port, append([]recipes.CertificateDefect{}, defects...)}) // not null if there are none, so that the recipe says so
}

// DanglingAlias maps a manual finding to a check for an alias that leads nowhere.
func (m *Mapper) DanglingAlias() (Mapping, error) { return validate(m.alias, struct{}{}) }

// HTTPPath is the place that an analyst wants checked. Port 0 means the default port of the scheme.
type HTTPPath struct {
	Scheme string `json:"scheme"`
	Port   int    `json:"port,omitzero"`
	Path   string `json:"path"`
}

// PathWithMatcher maps a manual finding to a check of a path with one of NamedMatchers.
func (m *Mapper) PathWithMatcher(path HTTPPath, matcherID string) (Mapping, error) {
	for _, named := range namedMatchers {
		if named.matcher.ID == matcherID {
			return m.checkPath(path, named.matcher)
		}
	}
	return unverifiable(CauseMatcher), nil
}

// PathContaining maps a manual finding to a check of a path for content that contains pattern.
func (m *Mapper) PathContaining(path HTTPPath, pattern string) (Mapping, error) {
	return m.checkPath(path, httpMatcher{customMatcherID, "contains", pattern})
}

func (m *Mapper) checkPath(path HTTPPath, matcher httpMatcher) (Mapping, error) {
	// The encoder would replace invalid bytes, and the check would look for something else than was asked.
	for _, p := range []struct{ field, value string }{{"path", path.Path}, {"matcher.pattern", matcher.Pattern}} {
		if !utf8.ValidString(p.value) {
			return refused(&recipes.ParamError{Field: p.field, Problem: "must be valid UTF-8"}), nil
		}
	}
	return validate(m.path, struct {
		HTTPPath
		ExpectStatus []int       `json:"expectStatus"`
		Matcher      httpMatcher `json:"matcher"`
	}{path, []int{200}, matcher})
}

func refused(err *recipes.ParamError) Mapping {
	mapping := unverifiable(CauseRecipe)
	mapping.Detail = err.Error()
	return mapping
}

// validate asks the recipe for the canonical parameters. A refusal is a mapping, not an error; an error is a defect
// of this program.
func validate(recipe recipes.Recipe, params any) (Mapping, error) {
	var raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	enc.SetEscapeHTML(false) // The recipe limits the size of the encoded parameters.
	if err := enc.Encode(params); err != nil {
		return Mapping{}, fmt.Errorf("cases: encode parameters: %w", err)
	}
	canonical, err := recipe.CanonicalParams(raw.Bytes())
	if problem, ok := errors.AsType[*recipes.ParamError](err); ok {
		return refused(problem), nil
	} else if err != nil {
		return Mapping{}, fmt.Errorf("cases: canonical parameters: %w", err)
	}
	return Mapping{
		Version: MappingVersion, Recipe: evidence.Recipe{ID: recipe.ID(), Version: recipe.Version()}, Params: canonical,
	}, nil
}
