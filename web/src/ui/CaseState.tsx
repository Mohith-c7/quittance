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
  color: string;
}

/** The one word for each state. Green belongs to `closed_verified` and to nothing else. */
export const caseStates: Record<CaseState, Mark> = {
  new: {
    label: "New",
    meaning: "Claimed. Our checks have not settled it yet",
    Icon: NewIcon,
    color: "text-ink-2",
  },
  confirmed: {
    label: "Confirmed",
    meaning: "A quorum saw it from outside",
    Icon: ConfirmedIcon,
    color: "text-exposed",
  },
  remediating: {
    label: "Remediating",
    meaning: "Confirmed, and somebody is working on it",
    Icon: RemediatingIcon,
    color: "text-exposed",
  },
  verifying: {
    label: "Verifying",
    meaning: "A fix is claimed. Clean runs are being collected",
    Icon: VerifyingIcon,
    color: "text-ink-2",
  },
  closed_verified: {
    label: "Closed, verified",
    meaning: "Enough clean runs, over enough time. Still watched",
    Icon: ClosedVerifiedIcon,
    color: "text-proven",
  },
  not_reproduced: {
    label: "Not reproduced",
    meaning: "A quorum looked and did not see it",
    Icon: NotReproducedIcon,
    color: "text-ink-2",
  },
  unverifiable: {
    label: "Unverifiable",
    meaning: "No recipe can check it",
    Icon: UnverifiableIcon,
    color: "text-ink-2",
  },
  closed_attested: {
    label: "Closed, attested",
    meaning: "A named person says it is gone. No check supports that",
    Icon: ClosedAttestedIcon,
    color: "text-ink-2",
  },
  risk_accepted: {
    label: "Risk accepted",
    meaning: "Still exposed. Accepted by a named person until a date",
    Icon: RiskAcceptedIcon,
    color: "text-ink-2",
  },
};

export function CaseStateMark({ state }: { state: CaseState }) {
  const { label, Icon, color } = caseStates[state];
  return (
    <span data-state={state} className="inline-flex items-center gap-1.5 font-medium">
      <Icon className={`size-4 ${color}`} />
      {label}
    </span>
  );
}
