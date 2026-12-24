import type { ReactNode } from "react";

/** A word that sets something apart from the usual, such as a key that is revoked. It has no colour. */
export function Badge({ children }: { children: ReactNode }) {
  return (
    <span className="inline-block rounded-label border border-line-strong px-1.5 text-small font-medium whitespace-nowrap">
      {children}
    </span>
  );
}
