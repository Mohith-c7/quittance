import { describe, expect, test } from "vitest";

import type { Case, CaseDetail, Check, ConcludedRun, RunDetail, TimelineEntry } from "../api/cases";
import { example, exampleNow as now } from "../test/examples";
import {
  actorName,
  attemptName,
  entryText,
  entryWithNextCheck,
  leastRole,
  mappingText,
  methodOf,
  nth,
  parametersOf,
  recipeOf,
  ruleText,
  runSummary,
  targetOf,
  undecided,
  waitText,
} from "./words";

const list = example<{ items: Case[] }>("cases-all").items;
const at = (hostname: string) => {
  const found = list.find((c) => c.hostname === hostname);
  if (found === undefined) throw new Error(`no case of ${hostname}`);
  return found;
};
const check = (name: string) => example<RunDetail>(name).check;
const run = (name: string) => example<RunDetail>(name).run as ConcludedRun;

test("a check is told by its target, its parameters and its method", () => {
  const told = (c: Check) => [recipeOf(c), targetOf(c), parametersOf(c)];
  expect(told(check("run-clean"))).toEqual([
    "http.path_exposed v1",
    "https://shop.example.com/.git/config",
    "/.git/config, expect 200, rule git-config",
  ]);
  expect(told(check("run-running"))).toEqual([
    "http.path_exposed v1",
    "https://files.example.com/backup/",
    "/backup/, expect 200, contains “backup.tar.gz”",
  ]);
  expect(told(check("run-missing-results"))).toEqual(["tcp.port_open v1", "cache-eu.example.com:6379", "port 6379, control ports 80 and 443"]);
  expect(told(check("run-certificate-exposed"))).toEqual(["tls.certificate v1", "portal.example.com:443", "port 443, defects expired"]);
  expect(told(check("run-alias-exposed"))).toEqual(["dns.dangling_cname v1", "spring.example.com", "none"]);

  const unusual = structuredClone(check("run-clean"));
  if (unusual.recipe !== "http.path_exposed") throw new Error("another recipe");
  unusual.params.port = 8443;
  expect(targetOf(unusual)).toBe("https://shop.example.com:8443/.git/config");
});

test("the method claims no more than the recipe does", () => {
  // An open port says nothing about the service, and nobody tries a takeover (recipes.md; ADR 0012, decision 31).
  expect(methodOf(check("run-missing-results"))).toContain("What answers behind it is not checked.");
  expect(methodOf(check("run-alias-exposed"))).toContain("Nobody tries whether a stranger could take it.");
});

test("rules, attempts and ordinals", () => {
  const rule = { m: 2, n: 3, k: 3, minIntervalSeconds: 172_800, windowSeconds: 604_800 };
  expect(ruleText(rule)).toBe("2 of 3 agree, 3 clean runs, over at least 48 h, within 7 days");
  expect(ruleText({ m: 1, n: 1, k: 1, minIntervalSeconds: 0, windowSeconds: 90_000 })).toBe("1 of 1 agree, 1 clean run, within 25 h");
  expect([nth(1, "fix"), nth(2, "clean run"), nth(11, "fix")]).toEqual(["First fix", "Second clean run", "Fix 11"]);
  expect(attemptName({ purpose: "reproduce", attempt: 1 })).toBe("Reproduction");
  expect(attemptName({ purpose: "verify_fix", attempt: 2 }, "current")).toBe("Second fix, being verified");
  expect(attemptName({ purpose: "verify_fix", attempt: 1 }, "closed")).toBe("First fix, verified");
  expect(attemptName({ purpose: "regression", attempt: 2 })).toBe("On watch, second time");
  expect(leastRole(["admin", "approver", "analyst"])).toBe("an analyst");
});

test("an actor is told by its kind and its name, and nobody passes for the system or for a person", () => {
  const id = "019b43ac-0537-7cac-8984-36e72ab29f88";
  expect(actorName({ type: "user", id, name: "Daniel Okafor" })).toBe("Daniel Okafor");
  expect(actorName({ type: "api_key", id, name: "Daniel Okafor" })).toBe("API key Daniel Okafor");
  expect(actorName({ type: "vantage", id, name: "vp-mumbai" })).toBe("vp-mumbai");
  expect(actorName({ type: "system", id: "system" })).toBe("Quittance");
  expect(actorName({ type: "user", id, name: "quittance " })).toBe("Person quittance ");
  expect(actorName({ type: "user", id, name: "API key Deploy" })).toBe("Person API key Deploy");
  expect(actorName({ type: "user", id })).toBe("Person 019b43ac…b29f88");
  expect(actorName({ type: "api_key", id })).toBe("API key 019b43ac…b29f88");
});

test("a run in a row says what most of it says, and does not round up", () => {
  const of = (hostname: string) => {
    const { lastRun } = at(hostname);
    if (lastRun === undefined) throw new Error("no run");
    return runSummary(lastRun);
  };
  expect(of("cache-eu.example.com")).toBe("2 of 3 exposed");
  expect(of("files.example.com")).toBe("Split, 1 of 3");
  expect(of("shop.example.com")).toBe("1 of 3 not exposed");
  expect(of("ftp.example.com")).toBe("3 of 3 not exposed");
  expect(runSummary({ ...run("run-missing-results"), reason: "insufficient_vantages" })).toBe("Too few vantage points");
});

test("a run that could not tell gives its reason with the numbers that belong to it", () => {
  expect(undecided(run("run-undecided"))).toBe("The vantage points disagree. 1 of 3 still saw it");
  const last = at("shop.example.com").lastRun;
  if (last === undefined) throw new Error("no run");
  expect(undecided(last)).toBe("Only 1 of 3 could decide, and 2 must agree");
  expect(undecided({ ...last, reason: "insufficient_vantages", eligibleVantages: 1 })).toBe("Only 1 vantage point was available, and 2 are needed");
});

describe("what a row waits for", () => {
  test("in the examples", () => {
    expect(waitText(at("api.example.org"), now)).toBe("Prove example.org");
    expect(waitText(at("shop.example.com"), now)).toBe("Check at 09:01");
    expect(waitText(at("vpn-old.example.com"), now)).toBe("Daniel Okafor fixes it");
    expect(waitText(at("build.example.com"), now)).toBe("No recipe checks it");
    expect(waitText(at("blog.example.com"), now)).toBe("Nothing to do");
  });

  test("a planned check can be on another day, due, under way, or a retry", () => {
    const c = at("files.example.com");
    const step = (more: object): Case => ({ ...c, nextStep: { actor: "check", purpose: "reproduce", running: false, ...more } });
    expect(waitText(step({ at: "2026-12-24T08:05:00Z" }), now)).toBe("Retry at 08:05");
    expect(waitText(step({ at: "2026-12-27T08:05:00Z" }), now)).toBe("Retry on 27 Dec, 08:05");
    expect(waitText(step({ at: "2026-12-24T07:39:00Z" }), now)).toBe("Check due");
    expect(waitText(step({ running: true }), now)).toBe("Check under way");
    expect(waitText({ ...c, nextStep: { actor: "other", move: "add_vantage_point", who: "operator" } }, now)).toBe("An operator adds a vantage point");
    expect(waitText({ ...c, nextStep: { actor: "other", move: "claim_fix", who: "role", roles: ["admin", "analyst"] } }, now)).toBe("An analyst fixes it");
  });
});

describe("the entries of the record", () => {
  const told = (name: string, change: (detail: CaseDetail) => void = () => undefined) => {
    const detail = example<CaseDetail>(name);
    change(detail);
    const { case: c, timeline } = detail;
    const withNextCheck = entryWithNextCheck(c, timeline.items);
    return timeline.items.map((entry) => {
      const { what, rest, detail } = entryText(entry, c.mapping, now, withNextCheck);
      return [entry.entry, `${what} ${rest}`.trim(), detail];
    });
  };

  test("of a case that is being verified", () => {
    const policy = "Policy fixed for this attempt: 2 of 3 agree, 3 clean runs, over at least 48 h, within 7 days";
    expect(told("case-verifying")).toEqual([
      [2101, "Could not tell: 1 not exposed, 2 could not tell", "Not counted. Clean runs stay at 2."],
      [2063, "Second clean run, 2 of 3 agreed", ""],
      [1994, "First clean run, 3 of 3 agreed", ""],
      [1990, "Asha Rao claimed the fix.", policy],
      [1866, "The fix did not work.", "A quorum still saw the exposure."],
      [1865, "Still exposed, 3 of 3 agreed", "Clean runs are back to 0."],
      [1861, "Asha Rao claimed the fix.", policy],
      [1852, "Asha Rao started work.", ""],
      [1846, "Reproduced, 2 of 3 agreed", ""],
      [1844, "Could not tell: 1 exposed, 2 could not tell", "The case stayed New."],
      [1841, "Claim received from a nuclei import", "Reported severity high. Added by Asha Rao. Mapped to http.path_exposed v1."],
    ]);
  });

  test("of a case that was opened again, and of one that is closed", () => {
    expect(told("case-reopened").slice(0, 3)).toEqual([
      [2090, "Exposed again, 2 of 3 agreed", "The case is open again."],
      [2089, "Another finding joined, from a nuclei import", "Reported severity info. Added by Asha Rao."],
      // Its next check was planned for 14:10. The entry above opened the case again, so that check does not come.
      [2086, "Still not exposed, 3 of 3 agreed", ""],
    ]);
    const closed = told("case-closed-verified");
    // Only the newest entry still has a check before it.
    const announces = (entries: typeof closed) => entries.filter(([, , detail]) => String(detail).includes("Next check")).map(([entry]) => entry);
    expect(announces(closed)).toEqual([2084]);
    // No check comes while they are stopped.
    expect(announces(told("case-closed-verified", ({ case: c, ownership }) => { c.block = { reason: "no_ownership_proof", since: "2026-12-24T07:00:00Z", ownership }; }))).toEqual([]);
    // Another entry on top, such as a finding, changes nothing about it.
    expect(announces(told("case-closed-verified", ({ timeline }) => { timeline.items.unshift({ entry: 2100, event: "finding_added", at: "2026-12-24T07:00:00Z", actor: { type: "user", id: "1", name: "Bo" }, entryHash: "0".repeat(64), source: "manual", severity: "low" }); }))).toEqual([2084]);
    expect(closed.find(([entry]) => entry === 1823)).toEqual([
      1823,
      "Closed as verified.",
      "2 of 3 agree, 3 clean runs, over at least 48 h, within 7 days.",
    ]);
  });

  test("of an unverifiable case, and events that the examples do not have", () => {
    expect(told("case-unverifiable")[0]?.[2]).toBe("Reported severity critical. Added by Asha Rao. No recipe can check it.");
    const { mapping } = at("build.example.com");
    expect(mappingText(mapping)).toBe("No recipe can check it");
    const entry = (more: Partial<TimelineEntry>): TimelineEntry => ({
      entry: 5,
      event: "state_changed",
      at: "2026-12-24T07:00:00Z",
      actor: { type: "user", id: "1", name: "Bo" },
      entryHash: "0".repeat(64),
      ...more,
    });
    const text = (more: Partial<TimelineEntry>) => {
      const { what, detail } = entryText(entry(more), mapping, now, undefined);
      return `${what} ${detail}`.trim();
    };
    expect(text({ reason: "work_withdrawn" })).toBe("Bo withdrew the work.");
    expect(text({ reason: "verification_stalled" })).toContain("ran out of time");
    expect(text({ reason: "new_finding" })).toBe("A new finding asks for another check.");
    expect(text({ event: "watch_suspended", reason: "no_ownership_proof" })).toBe("Checks stopped. The proof of the domain does not hold.");
    expect(text({ event: "watch_resumed", reason: "ownership_proof_restored" })).toBe("Checks go on. The proof of the domain holds again.");
    const outcomes = { exposed: 1, not_exposed: 1, inconclusive: 1 };
    const split = { id: "1", policy: { m: 2, n: 3 }, verdict: "inconclusive", reason: "split", outcomes, cleanStreak: 0 } as const;
    expect(text({ event: "verification_run", run: split })).toBe("Could not tell: It was still seen, so clean runs are back to 0.");
  });
});
