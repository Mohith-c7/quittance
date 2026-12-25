import { readFileSync } from "node:fs";
import { join } from "node:path";

import type { Case, CaseCounts, CaseDetail, CaseState, Pack, Run, Severity } from "../src/api/cases";

/*
 * What a server of phase 4 would answer, for the tests of the screens. The answers are those of docs/api/examples, which
 * docs/api/contract_test.go checks against the contract. Longer lists are made of the same cases with other names. None
 * of it is in the product; src/production.test.ts proves that.
 */

const directory = join(import.meta.dirname, "../../docs/api/examples");

/** The moment at which the examples are told. */
export const now = new Date("2026-12-24T07:40:00Z");

const read = (name: string) => (JSON.parse(readFileSync(join(directory, `${name}.json`), "utf8")) as { body: unknown }).body;

/** The body of an answer. The contract test has compared it with its schema, which the caller names. */
// eslint-disable-next-line @typescript-eslint/no-unnecessary-type-parameters -- it saves every caller the same assertion.
export const example = <T>(name: string): T => read(name) as T;

export const caseWithRuns = example<CaseDetail>("case-verifying");

const id = (n: number) => `019c0000-0000-7000-8000-${String(n).padStart(12, "0")}`;
const day = 86_400_000;

/** What a case in the list is told about, in the words of a scanner or of a person. */
const names: readonly [title: string, host: string, severity: Severity, prototype: number, dueInDays?: number][] = [
  ["PostgreSQL port open to the internet", "db-legacy.example.com", "critical", 0, -2.2],
  ["Environment file readable", "staging.example.com", "critical", 0, 1.1],
  ["Redis Service - Detect", "cache-eu.example.com", "high", 0, -1.1],
  ["MongoDB port open to the internet", "reports.example.com", "high", 1, 3.2],
  ["Elasticsearch port open to the internet", "search.example.com", "medium", 1, 5.3],
  ["Server status page readable", "www.example.net", "medium", 0, 12.4],
  ["Backup archive readable", "files.example.com", "high", 2],
  ["API description readable", "api.example.org", "medium", 3],
  ["Git Config File - Detect", "shop.example.com", "high", 4, 8.1],
  ["Remote Desktop port open to the internet", "vpn-old.example.com", "high", 4, -1.4],
  ["FTP port open to the internet", "ftp.example.net", "medium", 4, 15.2],
  ["Telnet port open to the internet", "lab.example.net", "low", 4, 40.2],
  ["Remote Desktop port open to the internet", "bastion-2.example.com", "medium", 5, 9.3],
  ["SMB port open to the internet", "files-old.example.com", "high", 5, 14.3],
  ["Jenkins Script Console - Detect", "build.example.com", "critical", 6],
  ["Grafana Default Login", "metrics.example.com", "high", 6],
];

/** One for each kind of row: to claim, reopened, to check, blocked, verifying, somebody else's, unverifiable. */
const open = example<{ items: Case[] }>("cases-list").items;
const closed = example<{ items: Case[] }>("cases-all").items.filter(({ state }) => !open.some((c) => c.state === state));

function made(n: number, prototype: Case, title: string, hostname: string, severity: Severity, dueInDays?: number): Case {
  const copy = structuredClone(prototype);
  // The cases of the examples keep their names, so that their pages open.
  if (copy.hostname === hostname) return copy;
  const { dueAt, ...others } = copy;
  return {
    ...others,
    id: id(n),
    version: 2000 + n,
    title,
    hostname,
    severity,
    overdue: dueInDays !== undefined && dueInDays < 0,
    ...(dueInDays !== undefined && { dueAt: new Date(now.getTime() + dueInDays * day).toISOString() }),
    ...(dueAt === undefined || dueInDays !== undefined ? {} : { dueAt }),
  };
}

const prototypeAt = (i: number): Case => {
  const all = [...open, ...closed];
  const found = all[i % all.length];
  if (found === undefined) throw new Error("the examples have no cases");
  return found;
};

/** The cases of the design, as far as version 1 can have them. */
export const fewCases: readonly Case[] = [
  ...names.map(([title, host, severity, prototype, due], i) => made(i + 1, prototypeAt(prototype), title, host, severity, due)),
  ...closed,
];

const titles = ["PostgreSQL port open", "Git Config File - Detect", "Environment file readable", "Redis Service - Detect", "Backup archive readable", "PHP Info - Detect"];
const severityCycle: readonly Severity[] = ["critical", "high", "medium", "low", "info"];

/** As many cases as a test wants, always the same ones. */
export function manyCases(count: number): Case[] {
  return Array.from({ length: count }, (_, i) =>
    made(i + 1, prototypeAt(i), titles[i % titles.length] ?? "", `host-${String(i)}.example.com`, severityCycle[(i * 7) % 5] ?? "low", (i % 60) - 4.5),
  );
}

/** The same cases in an installation with one vantage point. */
export const withOnePoint = (cases: readonly Case[]): Case[] =>
  cases.map((c) => (c.lastRun === undefined ? c : { ...c, lastRun: { ...c.lastRun, policy: { m: 1, n: 1 }, results: c.lastRun.results.slice(0, 1) } }));

const views: Record<keyof CaseCounts["views"], (c: Case) => boolean> = {
  open: ({ state }) => ["new", "confirmed", "remediating", "verifying", "unverifiable"].includes(state),
  yours: (c) => views.open(c) && c.nextStep.actor === "you",
  overdue: (c) => views.open(c) && c.overdue,
  on_watch: ({ state }) => state === "closed_verified",
  all: () => true,
};

const actors = ["you", "check", "other", "nobody"] as const;
const severityOrder: readonly Severity[] = ["info", "low", "medium", "high", "critical"];

const sorts: Readonly<Record<string, (c: Case) => string | number>> = {
  severity: (c) => severityOrder.indexOf(c.severity),
  title: (c) => c.title.toLowerCase(),
  state: (c) => c.state,
  due: (c) => c.dueAt ?? "9999",
  last_run: (c) => c.lastRun?.concludedAt ?? "0000",
};

const compare = (a: string | number, b: string | number) => (a < b ? -1 : a > b ? 1 : 0);

/** The list and its numbers, with the filters, the orders and the pages of the contract. */
export class CaseAnswers {
  private readonly sorted = new Map<string, Case[]>();
  private readonly cases: readonly Case[];

  constructor(cases: readonly Case[]) {
    this.cases = cases;
  }

  private inOrder(sort: string): Case[] {
    let list = this.sorted.get(sort);
    if (list === undefined) {
      const by = sorts[sort.replace("-", "")];
      list =
        by === undefined
          ? this.cases.toSorted(
              (a, b) =>
                actors.indexOf(a.nextStep.actor) - actors.indexOf(b.nextStep.actor) ||
                compare(a.dueAt ?? "9999", b.dueAt ?? "9999") ||
                severityOrder.indexOf(b.severity) - severityOrder.indexOf(a.severity),
            )
          : this.cases.toSorted((a, b) => (sort.startsWith("-") ? -1 : 1) * compare(by(a), by(b)));
      this.sorted.set(sort, list);
    }
    return list;
  }

  private matching(query: URLSearchParams, sort: string): Case[] {
    const view = views[(query.get("view") ?? "open") as keyof typeof views];
    const states = query.getAll("state");
    const severities = query.getAll("severity");
    const actor = query.get("nextActor");
    const text = query.get("q")?.toLowerCase();
    const blocked = query.get("blocked");
    return this.inOrder(sort).filter(
      (c) =>
        view(c) &&
        (states.length === 0 || states.includes(c.state)) &&
        (severities.length === 0 || severities.includes(c.severity)) &&
        (actor === null || c.nextStep.actor === actor) &&
        (blocked === null || (c.block !== undefined) === (blocked === "true")) &&
        (text === undefined || `${c.title} ${c.hostname}`.toLowerCase().includes(text)),
    );
  }

  list(query: URLSearchParams): { items: Case[]; nextCursor?: string } {
    const all = this.matching(query, query.get("sort") ?? "next");
    const from = Number(query.get("cursor") ?? 0);
    const to = from + Number(query.get("limit") ?? 50);
    return { items: all.slice(from, to), ...(to < all.length && { nextCursor: String(to) }) };
  }

  counts(query: URLSearchParams): CaseCounts {
    const matching = this.matching(query, "next");
    const inView = this.cases.filter(views[(query.get("view") ?? "open") as keyof typeof views]);
    const tally = <K extends string>(keys: readonly K[], list: readonly Case[], of: (c: Case) => K) =>
      Object.fromEntries(keys.map((key) => [key, list.filter((c) => of(c) === key).length])) as Record<K, number>;
    const states: readonly CaseState[] = [
      "new",
      "confirmed",
      "not_reproduced",
      "unverifiable",
      "remediating",
      "verifying",
      "closed_verified",
      "closed_attested",
      "risk_accepted",
    ];
    return {
      matching: matching.length,
      views: Object.fromEntries(Object.entries(views).map(([name, is]) => [name, this.cases.filter(is).length])) as CaseCounts["views"],
      states: tally(states, inView, (c) => c.state),
      severities: tally(severityOrder, inView, (c) => c.severity),
      nextActors: tally(actors, matching, (c) => c.nextStep.actor),
    };
  }
}

/** The pages of the examples, by the id of their case. */
export const details = new Map(
  ["case-verifying", "case-undecided", "case-blocked", "case-closed-verified", "case-reopened", "case-unverifiable", "case-confirmed-disagreement"].map(
    (name) => {
      const detail = example<CaseDetail>(name);
      return [detail.case.id, detail] as const;
    },
  ),
);

const runExamples = ["run-clean", "run-undecided", "run-exposed-disagreement", "run-single-vantage-point", "run-missing-results", "run-running"].map((name) => example<{ run: Run; check: unknown; caseId?: string }>(name));

/** The evidence of a run: that of the examples, or for another run of a case one with the same outcomes. */
export function runAnswer(runId: string): unknown {
  const known = runExamples.find(({ run }) => run.id === runId);
  if (known !== undefined) return known;
  for (const detail of details.values()) {
    const run = detail.runGroups.flatMap((group) => group.runs).find((candidate) => candidate.id === runId);
    if (run === undefined || !detail.case.mapping.verifiable) continue;
    const patterns = runExamples.flatMap((sample) => sample.run.results);
    return {
      caseId: detail.case.id,
      check: detail.case.mapping.check,
      run: {
        ...run,
        results: run.results.map((result, i) => {
          if (result.state !== "observed") return result;
          const pattern = patterns.find((p) => p.state === "observed" && p.outcomeReason === result.outcomeReason);
          const observation = pattern?.state === "observed" ? pattern.observation : undefined;
          const at = new Date(new Date(run.createdAt).getTime() + (4 + 3 * i) * 1000).toISOString().replace(".000", "");
          const fallback = {
            ...structuredClone(patterns[0]?.state === "observed" ? patterns[0].observation : undefined),
            facts: { perAddress: [{ address: "203.0.113.20", outcome: result.outcome, reason: result.outcomeReason }] },
          };
          return { ...result, observation: { ...(observation ?? fallback), startedAt: at, finishedAt: at } };
        }),
      },
    };
  }
  return undefined;
}

export const packs = example<{ items: Pack[] }>("packs-list").items;
