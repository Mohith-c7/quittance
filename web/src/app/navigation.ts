import { matchPath } from "react-router";

import type { Permission, Session } from "../api/client";
import {
  ApiKeysIcon,
  AuditLogIcon,
  CasesIcon,
  DomainsIcon,
  KeysIcon,
  LedgerIcon,
  OrganizationsIcon,
  OverviewIcon,
  PacksIcon,
  PeopleIcon,
  PolicyIcon,
  VantagesIcon,
  type NavigationIcon,
} from "./navigationIcons";

interface PageEntry {
  to: string;
  label: string;
  /** Absent for a page that everyone who is signed in may open. */
  permission?: Permission;
}

/** A page that the side menu lists. */
export interface MenuEntry extends PageEntry {
  Icon: NavigationIcon;
}

export const overviewPage: MenuEntry = { to: "/", label: "Overview", permission: "case.read", Icon: OverviewIcon };
/** The start page of somebody who may not read cases, for example of an operator without an organisation. */
export const homePage: PageEntry = { to: "/", label: "Home" };
export const casesPage: MenuEntry = { to: "/cases", label: "Cases", permission: "case.read", Icon: CasesIcon };
export const domainsPage: MenuEntry = { to: "/domains", label: "Domains", permission: "domain.read", Icon: DomainsIcon };
export const vantagesPage: MenuEntry = { to: "/vantage-points", label: "Vantage points", permission: "vantage.read", Icon: VantagesIcon };
export const accountPage: PageEntry = { to: "/profile", label: "Your account" };

export const organizationsPage: MenuEntry = {
  to: "/organizations",
  label: "Organisations",
  permission: "organization.list",
  Icon: OrganizationsIcon,
};

export const evidencePages: readonly MenuEntry[] = [
  { to: "/evidence/ledger", label: "Ledger", permission: "ledger.read", Icon: LedgerIcon },
  { to: "/evidence/packs", label: "Evidence packs", permission: "pack.export", Icon: PacksIcon },
  { to: "/evidence/keys", label: "Keys and checkpoints", permission: "ledger.read", Icon: KeysIcon },
];

export const settingsPages: readonly MenuEntry[] = [
  { to: "/members", label: "People", permission: "member.read", Icon: PeopleIcon },
  { to: "/api-keys", label: "API keys", permission: "api_key.read", Icon: ApiKeysIcon },
  { to: "/audit-log", label: "Audit log", permission: "audit.read", Icon: AuditLogIcon },
  { to: "/policy", label: "Policy", permission: "policy.read", Icon: PolicyIcon },
  organizationsPage,
];

export function permitted<Entry extends PageEntry>(pages: readonly Entry[], { permissions }: Session): Entry[] {
  return pages.filter(({ permission }) => permission === undefined || permissions.includes(permission));
}

/**
 * Whether a path is that of a page or below it, as a case is below the cases. Everything is below the start page, so that
 * one has to be the path itself. As the router sees it: a slash at the end makes no difference.
 */
export const isAt = ({ to }: PageEntry, pathname: string) => matchPath({ path: to, end: to === "/" }, pathname) !== null;

interface MenuGroup {
  /** Absent for the pages at the top, which need no heading. */
  heading?: string;
  pages: readonly MenuEntry[];
}

const groups: readonly MenuGroup[] = [
  { pages: [overviewPage, casesPage, domainsPage, vantagesPage] },
  { heading: "Evidence", pages: evidencePages },
  { heading: "Settings", pages: settingsPages },
];

/** The side menu of this person: only the pages that they may open, and no group without one. */
export const menuOf = (session: Session): MenuGroup[] =>
  groups.map((group) => ({ ...group, pages: permitted(group.pages, session) })).filter(({ pages }) => pages.length > 0);
