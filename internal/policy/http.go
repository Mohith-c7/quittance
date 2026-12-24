package policy

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
)

// CodePolicyChanged is the problem code for a change that is based on an old version.
const CodePolicyChanged = "policy_changed"

// API has the handlers of this package.
type API struct {
	st     *store.Store
	ledger *ledger.Ledger
	logger *slog.Logger
	caller func(context.Context) ledger.Caller
}

// NewAPI returns the handlers.
func NewAPI(st *store.Store, l *ledger.Ledger, logger *slog.Logger, caller func(context.Context) ledger.Caller) *API {
	return &API{st: st, ledger: l, logger: logger, caller: caller}
}

func (a *API) write(w http.ResponseWriter, c Current) {
	httpx.WriteJSON(w, http.StatusOK, struct {
		Version     uint64          `json:"version"`
		ChangedAt   time.Time       `json:"changedAt"`
		Policy      evidence.Policy `json:"policy"`
		Quotas      Quotas          `json:"quotas"`
		RunningWork []string        `json:"runningWork"`
	}{c.Version, c.ChangedAt, c.Policy, c.Quotas, RunningWork()})
}

// Get serves the policy in force.
func (a *API) Get(w http.ResponseWriter, r *http.Request) {
	orgID := a.caller(r.Context()).OrgID
	var c Current
	if err := a.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
		c, err = Get(ctx, tx, orgID)
		return err
	}); err != nil {
		httpx.ServerError(w, r, a.logger, err)
		return
	}
	a.write(w, c)
}

// signedInput is evidence.Policy with a member whose absence can be seen.
type signedInput struct {
	evidence.Policy
	FourEyes *bool `json:"fourEyes"`
}

// Put replaces the whole policy. Every member is required: a missing one must not silently switch something off.
func (a *API) Put(w http.ResponseWriter, r *http.Request) {
	// No number may be negative, so one that the request leaves out does not pass the validation.
	const missing = -1
	in := struct {
		Version uint64      `json:"version"`
		Policy  signedInput `json:"policy"`
		Quotas  Quotas      `json:"quotas"`
	}{
		Policy: signedInput{Policy: evidence.Policy{
			QuorumM: missing, QuorumN: missing, ClosureK: missing, ClosureMinIntervalSeconds: missing,
			VerificationWindowSeconds: missing, RecheckIntervalSeconds: missing, ProofValiditySeconds: missing,
			SLADays: evidence.SLADays{Critical: missing, High: missing, Medium: missing, Low: missing},
		}},
		Quotas: Quotas{missing, missing, missing, missing, missing},
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	s := Settings{Policy: in.Policy.Policy, Quotas: in.Quotas}
	var v httpx.Validator
	v.Check(in.Version >= 1, "version", "Must be the version of the policy that this change is based on.")
	v.Check(in.Policy.FourEyes != nil, "policy.fourEyes", "Must be true or false.")
	if in.Policy.FourEyes != nil {
		s.Policy.FourEyes = *in.Policy.FourEyes
	}
	for _, p := range s.Validate() {
		v.Check(false, p.Field, p.Message)
	}
	if !v.Valid(w, r) {
		return
	}

	c := a.caller(r.Context())
	var changed Current
	err := a.st.TenantTx(r.Context(), c.OrgID, func(ctx context.Context, tx store.Tx) error {
		writer, err := a.ledger.Lock(ctx, tx, c.OrgID)
		if err != nil {
			return err
		}
		var changes map[string]string
		if changed, changes, err = Change(ctx, tx, writer, c.OrgID, c.Actor, in.Version, s); err != nil || len(changes) == 0 {
			return err
		}
		changes["seq"] = strconv.FormatUint(changed.Version, 10)
		return audit.Record(ctx, tx, c.AuditEvent(changed.ChangedAt, audit.PolicyChanged, changes))
	})
	if errors.Is(err, ErrVersion) {
		httpx.WriteProblem(w, r, http.StatusConflict, CodePolicyChanged, "Somebody else has changed the policy. Read it again and repeat your change.")
		return
	}
	if err != nil {
		httpx.ServerError(w, r, a.logger, err)
		return
	}
	a.write(w, changed)
}
