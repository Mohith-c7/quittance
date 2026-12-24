import type { ComponentType, ReactNode } from "react";

import { CouldNotTellIcon, ExposedIcon, NotExposedIcon, NotPublishedIcon, PublishedIcon } from "./icons";

/** What one vantage point saw, or the verdict of a run. */
export type Outcome = "exposed" | "not_exposed" | "inconclusive";

interface Mark {
  label: string;
  Icon: ComponentType<{ className?: string }>;
  color: string;
}

export const outcomes: Record<Outcome, Mark> = {
  exposed: { label: "Exposed", Icon: ExposedIcon, color: "text-exposed" },
  not_exposed: { label: "Not exposed", Icon: NotExposedIcon, color: "text-clear" },
  inconclusive: { label: "Could not tell", Icon: CouldNotTellIcon, color: "text-unsure" },
};

/**
 * Finding the DNS record that proves control of a domain is no exposure, so `ownership.dns_txt` has its own
 * words and no colour for the two answers.
 */
const proofOutcomes: Record<Outcome, Mark> = {
  exposed: { label: "Published", Icon: PublishedIcon, color: "text-ink" },
  not_exposed: { label: "Not published", Icon: NotPublishedIcon, color: "text-ink" },
  inconclusive: outcomes.inconclusive,
};

const reasons: Readonly<Record<string, string>> = {
  content_matched: "Content found",
  marker_absent: "Content absent",
  access_denied: "Access denied",
  not_found: "Not found",
  redirect: "Redirected",
  status_mismatch: "Other status",
  rate_limited: "Rate limited",
  server_error: "Server error",
  tls_error: "TLS failed",
  vantage_error: "Vantage point error",
  connection_accepted: "Port open",
  connection_refused: "Refused",
  filtered: "No answer, path works",
  host_unreachable: "Unreachable",
  resolver_failure: "DNS failed",
  name_not_found: "Name does not exist",
  no_address: "No address",
  non_public_address: "Private address",
  protocol_error: "Bad response",
};

/** The short text for an `outcomeReason`. One that this version does not know is shown as it is. */
export function reasonText(code: string): string {
  return reasons[code] ?? code;
}

interface Count {
  /** How many vantage points saw the exposure, could decide, or were available, as the reason has it. */
  count: number;
  /** How many vantage points took part. */
  total: number;
  /** How many the policy wants to agree. */
  needed: number;
}

/** Why a run could not tell. A reason that this version does not know is shown as it is. */
export function undecidedText(reason: string, { count, total, needed }: Count): string {
  switch (reason) {
    case "split":
      return `The vantage points disagree. ${String(count)} of ${String(total)} still saw it`;
    case "insufficient_results":
      return `Only ${String(count)} of ${String(total)} could decide, and ${String(needed)} must agree`;
    case "insufficient_vantages":
      return `Only ${String(count)} ${count === 1 ? "vantage point was" : "vantage points were"} available, and ${String(needed)} are needed`;
    default:
      return reason;
  }
}

interface OutcomeMarkProps {
  outcome: Outcome;
  /** The outcome is an answer to the question whether a proof of ownership is published. */
  proof?: boolean;
  /** Text after the label, such as the reason. */
  children?: ReactNode;
}

export function OutcomeMark({ outcome, proof = false, children }: OutcomeMarkProps) {
  const { label, Icon, color } = (proof ? proofOutcomes : outcomes)[outcome];
  return (
    <span className="inline-flex items-start gap-1.5">
      <Icon className={`mt-0.5 size-4 ${color}`} />
      <span>
        {label}
        {children}
      </span>
    </span>
  );
}

interface VerdictProps {
  outcome: Outcome;
  /** How many vantage points saw what the verdict says; for `inconclusive`, how many saw the exposure. */
  agreeing: number;
  /** How many vantage points took part. */
  total: number;
  /** How many the policy asks for. With one, every verdict says so. */
  policyTotal: number;
}

/** The verdict of a run. It always carries its count. */
export function Verdict({ outcome, agreeing, total, policyTotal }: VerdictProps) {
  const points = total === 1 ? "vantage point" : "vantage points";
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1">
      <OutcomeMark outcome={outcome}>
        {outcome === "inconclusive"
          ? `, ${String(agreeing)} of ${String(total)} ${points} saw it`
          : `, ${String(agreeing)} of ${String(total)} ${points}`}
      </OutcomeMark>
      {policyTotal === 1 && <SingleVantagePoint />}
    </span>
  );
}

/** Stands beside every verdict, clean run and closure of a policy with one vantage point. It cannot be hidden. */
export function SingleVantagePoint() {
  return (
    <span className="inline-block rounded-control border border-dashed border-ink-2 px-2 text-small font-medium">
      Single vantage point
    </span>
  );
}
