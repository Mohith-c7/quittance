package evidence_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// The limits of section 1 of the specification, at and just past each limit.
func TestEnvelopeLimitsAreExact(t *testing.T) {
	envelope := func(signatures int, extra string) string {
		return `{"payloadType":"t","payload":"","signatures":[` +
			strings.TrimSuffix(strings.Repeat(`{"sig":""},`, signatures), ",") + `]` + extra + `}`
	}
	members := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, `,"m%d":0`, i)
		}
		return b.String()
	}
	list := func(n int) string { return `,"x":[` + strings.TrimSuffix(strings.Repeat("0,", n), ",") + `]` }
	nested := func(n int) string { return `,"x":` + strings.Repeat("[", n) + strings.Repeat("]", n) }
	pad := func(size int) string {
		return envelope(1, strings.Repeat(" ", size-len(envelope(1, ""))))
	}
	for _, tt := range []struct {
		name string
		raw  string
		ok   bool
	}{
		{"16 signatures", envelope(16, ""), true},
		{"17 signatures", envelope(17, ""), false},
		{"1024 members", envelope(1, members(1024-3)), true},
		{"1025 members", envelope(1, members(1025-3)), false},
		{"4096 elements", envelope(1, list(4096)), true},
		{"4097 elements", envelope(1, list(4097)), false},
		{"32 levels", envelope(1, nested(31)), true},
		{"33 levels", envelope(1, nested(32)), false},
		{"1 MiB", pad(evidence.MaxEnvelopeBytes), true},
		{"1 MiB and a byte", pad(evidence.MaxEnvelopeBytes + 1), false},
	} {
		if _, err := evidence.ParseEnvelope([]byte(tt.raw)); (err == nil) != tt.ok {
			t.Errorf("%s: error = %v, want accepted = %t", tt.name, err, tt.ok)
		}
	}
}

// A member name that occurs twice is refused at every level, also inside the free-form parts of a predicate,
// where two readers could otherwise see two different checks.
func TestDuplicateMembersInsideThePayload(t *testing.T) {
	s, err := evidence.MarshalStatement(samples(t)["Observation"])
	if err != nil {
		t.Fatal(err)
	}
	statement := string(s)
	for name, change := range map[string][2]string{
		"statement":      {`{"_type":`, `{"_type":"x","_type":`},
		"subject":        {`{"name":`, `{"name":"x","name":`},
		"predicate":      {`"outcome":`, `"outcome":"exposed","outcome":`},
		"params":         {`"params":{`, `"params":{"dup":1,"dup":2,`},
		"nested params":  {`"params":{`, `"params":{"a":{"dup":1,"dup":1},`},
		"escaped member": {`"outcome":`, `"\u006futcome":"exposed","outcome":`},
	} {
		if !strings.Contains(statement, change[0]) {
			t.Fatalf("%s: the statement has no %s", name, change[0])
		}
		if _, err := evidence.ParseStatement([]byte(strings.Replace(statement, change[0], change[1], 1))); err == nil {
			t.Errorf("%s: a duplicate member was accepted", name)
		}
	}
}
