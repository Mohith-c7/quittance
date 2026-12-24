import type { LedgerKind } from "../api/ledger";

/* The words for the ledger (DESIGN.md, 7.2). */

export const kindNames: Record<LedgerKind, string> = {
  "key-event": "Key",
  "policy-event": "Policy",
  "ownership-proof": "Domain proof",
  "case-event": "Case",
  "action-event": "Action",
};

/** The kinds that this version records, for the filter. Actions on other systems come with a later one. */
export const filterKinds: readonly LedgerKind[] = ["case-event", "ownership-proof", "policy-event", "key-event"];

/** evidence-spec.md, section 10, and ARCHITECTURE.md, section 11. */
export const ledgerLimits: readonly string[] = [
  "Whether history was rewritten before a checkpoint left this installation. Whoever holds the ledger key and the database could do that. A checkpoint in other hands rules it out for every entry up to it.",
  "That a time is true. Every time is stated by the machine that signed it.",
  "That a vantage point reported honestly, or that it is independent of the organisation that operates it.",
  "That a named person really did what an entry says. People sign nothing themselves. The server states who acted.",
  "That every observation was recorded, or that an exposure which is not on the ledger does not exist.",
  "What the entries outside a pack say. The recipient sees only that they exist.",
];

export const checkpointText =
  "A checkpoint states the number and the hash of the last entry, signed with the ledger key. Whoever keeps one can detect later that an entry up to it was changed or removed.";
