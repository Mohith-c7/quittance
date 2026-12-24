package policy

import "testing"

// Added by the independent QA review of phase 2, part B.

// The clean runs of a verification are checks of one hostname, so quotas.minCheckSpacingSeconds lies between each two of
// them (ARCHITECTURE.md, section 6). If the window ends before closureK runs fit into it, no fix can ever be verified.
// Validate refuses the same consequence of closureMinIntervalSeconds, with that reason.
func TestQAPolicyUnderWhichNoFixCanBeVerified(t *testing.T) {
	for name, change := range map[string]func(*Settings){
		"3 runs, a day apart, in an hour": func(s *Settings) {
			s.Policy.ClosureMinIntervalSeconds, s.Policy.VerificationWindowSeconds, s.Quotas.MinCheckSpacing = 0, hour, day
		},
		"100 runs, a day apart, in the default 7 days": func(s *Settings) {
			s.Policy.ClosureK, s.Quotas.MinCheckSpacing = 100, day
		},
	} {
		s := Default()
		change(&s)
		needed := int64(s.Policy.ClosureK-1) * s.Quotas.MinCheckSpacing
		if needed <= s.Policy.VerificationWindowSeconds {
			t.Fatalf("%s: the test is wrong", name)
		}
		if problems := s.Validate(); len(problems) == 0 {
			t.Errorf("%s: accepted, but the runs need %d s and the window has %d s", name, needed, s.Policy.VerificationWindowSeconds)
		}
	}
}
