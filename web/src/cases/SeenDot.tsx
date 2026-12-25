import type { RunResult } from "../api/cases";
import { outcomes, type Outcome } from "../ui/Outcome";

/** What one vantage point saw, or what a run would find, as a shape: solid, a ring or dashed. The words always stand beside it. */
export function OutcomeDot({ outcome, title, className = "" }: { outcome: Outcome | undefined; title?: string; className?: string }) {
  const look = outcome === undefined ? "" : `${outcomes[outcome].mark ?? ""} ${outcomes[outcome].tone}`;
  return <span aria-hidden="true" title={title} className={`q-outcome ${look} ${className}`} />;
}

/** The shape for one result of a run. One that never came has a grey ring. */
export function SeenDot({ result, ...rest }: { result: RunResult; title?: string; className?: string }) {
  return <OutcomeDot outcome={result.state === "observed" ? result.outcome : undefined} {...rest} />;
}
