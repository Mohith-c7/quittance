import { usePermission } from "../session/session";
import { Digest } from "../ui/Copy";
import { Time } from "../ui/Time";
import { EntryLink } from "./EntryLink";
import { useCurrentKey, useLedgerHead } from "./head";

/** At the end of every page: how far the ledger reaches, and the key that signs it. */
export function LedgerFooter() {
  const canRead = usePermission("ledger.read");
  const head = useLedgerHead(canRead).data;
  const key = useCurrentKey(canRead).data;
  return (
    <footer className="flex shrink-0 flex-wrap items-center gap-x-5.5 gap-y-0.5 border-t border-line bg-ground px-gutter py-1 text-small text-ink-2 max-md:py-2">
      {head !== undefined && head !== null && (
        <span className="inline-flex flex-wrap gap-x-2">
          <span>
            Ledger head <EntryLink entry={head.seq} />
          </span>{" "}
          <Time value={head.recordedAt} />
        </span>
      )}
      {key !== undefined && key !== null && (
        <span>
          Ledger key <Digest label="fingerprint of the ledger key" value={key.fingerprint} />
        </span>
      )}
      <span className="md:ml-auto">All times are UTC.</span>
    </footer>
  );
}
