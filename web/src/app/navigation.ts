import { matchPath } from "react-router";

import type { Permission, Session } from "../api/client";

interface PageEntry {
  to: string;
  label: string;
  /** Absent for a page that everyone who is signed in may open. */
  permission?: Permission;
}

/** The start page of somebody who may not read cases, for example of an operator without an organisation. */
export const homePage: PageEntry = { to: "/", label: "Home" };
export const casesPage: PageEntry = { to: "/cases", label: "Cases", permission: "case.read" };
export const domainsPage: PageEntry = { to: "/domains", label: "Domains", permission: "domain.read" };
export const vantagesPage: PageEntry = { to: "/vantage-points", label: "Vantage points", permission: "vantage.read" };
export const accountPage: PageEntry = { to: "/profile", label: "Your account" };

export const organizationsPage: PageEntry = { to: "/organizations", label: "Organisations", permission: "organization.list" };

/** The pages below the destination Evidence. */
export const evidencePages: readonly PageEntry[] = [
  { to: "/evidence/ledger", label: "Ledger", permission: "ledger.read" },
  { to: "/evidence/packs", label: "Evidence packs", permission: "pack.export" },
  { to: "/evidence/keys", label: "Keys and checkpoints", permission: "ledger.read" },
];

/** The pages below the destination Settings. */
export const settingsPages: readonly PageEntry[] = [
  { to: "/members", label: "People", permission: "member.read" },
  { to: "/api-keys", label: "API keys", permission: "api_key.read" },
  { to: "/audit-log", label: "Audit log", permission: "audit.read" },
  { to: "/policy", label: "Policy", permission: "policy.read" },
  organizationsPage,
];

export function permitted(pages: readonly PageEntry[], { permissions }: Session): PageEntry[] {
  return pages.filter(({ permission }) => permission === undefined || permissions.includes(permission));
}

/**
 * Whether a path is that of a page or below it, as a case is below the cases. As the router sees it: a slash at the end
 * makes no difference.
 */
export const isAt = ({ to }: PageEntry, pathname: string) => matchPath({ path: to, end: false }, pathname) !== null;

/**
 * The state of a navigation by a control that stays on the page it leads to, and keeps the focus: the arrow keys choose
 * in a select, and somebody who goes through its options must not lose it at the first one.
 */
export const keepFocus = { keepFocus: true } as const;

export const keepsFocus = (state: unknown) => typeof state === "object" && state !== null && "keepFocus" in state;

interface Destination {
  label: string;
  /** Where it leads this person. */
  to: string;
  /** Every page that belongs to it. */
  pages: readonly PageEntry[];
}

/**
 * The destinations of the top bar that exist and that this person may open, in the order of DESIGN.md, 4.1. The start
 * page is not one of them: the name of the product leads there.
 */
export function destinations(session: Session): Destination[] {
  const single = (page: PageEntry): Destination[] =>
    permitted([page], session).map(({ to, label }) => ({ to, label, pages: [page] }));
  // Several pages behind one name: it leads to the first of them that the person may open.
  const several = (label: string, pages: readonly PageEntry[]): Destination[] =>
    permitted(pages, session)
      .slice(0, 1)
      .map(({ to }) => ({ to, label, pages }));
  return [
    ...single(casesPage),
    ...single(domainsPage),
    ...several("Evidence", evidencePages),
    ...single(vantagesPage),
    ...several("Settings", settingsPages),
  ];
}
