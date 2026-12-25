import type { Policy, PolicyQuotas } from "../api/ledger";
import type { Quorum } from "../api/cases";
import { formatCount, formatHours } from "../ui/clock";

/* A policy as sentences, and as single values for the form that changes it (DESIGN.md, 7.3). */

const day = 86_400;

/** The value is signed with the policy already. What it is about comes in phase 6. */
export const noProposals = "This version has no proposals yet, so nothing depends on this rule today.";

/** "7 days", "48 h", "1 h 30 m", "5 minutes", "45 seconds". Exact, because a policy is. */
export function formatSeconds(seconds: number, inDays = true): string {
  if (inDays && seconds >= day && seconds % day === 0) return seconds === day ? "1 day" : `${formatCount(seconds / day)} days`;
  if (seconds >= 3600 && seconds % 60 === 0) return formatHours(seconds * 1000);
  if (seconds >= 60 && seconds % 60 === 0) return seconds === 60 ? "1 minute" : `${String(seconds / 60)} minutes`;
  return `${formatCount(seconds)} ${seconds === 1 ? "second" : "seconds"}`;
}

const every = (seconds: number) => (seconds === day ? "every day" : `every ${formatSeconds(seconds)}`);
const runs = (n: number) => `${formatCount(n)} clean ${n === 1 ? "run" : "runs"}`;
const daysOf = (n: number) => `${formatCount(n)} ${n === 1 ? "day" : "days"}`;

export interface Rule {
  title: string;
  sentences: readonly string[];
}

/** The part of the policy that is on the ledger, as a person would say it. */
export function rulesOf(policy: Policy): Rule[] {
  const { agreement, closure, attempt, recheck, proof, approvals, due } = sentencesOf(policy);
  return [
    { title: "Agreement", sentences: agreement },
    { title: "Closure", sentences: [closure, attempt, recheck] },
    { title: "Domain proofs", sentences: [proof] },
    { title: "Approvals", sentences: approvals },
    { title: "Due dates", sentences: [due] },
  ];
}

export interface Tile {
  label: string;
  /** What one looks for: the number or the word that the sentences are about. */
  value: string;
  sentences: readonly string[];
}

/** The same sentences, each beside its value. The due dates are a table. */
export function tilesOf(policy: Policy): Tile[] {
  const { agreement, closure, attempt, recheck, proof, approvals } = sentencesOf(policy);
  const again = every(policy.recheckIntervalSeconds);
  return [
    { label: "Vantage points that must agree", value: `${String(policy.quorumM)} of ${String(policy.quorumN)}`, sentences: agreement },
    { label: "To close a case as verified", value: runs(policy.closureK), sentences: [closure] },
    { label: "Time for an attempt", value: formatSeconds(policy.verificationWindowSeconds), sentences: [attempt] },
    { label: "Checks of a closed case", value: again.charAt(0).toUpperCase() + again.slice(1), sentences: [recheck] },
    { label: "A domain proof ends after", value: formatSeconds(policy.proofValiditySeconds), sentences: [proof] },
    { label: "Who approves a proposal", value: policy.fourEyes ? "Another person" : "Also the same person", sentences: approvals },
  ];
}

export const dueSentence = (policy: Policy) => sentencesOf(policy).due;
export const dueAfter = daysOf;

function sentencesOf(policy: Policy) {
  const { quorumM: m, quorumN: n, closureK, slaDays } = policy;
  const over = policy.closureMinIntervalSeconds === 0 ? "" : ` over at least ${formatSeconds(policy.closureMinIntervalSeconds, false)}`;
  return {
    agreement:
      n === 1
        ? ["One vantage point decides alone.", "Every result is marked Single vantage point."]
        : [`${String(m)} of ${String(n)} vantage points must agree.`, "If fewer are available, the number that must agree stays the same, and the run could not tell."],
    closure: `A claimed fix closes the case as verified after ${runs(closureK)}${over}.`,
    attempt: `If that does not happen within ${formatSeconds(policy.verificationWindowSeconds)}, the case goes back to Confirmed.`,
    recheck: `A closed case is checked again ${every(policy.recheckIntervalSeconds)}.`,
    proof: `The proof of a domain ends after ${formatSeconds(policy.proofValiditySeconds)} without a renewal.`,
    approvals: [
      policy.fourEyes
        ? "An approval must come from another person than the proposal."
        : "An approval may come from the person who made the proposal.",
      noProposals,
    ],
    due: `A confirmed case is due after ${daysOf(slaDays.critical)} if it is critical, ${daysOf(slaDays.high)} if high, ${daysOf(slaDays.medium)} if medium and ${daysOf(slaDays.low)} if low. A case of severity info has no due date.`,
  };
}

/** The bounds that are not part of the evidence. */
export const quotasOf = (quotas: PolicyQuotas): Rule => ({
  title: "Quotas",
  sentences: [
    `At most ${formatCount(quotas.maxHostnames)} host names and ${formatCount(quotas.maxOpenCases)} open cases.`,
    `At most ${formatCount(quotas.maxPendingRuns)} runs wait or are under way, and ${formatCount(quotas.maxRunsPerHour)} start in an hour.`,
    `Between two checks of the same host name are at least ${formatSeconds(quotas.minCheckSpacingSeconds)}.`,
  ],
});

/** Why M and N do not fit together, if they do not. Two verdicts that contradict each other must be impossible. */
export function quorumProblem({ m, n }: Quorum): string | undefined {
  if (m > n) return `At most ${formatCount(n)} take part in a run, so ${formatCount(m)} can never agree. Write at most ${formatCount(n)}.`;
  if (n > 1 && 2 * m <= n) {
    return `With ${formatCount(m)} of ${formatCount(n)}, one group could see the exposure while another does not, and both would be right. Write at least ${formatCount(Math.floor(n / 2) + 1)}.`;
  }
  return undefined;
}
