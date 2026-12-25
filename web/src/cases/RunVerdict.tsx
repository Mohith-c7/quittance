import type { ConcludedRun } from "../api/cases";
import { RelaxedNetworkRules, Verdict } from "../ui/Outcome";
import { agreeing, tallyOf } from "./words";

/** The verdict of a run with its count, and what has to stand beside it. */
export function RunVerdict({ run }: { run: ConcludedRun }) {
  const tally = tallyOf(run);
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1">
      <Verdict
        outcome={run.verdict}
        agreeing={agreeing(run.verdict, tally)}
        total={tally.total}
        policyTotal={run.policy.n}
        proof={run.purpose === "ownership"}
      />
      {run.netguard === "relaxed" && <RelaxedNetworkRules />}
    </span>
  );
}
