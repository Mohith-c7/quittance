// Package api_test checks the draft contract and the invented answers in examples/ that the web tests use as fixtures.
package api_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

const (
	draftFile   = "draft-phases-3-4.yaml"
	currentFile = "openapi.yaml"
	exampleNote = "Invented example on example.com names. No real host, person, key or signature."
)

// example is a file in examples/.
type example struct {
	Note        string          `json:"note"`
	OperationID string          `json:"operationId"`
	Request     json.RawMessage `json:"request"` // body of the request, if it has one
	Status      int             `json:"status"`
	Body        json.RawMessage `json:"body"`
}

type operation struct {
	doc          *openapi3.T
	method, path string
	*openapi3.Operation
}

func parseContract(data []byte) (*openapi3.T, error) {
	doc, err := openapi3.NewLoader().LoadFromData(data)
	if err != nil {
		return nil, err
	}
	return doc, doc.Validate(context.Background())
}

func readContract(t *testing.T, file string) *openapi3.T {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseContract(data)
	if err != nil {
		t.Fatalf("%s is not valid: %v", file, err)
	}
	return doc
}

func operationsOf(doc *openapi3.T) map[string]operation {
	ops := map[string]operation{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			ops[op.OperationID] = operation{doc, method, path, op}
		}
	}
	return ops
}

// allOperations includes those of openapi.yaml, because an example outlives the move of its operation.
func allOperations(t *testing.T) map[string]operation {
	ops := operationsOf(readContract(t, currentFile))
	maps.Copy(ops, operationsOf(readContract(t, draftFile)))
	return ops
}

func examples(t *testing.T) map[string][]byte {
	t.Helper()
	files, err := filepath.Glob("examples/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no examples: %v", err)
	}
	all := map[string][]byte{}
	for _, file := range files {
		if all[filepath.Base(file)], err = os.ReadFile(file); err != nil {
			t.Fatal(err)
		}
	}
	return all
}

// checkExample reports everything that is wrong with one example file.
func checkExample(ops map[string]operation, data []byte) error {
	var ex example
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ex); err != nil {
		return err
	}
	if ex.Note != exampleNote {
		return errors.New("the note does not say that the example is invented")
	}
	op, ok := ops[ex.OperationID]
	if !ok {
		return fmt.Errorf("there is no operation %q", ex.OperationID)
	}
	if ex.Status < 400 && op.Responses.Status(ex.Status) == nil {
		return fmt.Errorf("%s does not answer with %d", ex.OperationID, ex.Status)
	}
	if ex.Request != nil {
		if op.RequestBody == nil || op.RequestBody.Value.Content.Get("application/json") == nil {
			return fmt.Errorf("%s takes no JSON body", ex.OperationID)
		}
		value, err := decode(ex.Request)
		if err != nil {
			return err
		}
		schema := op.RequestBody.Value.Content.Get("application/json").Schema.Value
		if err := schema.VisitJSON(value, openapi3.EnableJSONSchema2020()); err != nil {
			return fmt.Errorf("request: %w", err)
		}
	}
	contentType := "application/json"
	if ex.Status >= 400 {
		contentType = "application/problem+json"
	}
	req, err := http.NewRequest(op.method, op.path, nil)
	if err != nil {
		return err
	}
	err = openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, Route: &routers.Route{
			Spec: op.doc, Path: op.path, PathItem: op.doc.Paths.Value(op.path), Method: op.method, Operation: op.Operation,
		}},
		Status: ex.Status,
		Header: http.Header{
			"Content-Type": {contentType}, "X-Request-Id": {"x"}, "Content-Disposition": {`attachment; filename="x"`},
		},
		Body:    io.NopCloser(bytes.NewReader(ex.Body)),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	})
	if err != nil {
		return err
	}
	if ex.Status >= 400 {
		return checkProblem(op, ex)
	}
	return errors.Join(checkMeaning(ex.Request), checkMeaning(ex.Body))
}

func decode(data []byte) (any, error) {
	var value any
	err := json.Unmarshal(data, &value)
	return value, err
}

// checkProblem requires that the operation names the code with this status.
func checkProblem(op operation, ex example) error {
	var problem struct {
		Status int
		Code   string
	}
	if err := json.Unmarshal(ex.Body, &problem); err != nil {
		return err
	}
	if problem.Status != ex.Status || !slices.Contains(problemCodes(op.Description), [2]string{fmt.Sprint(ex.Status), problem.Code}) {
		return fmt.Errorf("%s does not name %d %s", ex.OperationID, ex.Status, problem.Code)
	}
	return nil
}

var codePattern = regexp.MustCompile("`([45][0-9]{2})`\\s+`([a-z_]+)`")

// problemCodes returns the pairs of status and code that a description names, as in "`404` `not_found`".
func problemCodes(description string) [][2]string {
	var codes [][2]string
	for _, m := range codePattern.FindAllStringSubmatch(description, -1) {
		codes = append(codes, [2]string{m[1], m[2]})
	}
	return codes
}

// checkMeaning checks what a schema cannot say: the formats, which the validator does not assert, the verdicts and the
// transitions, both with the rules that the server and the verifier use, and members that depend on each other.
func checkMeaning(data []byte) error {
	if data == nil {
		return nil
	}
	value, err := decode(data)
	if err != nil {
		return err
	}
	problems := []error{checkLedgerOrder(value)}
	report := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }
	var walk func(name string, value any)
	walk = func(name string, value any) {
		switch v := value.(type) {
		case []any:
			for _, item := range v {
				walk(name, item)
			}
		case map[string]any:
			for key, member := range v {
				if name != "matcher" || key != "id" { // Matchers have names.
					walk(key, member)
				}
			}
			if err := checkMembers(v); err != nil {
				problems = append(problems, err)
			}
			if v["state"] == "concluded" {
				if err := checkVerdict(v); err != nil {
					report("run %v: %w", v["id"], err)
				}
			}
			if event, ok := v["event"].(string); ok && v["to"] != nil {
				from, _ := v["from"].(string)
				to, _ := v["to"].(string)
				if err := rules.CheckTransition(evidence.CaseEventType(event), evidence.State(from), evidence.State(to)); err != nil {
					report("entry %v: %w", v["entry"], err)
				}
			}
		case string:
			switch {
			case strings.HasSuffix(name, "At"), name == "validUntil", name == "notBefore", name == "notAfter",
				// In a pack these are times, in a ledger entry states.
				(name == "from" || name == "to") && !slices.Contains(evidence.States(), evidence.State(v)):
				if at, err := time.Parse(time.RFC3339, v); err != nil || at.Location() != time.UTC {
					report("%s: %q is not a time in UTC", name, v)
				}
			case name == "id" && v != "system", name == "caseId", name == "domainId", name == "runId":
				if _, err := uuid.Parse(v); err != nil {
					report("%s: %q is not a UUID", name, v)
				}
			case name == "payload", name == "sig", name == "envelope", name == "checkpoint", name == "observations":
				if _, err := base64.StdEncoding.Strict().DecodeString(v); err != nil {
					report("%s: %w", name, err)
				}
			}
		}
	}
	walk("", value)
	return errors.Join(problems...)
}

// checkLedgerOrder checks that a later entry never has an earlier time. The verifier rejects such a ledger. One answer
// is about one organisation, so all its entries are on the same ledger.
func checkLedgerOrder(value any) error {
	type entry struct {
		seq float64
		at  time.Time
	}
	var entries []entry
	var walk func(value any)
	walk = func(value any) {
		switch v := value.(type) {
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			for _, member := range v {
				walk(member)
			}
			seq, ok := v["entry"].(float64)
			if !ok {
				return
			}
			for _, name := range []string{"at", "receivedAt", "concludedAt"} { // of an entry, a finding and a run
				text, _ := v[name].(string)
				if at, err := time.Parse(time.RFC3339, text); err == nil {
					entries = append(entries, entry{seq, at})
				}
			}
		}
	}
	walk(value)
	slices.SortFunc(entries, func(a, b entry) int { return cmp.Or(cmp.Compare(a.seq, b.seq), a.at.Compare(b.at)) })
	for i := 1; i < len(entries); i++ {
		a, b := entries[i-1], entries[i]
		if b.at.Before(a.at) || a.seq == b.seq && !a.at.Equal(b.at) {
			return fmt.Errorf("entry %v is of %v and entry %v of %v", a.seq, a.at, b.seq, b.at)
		}
	}
	return nil
}

// checkMembers checks members of one object that depend on each other.
func checkMembers(object map[string]any) error {
	list := func(name string) []any { items, _ := object[name].([]any); return items }
	var problems []error
	for _, order := range []struct {
		list, member string
		want         []string
	}{
		{"chain", "link", []string{"claim", "ownership", "reproduction", "action", "verification", "closure"}},
		{"actions", "action", []string{"start_work", "withdraw_work", "claim_fix", "check_again"}},
	} {
		if object["nextStep"] == nil {
			break // Not a case.
		}
		var got []string
		for _, item := range list(order.list) {
			got = append(got, item.(map[string]any)[order.member].(string))
		}
		if !slices.Equal(got, order.want) {
			problems = append(problems, fmt.Errorf("%s = %q, want %q", order.list, got, order.want))
		}
	}
	if rejected, ok := object["rejected"].(float64); ok && int(rejected) != len(list("rejections")) {
		problems = append(problems, fmt.Errorf("rejected = %v with %d rejections", rejected, len(list("rejections"))))
	}
	if quorum, ok := object["quorum"].(map[string]any); ok && object["nextCursor"] == nil {
		available := 0
		for _, item := range list("items") {
			vantage := item.(map[string]any)
			if vantage["state"] == "reporting" && vantage["clock"].(map[string]any)["state"] == "in_bounds" {
				available++
			}
		}
		if quorum["available"] != float64(available) {
			problems = append(problems, fmt.Errorf("available = %v, but %d vantage points are", quorum["available"], available))
		}
	}
	if event := object["event"]; (event == "created" || event == "finding_added") && object["source"] != nil && object["severity"] == nil {
		problems = append(problems, fmt.Errorf("entry %v does not say how severe the finding is", object["entry"]))
	}
	if exposure, ok := object["case"].(map[string]any); ok {
		problems = append(problems, checkMapping(exposure, object["findings"]))
	}
	return errors.Join(problems...)
}

// recipesOfTemplates has the templates that mapping version 1 leads to a recipe. A template that claims more than its
// check tests, such as exposed-redis, must not be here: an open port would seem to confirm the claim.
var recipesOfTemplates = map[string]map[string][]string{
	"tcp": {"tcp.port_open": {
		"mysql-detect", "mongodb-detect", "redis-detect", "cql-native-transport", "rdp-detection", "vnc-service-detect",
		"telnet-detect", "famatech-radmin-detect", "mikrotik-routeros-winbox", "mikrotik-routeros-api", "rsyncd-service-detect",
		"afp-server-detect",
	}},
	"http": {"http.path_exposed": {"git-config", "laravel-env", "phpinfo-files", "apache-server-status", "ds-store-file"}},
	"ssl": {"tls.certificate": {
		"expired-ssl", "mismatched-ssl-certificate", "self-signed-ssl", "untrusted-root-certificate",
	}},
	"dns": {"dns.dangling_cname": {"detect-dangling-cname", "elasticbeanstalk-takeover", "azure-takeover-detection"}},
}

// checkMapping checks that the findings of a case can have led to its check, or to none, and to its severity.
func checkMapping(exposure map[string]any, findings any) error {
	mapping := exposure["mapping"].(map[string]any)
	check, _ := mapping["check"].(map[string]any)
	list, _ := findings.(map[string]any)
	items, _ := list["items"].([]any)
	severities := []any{"info", "low", "medium", "high", "critical"}
	highest := 0
	for _, item := range items {
		finding := item.(map[string]any)
		highest = max(highest, slices.Index(severities, finding["severity"]))
		if finding["source"] != "nuclei" {
			continue
		}
		mapped := ""
		for recipe, templates := range recipesOfTemplates[finding["type"].(string)] {
			if slices.Contains(templates, finding["sourceRuleId"].(string)) {
				mapped = recipe
			}
		}
		switch {
		case check != nil && check["recipe"] != mapped:
			return fmt.Errorf("a finding of %v cannot lead to %v", finding["sourceRuleId"], check["recipe"])
		case check == nil && (mapped == "") != (mapping["cause"] == "no_mapping"):
			return fmt.Errorf("a finding of %v is not unverifiable because of %v", finding["sourceRuleId"], mapping["cause"])
		}
	}
	if len(items) > 0 && list["nextCursor"] == nil && exposure["severity"] != severities[highest] {
		return fmt.Errorf("the severity is %v, but the highest of the findings is %v", exposure["severity"], severities[highest])
	}
	return nil
}

func checkVerdict(run map[string]any) error {
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	var r struct {
		Policy           evidence.QuorumPolicy
		EligibleVantages int
		Verdict          evidence.Outcome
		Reason           evidence.QuorumReason
		Results          []struct {
			Vantage struct{ ID evidence.ID }
			State   string
			Outcome evidence.Outcome
		}
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	var votes []rules.Vote
	for _, result := range r.Results {
		if result.State == "observed" {
			votes = append(votes, rules.Vote{Vantage: result.Vantage.ID, Outcome: result.Outcome})
		}
	}
	verdict, reason, err := rules.Quorum(r.Policy, r.EligibleVantages, votes)
	if err == nil && (verdict != r.Verdict || reason != r.Reason) {
		err = fmt.Errorf("the results give %s (%s), not %s (%s)", verdict, reason, r.Verdict, r.Reason)
	}
	return err
}

func TestDraftExamplesMatchTheContract(t *testing.T) {
	ops := allOperations(t)
	shown := map[string]bool{}
	for name, data := range examples(t) {
		if err := checkExample(ops, data); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var ex example
		if err := json.Unmarshal(data, &ex); err != nil {
			t.Fatal(err)
		}
		shown[ex.OperationID] = shown[ex.OperationID] || ex.Status < 300
	}
	for id, op := range operationsOf(readContract(t, draftFile)) {
		if op.Responses.Value("204") == nil && !shown[id] {
			t.Errorf("no example shows a successful answer of %s", id)
		}
	}
}

// A test that accepts everything would look the same as one that finds nothing.
func TestDraftCheckFindsBrokenExamples(t *testing.T) {
	ops, all := allOperations(t), examples(t)
	tests := []struct{ name, file, old, new string }{
		{"undocumented member", "domains-list.json", `"blockedCases":`, `"blocked": 1, "blockedCases":`},
		{"missing member", "domains-list.json", `"blockedCases":`, `"nextCursor":`},
		{"unknown state", "domains-list.json", `"state": "proven"`, `"state": "verified"`},
		{"null", "cases-empty.json", `"items": []`, `"items": null`},
		{"unknown reason of an outcome", "run-exposed-disagreement.json", `"access_denied"`, `"denied"`},
		{"verdict against its results", "run-exposed-disagreement.json", `"verdict": "exposed"`, `"verdict": "inconclusive"`},
		{"illegal transition", "case-timeline.json", `"from": "confirmed"`, `"from": "unverifiable"`},
		{"malformed id", "case-blocked.json", `"id": "0`, `"id": "x`},
		{"malformed time", "case-blocked.json", `"createdAt": "2026-12-`, `"createdAt": "2026-13-`},
		{"wrong branch of a union", "finding-created.json", `"kind": "port"`, `"kind": "none"`},
		{"unknown operation", "cases-empty.json", `"listCases"`, `"listCase"`},
		{"status of another operation", "finding-joined.json", `"status": 200`, `"status": 202`},
		{"problem that the operation does not name", "fix-claim-conflict.json", `"case_changed"`, `"domain_exists"`},
		{"ledger that goes back in time", "case-reopened.json", `"at": "2026-12-23T15:59:58Z"`, `"at": "2026-12-23T09:12:04Z"`},
		{"one entry with two times", "case-reopened.json", `"receivedAt": "2026-12-23T15:59:58Z"`, `"receivedAt": "2026-12-23T15:59:57Z"`},
		{"chain out of order", "case-blocked.json", `"link": "claim"`, `"link": "closure"`},
		{"actions out of order", "case-blocked.json", `"action": "start_work"`, `"action": "claim_fix"`},
		{"number of rejections", "nuclei-upload.json", `"rejected": 5`, `"rejected": 4`},
		{"number of available vantage points", "vantages-list.json", `"available": 2`, `"available": 3`},
		{"malformed base64", "observation-envelope.json", `"payload": "`, `"payload": "*`},
		{"person who is not named", "cases-for-viewer.json", `"who": "role"`, `"who": "person"`},
		{"roles that are not named", "cases-for-viewer.json", `"who": "person"`, `"who": "role"`},
		{"finding without its severity on the ledger", "case-confirmed-disagreement.json", "\"source\": \"manual\",\n          \"severity\": \"critical\"", `"source": "manual"`},
		{"severity below that of a finding", "case-reopened.json", "\"severity\": \"high\",\n      \"state\"", "\"severity\": \"low\",\n      \"state\""},
		{"open port for a claim of access", "case-reopened.json", `"mongodb-detect"`, `"mongodb-unauth"`},
		{"no mapping for a template that has one", "case-recipe-not-offered.json", `"recipe_not_offered"`, `"no_mapping"`},
		{"parameter of a recipe that has none", "case-alias-undecided.json", `"params": {}`, `"params": {"port": 80}`},
		{"alias that is not a list", "run-alias-exposed.json", `"aliases": [`, `"aliases": "x", "otherAliases": [`},
		{"unknown defect", "run-certificate-exposed.json", `"expired"`, `"revoked"`},
		{"malformed date of a certificate", "run-certificate-exposed.json", `"notAfter": "2026-12-`, `"notAfter": "2026-13-`},
		{"not marked as invented", "cases-empty.json", "Invented example", "Example"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !bytes.Contains(all[tt.file], []byte(tt.old)) {
				t.Fatalf("%s does not contain %s", tt.file, tt.old)
			}
			broken := bytes.ReplaceAll(all[tt.file], []byte(tt.old), []byte(tt.new))
			if err := checkExample(ops, broken); err == nil {
				t.Error("the broken example was accepted")
			}
		})
	}
}

func TestDraftCheckFindsABrokenContract(t *testing.T) {
	data, err := os.ReadFile(draftFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, old, new string }{
		{"dangling reference", `"#/components/schemas/CaseList"`, `"#/components/schemas/CaseLists"`},
		{"operation id twice", "operationId: getCase\n", "operationId: listCases\n"},
		{"unknown type", "    CaseState:\n      type: string", "    CaseState:\n      type: text"},
		{"path parameter that is not declared", "/api/v1/cases/{caseId}/work:", "/api/v1/cases/{id}/work:"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			broken := bytes.Replace(data, []byte(tt.old), []byte(tt.new), 1)
			if bytes.Equal(broken, data) {
				t.Fatalf("the document does not contain %q", tt.old)
			}
			if _, err := parseContract(broken); err == nil {
				t.Error("the broken document was accepted")
			}
		})
	}
}

// While both documents exist they must not contradict each other.
func TestDraftAgreesWithTheCurrentContract(t *testing.T) {
	draft, current := readContract(t, draftFile), readContract(t, currentFile)
	for id, op := range operationsOf(draft) {
		if _, ok := operationsOf(current)[id]; ok {
			t.Errorf("%s is in both documents: remove it from the draft", id)
		}
		if item := current.Paths.Value(op.path); item != nil && item.GetOperation(op.method) != nil {
			t.Errorf("%s %s is in both documents: remove it from the draft", op.method, op.path)
		}
	}
	components := func(doc *openapi3.T) map[string]map[string]any {
		data, err := json.Marshal(doc.Components)
		if err != nil {
			t.Fatal(err)
		}
		var kinds map[string]map[string]any
		if err := json.Unmarshal(data, &kinds); err != nil {
			t.Fatal(err)
		}
		return kinds
	}
	inCurrent := components(current)
	compared := 0
	for kind, named := range components(draft) {
		for name, component := range named {
			if other, ok := inCurrent[kind][name]; ok {
				if compared++; !reflect.DeepEqual(component, other) {
					t.Errorf("%s %s differs between the documents", kind, name)
				}
			}
		}
	}
	if compared == 0 {
		t.Error("no component was compared")
	}
}

func enum(t *testing.T, doc *openapi3.T, name string) []string {
	t.Helper()
	ref := doc.Components.Schemas[name]
	if ref == nil || len(ref.Value.Enum) == 0 {
		t.Fatalf("%s is not an enumeration", name)
	}
	var values []string
	for _, v := range ref.Value.Enum {
		values = append(values, v.(string))
	}
	slices.Sort(values)
	return values
}

// The codes that are in the evidence have to be those of the code that signs and verifies it.
func TestDraftEnumerationsMatchTheEvidence(t *testing.T) {
	doc := readContract(t, draftFile)
	for name, want := range map[string][]string{
		"CaseState": text(evidence.States()),
		"Outcome":   text([]evidence.Outcome{evidence.Exposed, evidence.NotExposed, evidence.Inconclusive}),
		"QuorumReason": text([]evidence.QuorumReason{
			evidence.ReasonQuorum, evidence.ReasonSplit, evidence.ReasonInsufficientVantages, evidence.ReasonInsufficientResults,
		}),
		"RunPurpose": text([]evidence.Purpose{
			evidence.PurposeOwnership, evidence.PurposeReproduce, evidence.PurposeVerifyFix, evidence.PurposeRegression,
		}),
		"Severity": text([]evidence.Severity{
			evidence.SeverityCritical, evidence.SeverityHigh, evidence.SeverityMedium, evidence.SeverityLow, evidence.SeverityInfo,
		}),
		"VantageClass": text([]evidence.OperatorClass{evidence.BuiltIn, evidence.Operator}),
		"Netguard":     text([]evidence.Netguard{evidence.NetguardEnforced, evidence.NetguardRelaxed}),
		// The other events belong to phase 5.
		"CaseEventType": text([]evidence.CaseEventType{
			evidence.CaseCreated, evidence.CaseFindingAdded, evidence.CaseReproductionVerdict, evidence.CaseStateChanged,
			evidence.CaseFixClaimed, evidence.CaseVerificationRun, evidence.CaseClosedVerified, evidence.CaseRecheckClean,
			evidence.CaseRegression, evidence.CaseWatchSuspended, evidence.CaseWatchResumed,
		}),
	} {
		if got := enum(t, doc, name); !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// The specifications can name more codes than the code of this package's imports has. Every one has to be in the contract, or
// the server could get a value that it cannot return.
func TestDraftHasTheCodesOfTheSpecifications(t *testing.T) {
	doc := readContract(t, draftFile)
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("..", "architecture", name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(data), "\r\n", "\n")
	}
	check := func(what string, inContract []string, found [][]string, atLeast int) {
		t.Helper()
		if len(found) < atLeast {
			t.Errorf("only %d codes were found for %s: has the form of the specification changed?", len(found), what)
		}
		for _, m := range found {
			if !slices.Contains(inContract, m[1]) {
				t.Errorf("%s lacks %s", what, m[1])
			}
		}
	}
	mapping, code := read("finding-mapping.md"), regexp.MustCompile("`([a-z_]+)`")
	_, reasons, _ := strings.Cut(mapping, "Reasons are a closed list:")
	reasons, _, _ = strings.Cut(reasons, ".")
	check("RejectionReason", enum(t, doc, "RejectionReason"), code.FindAllStringSubmatch(reasons, -1), 7)

	if _, causes, ok := strings.Cut(mapping, "| Cause | Meaning |\n"); ok {
		causes, _, _ = strings.Cut(causes, "\n\n")
		check("UnverifiableCause", enum(t, doc, "UnverifiableCause"), regexp.MustCompile("(?m)^\\| `([a-z_]+)`").FindAllStringSubmatch(causes, -1), 9)
	} else if strings.Contains(mapping, "closed list, which is stored on the case") {
		t.Error("the table of causes was not found")
	}

	var offered []string
	for _, member := range doc.Components.Schemas["CaseCheck"].Value.OneOf {
		offered = append(offered, member.Value.Properties["recipe"].Value.Const.(string))
	}
	check("CaseCheck", offered, regexp.MustCompile("`((?:tcp|http|tls|dns)\\.[a-z_]+)`").FindAllStringSubmatch(mapping, -1), 2)

	outcome := regexp.MustCompile("`(?:exposed|not_exposed|inconclusive)`(?: \\||, reason) `([a-z_]+)`")
	check("OutcomeReason", enum(t, doc, "OutcomeReason"), outcome.FindAllStringSubmatch(read("recipes.md"), -1), 24)
}

func text[T ~string](values []T) []string {
	var out []string
	for _, v := range values {
		out = append(out, string(v))
	}
	slices.Sort(out)
	return out
}

// Every operation names its permission and its errors, and the closed lists have exactly what the operations name.
func TestDraftOperationsNamePermissionsAndCodes(t *testing.T) {
	doc := readContract(t, draftFile)
	needs := regexp.MustCompile("Needs\\s+`([a-z_.]+)`\\.$")
	var permissions []string
	codes := map[string]bool{}
	for id, op := range operationsOf(doc) {
		m := needs.FindStringSubmatch(strings.TrimSpace(op.Description))
		if m == nil {
			t.Errorf("%s does not end with the permission that it needs", id)
			continue
		}
		permissions = append(permissions, m[1])
		for _, c := range problemCodes(op.Description) {
			codes[c[1]] = true
		}
		if strings.Contains(op.path, "{") && !slices.Contains(problemCodes(op.Description), [2]string{"404", "not_found"}) {
			t.Errorf("%s does not say what an unknown id gets", id)
		}
	}
	slices.Sort(permissions)
	if got, want := enum(t, doc, "AddedPermission"), slices.Compact(permissions); !slices.Equal(got, want) {
		t.Errorf("AddedPermission = %q, the operations need %q", got, want)
	}
	if got, want := enum(t, doc, "ProblemCode"), slices.Sorted(maps.Keys(codes)); !slices.Equal(got, want) {
		t.Errorf("ProblemCode = %q, the operations name %q", got, want)
	}
}
