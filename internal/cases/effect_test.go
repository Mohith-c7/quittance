package cases

import (
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/internal/evidence/rules"
)

func TestHighestSeverity(t *testing.T) {
	t.Parallel()
	const c, h, m, l, i = evidence.SeverityCritical, evidence.SeverityHigh, evidence.SeverityMedium, evidence.SeverityLow, evidence.SeverityInfo
	for _, tt := range []struct {
		in   []evidence.Severity
		want evidence.Severity
	}{
		{[]evidence.Severity{l}, l}, {[]evidence.Severity{i, l, m, h, c}, c}, {[]evidence.Severity{c, h, m, l, i}, c},
		{[]evidence.Severity{i, l}, l}, {[]evidence.Severity{l, m}, m}, {[]evidence.Severity{m, h, l}, h}, {[]evidence.Severity{"severe", i}, i},
	} {
		if got := HighestSeverity(tt.in[0], tt.in[1:]...); got != tt.want {
			t.Errorf("%q: %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestOpen(t *testing.T) {
	t.Parallel()
	mapped, err := newMapper(t).Port(22)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		mapping Mapping
		want    Effect
	}{
		{mapped, Effect{[]Step{{Event: evidence.CaseCreated, To: evidence.StateNew}}, evidence.PurposeReproduce}},
		{Unverifiable(), Effect{Steps: []Step{{Event: evidence.CaseCreated, To: evidence.StateUnverifiable}}}},
	} {
		if got, err := Open(tt.mapping); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%+v, %v, want %+v", got, err, tt.want)
		}
	}
}

var added = Step{Event: evidence.CaseFindingAdded}

// The dedupe branches of section 5, for every state. That of a case whose closure was attested depends on the state in
// which that happened, see recurrenceTable.
var attachTable = map[evidence.State]Effect{
	evidence.StateNew:         {Steps: []Step{added}},
	evidence.StateConfirmed:   {Steps: []Step{added}},
	evidence.StateRemediating: {Steps: []Step{added}},
	evidence.StateVerifying:   {Steps: []Step{added}},
	evidence.StateNotReproduced: {
		[]Step{added, {evidence.CaseStateChanged, evidence.StateNotReproduced, evidence.StateNew, "new_finding"}}, evidence.PurposeReproduce,
	},
	evidence.StateUnverifiable:   {Steps: []Step{added}},
	evidence.StateClosedVerified: {[]Step{added}, evidence.PurposeRegression},
	evidence.StateRiskAccepted:   {Steps: []Step{added}},
}

// A case goes back to the state in which its closure was attested. One that has a recipe is checked again.
var recurrenceTable = map[evidence.State]Effect{
	evidence.StateUnverifiable: {
		Steps: []Step{added, {evidence.CaseRecurrence, evidence.StateClosedAttested, evidence.StateUnverifiable, ""}},
	},
	evidence.StateNew: {
		[]Step{added, {evidence.CaseRecurrence, evidence.StateClosedAttested, evidence.StateNew, ""}}, evidence.PurposeReproduce,
	},
}

func TestAttach(t *testing.T) {
	t.Parallel()
	for _, state := range evidence.States() {
		if state == evidence.StateClosedAttested {
			continue
		}
		want, ok := attachTable[state]
		if !ok {
			t.Errorf("no expectation for the state %s", state)
			continue
		}
		got, err := Attach(state, "")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v, want %+v", state, got, err, want)
		}
		for _, s := range got.Steps {
			if s.To == evidence.StateConfirmed {
				t.Errorf("%s: a finding confirms an exposure", state)
			}
		}
	}
	for _, state := range []evidence.State{"", "closed"} {
		if got, err := Attach(state, ""); err == nil {
			t.Errorf("%q: %+v", state, got)
		}
	}
}

func TestAttachToAnAttestedCase(t *testing.T) {
	t.Parallel()
	for _, from := range append([]evidence.State{"", "closed"}, evidence.States()...) {
		got, err := Attach(evidence.StateClosedAttested, from)
		if want, possible := recurrenceTable[from]; (err == nil) != possible || !reflect.DeepEqual(got, want) {
			t.Errorf("attested from %q: %+v, %v, want %+v", from, got, err, want)
		}
	}
}

func TestIllegalEffectIsAnError(t *testing.T) {
	t.Parallel()
	_, err := legal(Effect{Steps: []Step{added, {evidence.CaseStateChanged, evidence.StateClosedVerified, evidence.StateNew, "x"}}})
	var violation *rules.Violation
	if !errors.As(err, &violation) || violation.Code != rules.IllegalTransition {
		t.Errorf("%v", err)
	}
}

// Every step is an entry that evidence-spec.md, section 4.6, allows as it stands.
func TestStepsAreValidLedgerEntries(t *testing.T) {
	t.Parallel()
	mapping, err := newMapper(t).Port(22)
	if err != nil {
		t.Fatal(err)
	}
	effects := []Effect{}
	for _, m := range []Mapping{mapping, Unverifiable()} {
		e, err := Open(m)
		if err != nil {
			t.Fatal(err)
		}
		effects = append(effects, e)
	}
	for _, state := range evidence.States() {
		for _, attestedFrom := range []evidence.State{evidence.StateUnverifiable, evidence.StateNew} {
			e, err := Attach(state, attestedFrom)
			if err != nil {
				t.Fatal(err)
			}
			effects = append(effects, e)
		}
	}
	events := map[evidence.CaseEventType]bool{}
	for _, effect := range effects {
		for i, s := range effect.Steps {
			entry := &evidence.CaseEvent{
				Hostname: "www.example.com", CaseID: evidencetest.ID("case"), Fingerprint: evidence.DigestOf([]byte("case")),
				Event: s.Event, From: s.From, To: s.To, Reason: s.Reason,
				EntryHeader: evidence.EntryHeader{
					Ledger:     evidence.Position{OrgID: evidencetest.ID("org"), Seq: uint64(i + 2), PrevEntryHash: evidence.DigestOf([]byte("previous"))},
					RecordedAt: evidence.At(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)), Actor: evidencetest.User("analyst"),
				},
			}
			if slices.Contains([]evidence.CaseEventType{evidence.CaseCreated, evidence.CaseFindingAdded}, s.Event) {
				entry.Source, entry.Severity = SourceNuclei, evidence.SeverityLow
			}
			if s.Event == evidence.CaseCreated {
				if s.To == evidence.StateNew {
					entry.Recipe, entry.Params = &mapping.Recipe, jsontext.Value(mapping.Params)
				}
			}
			if err := entry.Validate(); err != nil {
				t.Errorf("%+v: %v", s, err)
			}
			events[s.Event] = true
		}
	}
	if len(events) != 4 {
		t.Errorf("events %v", events)
	}
}

// Which findings the ledger can do without, once there are very many (ADR 0016, section 7).
func TestRepeats(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	sources := []string{SourceNuclei}
	for _, state := range evidence.States() {
		f := Facts{State: state, Severity: evidence.SeverityHigh}
		want := state != evidence.StateNotReproduced && state != evidence.StateClosedAttested && state != evidence.StateClosedVerified
		if state == evidence.StateClosedVerified {
			f.Watch = &Watch{Since: at}
		}
		for _, severity := range []evidence.Severity{evidence.SeverityHigh, evidence.SeverityLow} {
			if got := Repeats(f, sources, SourceNuclei, severity); got != want {
				t.Errorf("%s, %s: %v", state, severity, got)
			}
		}
		if Repeats(f, sources, SourceNuclei, evidence.SeverityCritical) || Repeats(f, sources, SourceManual, evidence.SeverityHigh) {
			t.Errorf("%s: a higher severity or another source is news", state)
		}
	}
	// A closed case is checked again after a finding. Until somebody has looked, another one changes nothing.
	f := Facts{State: evidence.StateClosedVerified, Severity: evidence.SeverityHigh, Watch: &Watch{Since: at, FindingAt: at.Add(time.Hour)}}
	if !Repeats(f, sources, SourceNuclei, evidence.SeverityHigh) {
		t.Error("the check is wanted already")
	}
	f.Last = &LastRun{CreatedAt: at.Add(2 * time.Hour)}
	if Repeats(f, sources, SourceNuclei, evidence.SeverityHigh) {
		t.Error("somebody has looked since, so this asks for another check")
	}
}
