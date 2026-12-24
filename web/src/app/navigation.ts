import { matchPath } from "react-router";

import type { Permission, Session } from "../api/client";

interface PageEntry {
  to: string;
  label: string;
  /** Absent for a page that everyone who is signed in may open. */
  permission?: Permission;
}

export const homePage: PageEntry = { to: "/", label: "Home" };
export const accountPage: PageEntry = { to: "/profile", label: "Your account" };

/** The pages below the destination Settings. */
export const settingsPages: readonly PageEntry[] = [
  { to: "/members", label: "People", permission: "member.read" },
  { to: "/api-keys", label: "API keys", permission: "api_key.read" },
  { to: "/audit-log", label: "Audit log", permission: "audit.read" },
  { to: "/organizations", label: "Organisations", permission: "organization.list" },
];

export function permitted(pages: readonly PageEntry[], { permissions }: Session): PageEntry[] {
  return pages.filter(({ permission }) => permission === undefined || permissions.includes(permission));
}

/** Whether a page is the one at a path. As the router sees it: a slash at the end makes no difference. */
export const isAt = ({ to }: PageEntry, pathname: string) => matchPath(to, pathname) !== null;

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
  const first = permitted(settingsPages, session)[0];
  return first === undefined ? [] : [{ label: "Settings", to: first.to, pages: settingsPages }];
}
