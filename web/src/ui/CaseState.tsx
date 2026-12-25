import type { ComponentType } from "react";

import {
  ClosedAttestedIcon,
  ClosedVerifiedIcon,
  ConfirmedIcon,
  NewIcon,
  NotReproducedIcon,
  RemediatingIcon,
  RiskAcceptedIcon,
  UnverifiableIcon,
  VerifyingIcon,
} from "./icons";

export type CaseState =
  | "new"
  | "confirmed"
  | "remediating"
  | "verifying"
  | "closed_verified"
  | "not_reproduced"
  | "unverifiable"
  | "closed_attested"
  | "risk_accepted";

interface Mark {
  label: string;
  meaning: string;
  Icon: ComponentType<{ className?: string }>;
  /** Of the icon, where that stands without the label. */
  color: string;
  /** The tone of the label, and whether it is solid or only an outline. */
  lozenge: string;
}

/** The one word for each state. Each has a tone of its own. Only `closed_verified` is solid: everything unproven stays light. */
export const caseStates: Record<CaseState, Mark> = {
  new: {
    label: "New",
    meaning: "Claimed. Our checks have not settled it yet",
    Icon: NewIcon,
    color: "text-brand-text",
    lozenge: "q-tone-brand",
  },
  confirmed: {
    label: "Confirmed",
    meaning: "A quorum saw it from outside",
    Icon: ConfirmedIcon,
    color: "text-danger-text",
    lozenge: "q-tone-danger",
  },
  remediating: {
    label: "Remediating",
    meaning: "Confirmed, and somebody is working on it",
    Icon: RemediatingIcon,
    color: "text-high-text",
    lozenge: "q-tone-high",
  },
  verifying: {
    label: "Verifying",
    meaning: "A fix is claimed. Clean runs are being collected",
    Icon: VerifyingIcon,
    color: "text-info-text",
    lozenge: "q-tone-info",
  },
  closed_verified: {
    label: "Closed, verified",
    meaning: "Enough clean runs, over enough time. Still watched",
    Icon: ClosedVerifiedIcon,
    color: "text-success-text",
    lozenge: "q-tone-success q-lozenge--bold",
  },
  not_reproduced: {
    label: "Not reproduced",
    meaning: "A quorum looked and did not see it",
    Icon: NotReproducedIcon,
    color: "text-neutral-text",
    lozenge: "q-tone-neutral",
  },
  unverifiable: {
    label: "Unverifiable",
    meaning: "No recipe can check it",
    Icon: UnverifiableIcon,
    color: "text-neutral-text",
    lozenge: "q-tone-neutral q-lozenge--outline",
  },
  closed_attested: {
    label: "Closed, attested",
    meaning: "A named person says it is gone. No check supports that",
    Icon: ClosedAttestedIcon,
    color: "text-discovery-text",
    lozenge: "q-tone-discovery",
  },
  risk_accepted: {
    label: "Risk accepted",
    meaning: "Still exposed. Accepted by a named person until a date",
    Icon: RiskAcceptedIcon,
    color: "text-warning-text",
    lozenge: "q-tone-warning",
  },
};

export function CaseStateMark({ state }: { state: CaseState }) {
  const { label, lozenge } = caseStates[state];
  return (
    <span data-state={state} className={`q-lozenge ${lozenge}`}>
      {label}
    </span>
  );
}
