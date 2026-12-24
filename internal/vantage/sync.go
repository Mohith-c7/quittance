package vantage

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/tenancy"
)

// syncTimeout bounds how long a request waits for the ledgers. The scheduler does what is left. It is well below callTimeout: a
// vantage point that gives up waiting loses its credential.
const syncTimeout = 5 * time.Second

// registered is a vantage point with what its key events say.
type registered struct {
	checks.Vantage
	revokedBy uuid.UUID // Nil for the server itself.
}

// change is a key event that a ledger lacks.
type change struct {
	vantageID uuid.UUID
	event     evidence.KeyEventType
	key       evidence.Key
	actor     evidence.Actor
}

// outstanding compares the ledger of an organisation with the table, revocations first. A vantage point that was revoked
// before the ledger knew it has no event: no entry rests on it.
//
// The actor is whoever caused the change, not whoever happens to write it down: a vantage point enrols itself, with the
// token of an operator, and an operator revokes it. What the server does by itself has the system as its actor.
func outstanding(ctx context.Context, tx store.Tx, orgID uuid.UUID) ([]change, error) {
	keys, err := ledger.ReadVantageKeys(ctx, tx, orgID)
	if err != nil {
		return nil, err
	}
	all, err := listRegistered(ctx, tx)
	if err != nil {
		return nil, err
	}
	var enrolled, revoked []change
	for _, v := range all {
		key, onLedger := keys[evidence.ID(v.ID)]
		c := change{vantageID: v.ID, actor: evidence.SystemActor()}
		switch {
		case v.RevokedAt == nil && !onLedger:
			c.event, c.key = evidence.KeyVantageEnrolled, evidence.VantageKey(v.PublicKey, evidence.ID(v.ID), v.Class)
			if v.Class == evidence.Operator {
				c.actor = evidence.Actor{Type: evidence.ActorVantage, ID: v.ID.String(), AuthMethod: evidence.AuthNone}
			}
			enrolled = append(enrolled, c)
		case v.RevokedAt != nil && onLedger:
			c.event, c.key = evidence.KeyVantageRevoked, key
			if v.revokedBy != uuid.Nil() {
				c.actor = evidence.Actor{Type: evidence.ActorUser, ID: v.revokedBy.String(), AuthMethod: evidence.AuthSession}
			}
			revoked = append(revoked, c)
		}
	}
	return append(revoked, enrolled...), nil
}

func (c change) record(ctx context.Context, w *ledger.Writer) error {
	if _, err := w.Append(ctx, c.actor, func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
		return &evidence.KeyEvent{EntryHeader: h, Event: c.event, Key: c.key}, nil
	}); err != nil {
		return fmt.Errorf("record %s of vantage point %s: %w", c.event, c.vantageID, err)
	}
	return nil
}

// RecordAll records the vantage points of the installation on the ledger of w, which must come from tx. It is for the
// transaction that creates an organisation.
func (s *Service) RecordAll(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
	changes, err := outstanding(ctx, tx, w.OrgID())
	if err != nil {
		return err
	}
	for _, c := range changes {
		if err := c.record(ctx, w); err != nil {
			return err
		}
	}
	return nil
}

// Sync records what the ledger of an organisation lacks. Usually that is nothing, and then it takes no lock. Several servers may
// do it at once: what is lacking is decided again under the lock of the ledger.
func (s *Service) Sync(ctx context.Context, orgID uuid.UUID) error {
	var changes []change
	if err := s.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) (err error) {
		changes, err = outstanding(ctx, tx, orgID)
		return err
	}); err != nil {
		return err
	}
	var problems []error
	for _, wanted := range changes {
		// One transaction for each, so that one that the ledger refuses does not hold up the others.
		if err := s.st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
			w, err := s.ledger.Lock(ctx, tx, orgID)
			if err != nil {
				return err
			}
			still, err := outstanding(ctx, tx, orgID)
			if err != nil {
				return err
			}
			for _, c := range still {
				if c.vantageID == wanted.vantageID {
					return c.record(ctx, w)
				}
			}
			return nil
		}); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

// syncAll brings the ledgers of all organisations up to date after a change. A failure is logged only: the change is made, and
// the scheduler goes on with Sync until every ledger has it.
func (s *Service) syncAll(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	orgs, err := tenancy.OrganizationIDs(ctx, s.st)
	for _, orgID := range orgs {
		if err != nil {
			break
		}
		if failed := s.Sync(ctx, orgID); failed != nil {
			s.logger.ErrorContext(ctx, "a ledger does not have the change of the vantage points yet; it will be tried again",
				"org_id", orgID.String(), "error", failed.Error())
		}
		err = ctx.Err()
	}
	if err != nil {
		s.logger.WarnContext(ctx, "not every ledger has the change of the vantage points yet; the scheduler goes on", "error", err.Error())
	}
}
