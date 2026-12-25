import type { ComponentType } from "react";

/*
 * The drawings of the side menu and the top bar, from the design canvas: 16 px on a line of 1.5 px. As in ui/icons.tsx, one
 * drawing has one meaning, and the word beside it or the name of its button says it, so screen readers skip it.
 */

export type NavigationIcon = ComponentType;

function drawing(path: string): NavigationIcon {
  return function Icon() {
    return (
      <svg
        viewBox="0 0 16 16"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
        className="q-icon size-4 shrink-0"
      >
        <path d={path} />
      </svg>
    );
  };
}

export const OverviewIcon = drawing("M2.5 2.5H7V7H2.5zM9 2.5h4.5V7H9zM2.5 9H7v4.5H2.5zM9 9h4.5v4.5H9z");
export const CasesIcon = drawing("M8 1.8l5 1.9v4c0 3-2.1 5.3-5 6.5-2.9-1.2-5-3.5-5-6.5v-4z");
export const DomainsIcon = drawing(
  "M8 14A6 6 0 1 0 8 2a6 6 0 0 0 0 12zM2 8h12M8 2c1.8 1.7 2.6 3.7 2.6 6S9.8 12.3 8 14c-1.8-1.7-2.6-3.7-2.6-6S6.2 3.7 8 2z",
);
export const VantagesIcon = drawing(
  "M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8s-2.4 4.5-6.5 4.5S1.5 8 1.5 8zM8 10a2 2 0 1 0 0-4 2 2 0 0 0 0 4z",
);
export const LedgerIcon = drawing("M3 2.5h10v11H3zM5.5 5.5h5M5.5 8h5M5.5 10.5h3");
export const PacksIcon = drawing("M2.5 5L8 2l5.5 3v6L8 14l-5.5-3zM2.5 5L8 8l5.5-3M8 8v6");
export const KeysIcon = drawing(
  "M10 9.5a3.5 3.5 0 1 0-3.3-2.3L2 11.9V14h2.2v-1.6h1.6v-1.6h1.4l.9-.9c.6.4 1.2.6 1.9.6zM10.8 5.2h.01",
);
export const PeopleIcon = drawing(
  "M6 7.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM1.5 13.5c0-2.5 2-4 4.5-4s4.5 1.5 4.5 4M11 2.8a2.5 2.5 0 0 1 0 4.5M12.2 9.8c1.4.5 2.3 1.7 2.3 3.7",
);
export const ApiKeysIcon = drawing("M5.5 4.5L2 8l3.5 3.5M10.5 4.5L14 8l-3.5 3.5");
export const AuditLogIcon = drawing("M8 14A6 6 0 1 0 8 2a6 6 0 0 0 0 12zM8 4.5V8l2.5 1.5");
export const PolicyIcon = drawing(
  "M2 4.5h7M12 4.5h2M2 11.5h2M7 11.5h7M10.5 6a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3zM5.5 13a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3z",
);
export const OrganizationsIcon = drawing(
  "M3 13.5v-11h6v11M9 6.5h4v7M1.5 13.5h13M5.2 5.2h1.6M5.2 7.7h1.6M5.2 10.2h1.6",
);

/** Begins something new. */
export const AddIcon = drawing("M8 3v10M3 8h10");
/** Brings a file into the application. */
export const ImportIcon = drawing("M8 11V3M4.5 6.5L8 3l3.5 3.5M2.5 13.5h11");
/** Says how something is used. */
export const HelpIcon = drawing(
  "M8 14A6 6 0 1 0 8 2a6 6 0 0 0 0 12zM6.2 6.3a1.9 1.9 0 1 1 3 1.5c-.7.5-1.2.9-1.2 1.7M8 11.6h.01",
);
/** Opens a choice of organisations. */
export const ChoiceIcon = drawing("M5 6l3-3 3 3M5 10l3 3 3-3");
