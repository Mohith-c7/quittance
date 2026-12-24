package evidence_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
)

// Computed with a separate implementation (Python hashlib and struct) from section 5 of the specification.
func TestEntryHashKnownAnswer(t *testing.T) {
	org, err := evidence.ParseID("0197f1c0-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	first := evidence.EntryHash(org, 1, evidence.Digest{}, evidence.DigestOf([]byte("envelope one")))
	if want := "9c525204c0ee886ba61fca5b74cae67e516fb6f9eb2f161ea8fca39585d9e7fc"; first.String() != want {
		t.Errorf("hash of entry 1 = %s, want %s", first, want)
	}
	second := evidence.EntryHash(org, 2, first, evidence.DigestOf([]byte("envelope two")))
	if want := "3d5d93aa6e8c563256fafea3a37a8996c7f26ba421fb1298b53ecc3961876dfc"; second.String() != want {
		t.Errorf("hash of entry 2 = %s, want %s", second, want)
	}
}

func TestTextForms(t *testing.T) {
	const digest = "9c525204c0ee886ba61fca5b74cae67e516fb6f9eb2f161ea8fca39585d9e7fc"
	for s, ok := range map[string]bool{
		digest: true, strings.ToUpper(digest): false, digest[:62]: false, digest + "00": false, "zz" + digest[2:]: false, "": false,
	} {
		if d, err := evidence.ParseDigest(s); (err == nil) != ok || ok && d.String() != s {
			t.Errorf("ParseDigest(%q) = %s, %v", s, d, err)
		}
	}
	const id = "0197f1c0-0000-7000-8000-00000000000a"
	for s, ok := range map[string]bool{
		id: true, strings.ToUpper(id): false, "{" + id + "}": false, "urn:uuid:" + id: false, strings.ReplaceAll(id, "-", ""): false, "": false,
	} {
		if got, err := evidence.ParseID(s); (err == nil) != ok || ok && got.String() != s {
			t.Errorf("ParseID(%q) = %s, %v", s, got, err)
		}
	}
	for s, ok := range map[string]bool{
		"2026-01-05T09:00:00Z": true, "2026-01-05T09:00:00.123456Z": true, "2026-01-05T09:00:00+00:00": false,
		"2026-01-05T09:00:00": false, "2026-01-05 09:00:00Z": false, "2026-02-30T09:00:00Z": false, "Z": false, "": false,
	} {
		var got evidence.Time
		if err := got.UnmarshalText([]byte(s)); (err == nil) != ok || ok && got.String() != s {
			t.Errorf("time %q = %s, %v", s, got, err)
		}
	}
	local := time.Date(2026, 1, 5, 10, 0, 0, 0, time.FixedZone("", 3600))
	if got := evidence.At(local).String(); got != "2026-01-05T09:00:00Z" {
		t.Errorf("At = %s", got)
	}
}

func TestCheckHostname(t *testing.T) {
	for name, ok := range map[string]bool{
		"example.com": true, "_quittance-challenge.example.com": true, "xn--bcher-kva.example": true, "a": true,
		strings.Repeat("a", 63) + ".com": true, strings.Repeat("a", 64) + ".com": false,
		"": false, "Example.com": false, "example.com.": false, "a..b": false, "-a.com": false, "a-.com": false,
		"bücher.example": false, "a b.com": false, "a/b": false, "a:80": false, "a\x1b[31m.com": false,
		strings.Repeat("abcdefg.", 32) + "com": false,
	} {
		if err := evidence.CheckHostname(name); (err == nil) != ok {
			t.Errorf("CheckHostname(%q) = %v, want ok = %t", name, err, ok)
		}
	}
}

// samples returns one valid statement of every kind and event, taken from the full scenario and completed
// with the events that it lacks.
func samples(t *testing.T) map[string]evidence.Predicate {
	t.Helper()
	l, _ := evidencetest.FullScenario(t)
	out := map[string]evidence.Predicate{}
	add := func(p evidence.Predicate) {
		event := ""
		if f := reflect.ValueOf(p).Elem().FieldByName("Event"); f.IsValid() {
			event = " " + f.String()
		}
		name := strings.TrimPrefix(strings.TrimPrefix(fmt.Sprintf("%T", p), "*"), "evidence.") + event
		if _, ok := out[name]; !ok {
			out[name] = p
		}
	}
	parse := func(raw []byte) evidence.Predicate {
		env, err := evidence.ParseEnvelope(raw)
		if err != nil {
			t.Fatal(err)
		}
		p, err := env.Statement()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, raw := range l.Observations {
		add(parse(raw))
		break
	}
	add(parse(l.Checkpoint().Bytes()))
	for _, env := range l.Entries {
		add(parse(env.Bytes()))
	}

	revoked := *out["KeyEvent vantage_enrolled"].(*evidence.KeyEvent)
	revoked.Event = evidence.KeyVantageRevoked
	add(&revoked)
	for _, event := range []evidence.OwnershipEventType{evidence.OwnershipRenewed, evidence.OwnershipFailed} {
		p := *out["OwnershipProof verified"].(*evidence.OwnershipProof)
		p.Event = event
		add(&p)
	}
	for _, event := range []evidence.OwnershipEventType{evidence.OwnershipExpired, evidence.OwnershipSuspended} {
		p := *out["OwnershipProof issued"].(*evidence.OwnershipProof)
		p.Event = event
		add(&p)
	}
	for _, event := range []evidence.ActionEventType{evidence.ActionRejected, evidence.ActionExpired, evidence.ActionVoided, evidence.ActionFailed} {
		p := *out["ActionEvent executing"].(*evidence.ActionEvent)
		p.Event = event
		add(&p)
	}
	base := *out["CaseEvent owner_assigned"].(*evidence.CaseEvent)
	base.TeamID = evidence.Team{}
	caseEvent := func(p evidence.CaseEvent) {
		p.Hostname, p.EntryHeader, p.CaseID, p.Fingerprint = base.Hostname, base.EntryHeader, base.CaseID, base.Fingerprint
		add(&p)
	}
	caseEvent(evidence.CaseEvent{Event: evidence.CaseFindingAdded, Source: "nuclei", Severity: evidence.SeverityHigh})
	caseEvent(evidence.CaseEvent{Event: evidence.CaseRiskAcceptanceEnded, From: evidence.StateRiskAccepted, To: evidence.StateNew, Reason: evidence.ReasonExpired})
	caseEvent(evidence.CaseEvent{Event: evidence.CaseRecurrence, From: evidence.StateClosedAttested, To: evidence.StateUnverifiable})
	caseEvent(evidence.CaseEvent{Event: evidence.CaseWatchSuspended, Reason: "proof_expired"})
	caseEvent(evidence.CaseEvent{Event: evidence.CaseWatchResumed, Reason: "proof_renewed"})
	return out
}

func TestEveryPredicateRoundTrips(t *testing.T) {
	all := samples(t)
	// observation, checkpoint, 4 key events, 1 policy event, 6 ownership, 16 case and 8 action events
	if want := 1 + 1 + 4 + 1 + 6 + 16 + 8; len(all) != want {
		t.Errorf("%d samples, want %d", len(all), want)
	}
	for name, p := range all {
		first, err := evidence.MarshalStatement(p)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		parsed, err := evidence.ParseStatement(first)
		if err != nil {
			t.Errorf("%s: %v\n%s", name, err, first)
			continue
		}
		second, err := evidence.MarshalStatement(parsed)
		if err != nil || !bytes.Equal(first, second) {
			t.Errorf("%s changed in a round trip (%v):\n%s\n%s", name, err, first, second)
		}
		if parsed.PredicateType() != p.PredicateType() || parsed.Subject() != p.Subject() {
			t.Errorf("%s: type or subject changed", name)
		}
	}
}

// The emitted members are exactly those of the specification.
func TestStatementForm(t *testing.T) {
	seq := evidence.CaseEvent{
		Hostname: "db.example.com", EntryHeader: evidence.EntryHeader{
			Ledger:     evidence.Position{OrgID: evidencetest.ID("o"), Seq: 42},
			RecordedAt: evidence.At(time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)), Actor: evidence.SystemActor(),
		},
		CaseID: evidencetest.ID("c"), Fingerprint: evidence.DigestOf([]byte("f")), Event: evidence.CaseOwnerAssigned,
		TeamID: evidence.Team{Stated: true},
	}
	got, err := evidence.MarshalStatement(&seq)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"_type":"https://in-toto.io/Statement/v1","subject":[{"name":"db.example.com","digest":{"sha256":"` +
		evidence.DigestOf([]byte("db.example.com")).String() + `"}}],` +
		`"predicateType":"https://github.com/Mohith-c7/quittance/attestation/case-event/v0.1","predicate":{` +
		`"ledger":{"orgId":"` + evidencetest.ID("o").String() + `","seq":42,"prevEntryHash":"` + strings.Repeat("0", 64) + `"},` +
		`"recordedAt":"2026-01-05T09:00:00Z","actor":{"type":"system","id":"system","authMethod":"none"},` +
		`"caseId":"` + evidencetest.ID("c").String() + `","fingerprint":"` + evidence.DigestOf([]byte("f")).String() + `",` +
		`"event":"owner_assigned","teamId":null}}`
	if string(got) != want {
		t.Errorf("statement = %s\nwant        %s", got, want)
	}
}

type object = map[string]any

// change decodes a statement, applies f to the statement and its predicate, and encodes it again.
func change(t *testing.T, p evidence.Predicate, f func(statement, predicate object)) []byte {
	t.Helper()
	raw, err := evidence.MarshalStatement(p)
	if err != nil {
		t.Fatal(err)
	}
	var s object
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	f(s, s["predicate"].(object))
	if raw, err = json.Marshal(s); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestUnknownMembersAreIgnored(t *testing.T) {
	for name, p := range samples(t) {
		raw := change(t, p, func(s, p object) {
			s["future"], p["future"] = 1, object{"a": []any{nil}}
			subject := s["subject"].([]any)[0].(object)
			subject["annotations"] = object{"x": 1}
			subject["digest"].(object)["sha512"] = "00"
		})
		if _, err := evidence.ParseStatement(raw); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Removing any member that the encoder writes, or giving it a value of another type, makes the statement
// invalid. The exceptions are optional by the specification.
func TestEveryMemberIsRequired(t *testing.T) {
	optional := map[string]bool{
		"ActionEvent approved.approvalExpiresAt": true,
		"ActionEvent succeeded.resultCode":       true,
		"OwnershipProof failed.validUntil":       true,
		"CaseEvent finding_added.severity":       true,
	}
	for name, p := range samples(t) {
		var members []string
		change(t, p, func(_, p object) {
			for m := range maps.Keys(p) {
				members = append(members, m)
			}
		})
		for _, m := range members {
			_, err := evidence.ParseStatement(change(t, p, func(_, p object) { delete(p, m) }))
			if key := name + "." + m; (err == nil) != optional[key] {
				t.Errorf("%s removed: error %v, want optional = %t", key, err, optional[key])
			}
			if _, err := evidence.ParseStatement(change(t, p, func(_, p object) { p[m] = []any{[]any{}} })); err == nil {
				t.Errorf("%s.%s: a value of the wrong type was accepted", name, m)
			}
		}
	}
}

func TestParseStatementRejects(t *testing.T) {
	all := samples(t)
	set := func(path string, value any) func(_, p object) {
		return func(_, p object) {
			parts := strings.Split(path, ".")
			for _, part := range parts[:len(parts)-1] {
				if list, ok := p[part].([]any); ok {
					p = list[0].(object)
				} else {
					p = p[part].(object)
				}
			}
			if last := parts[len(parts)-1]; value == nil {
				delete(p, last)
			} else {
				p[last] = value
			}
		}
	}
	subject := func(f func(s object)) func(s, _ object) {
		return func(s, _ object) { f(s["subject"].([]any)[0].(object)) }
	}
	otherKey := evidence.LedgerKey(evidencetest.Public(evidencetest.Key("other")))
	tests := []struct {
		sample, name string
		change       func(s, p object)
		want         string
	}{
		{"Observation", "statement type", func(s, _ object) { s["_type"] = "https://in-toto.io/Statement/v0.1" }, "statement type"},
		{"Observation", "predicate type", func(s, _ object) { s["predicateType"] = "https://slsa.dev/provenance/v1" }, "unknown predicate type"},
		{"Observation", "predicate missing", func(s, _ object) { delete(s, "predicate") }, "predicate is missing"},
		{"Observation", "no subject", func(s, _ object) { s["subject"] = []any{} }, "exactly one"},
		{"Observation", "two subjects", func(s, _ object) { s["subject"] = append(s["subject"].([]any), s["subject"].([]any)[0]) }, "exactly one"},
		{"Observation", "subject without sha256", subject(func(s object) { s["digest"] = object{"sha512": "00"} }), "sha256 is missing"},
		{"Observation", "subject digest of something else", subject(func(s object) { s["digest"] = object{"sha256": strings.Repeat("ab", 32)} }), "subject digest"},
		{"Observation", "subject other than the target", subject(func(s object) { s["name"] = "other.example.com" }), "subject is"},
		{"KeyEvent genesis", "subject of another organisation", subject(func(s object) { s["name"] = "org:x" }), "subject is"},
		{"CaseEvent created", "subject not a hostname", subject(func(s object) { s["name"] = "DB.example.com" }), "hostname"},
		{"Checkpoint", "subject name", subject(func(s object) { s["name"] = "org:x" }), "subject is"},

		{"Observation", "unknown outcome", set("outcome", "maybe"), "outcome"},
		{"Observation", "unknown netguard", set("netguard", "off"), "netguard"},
		{"Observation", "time with offset", set("startedAt", "2026-01-05T09:00:00+01:00"), "Z suffix"},
		{"Observation", "finished before started", set("finishedAt", "2020-01-01T00:00:00Z"), "before startedAt"},
		{"Observation", "params not an object", set("params", "x"), "params"},
		{"Observation", "facts not an object", set("facts", 1), "facts"},
		{"Observation", "recipe version zero", set("recipe.version", 0), "version"},
		{"Observation", "recipe version a fraction", set("recipe.version", 1.5), "invalid JSON"},
		{"Observation", "recipe id", set("recipe.id", "x\x1b[0m"), "recipe id"},
		{"Observation", "control.resolved missing", set("control.resolved", nil), "control.resolved is missing"},
		{"Observation", "unknown address family", set("control.endpointFamilies", []any{"ipx"}), "endpointFamilies"},
		{"Observation", "address family twice", set("control.endpointFamilies", []any{"ipv4", "ipv4"}), "endpointFamilies"},
		{"Observation", "identifier in capitals", set("runId", strings.ToUpper(evidencetest.ID("x").String())), "UUID"},

		{"KeyEvent genesis", "seq zero", set("ledger.seq", 0), "seq"},
		{"KeyEvent genesis", "prevEntryHash missing", set("ledger.prevEntryHash", nil), "prevEntryHash is missing"},
		{"KeyEvent genesis", "actor type", set("actor.type", "robot"), "actor.type"},
		{"KeyEvent genesis", "actor method", set("actor.authMethod", "password"), "actor.authMethod"},
		{"KeyEvent genesis", "role vantage", set("key.role", "vantage"), "role"},
		{"KeyEvent genesis", "ledger key with a vantage", set("key.vantageId", evidencetest.ID("v").String()), "no vantageId"},
		{"KeyEvent genesis", "fingerprint of another key", set("key.fingerprint", otherKey.Fingerprint.String()), "fingerprint"},
		{"KeyEvent genesis", "short key", set("key.publicKey", "AAAA"), "32 bytes"},
		{"KeyEvent vantage_enrolled", "role ledger", set("key.role", "ledger"), "role"},
		{"KeyEvent vantage_enrolled", "no vantage id", set("key.vantageId", nil), "vantageId"},
		{"KeyEvent vantage_enrolled", "operator class", set("key.operatorClass", "tenant"), "operatorClass"},

		{"PolicyEvent policy_set", "event", set("event", "policy_removed"), "event"},
		{"PolicyEvent policy_set", "m zero", set("policy.quorumM", 0), "quorum"},
		{"PolicyEvent policy_set", "m above n", set("policy.quorumM", 4), "quorum"},
		{"PolicyEvent policy_set", "no majority", set("policy.quorumM", 1), "majority"},
		{"PolicyEvent policy_set", "k zero", set("policy.closureK", 0), "closureK"},
		{"PolicyEvent policy_set", "negative interval", set("policy.closureMinIntervalSeconds", -1), "negative"},
		{"PolicyEvent policy_set", "proof valid for more than 90 days", set("policy.proofValiditySeconds", 7776001), "proofValiditySeconds"},
		{"PolicyEvent policy_set", "window zero", set("policy.verificationWindowSeconds", 0), "verificationWindowSeconds"},
		{"PolicyEvent policy_set", "recheck zero", set("policy.recheckIntervalSeconds", 0), "recheckIntervalSeconds"},
		{"PolicyEvent policy_set", "negative sla", set("policy.slaDays.low", -1), "slaDays"},
		{"PolicyEvent policy_set", "fourEyes missing", set("policy.fourEyes", nil), "fourEyes is missing"},

		{"OwnershipProof issued", "method", set("method", "http_file"), "method"},
		{"OwnershipProof verified", "verdict missing", set("verdict", nil), "verdict must be present"},
		{"OwnershipProof verified", "validUntil missing", set("validUntil", nil), "validUntil"},
		{"OwnershipProof verified", "eligibleVantages missing", set("verdict.eligibleVantages", nil), "eligibleVantages is missing"},
		{"OwnershipProof verified", "verdict of a minority", set("verdict.policy", object{"m": 1, "n": 3}), "majority"},
		{"OwnershipProof verified", "unknown reason", set("verdict.reason", "luck"), "reason"},
		{"OwnershipProof verified", "unknown purpose", set("verdict.purpose", "fun"), "purpose"},
		{"OwnershipProof verified", "reference without outcome", set("verdict.observations.outcome", nil), "observations[0].outcome is missing"},
		{"OwnershipProof verified", "reference with an unknown class", set("verdict.observations.operatorClass", "tenant"), "operatorClass"},

		{"CaseEvent created", "unknown event", set("event", "deleted"), "event"},
		{"CaseEvent created", "unknown state", set("to", "closed"), "unknown value"},
		{"CaseEvent created", "from present", set("from", "new"), "must not have the member from"},
		{"CaseEvent created", "unknown severity", set("severity", "urgent"), "severity"},
		{"CaseEvent created", "new without recipe", set("recipe", nil), "needs the member recipe"},
		{"CaseEvent finding_added", "unknown severity", set("severity", "urgent"), "severity"},
		{"CaseEvent recurrence", "carries a severity", set("severity", "high"), "must not have the member severity"},
		{"CaseEvent finding_added", "carries a state", set("to", "closed_verified"), "must not have the member to"},
		{"CaseEvent verification_run", "negative streak", set("cleanStreak", -1), "cleanStreak"},
		{"CaseEvent fix_claimed", "snapshot without majority", set("policySnapshot.m", 1), "majority"},
		{"CaseEvent fix_claimed", "snapshot without window", set("policySnapshot.windowSeconds", 0), "windowSeconds"},
		{"CaseEvent closed_verified", "no runs", set("closure.runs", []any{}), "closure.runs"},
		{"CaseEvent closed_verified", "closure policy", set("closure.policy.k", 0), "k must be"},
		{"CaseEvent closed_verified", "reproducedBy zero", set("closure.reproducedBy.seq", 0), "reproducedBy"},
		{"CaseEvent risk_accepted", "justification too long", set("justification", strings.Repeat("ü", 2001)), "justification"},
		{"CaseEvent risk_acceptance_ended", "reason", set("reason", "bored"), "reason"},

		{"ActionEvent proposed", "unknown event", set("event", "undone"), "event"},
		{"ActionEvent proposed", "connector version", set("connector.configVersion", 0), "configVersion"},
		{"Checkpoint", "seq zero", set("seq", 0), "seq"},
	}
	for _, tt := range tests {
		t.Run(tt.sample+"/"+tt.name, func(t *testing.T) {
			p, ok := all[tt.sample]
			if !ok {
				t.Fatalf("no sample %q", tt.sample)
			}
			_, err := evidence.ParseStatement(change(t, p, tt.change))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
	if _, err := evidence.ParseStatement(change(t, all["CaseEvent risk_accepted"], set("justification", strings.Repeat("ü", 2000)))); err != nil {
		t.Errorf("a justification of 2000 characters was rejected: %v", err)
	}
}

// Nothing invalid gets signed.
func TestSignValidates(t *testing.T) {
	if _, err := evidence.Sign(&evidence.Checkpoint{}, evidencetest.Key("a")); err == nil {
		t.Error("an empty checkpoint was signed")
	}
	tooLarge := samples(t)["Observation"].(*evidence.Observation)
	tooLarge.Facts = []byte(`{"x":"` + strings.Repeat("a", evidence.MaxEnvelopeBytes) + `"}`)
	if _, err := evidence.Sign(tooLarge, evidencetest.Key("a")); err == nil {
		t.Error("an observation that no verifier accepts was signed")
	}
}
