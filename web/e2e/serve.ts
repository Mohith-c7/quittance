import type { Page, Route } from "@playwright/test";

import type { DomainDetail } from "../src/api/assets";
import { breaksContract } from "../src/test/contract";
import { checkpoint, ledgerEntry, ledgerKeys, listEntries, organizationPolicy } from "../src/test/ledger-answers";
import { permissionsOf } from "../src/test/permissions";
import { CaseAnswers, details, example, fewCases, now, packs, runAnswer } from "./case-answers";
import * as sample from "./sample";

/*
 * An invented server, for conditions and amounts that a real one would take hours to come to. It answers from docs/api/examples
 * and from src/test/ledger-answers.ts. The page and its policy still come from the real server.
 */

export interface Reply {
  status: number;
  body: unknown;
}

/** Answers by method and path. What is not here comes from the examples. */
export type Replies = Record<string, Reply | "never">;

export const ok = (body: unknown, status = 200): Reply => ({ status, body });
export const problem = (status: number, code: string, detail: string, errors?: { field: string; message: string }[]): Reply =>
  ok({ type: "about:blank", title: "Problem", status, code, detail, requestId: "01a288f0-77c1-7b1c-9a50-2d7a7c1f0e9b", errors }, status);
export const failed = problem(500, "internal_error", "An unexpected error occurred.");

export const reader = sample.viewer;
export const analyst = {
  ...sample.viewer,
  user: { ...sample.viewer.user, displayName: "Asha Rao" },
  activeOrganization: { ...sample.viewer.activeOrganization, role: "analyst" },
  organizations: [{ ...sample.viewer.activeOrganization, role: "analyst" }],
  permissions: permissionsOf("analyst"),
};
/** An admin who is also an operator, and so may do everything. */
export const admin = sample.operator;

const domains = new Map(
  ["domain-undecided", "domain-failed", "domain-proven"].map((name) => {
    const detail = example<DomainDetail>(name);
    return [detail.domain.id, detail] as const;
  }),
);

export function answerFrom(list: CaseAnswers, path: string, query: URLSearchParams): Reply {
  if (path === "/session") return ok(admin);
  if (path === "/members") return ok({ items: sample.people });
  if (path === "/api-keys") return ok({ items: sample.keys });
  if (path === "/policy") return ok(organizationPolicy);
  if (path === "/cases") return ok(list.list(query));
  if (path === "/cases/counts") return ok(list.counts(query));
  if (path === "/packs") return ok({ items: packs });
  if (path === "/vantages") return ok(example("vantages-list"));
  if (path === "/ledger/entries") return ok(listEntries(query));
  if (path === "/ledger/keys") return ok({ items: ledgerKeys });
  if (path === `/ledger/checkpoints/${checkpoint.id}`) return ok({ payloadType: "application/vnd.in-toto+json", payload: "e30=", signatures: [{ sig: "AA==" }] });
  if (path === "/domains") {
    const { items } = example<{ items: DomainDetail["domain"][] }>("domains-list");
    const [text, state] = [query.get("q"), query.get("proofState")];
    return ok({ items: items.filter((d) => (text === null || d.name.includes(text)) && (state === null || d.proof.state === state)) });
  }
  const [, kind, id = "", part] = path.split("/");
  const found =
    kind === "cases" && part === undefined
      ? details.get(id)
      : kind === "domains"
        ? part === undefined
          ? domains.get(id)
          : example(domains.get(id)?.domain.name === "example.com" ? "hostnames-list" : "hostnames-empty")
        : kind === "runs"
          ? id === example<{ run: { id: string } }>("run-domain-proof").run.id
            ? example("run-domain-proof")
            : runAnswer(id)
          : kind === "ledger"
            ? ledgerEntry(Number(part))
            : undefined;
  return found === undefined ? problem(404, "not_found", `No answer for ${path}.`) : ok(found);
}

/** Answers a question of the page. An answer whose body or status breaks the contract, as far as src/test/contract.ts sees, fails the test. */
export async function reply(route: Route, { status, body }: Reply, headers: Record<string, string> = {}): Promise<void> {
  const text = JSON.stringify(body);
  const request = route.request();
  const broken = breaksContract(request.method(), new URL(request.url()).pathname, status, JSON.parse(text));
  if (broken !== undefined) throw new Error(`The invented answer breaks docs/api/openapi.yaml. ${broken}`);
  await route.fulfill({ status, contentType: status >= 400 ? "application/problem+json" : "application/json", headers, body: text });
}

/** Puts the invented server in place of the real one, for everything except the page itself. */
export async function serve(page: Page, { cases = fewCases, replies = {} }: { cases?: typeof fewCases; replies?: Replies } = {}): Promise<Replies> {
  const list = new CaseAnswers(cases);
  await page.clock.setFixedTime(now);
  await page.route(/\/(api\/v1\/|readyz)/, async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.replace("/api/v1", "");
    const answer =
      replies[`${request.method()} ${path}`] ??
      (request.method() === "GET" ? answerFrom(list, path, url.searchParams) : problem(404, "not_found", "No answer."));
    if (answer !== "never") await reply(route, answer);
  });
  return replies;
}
