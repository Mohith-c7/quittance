import { Link } from "react-router";

import { usePermission } from "../session/session";

/** The name in the address of the entry whose panel is open. */
export const entryParam = "entry";

export const entryAddress = (seq: number) => `/evidence/ledger?${entryParam}=${String(seq)}`;

/** The number of a ledger entry, which leads to the entry for those who may read the ledger. */
export function EntryLink({
  entry,
  underlined = false,
  inSentence = false,
}: {
  entry: number;
  /** Words stand beside it, so its colour alone does not set it apart. It keeps the room of a target, as another one can be near. */
  underlined?: boolean;
  /** It stands within a line of words: underlined, and no wider than its text. */
  inSentence?: boolean;
}) {
  const canRead = usePermission("ledger.read");
  const text = `#${String(entry)}`;
  if (!canRead) return <span className="q-mono text-text-subtle">{text}</span>;
  return (
    <Link
      to={entryAddress(entry)}
      className={`q-link q-mono -my-1 inline-flex min-h-6 items-center max-md:-my-3 max-md:min-h-11 ${underlined || inSentence ? "" : "q-link--alone"} ${inSentence ? "" : "min-w-6 max-md:min-w-11"}`}
    >
      {text}
    </Link>
  );
}

/** Below a message that repeats what the server has recorded. */
export function SeeEntry({ entry }: { entry: number }) {
  if (!usePermission("ledger.read")) return null;
  return (
    <Link to={entryAddress(entry)} className="q-link q-link--alone text-body-s max-md:inline-flex max-md:min-h-11 max-md:items-center">
      See entry #{entry}
    </Link>
  );
}
