package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/tenancy"
)

// keyCommand prints the ledger keys of an organisation, the current one first. Whoever verifies an evidence pack needs
// one of these fingerprints from a source that they trust, so ReadKeys checks the keys against the signed ledger.
func keyCommand(ctx context.Context, slug string, getenv config.Getenv, stdout, stderr io.Writer) error {
	cfg, err := config.LoadHost(getenv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	st, err := openForHost(ctx, cfg, newLogger(stderr, cfg.LogLevel))
	if err != nil {
		return err
	}
	defer st.Close()
	orgID, name, err := tenancy.OrganizationBySlug(ctx, st, slug)
	if err != nil {
		return err
	}
	var keys []ledger.Key
	if err := st.TenantTx(ctx, orgID, func(ctx context.Context, tx store.Tx) (err error) {
		keys, err = ledger.ReadKeys(ctx, tx, orgID)
		return err
	}); err != nil {
		return err
	}
	if len(keys) == 0 {
		return ledger.ErrNoLedger
	}
	fmt.Fprintf(stdout, "Organisation:  %s\nId:            %s\nLedger keys, the current one first:\n", name, orgID)
	for _, k := range keys {
		until := "on, current key"
		if k.RetiredAtSeq != 0 {
			until = fmt.Sprintf("to %d, retired %s", k.RetiredAtSeq, k.RetiredAt.Format(time.DateOnly))
		}
		fmt.Fprintf(stdout, "  %s  signs entries from %d %s\n", evidence.FormatFingerprint(k.Fingerprint()), k.ActiveFromSeq, until)
	}
	return nil
}
