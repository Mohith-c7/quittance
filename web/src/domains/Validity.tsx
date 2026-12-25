import type { Domain } from "../api/assets";
import { Time } from "../ui/Time";

/** When the proof ends, or ended, without a renewal. */
export function Validity({ proof: { validUntil, state, checksAllowed } }: Domain) {
  if (validUntil === undefined) return <span className="q-subtlest">Not valid yet</span>;
  return (
    <>
      <Time value={validUntil} dayOnly />
      {state === "failing" && !checksAllowed && <span className="q-text-s q-subtle block">Not in effect</span>}
    </>
  );
}
