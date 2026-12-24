package store_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

// Added by the phase 0 security audit. A superuser connection must be refused however the connection URL
// tries to present it as the runtime role: TestCheckRuntimeRole covers the `role` parameter; these are the
// other start-up settings that change the identity a session reports.
func TestCheckRuntimeRoleIgnoresStartUpDisguises(t *testing.T) {
	db := testutil.NewDB(t)
	ctx := testContext(t)
	appRole := userOf(t, db.RuntimeURL)
	separator := "?"
	if strings.Contains(db.AdminURL, "?") {
		separator = "&"
	}
	for name, param := range map[string]string{
		"session_authorization parameter":  "session_authorization=" + appRole,
		"session_authorization in options": "options=-c%20session_authorization%3D" + appRole,
		"role in options":                  "options=-c%20role%3D" + appRole,
	} {
		t.Run(name, func(t *testing.T) {
			st, err := store.Open(ctx, db.AdminURL+separator+param)
			if err != nil {
				// A server that rejects the setting outright is as good as a refusal by the check.
				t.Skipf("the server refused the connection: %v", err)
			}
			defer st.Close()
			var privileged *store.PrivilegedRoleError
			if err := st.CheckRuntimeRole(ctx); !errors.As(err, &privileged) {
				t.Errorf("err = %v, want a PrivilegedRoleError", err)
			}
		})
	}
}
