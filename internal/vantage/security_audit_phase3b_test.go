package vantage

import (
	"fmt"
	"testing"
)

// An enrolment token is as good as the right to add a vantage point, on which the evidence of every organisation then rests.
// Locking an account out of the installation stops its sessions and its API keys (threat model, A11), and has to stop the
// tokens that it has made too.
func TestAuditTokenOfALockedOutOperatorDoesNotEnrol(t *testing.T) {
	for name, change := range map[string]string{
		"account disabled":      "disabled_at = now()",
		"no longer an operator": "is_operator = false",
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			token := e.token("vp-rogue")
			e.DB.ExecAdmin(t, fmt.Sprintf(`update users set %s where id = '%s'`, change, e.operator.UserID))
			if id, err := Enrol(e.Context(), e.server, token, e.stateFile(), e.Logger()); err == nil {
				t.Errorf("the token still enrols: vantage point %s (%s) is active", id.ID, id.Name)
			}
		})
	}
}
