import type { ReactNode } from "react";

/*
 * Our own drawings: 16 px on a line of 1.5 px. They belong to the project. One icon has one meaning, which its comment gives. An icon never stands alone: the word beside
 * it, or the name of its button, says what it means, so screen readers skip it.
 */

interface IconProps {
  /** Replaces the size of 16 px. */
  className?: string;
}

function icon(drawing: ReactNode) {
  return function Icon({ className = "" }: IconProps) {
    return (
      <svg
        viewBox="0 0 16 16"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
        className={`q-icon ${className}`}
      >
        {drawing}
      </svg>
    );
  };
}

/** Case state New, and the link Claim. */
export const NewIcon = icon(
  <path d="M2.5 3h11v7.5H7.2L4 13.2v-2.7H2.5z" />,
);

/** Case state Confirmed. */
export const ConfirmedIcon = icon(
  <>
    <path d="M8 .9 15.1 8 8 15.1.9 8z" fill="currentColor" stroke="none" />
    <path d="M8 4.8v3.8M8 10.9v.1" className="stroke-surface" strokeWidth="1.8" />
  </>,
);

/** Case state Not reproduced. */
export const NotReproducedIcon = icon(
  <>
    <circle cx="8" cy="8" r="5.9" />
    <path d="m4 12 8-8" />
  </>,
);

/** Case state Unverifiable. */
export const UnverifiableIcon = icon(
  <>
    <rect x="2.2" y="2.2" width="11.6" height="11.6" rx="1" />
    <path d="M6.2 6.3c.2-2.3 3.7-2.1 3.6.1C9.7 7.9 8 7.8 8 9.3M8 11.5v.05" />
  </>,
);

/** Case state Remediating. */
export const RemediatingIcon = icon(
  <>
    <path d="M8 1.6 14.4 8 8 14.4 1.6 8z" />
    <path d="M8 1.6V14.4L1.6 8z" fill="currentColor" />
  </>,
);

/** Case state Verifying. */
export const VerifyingIcon = icon(
  <>
    <path d="M9.2 2.1a6 6 0 0 1 4.5 7.5M12.3 12.2a6 6 0 0 1-8.6 0M2.3 9.6a6 6 0 0 1 4.5-7.5" strokeWidth="2.2" strokeLinecap="butt" />
    <circle cx="8" cy="8" r="1.5" fill="currentColor" stroke="none" />
  </>,
);

/** Case state Closed, verified. */
export const ClosedVerifiedIcon = icon(
  <>
    <path d="M5.1.9h5.8l4.2 4.2v5.8l-4.2 4.2H5.1L.9 10.9V5.1z" fill="currentColor" stroke="none" />
    <path d="m4.7 8.2 2.3 2.3 4.3-4.7" className="stroke-surface" strokeWidth="1.9" />
  </>,
);

/** Case state Closed, attested. */
export const ClosedAttestedIcon = icon(
  <>
    <path d="M3 1.7h10v12.6H3z" />
    <path d="M5 10.7c1.2-3.4 2.3-3.4 2 -.9-.1 1.5 1.2.9 1.7-.3.3 1.1 1 1.2 2.3.9M5.5 4.7h5" />
  </>,
);

/** Case state Risk accepted. */
export const RiskAcceptedIcon = icon(
  <path d="M3.5 1.8h9M3.5 14.2h9M4.5 1.8c0 3.6 2.5 4.3 2.5 6.2s-2.5 2.6-2.5 6.2M11.5 1.8c0 3.6-2.5 4.3-2.5 6.2s2.5 2.6 2.5 6.2" />,
);

/** Outcome Exposed. */
export const ExposedIcon = icon(
  <>
    <circle cx="8" cy="8" r="7" fill="currentColor" stroke="none" />
    <circle cx="8" cy="8" r="2.7" className="fill-surface" stroke="none" />
  </>,
);

/** Outcome Not exposed. */
export const NotExposedIcon = icon(
  <>
    <circle cx="8" cy="8" r="6.2" />
    <path d="m5.2 8.2 2 2 3.6-4" />
  </>,
);

/** Outcome Could not tell. */
export const CouldNotTellIcon = icon(
  <>
    <circle cx="8" cy="8" r="6.2" strokeDasharray="2.4 2.46" strokeLinecap="butt" strokeWidth="1.7" />
    <path d="M5.5 8h5" strokeWidth="1.7" />
  </>,
);

/** A run that has not happened yet. */
export const PlannedIcon = icon(
  <>
    <circle cx="8" cy="8" r="6" />
    <path d="M8 4.7V8l2.3 1.6" />
  </>,
);

/** Copies a value. */
export const CopyIcon = icon(
  <>
    <rect x="5.5" y="5.5" width="8" height="8" rx="1" />
    <path d="M10.5 5.5v-3h-8v8h3" />
  </>,
);

/** Search. */
export const SearchIcon = icon(
  <>
    <circle cx="7" cy="7" r="4.5" />
    <path d="m10.5 10.5 3.5 3.5" />
  </>,
);

/** Opens the navigation. */
export const MenuIcon = icon(
  <path d="M2 4h12M2 8h12M2 12h12" />,
);

/** Closes something. */
export const CloseIcon = icon(
  <path d="m3.5 3.5 9 9M12.5 3.5l-9 9" />,
);

/** Previous. */
export const UpIcon = icon(
  <path d="m3.5 10 4.5-4.5L12.5 10" />,
);

/** Next, or opens a menu. */
export const DownIcon = icon(
  <path d="M3.5 6 8 10.5 12.5 6" />,
);

/** Proof of ownership. */
export const KeyIcon = icon(
  <>
    <circle cx="5" cy="8" r="3" />
    <path d="M8 8h6.5M11.5 8v2.5M14 8v2" />
  </>,
);

/** An entry of the ledger or another record. */
export const RecordIcon = icon(
  <path d="M3 2h7l3 3v9H3zM5.5 7.5h5M5.5 10.5h5" />,
);

/** The link Action. */
export const ActionIcon = icon(
  <path d="M2 8h9.5M8 4l4 4-4 4M14.5 3v10" />,
);

/** A person. */
export const PersonIcon = icon(
  <>
    <circle cx="8" cy="5" r="2.7" />
    <path d="M2.7 14c.5-3 2.5-4.5 5.3-4.5s4.8 1.5 5.3 4.5" />
  </>,
);

/** Errors only. Never an outcome, and not a warning. */
export const AlertIcon = icon(
  <path d="M8 2 14.5 13.5h-13zM8 6.5v3.2M8 11.6v.05" />,
);

/** The link Closure, not reached. */
export const ClosureIcon = icon(
  <path d="M5.4 1.7h5.2l3.7 3.7v5.2l-3.7 3.7H5.4l-3.7-3.7V5.4z" />,
);

/** A DNS record is published. */
export const PublishedIcon = icon(
  <path d="M3 2h7l3 3v9H3zM5.5 9l1.8 1.8L10.7 7" />,
);

/** A DNS record is not published. */
export const NotPublishedIcon = icon(
  <path d="M3 2h7l3 3v9H3zM6 7.2l4 4M10 7.2l-4 4" />,
);

/** No permission. */
export const LockIcon = icon(
  <>
    <rect x="3" y="7" width="10" height="7" rx="1" />
    <path d="M5.2 7V5a2.8 2.8 0 0 1 5.6 0v2" />
  </>,
);

/** Density of a list. */
export const RowsIcon = icon(
  <path d="M2 3.5h12M2 6.5h12M2 9.5h12M2 12.5h12" />,
);

/** Something is recorded or holds. */
export const CheckIcon = icon(
  <path d="m3 8.5 3.2 3.2L13 5" />,
);

/** A warning: something is stopped, missing or about to be lost. */
export const WarningIcon = icon(
  <>
    <circle cx="8" cy="8" r="6" />
    <path d="M8 4.5v4M8 11v.01" />
  </>,
);

/** A remark that is no warning. */
export const InfoIcon = icon(
  <>
    <circle cx="8" cy="8" r="6" />
    <path d="M8 7.5V11M8 5v.01" />
  </>,
);
