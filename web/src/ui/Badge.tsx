import type { ReactNode } from "react";

/** A word that sets something apart from the usual, such as a key that is revoked. It has no colour, because it is no state of a case. */
export function Badge({ children }: { children: ReactNode }) {
  return <span className="q-lozenge q-tone-neutral">{children}</span>;
}
