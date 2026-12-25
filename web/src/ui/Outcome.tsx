import type { ComponentType, ReactNode } from "react";

import type { OutcomeReason } from "../api/cases";
import { CouldNotTellIcon, ExposedIcon, NotExposedIcon, NotPublishedIcon, PublishedIcon } from "./icons";

/** What one vantage point saw, or the verdict of a run. */
export type Outcome = "exposed" | "not_exposed" | "inconclusive";

interface Mark {
  label: string;
  Icon: ComponentType<{ className?: string }>;
  /** Of the icon, where that is used instead of the mark. */
  color: string;
  tone: string;
  /** The mark beside the words: solid, a ring or dashed, so that its shape says it too. Absent for a proof. */
  mark?: string;
}

export const outcomes: Record<Outcome, Mark> = {
  exposed: { label: "Exposed", Icon: ExposedIcon, color: "text-danger-bold", tone: "q-tone-danger", mark: "q-outcome--exposed" },
  not_exposed: { label: "Not exposed", Icon: NotExposedIcon, color: "text-info-bold", tone: "q-tone-info", mark: "" },
  inconclusive: { label: "Could not tell", Icon: CouldNotTellIcon, color: "text-warning-bold", tone: "q-tone-warning", mark: "q-outcome--unsure" },
};

/**
 * Finding the DNS record that proves control of a domain is no exposure, so `ownership.dns_txt` has its own
 * words and no colour for the two answers.
 */
export const proofOutcomes: Record<Outcome, Mark> = {
  exposed: { label: "Published", Icon: PublishedIcon, color: "text-text-subtle", tone: "q-tone-neutral" },
  not_exposed: { label: "Not published", Icon: NotPublishedIcon, color: "text-text-subtle", tone: "q-tone-neutral" },
  inconclusive: outcomes.inconclusive,
};

/** DESIGN.md, 5.3, has the words up to `protocol_error`. A reason that the contract adds does not compile without words. */
const reasons: Readonly<Record<OutcomeReason, string>> = {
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
  address_family_unavailable: "No route to this address",
  too_many_addresses: "Too many addresses",
  value_published: "All servers agree",
  value_absent: "No server has it",
  authoritative_disagreement: "The name servers disagree",
  certificate_expired: "Certificate expired",
  certificate_name_mismatch: "Certificate for another name",
  certificate_not_yet_valid: "Certificate not valid yet",
  certificate_untrusted: "Certificate not trusted",
  certificate_valid: "Certificate valid",
  watched_defect_absent: "Watched defect absent",
  validity_boundary: "Too close to its dates",
  no_alias: "No alias",
  alias_target_exists: "Alias target exists",
  alias_target_not_found: "Alias target missing",
  alias_domain_not_found: "Domain of the alias missing",
  alias_within_domain: "Alias inside the domain",
  service_name_not_found: "Name missing at the service",
  service_says_unclaimed: "Service says unclaimed",
  service_name_in_use: "Name in use at the service",
  service_answer_unclear: "Service answer unclear",
  service_unreachable: "Service unreachable",
};

/** Why there is no outcome: still at work, given up, or revoked before the verdict. None of them is an outcome. */
export const missingText = { waiting: "At work", no_answer: "No result", revoked: "Revoked" };

/** The short text for an `outcomeReason`. One that this version does not know is shown as it is. */
export function reasonText(code: string): string {
  return (reasons as Readonly<Record<string, string>>)[code] ?? code;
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
  const { label, Icon, color, tone, mark } = (proof ? proofOutcomes : outcomes)[outcome];
  return (
    <span className="inline-flex items-start gap-2">
      {mark === undefined ? (
        <Icon className={`mt-0.5 ${color}`} />
      ) : (
        <span aria-hidden="true" className={`q-outcome mt-1 ${mark} ${tone}`} />
      )}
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
  /** The verdict says whether a proof of ownership is published. */
  proof?: boolean;
}

/** The verdict of a run. It always carries its count. */
export function Verdict({ outcome, agreeing, total, policyTotal, proof = false }: VerdictProps) {
  const { label, tone } = (proof ? proofOutcomes : outcomes)[outcome];
  const points = total === 1 ? "vantage point" : "vantage points";
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1">
      <span className={`q-lozenge q-lozenge--wrap ${tone}`}>
        {`${label}, ${String(agreeing)} of ${String(total)} ${points}${outcome === "inconclusive" ? " saw it" : ""}`}
      </span>
      {policyTotal === 1 && <SingleVantagePoint />}
    </span>
  );
}

/** A dashed label beside a verdict, that weakens what it says. */
const Caveat = ({ children }: { children: string }) => (
  <span className="verdict-mark q-lozenge q-lozenge--outline q-lozenge--wrap q-tone-neutral">{children}</span>
);

/** Stands beside a verdict whose observations were made with the address rules loosened for development. */
export const RelaxedNetworkRules = () => <Caveat>Relaxed network rules</Caveat>;

/** Stands beside every verdict, clean run and closure of a policy with one vantage point. It cannot be hidden. */
export const SingleVantagePoint = () => <Caveat>Single vantage point</Caveat>;

/** What has to stand beside a verdict, a clean run or a closure, wherever one is shown. Nothing if neither applies. */
export function VerdictMarks({ single, relaxed }: { single: boolean; relaxed: boolean }) {
  if (!single && !relaxed) return null;
  return (
    <span className="mt-1 flex flex-wrap gap-1">
      {single && <SingleVantagePoint />}
      {relaxed && <RelaxedNetworkRules />}
    </span>
  );
}
