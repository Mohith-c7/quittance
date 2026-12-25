import type { ProofState } from "../api/assets";
import { proofStates } from "./words";

const tones: Record<ProofState, string> = {
  not_proven: "q-tone-neutral",
  proven: "q-tone-success",
  failing: "q-tone-danger",
  expired: "q-tone-warning",
};

/** The state of the proof of a domain. The word says it, and the colour repeats it. */
export function ProofMark({ state }: { state: ProofState }) {
  return <span className={`q-lozenge ${tones[state]}`}>{proofStates[state]}</span>;
}
