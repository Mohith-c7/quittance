import type { ReactNode } from "react";
import { Link, useLocation, useSearchParams } from "react-router";

/** The name in the address of the run whose evidence is shown. */
export const runParam = "run";

/** The heading of the evidence, where a link to a run leads. */
export const evidenceAnchor = "evidence";

/** Shows the evidence of a run on the page of its case. */
export function RunLink({ runId, className = "", children }: { runId: string; className?: string; children: ReactNode }) {
  const [search] = useSearchParams();
  const { state } = useLocation() as { state: unknown };
  const next = new URLSearchParams(search);
  next.set(runParam, runId);
  return (
    <Link to={{ search: next.toString(), hash: evidenceAnchor }} state={state} className={`q-link ${className}`}>
      {children}
    </Link>
  );
}
