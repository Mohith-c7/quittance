import { Link } from "react-router";

import { usePermission } from "../session/session";

/** The name in the address of the entry whose panel is open. */
export const entryParam = "entry";

export const entryAddress = (seq: number) => `/evidence/ledger?${entryParam}=${String(seq)}`;

/** The number of a ledger entry, which leads to the entry for those who may read the ledger. */
export function EntryLink({ entry, inSentence = false }: { entry: number; /** Words stand beside it, so it takes no more room than its own. */ inSentence?: boolean }) {
  const canRead = usePermission("ledger.read");
  const text = `#${String(entry)}`;
  if (!canRead) return <span className="data font-medium text-ink-2">{text}</span>;
  return (
    <Link
      to={entryAddress(entry)}
      className={`data -my-1 inline-flex min-h-6 items-center font-medium text-accent hover:underline max-md:-my-3 max-md:min-h-11 ${inSentence ? "" : "min-w-6 max-md:min-w-11"}`}
    >
      {text}
    </Link>
  );
}

/** Below a message that repeats what the server has recorded. */
export function SeeEntry({ entry }: { entry: number }) {
  if (!usePermission("ledger.read")) return null;
  return (
    <Link to={entryAddress(entry)} className="link text-small max-md:inline-flex max-md:min-h-11 max-md:items-center">
      See entry #{entry}
    </Link>
  );
}
