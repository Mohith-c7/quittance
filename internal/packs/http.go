package packs

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Codes of problem documents.
const (
	CodeEmptyPeriod   = "empty_period"
	CodeTooLarge      = "pack_too_large"
	CodeQuotaExceeded = "pack_quota_exceeded"
	CodeBusy          = "packs_busy"
)

const (
	// workTimeout bounds how long a request may work on a pack once it has its turn.
	workTimeout = 2 * time.Minute
	// answerTimeout is for the answer itself, once the work is done or given up.
	answerTimeout = 10 * time.Second
	// busyRetryAfter is about as long as the largest pack takes.
	busyRetryAfter = 30 * time.Second

	// A download is over when the client does not take a part of partBytes within partTimeout (about 70 kbit/s), or the
	// whole file within transferTimeout (about 1 Mbit/s for the largest pack).
	partTimeout     = 30 * time.Second
	transferTimeout = 10 * time.Minute
)

type body struct {
	ID                 uuid.UUID       `json:"id"`
	From               time.Time       `json:"from"`
	To                 time.Time       `json:"to"`
	FromEntry          uint64          `json:"fromEntry"`
	ToEntry            uint64          `json:"toEntry"`
	HeadEntry          uint64          `json:"headEntry"`
	Observations       int             `json:"observations"`
	SingleVantagePoint bool            `json:"singleVantagePoint"`
	SizeBytes          int64           `json:"sizeBytes"`
	SHA256             evidence.Digest `json:"sha256"`
	LedgerKey          string          `json:"ledgerKey"`
	CreatedAt          time.Time       `json:"createdAt"`
	CreatedBy          Creator         `json:"createdBy"`
}

func newBody(p Pack) body {
	return body{
		ID: p.ID, From: p.From, To: p.To, FromEntry: p.FromEntry, ToEntry: p.ToEntry, HeadEntry: p.HeadEntry,
		Observations: p.Observations, SingleVantagePoint: p.SingleVantagePoint, SizeBytes: p.Size, SHA256: p.Digest,
		LedgerKey: evidence.FormatFingerprint(p.LedgerKey), CreatedAt: p.CreatedAt, CreatedBy: p.CreatedBy,
	}
}

// instant reads a time for a comparison with recorded times, which have whole microseconds. Rounding up selects the same
// entries as the exact time.
func instant(v *httpx.Validator, s, field string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	t = t.Add(time.Microsecond - 1).UTC().Truncate(time.Microsecond)
	v.Check(err == nil && t.Year() >= 1 && t.Year() <= 9999, field, "Must be a time such as 2026-01-31T00:00:00Z.")
	return t
}

// Create makes a pack for a period, and answers once it is stored.
func (a *API) Create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v httpx.Validator
	from, to := instant(&v, in.From, "from"), instant(&v, in.To, "to")
	if !v.Valid(w, r) {
		return
	}
	v.Check(from.Before(to), "to", "Must be later than from.")
	if !v.Valid(w, r) {
		return
	}
	if !a.allowTime(w, r) {
		return
	}
	p, err := a.create(r.Context(), a.Caller(r.Context()), from, to)
	var quota quotaError
	switch {
	case errors.As(err, &quota):
		retryLater(w, r, http.StatusTooManyRequests, CodeQuotaExceeded, quota.until.Sub(a.Clock.Now()),
			fmt.Sprintf("The organisation has stored packs of %d MiB within %d hours, which is the limit.", MaxDailyBytes>>20, quotaPeriod/time.Hour))
	case errors.Is(err, errBusy):
		writeBusy(w, r)
	case errors.Is(err, errEmptyPeriod):
		httpx.WriteProblem(w, r, http.StatusConflict, CodeEmptyPeriod, "The ledger has no entry in this period.")
	case errors.Is(err, errTooLarge):
		httpx.WriteProblem(w, r, http.StatusConflict, CodeTooLarge,
			fmt.Sprintf("The pack would be larger than %d MiB. A shorter period gives a smaller one.", MaxBytes>>20))
	case err != nil:
		httpx.ServerError(w, r, a.Logger, err)
	default:
		httpx.WriteJSON(w, http.StatusCreated, newBody(p))
	}
}

// writeBusy answers a request that has waited in vain for its turn. Nothing is broken, so it is not logged as an error.
func writeBusy(w http.ResponseWriter, r *http.Request) {
	retryLater(w, r, http.StatusServiceUnavailable, CodeBusy, busyRetryAfter, "The server is working on other packs. Try again later.")
}

func retryLater(w http.ResponseWriter, r *http.Request, status int, code string, after time.Duration, detail string) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(after.Seconds())))))
	httpx.WriteProblem(w, r, status, code, detail)
}

// allowTime gives the request the time that a pack can take, which is more than the server allows otherwise.
func (a *API) allowTime(w http.ResponseWriter, r *http.Request) bool {
	if err := extend(w, waitTimeout+workTimeout+answerTimeout); err != nil {
		httpx.ServerError(w, r, a.Logger, err)
		return false
	}
	return true
}

func extend(w http.ResponseWriter, d time.Duration) error {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(d)); err != nil {
		return fmt.Errorf("allow the request more time: %w", err)
	}
	return nil
}

// List serves the packs of the organisation, the newest first.
func (a *API) List(w http.ResponseWriter, r *http.Request) {
	var v httpx.Validator
	page := httpx.ParsePage(&v, httpx.ParseQuery(&v, r))
	if !v.Valid(w, r) {
		return
	}
	orgID := a.Caller(r.Context()).OrgID
	var bodies []body
	if err := a.Store.TenantTx(r.Context(), orgID, func(ctx context.Context, tx store.Tx) error {
		packs, err := list(ctx, tx, orgID, page)
		for _, p := range packs {
			bodies = append(bodies, newBody(p))
		}
		return err
	}); err != nil {
		httpx.ServerError(w, r, a.Logger, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.NewList(bodies, page.Limit, func(b body) httpx.Position {
		return httpx.Position{Time: b.CreatedAt, ID: b.ID}
	}))
}

// Download serves a pack as a file for `quittance verify`.
func (a *API) Download(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "packId")
	if !ok {
		return
	}
	if !a.allowTime(w, r) {
		return
	}
	c := a.Caller(r.Context())
	p, _, err := a.open(r.Context(), c, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.WriteNotFound(w, r)
	case errors.Is(err, errBusy):
		writeBusy(w, r)
	case err != nil:
		httpx.ServerError(w, r, a.Logger, err)
	default:
		a.send(w, r, c.OrgID, p)
	}
}

// send reads the file of a pack that open has verified from the database again, in parts. It is not kept in memory for a client
// that takes its time, and no connection to the database either. The file is complete only if it still is the one that was
// verified: the last part is held back until the digest is known.
func (a *API) send(w http.ResponseWriter, r *http.Request, orgID uuid.UUID, p Pack) {
	ctx, cancel := context.WithTimeout(r.Context(), transferTimeout)
	defer cancel()
	digest := sha256.New()
	for offset := int64(0); offset < p.Size; {
		var part []byte
		err := a.Store.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) (err error) {
			part, err = readPart(ctx, tx, orgID, p, offset)
			return err
		})
		if err == nil {
			digest.Write(part)
			next := offset + int64(len(part))
			if next >= p.Size && evidence.Digest(digest.Sum(nil)) != p.Digest {
				err = fmt.Errorf("pack %s was changed after it was verified", p.ID)
			}
		}
		if err == nil {
			err = extend(w, partTimeout)
		}
		if err != nil && offset == 0 {
			httpx.ServerError(w, r, a.Logger, err)
			return
		}
		if err != nil {
			if r.Context().Err() == nil { // Otherwise the client is gone.
				a.Logger.ErrorContext(ctx, "download of a pack was cut off", "request_id", httpx.RequestID(ctx), "error", err.Error())
			}
			panic(http.ErrAbortHandler) // The client must not take what it has for the whole file.
		}
		if offset == 0 {
			httpx.SetFileHeader(w, fmt.Sprintf("quittance-pack-%s-%d-%d.json", orgID, p.FromEntry, p.ToEntry))
			w.Header().Set("Content-Length", strconv.FormatInt(p.Size, 10))
		}
		if _, err := w.Write(part); err != nil {
			return // The client is gone or too slow. It sees from the length that something is missing.
		}
		offset += int64(len(part))
	}
}
