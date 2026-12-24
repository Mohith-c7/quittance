package policy

import (
	"maps"
	"testing"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

func TestDefaultPolicyIsValid(t *testing.T) {
	if problems := Default().Validate(); len(problems) > 0 {
		t.Errorf("problems = %+v", problems)
	}
	if err := Default().Policy.Validate(); err != nil {
		t.Error(err)
	}
}

// E4.5: 1 <= M <= N, and N = 1 or 2M > N. The server and the verifier must agree on every pair.
func TestQuorumRule(t *testing.T) {
	for m := -1; m <= 8; m++ {
		for n := -1; n <= 8; n++ {
			s := Default()
			s.Policy.QuorumM, s.Policy.QuorumN = m, n
			want := 1 <= m && m <= n && (n == 1 || 2*m > n)
			if got := len(s.Validate()) == 0; got != want {
				t.Errorf("%d of %d: accepted = %v, want %v", m, n, got, want)
			}
			if got := s.Policy.Validate() == nil; got != want {
				t.Errorf("%d of %d: the verifier accepts = %v, want %v", m, n, got, want)
			}
		}
	}
}

func TestValidateNamesTheField(t *testing.T) {
	for field, change := range map[string]func(*Settings){
		"policy.quorumM":                   func(s *Settings) { s.Policy.QuorumM = 1 },
		"policy.quorumN":                   func(s *Settings) { s.Policy.QuorumN = 26 },
		"policy.closureK":                  func(s *Settings) { s.Policy.ClosureK = 0 },
		"policy.closureMinIntervalSeconds": func(s *Settings) { s.Policy.ClosureMinIntervalSeconds = -1 },
		"policy.verificationWindowSeconds": func(s *Settings) { s.Policy.VerificationWindowSeconds = s.Policy.ClosureMinIntervalSeconds },
		"policy.recheckIntervalSeconds":    func(s *Settings) { s.Policy.RecheckIntervalSeconds = hour - 1 },
		"policy.proofValiditySeconds":      func(s *Settings) { s.Policy.ProofValiditySeconds = 90*day + 1 },
		"policy.slaDays.critical":          func(s *Settings) { s.Policy.SLADays.Critical = 0 },
		"policy.slaDays.low":               func(s *Settings) { s.Policy.SLADays.Low = 3651 },
		"quotas.maxHostnames":              func(s *Settings) { s.Quotas.MaxHostnames = 10_001 },
		"quotas.maxOpenCases":              func(s *Settings) { s.Quotas.MaxOpenCases = 0 },
		"quotas.maxPendingRuns":            func(s *Settings) { s.Quotas.MaxPendingRuns = 0 },
		"quotas.maxRunsPerHour":            func(s *Settings) { s.Quotas.MaxRunsPerHour = 6_001 },
		"quotas.minCheckSpacingSeconds":    func(s *Settings) { s.Quotas.MinCheckSpacing = 9 },
	} {
		s := Default()
		change(&s)
		if got := s.Validate(); len(got) != 1 || got[0].Field != field {
			t.Errorf("%s: problems = %+v", field, got)
		}
	}
}

// The clean runs of one hostname have to fit into the window with the spacing between them.
func TestCleanRunsMustFitIntoTheWindow(t *testing.T) {
	for k, want := range map[int]bool{1: true, 60: true, 61: false, 62: false} { // 60 s between each two, in an hour.
		s := Default()
		s.Policy.ClosureK, s.Policy.ClosureMinIntervalSeconds, s.Policy.VerificationWindowSeconds = k, 0, hour
		got := s.Validate()
		if (len(got) == 0) != want || !want && got[0].Field != "policy.verificationWindowSeconds" {
			t.Errorf("%d runs: problems = %+v, want accepted = %v", k, got, want)
		}
	}
}

// Whatever the server accepts at its limits, the verifier accepts too.
func TestLimitsAreWithinThoseOfTheVerifier(t *testing.T) {
	low, high := Default(), Default()
	low.Policy = evidence.Policy{
		QuorumM: 1, QuorumN: 1, ClosureK: 1, VerificationWindowSeconds: hour, RecheckIntervalSeconds: hour, ProofValiditySeconds: 2 * day,
		SLADays: evidence.SLADays{Critical: 1, High: 1, Medium: 1, Low: 1},
	}
	high.Policy = evidence.Policy{
		QuorumM: 25, QuorumN: 25, ClosureK: 100, ClosureMinIntervalSeconds: 30 * day, VerificationWindowSeconds: 365 * day,
		RecheckIntervalSeconds: 90 * day, ProofValiditySeconds: 90 * day, SLADays: evidence.SLADays{Critical: 3650, High: 3650, Medium: 3650, Low: 3650},
	}
	for name, s := range map[string]Settings{"low": low, "high": high} {
		if problems, err := s.Validate(), s.Policy.Validate(); len(problems) > 0 || err != nil {
			t.Errorf("%s: %+v, %v", name, problems, err)
		}
	}
}

func TestChanges(t *testing.T) {
	next := Default()
	if got := Default().changes(next); len(got) != 0 {
		t.Errorf("changes = %v", got)
	}
	next.Policy.QuorumM, next.Policy.FourEyes, next.Quotas.MaxHostnames = 3, false, 7
	want := map[string]string{"policy.quorumM": "2 -> 3", "policy.fourEyes": "true -> false", "quotas.maxHostnames": "500 -> 7"}
	if got := Default().changes(next); !maps.Equal(got, want) {
		t.Errorf("changes = %v, want %v", got, want)
	}
}
