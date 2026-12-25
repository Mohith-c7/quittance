import type { Vantage, VantageList } from "../api/assets";
import { countOf } from "../cases/words";
import { formatCount } from "../ui/clock";

/* The words for vantage points (DESIGN.md, 7.3). */

export const vantageStates: Record<Vantage["state"], string> = {
  reporting: "Reporting",
  not_reporting: "Not reporting",
  revoked: "Revoked",
};

/** Who runs it. */
export const classNames: Record<Vantage["class"], string> = { built_in: "Built in", operator: "Operator" };

type Quorum = VantageList["quorum"];

const canTakePart = (n: number) => countOf(n, "vantage point can take part", "vantage points can take part");

/** How the vantage points that are there compare with the policy, in two sentences. */
export function quorumEffect({ m, n, available }: Quorum): { enough: boolean; what: string; effect: string } {
  const what = `${canTakePart(available)} now, and ${formatCount(m)} must agree.`;
  if (available < m) return { enough: false, what, effect: "So no run can decide. Every verdict is “Could not tell” until more report." };
  if (n === 1) return { enough: true, what: "One vantage point decides alone.", effect: "Nothing confirms or contradicts what it sees." };
  if (available === m) return { enough: true, what, effect: "All of them have to answer. One that does not is enough for a run that could not tell." };
  if (available < n) return { enough: true, what, effect: `The policy allows up to ${formatCount(n)} in a run.` };
  return { enough: true, what, effect: `Up to ${formatCount(n)} take part in each run.` };
}

/** What would be left if this one were gone. */
export function withoutOne(quorum: Quorum, { state, clock }: Vantage): Quorum {
  const counts = state === "reporting" && clock.state === "in_bounds";
  return { ...quorum, available: quorum.available - (counts ? 1 : 0) };
}

/** Why this one gets no work, or cannot answer everything. */
export function troubleOf({ state, clock, addressFamilies, lastReportAt }: Vantage): string[] {
  if (state === "revoked") return [];
  return [
    state === "not_reporting" &&
      (lastReportAt === undefined
        ? "It has not reported yet, so it takes part in no run."
        : "It missed two reports in a row, so it takes part in no run until it reports again."),
    clock.state === "out_of_bounds" && "Its clock differs too much from that of the server, so it gets no work. Set the clock of the machine.",
    state === "reporting" && !addressFamilies.includes("ipv6") && "It has no route for IPv6, so it can never show that a host name with IPv6 addresses is closed.",
    state === "reporting" && !addressFamilies.includes("ipv4") && "It has no route for IPv4, so it can never show that a host name with IPv4 addresses is closed.",
  ].filter((text) => text !== false);
}

/** "38 ms ahead of the server" */
export function clockText({ state, offsetMilliseconds: offset }: Vantage["clock"]): string {
  if (state === "unknown" || offset === undefined) return "Not measured yet";
  const size = Math.abs(offset);
  if (size === 0) return "The same as the server";
  const text = size < 1000 ? `${formatCount(size)} ms` : `${(size / 1000).toFixed(1)} s`;
  return `${text} ${offset > 0 ? "ahead of" : "behind"} the server`;
}
