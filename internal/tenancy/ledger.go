package tenancy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
)

// startLedger writes the genesis entry and the default policy of an organisation. w must come from tx.
func startLedger(ctx context.Context, tx store.Tx, w *ledger.Writer, orgID uuid.UUID, actor evidence.Actor) error {
	if _, err := w.Genesis(ctx, actor); err != nil {
		return err
	}
	return policy.Create(ctx, tx, w, orgID, actor)
}

// PrepareLedgers verifies that the master key opens the ledger key of every organisation, so that a server with the
// wrong one stops at once instead of failing at the first entry. An organisation that was created before there were
// ledgers gets one here. The migrations must have been applied.
//
// Nothing is written before every key has been checked. A ledger that is started under a wrong master key cannot be
// removed, and then neither that key nor the right one would open all ledgers.
func PrepareLedgers(ctx context.Context, st *store.Store, l *ledger.Ledger, logger *slog.Logger) error {
	var orgs, without []organization
	if err := st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		orgs, err = allOrganizations(ctx, tx)
		return err
	}); err != nil {
		return err
	}
	for _, org := range orgs {
		exists := false
		if err := st.TenantTx(ctx, org.ID, func(ctx context.Context, tx store.Tx) (err error) {
			exists, err = checkKey(ctx, tx, l, org.ID)
			return err
		}); err != nil {
			return fmt.Errorf("ledger of organisation %q: %w", org.Slug, err)
		}
		if !exists {
			without = append(without, org)
		}
	}
	for _, org := range without {
		if err := startMissingLedger(ctx, st, l, logger, org); err != nil {
			return fmt.Errorf("ledger of organisation %q: %w", org.Slug, err)
		}
	}
	return nil
}

func checkKey(ctx context.Context, tx store.Tx, l *ledger.Ledger, orgID uuid.UUID) (exists bool, err error) {
	exists, err = l.CheckKey(ctx, tx, orgID)
	if errors.Is(err, secrets.ErrWrongKey) {
		return false, fmt.Errorf("this is not the master key that the installation has used so far: %w", err)
	}
	return exists, err
}

func startMissingLedger(ctx context.Context, st *store.Store, l *ledger.Ledger, logger *slog.Logger, org organization) error {
	started := false
	if err := st.TenantTx(ctx, org.ID, func(ctx context.Context, tx store.Tx) error {
		w, err := l.Lock(ctx, tx, org.ID)
		if err != nil {
			return err
		}
		if w.Head().Seq != 0 { // Another server was faster. Its master key may be another one.
			exists, err := checkKey(ctx, tx, l, org.ID)
			if err == nil && !exists {
				err = fmt.Errorf("%w: one of them is missing", ledger.ErrDamaged)
			}
			return err
		}
		started = true
		return startLedger(ctx, tx, w, org.ID, evidence.SystemActor())
	}); err != nil {
		return err
	}
	if started {
		logger.WarnContext(ctx, "the organisation was created before there were ledgers; its ledger starts now", "organisation", org.Slug)
	}
	return nil
}

// ErrUnknownOrganization means that no organisation has the slug.
var ErrUnknownOrganization = errors.New("no organisation has this slug")

// OrganizationBySlug is for commands on the host.
func OrganizationBySlug(ctx context.Context, st *store.Store, slug string) (id uuid.UUID, name string, err error) {
	err = st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		id, name, err = organizationBySlug(ctx, tx, slug)
		return err
	})
	return id, name, err
}

// OrganizationIDs returns all organisations, the oldest first, for work that is done for each of them.
func OrganizationIDs(ctx context.Context, st *store.Store) (ids []uuid.UUID, err error) {
	err = st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		orgs, err := allOrganizations(ctx, tx)
		for _, org := range orgs {
			ids = append(ids, org.ID)
		}
		return err
	})
	return ids, err
}
