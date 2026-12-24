import type { Permission, Session } from "../api/client";
import { checkpoint, ledgerEntry, ledgerKeys, listEntries, organizationPolicy } from "./ledger-answers";
import { adminSession, json, problem, type Answer, type Routes } from "./server";

/*
 * The invented answers of docs/api/examples, which docs/api/contract_test.go checks against the contract. Only tests may
 * import this: src/production.test.ts proves that none of it is in the product.
 */

interface Example {
  status: number;
  request?: unknown;
  body: unknown;
}

const files = import.meta.glob<Example>("../../../docs/api/examples/*.json", { eager: true, import: "default" });

function read(name: string): Example {
  const file = files[`../../../docs/api/examples/${name}.json`];
  if (file === undefined) throw new Error(`there is no example ${name}`);
  return file;
}

/** The body of an answer. Each call gives its own copy, so a test can change it. */
// eslint-disable-next-line @typescript-eslint/no-unnecessary-type-parameters -- it saves every caller the same assertion.
export const example = <T>(name: string): T => structuredClone(read(name).body) as T;

export const exampleRequest = (name: string): unknown => read(name).request;

export function answer(name: string): Answer {
  const { status, body } = read(name);
  return json(body, status, status >= 400 ? "application/problem+json" : "application/json");
}

/** The moment at which the examples are told. */
export const exampleNow = new Date("2026-12-24T07:40:00Z");

const reading: Permission[] = ["policy.read", "case.read", "run.read"];
const working: Permission[] = [...reading, "case.work", "finding.create"];

const signedInAs = (role: "admin" | "analyst" | "viewer", permissions: Permission[]): Session => {
  const organization = { id: "a0000000-0000-7000-8000-000000000001", slug: "acme", name: "Acme", role };
  return { ...adminSession, activeOrganization: organization, organizations: [organization], permissions };
};

export const approverSession = signedInAs("admin", [...working, "pack.export"]);
export const analystSession = signedInAs("analyst", working);
export const readerSession = signedInAs("viewer", reading);

const readingAll: Permission[] = [...reading, "domain.read", "vantage.read", "ledger.read"];

/** An admin who is also an operator: everything that the contract knows. */
export const everythingSession = signedInAs("admin", [
  ...adminSession.permissions,
  ...readingAll,
  "case.work",
  "finding.create",
  "pack.export",
  "domain.manage",
  "domain.remove",
  "vantage.manage",
  "ledger.issue_checkpoint",
  "ledger.rotate_key",
  "policy.manage",
]);
/** A viewer who may read all of it and change nothing. */
export const readsEverythingSession = signedInAs("viewer", readingAll);

export const policyAnswer = json(organizationPolicy);

/** What every page of a person who reads cases asks for. */
export const caseRoutes = (session: Session = analystSession): Routes => ({
  "GET /api/v1/session": json(session),
  "GET /api/v1/policy": policyAnswer,
  "GET /api/v1/cases": answer("cases-list"),
  "GET /api/v1/cases/counts": answer("cases-counts"),
});

/** What the pages of phases 2 and 3 ask for, besides that. */
export const evidenceRoutes = (session: Session = everythingSession): Routes => ({
  ...caseRoutes(session),
  "GET /api/v1/domains": answer("domains-list"),
  "GET /api/v1/vantages": answer("vantages-list"),
  "GET /api/v1/api-keys": json({ items: [] }),
  "GET /api/v1/ledger/entries": (request) => json(listEntries(new URL(request.url).searchParams))(request),
  "GET /api/v1/ledger/keys": json({ items: ledgerKeys }),
  "POST /api/v1/ledger/checkpoints": json(checkpoint, 201),
  ...Object.fromEntries(
    [1, 3, 1409, 1500, 1823, 1846, 1990, 2101, 2104, 2111, 2112, 2121].map((seq): [string, Answer] => [
      `GET /api/v1/ledger/entries/${String(seq)}`,
      json(ledgerEntry(seq)),
    ]),
  ),
  "GET /api/v1/ledger/entries/2120": problem(404, "not_found", "There is no such entry."),
});
