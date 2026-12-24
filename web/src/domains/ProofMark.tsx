import type { ProofState } from "../api/assets";
import { KeyIcon } from "../ui/icons";
import { proofStates } from "./words";

/** The state of the proof of a domain. It is no observation of an exposure, so it is drawn in ink. */
export function ProofMark({ state }: { state: ProofState }) {
  return (
    <span className="inline-flex items-center gap-1.5 font-medium whitespace-nowrap">
      <KeyIcon className={`size-4 ${state === "proven" ? "" : "text-ink-2"}`} />
      {proofStates[state]}
    </span>
  );
}
