import { usePermission } from "../session/session";
import { Digest } from "../ui/Copy";
import { Time } from "../ui/Time";
import { EntryLink } from "./EntryLink";
import { useCurrentKey, useLedgerHead } from "./head";

/** At the foot of the side menu, on every page: how far the ledger reaches, and the key that signs it. */
export function LedgerFooter() {
  const canRead = usePermission("ledger.read");
  const head = useLedgerHead(canRead).data;
  const key = useCurrentKey(canRead).data;
  return (
    // It stays the landmark for what concerns the whole application, although it no longer lies below the page.
    <footer className="q-sidenav__foot">
      {head !== undefined && head !== null && (
        <span className="grid gap-1">
          <span className="q-strong">
            Ledger head <EntryLink entry={head.seq} />
          </span>{" "}
          <Time value={head.recordedAt} />
        </span>
      )}
      {key !== undefined && key !== null && (
        <span>
          <span className="sr-only">Ledger key </span>
          <Digest label="fingerprint of the ledger key" value={key.fingerprint} />
        </span>
      )}
      <span>All times are UTC.</span>
    </footer>
  );
}
