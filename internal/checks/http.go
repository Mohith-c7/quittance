package checks

import (
	"context"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// API has the handlers of this package.
type API struct {
	st     *store.Store
	logger *slog.Logger
	orgOf  func(context.Context) uuid.UUID
}

// NewAPI returns the handlers. orgOf returns the organisation of a request.
func NewAPI(st *store.Store, logger *slog.Logger, orgOf func(context.Context) uuid.UUID) *API {
	return &API{st: st, logger: logger, orgOf: orgOf}
}

// GetRun serves a run with everything that its vantage points have recorded.
func (a *API) GetRun(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "runId")
	if !ok {
		return
	}
	orgID := a.orgOf(r.Context())
	var detail runDetail
	err := a.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
		detail, err = readRunDetail(ctx, tx, orgID, id)
		return err
	})
	switch {
	case notFound(err):
		httpx.WriteNotFound(w, r)
	case err != nil:
		httpx.ServerError(w, r, a.logger, err)
	default:
		httpx.WriteJSON(w, http.StatusOK, detail)
	}
}

// DownloadObservation serves the exact bytes that a vantage point has signed and sent.
func (a *API) DownloadObservation(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "observationId")
	if !ok {
		return
	}
	orgID := a.orgOf(r.Context())
	var envelope []byte
	err := a.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
		envelope, err = readEnvelope(ctx, tx, orgID, id)
		return err
	})
	switch {
	case notFound(err):
		httpx.WriteNotFound(w, r)
	case err != nil:
		httpx.ServerError(w, r, a.logger, err)
	default:
		httpx.WriteFile(w, "quittance-observation-"+id.String()+".json", envelope)
	}
}
