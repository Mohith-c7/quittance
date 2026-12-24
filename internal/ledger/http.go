package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// CodeKeyChanged is the problem code for a rotation that came second.
const CodeKeyChanged = "ledger_key_changed"

// Caller is who makes a request. The package that knows about credentials is above this one, so whoever builds the
// route table passes in how to find out.
type Caller struct {
	OrgID uuid.UUID
	// UserID is Nil if the caller is an API key.
	UserID uuid.UUID
	Actor  evidence.Actor
}

// AuditEvent returns an event caused by the caller, about their organisation. An API key has no user, so the event
// names the key.
func (c Caller) AuditEvent(at time.Time, action audit.Action, details map[string]string) audit.Event {
	if c.UserID == uuid.Nil() {
		details["apiKeyId"] = c.Actor.ID
	}
	return audit.Event{
		OrgID: c.OrgID, At: at, Action: action, ActorID: c.UserID,
		TargetType: audit.TargetOrganization, TargetID: c.OrgID, Details: details,
	}
}

// API has the handlers of this package.
type API struct {
	st     *store.Store
	ledger *Ledger
	logger *slog.Logger
	caller func(context.Context) Caller
}

// NewAPI returns the handlers.
func NewAPI(st *store.Store, l *Ledger, logger *slog.Logger, caller func(context.Context) Caller) *API {
	return &API{st: st, ledger: l, logger: logger, caller: caller}
}

type entryBody struct {
	Seq        uint64          `json:"seq"`
	Kind       Kind            `json:"kind"`
	Event      string          `json:"event"`
	Summary    string          `json:"summary"`
	RecordedAt time.Time       `json:"recordedAt"`
	Actor      evidence.Actor  `json:"actor"`
	EntryHash  evidence.Digest `json:"entryHash"`
}

func newEntryBody(e Entry) entryBody {
	event, summary := Describe(e.Predicate)
	return entryBody{
		Seq: e.Seq, Kind: e.Kind, Event: event, Summary: summary, RecordedAt: e.RecordedAt,
		Actor: e.Predicate.Header().Actor, EntryHash: e.Hash,
	}
}

type keyBody struct {
	Fingerprint   string          `json:"fingerprint"`
	PublicKey     evidence.Base64 `json:"publicKey"`
	ActiveFromSeq uint64          `json:"activeFromSeq"`
	RetiredAtSeq  uint64          `json:"retiredAtSeq,omitempty"`
	CreatedAt     time.Time       `json:"createdAt"`
	RetiredAt     *time.Time      `json:"retiredAt,omitempty"`
}

func newKeyBody(k Key) keyBody {
	return keyBody{
		Fingerprint: evidence.FormatFingerprint(k.Fingerprint()), PublicKey: evidence.Base64(k.Public),
		ActiveFromSeq: k.ActiveFromSeq, RetiredAtSeq: k.RetiredAtSeq, CreatedAt: k.CreatedAt, RetiredAt: k.RetiredAt,
	}
}

// ListEntries serves the entries of the ledger, the newest first.
func (a *API) ListEntries(w http.ResponseWriter, r *http.Request) {
	var v httpx.Validator
	q := httpx.ParseQuery(&v, r)
	page := httpx.ParseSeqPage(&v, q, "kind", "from", "to")
	f := Filter{Kind: Kind(q.Get("kind")), From: v.Time(q, "from"), To: v.Time(q, "to")}
	if q.Has("kind") {
		known := false
		for _, k := range kinds {
			known = known || k == f.Kind
		}
		v.Check(known, "kind", "Unknown kind.")
	}
	if !v.Valid(w, r) {
		return
	}
	orgID := a.caller(r.Context()).OrgID
	var bodies []entryBody
	if err := a.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) error {
		entries, err := List(ctx, tx, orgID, f, page)
		for _, e := range entries {
			bodies = append(bodies, newEntryBody(e))
		}
		return err
	}); err != nil {
		httpx.ServerError(w, r, a.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.NewSeqList(bodies, page.Limit, func(e entryBody) uint64 { return e.Seq }))
}

// GetEntry serves one entry with everything that is needed to check it by hand.
func (a *API) GetEntry(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.ParseUint(r.PathValue("seq"), 10, 63)
	if err != nil {
		httpx.WriteNotFound(w, r)
		return
	}
	orgID := a.caller(r.Context()).OrgID
	var e Entry
	var key Key
	err = a.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
		if e, err = ReadEntry(ctx, tx, orgID, seq); err != nil {
			return err
		}
		key, err = keyFor(ctx, tx, orgID, seq)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) && e.Seq == 0 {
		httpx.WriteNotFound(w, r)
		return
	}
	if err != nil {
		httpx.ServerError(w, r, a.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		entryBody
		PrevEntryHash  evidence.Digest `json:"prevEntryHash"`
		EnvelopeDigest evidence.Digest `json:"envelopeDigest"`
		Envelope       evidence.Base64 `json:"envelope"`
		Statement      json.RawMessage `json:"statement"`
		SigningKey     keyBody         `json:"signingKey"`
	}{
		newEntryBody(e), e.Predicate.Header().Ledger.PrevEntryHash, e.Envelope.Digest(), e.Envelope.Bytes(),
		e.Envelope.Payload(), newKeyBody(key),
	})
}

// ListKeys serves the ledger keys, the active one first.
func (a *API) ListKeys(w http.ResponseWriter, r *http.Request) {
	var v httpx.Validator
	page := httpx.ParseSeqPage(&v, httpx.ParseQuery(&v, r))
	if !v.Valid(w, r) {
		return
	}
	orgID := a.caller(r.Context()).OrgID
	var bodies []keyBody
	if err := a.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) error {
		keys, err := ListKeys(ctx, tx, orgID, page)
		for _, k := range keys {
			bodies = append(bodies, newKeyBody(k))
		}
		return err
	}); err != nil {
		httpx.ServerError(w, r, a.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.NewSeqList(bodies, page.Limit, func(k keyBody) uint64 { return k.ActiveFromSeq }))
}

// RotateKey replaces the ledger key. The caller names the key they mean to replace, so that a repeated request, or
// two admins at once, rotate only once.
func (a *API) RotateKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CurrentFingerprint string `json:"currentFingerprint"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	current, err := evidence.ParseFingerprint(in.CurrentFingerprint)
	v.Check(err == nil, "currentFingerprint", "Must be the fingerprint of the ledger key, such as ed25519:0a1b…")
	if !v.Valid(w, r) {
		return
	}
	c := a.caller(r.Context())
	var active Key
	err = a.st.TenantTx(r.Context(), c.OrgID, func(ctx context.Context, tx store.Tx) error {
		writer, err := a.ledger.Lock(ctx, tx, c.OrgID)
		if err != nil {
			return err
		}
		e, err := writer.Rotate(ctx, c.Actor, current)
		if err != nil {
			return err
		}
		if active, err = keyFor(ctx, tx, c.OrgID, e.Seq+1); err != nil {
			return err
		}
		return audit.Record(ctx, tx, c.AuditEvent(e.RecordedAt, audit.LedgerKeyRotated, map[string]string{
			"seq": strconv.FormatUint(e.Seq, 10), "from": evidence.FormatFingerprint(current), "to": evidence.FormatFingerprint(active.Fingerprint()),
		}))
	})
	if errors.Is(err, ErrKeyChanged) {
		httpx.WriteProblem(w, r, http.StatusConflict, CodeKeyChanged, "This is not the current ledger key. It may have been rotated already.")
		return
	}
	if err != nil {
		httpx.ServerError(w, r, a.logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, newKeyBody(active))
}

// IssueCheckpoint makes a checkpoint of the head, or returns the one from the last minute.
func (a *API) IssueCheckpoint(w http.ResponseWriter, r *http.Request) {
	c := a.caller(r.Context())
	var checkpoint Checkpoint
	var key Key
	status := http.StatusOK
	if err := a.st.TenantTx(r.Context(), c.OrgID, func(ctx context.Context, tx store.Tx) error {
		writer, err := a.ledger.Lock(ctx, tx, c.OrgID)
		if err != nil {
			return err
		}
		var issued bool
		if checkpoint, issued, err = writer.Checkpoint(ctx); err != nil {
			return err
		}
		if key, err = keyFor(ctx, tx, c.OrgID, checkpoint.Seq+1); err != nil || !issued {
			return err
		}
		status = http.StatusCreated
		return audit.Record(ctx, tx, c.AuditEvent(checkpoint.IssuedAt, audit.CheckpointIssued, map[string]string{
			"seq": strconv.FormatUint(checkpoint.Seq, 10), "checkpointId": checkpoint.ID.String(),
		}))
	}); err != nil {
		httpx.ServerError(w, r, a.logger, err)
		return
	}
	httpx.WriteJSON(w, status, struct {
		ID         uuid.UUID       `json:"id"`
		Seq        uint64          `json:"seq"`
		HeadHash   evidence.Digest `json:"headHash"`
		IssuedAt   time.Time       `json:"issuedAt"`
		SigningKey string          `json:"signingKey"`
	}{checkpoint.ID, checkpoint.Seq, checkpoint.HeadHash, checkpoint.IssuedAt, evidence.FormatFingerprint(key.Fingerprint())})
}

// DownloadCheckpoint serves the exact bytes that were signed, as a file for `quittance verify --checkpoint`.
func (a *API) DownloadCheckpoint(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "checkpointId")
	if !ok {
		return
	}
	orgID := a.caller(r.Context()).OrgID
	var c Checkpoint
	err := a.st.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) (err error) {
		c, err = ReadCheckpoint(ctx, tx, orgID, id)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteNotFound(w, r)
		return
	}
	if err != nil {
		httpx.ServerError(w, r, a.logger, err)
		return
	}
	httpx.WriteFile(w, fmt.Sprintf("quittance-checkpoint-%s-%d.json", orgID, c.Seq), c.Envelope.Bytes())
}
