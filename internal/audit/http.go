package audit

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// ListHandler serves the events of one organisation. orgOf returns the organisation of the request; it is
// passed in because the package that knows about credentials is above this one.
func ListHandler(st *store.Store, logger *slog.Logger, orgOf func(context.Context) uuid.UUID) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v httpx.Validator
		q := httpx.ParseQuery(&v, r)
		page := httpx.ParsePage(&v, q, "action", "actorUserId", "from", "to")
		var f filter
		if q.Has("action") {
			f.action = new(q.Get("action"))
			v.Check(slices.Contains(actions, Action(*f.action)), "action", "Unknown action.")
		}
		if q.Has("actorUserId") {
			id, err := uuid.Parse(q.Get("actorUserId"))
			v.Check(err == nil, "actorUserId", "Must be a UUID.")
			f.actor = &id
		}
		instant := func(name string) *time.Time {
			if !q.Has(name) {
				return nil
			}
			t, err := time.Parse(time.RFC3339, q.Get(name))
			v.Check(err == nil, name, "Must be a time such as 2026-01-31T00:00:00Z.")
			return &t
		}
		f.from, f.to = instant("from"), instant("to")
		if !v.Valid(w, r) {
			return
		}

		orgID := orgOf(r.Context())
		var entries []entry
		if err := st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
			entries, err = list(ctx, tx, orgID, f, page)
			return err
		}); err != nil {
			httpx.ServerError(w, r, logger, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, httpx.NewList(entries, page.Limit, entry.position))
	})
}
