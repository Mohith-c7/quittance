import type { CaseFilter, CaseView } from "../api/cases";
import { preference } from "../preference";
import { pagesParam } from "../ui/List";

/*
 * What the list shows is in its address, so that a reload, Back and a shared link show the same. The text of the filter is
 * the exception: free text never goes into an address (DESIGN.md, 4.2), so it is in the entry of the history, which
 * a reload and Back keep too.
 */

export const views: readonly { id: CaseView; label: string }[] = [
  { id: "open", label: "Open" },
  { id: "yours", label: "Your move" },
  { id: "overdue", label: "Overdue" },
  { id: "on_watch", label: "Closed, on watch" },
  { id: "all", label: "All" },
];

const names = { view: "view", state: "state", severity: "severity", actor: "waits", sort: "sort", selected: "case", domain: "domain", blocked: "blocked" };
export const params = names;

export interface ListAddress {
  view: string;
  states: string[];
  severities: string[];
  /** Only the cases of one group. */
  actor: string | undefined;
  text: string;
  sort: string;
  selected: string | undefined;
  /** Only the cases of one domain. */
  domainId: string | undefined;
  /** Only the cases whose checks are stopped. */
  blocked: boolean;
}

/** What the history keeps for the list. */
export interface ListState {
  text?: string;
}

/** The list that a case was opened from. */
export interface BackToList extends ListState {
  list: string;
}

export function backOf(state: unknown): BackToList | undefined {
  if (typeof state !== "object" || state === null || !("list" in state) || typeof state.list !== "string") return undefined;
  return { list: state.list, text: textOf(state) };
}

export function textOf(state: unknown): string {
  return typeof state === "object" && state !== null && "text" in state && typeof state.text === "string" ? state.text : "";
}

export function readAddress(search: URLSearchParams, state: unknown): ListAddress {
  return {
    view: search.get(names.view) ?? "open",
    states: search.getAll(names.state),
    severities: search.getAll(names.severity),
    actor: search.get(names.actor) ?? undefined,
    text: textOf(state),
    sort: search.get(names.sort) ?? "next",
    selected: search.get(names.selected) ?? undefined,
    domainId: search.get(names.domain) ?? undefined,
    blocked: search.get(names.blocked) === "true",
  };
}

export function filterOf({ view, states, severities, actor, text, domainId, blocked }: ListAddress): CaseFilter {
  return {
    view,
    ...(states.length > 0 && { state: states }),
    ...(severities.length > 0 && { severity: severities }),
    ...(actor !== undefined && { nextActor: actor }),
    ...(domainId !== undefined && { domainId }),
    ...(blocked && { blocked }),
    ...(text !== "" && { q: text }),
  };
}

/** Another list, which begins at its first page. An empty value leaves the address. */
export function withChange(search: URLSearchParams, name: string, values: readonly string[]): URLSearchParams {
  const next = new URLSearchParams(search);
  next.delete(pagesParam);
  next.delete(name);
  for (const value of values) next.append(name, value);
  return next;
}

export const toAddress = (search: URLSearchParams) => {
  const text = search.toString();
  return text === "" ? "/cases" : `/cases?${text}`;
};

export const densityPreference = preference<"default" | "compact">("quittance-density", ["default", "compact"], "default");
