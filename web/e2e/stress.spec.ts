import { expect, test, type Page } from "@playwright/test";

import type { DomainDetail, VantageList } from "../src/api/assets";
import type { Case, CaseDetail, CaseState, ConcludedRun, Run } from "../src/api/cases";
import { example, fewCases } from "./case-answers";
import { brokenWords, hasWideFont, lines, setWideFont } from "./fit";
import { inspect, watch } from "./inspect";
import { ok, problem, serve, type Replies } from "./serve";

/*
 * The largest and the strangest values that the contract allows: long names, many vantage points and name servers, none at
 * all, every state in one list, and text that wants to be more than text.
 */

const longHost = `${"a-very-long-label-of-a-host-name-that-nobody-shortened".slice(0, 60)}.${"b".repeat(63)}.${"c".repeat(63)}.example.com`;
const longTitle = "Administration interface of the legacy document management system readable without signing in, including the export of every customer record since 2009, as reported by an external test";
const hostile = `<img src=x onerror=alert(1)>"><script>alert(2)</script>`;
const vantageName = (i: number) => (i === 0 ? "core" : `vp-${"frankfurt-am-main-data-centre-west-".repeat(2).slice(0, 50)}${String(i)}`);

/** The text that sticks out of its table cell to the side, and so lies on that of the next one. */
const spilled = (page: Page) =>
  page.evaluate(() => {
    const found: string[] = [];
    const walker = document.createTreeWalker(document.querySelector("main") ?? document.body, NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
      const cell = node.parentElement?.closest("td, th");
      if (cell == null || node.textContent?.trim() === "" || node.parentElement?.closest(".sr-only") !== null) continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      const box = cell.getBoundingClientRect();
      for (const rect of range.getClientRects()) {
        if (rect.width < 2 || (rect.right <= box.right + 2 && rect.left >= box.left - 2)) continue;
        // What a parent cuts off lies on nothing.
        let parent: Element | null = node.parentElement;
        let cut = false;
        while (parent !== null && parent !== cell.parentElement) {
          cut ||= getComputedStyle(parent).overflowX !== "visible";
          parent = parent.parentElement;
        }
        if (!cut) found.push(`${node.textContent ?? ""} (${String(Math.round(rect.right - box.right))} px)`);
      }
    }
    return [...new Set(found)];
  });

function withPoints<T extends Run>(run: T, count: number): T {
  const pattern = run.results;
  return {
    ...run,
    policy: { m: Math.floor(count / 2) + 1, n: count },
    results: Array.from({ length: count }, (_, i) => ({
      ...pattern[i % pattern.length],
      vantage: { id: `019e0000-0000-7000-8000-${String(i).padStart(12, "0")}`, name: vantageName(i), class: i === 0 ? "built_in" : "operator" },
    })),
  };
}

/** A case with long names that was looked at from many places. */
function manyWitnesses(count: number): CaseDetail {
  const detail = example<CaseDetail>("case-verifying");
  detail.case.title = longTitle;
  detail.case.hostname = longHost;
  if (detail.case.mapping.verifiable) detail.case.mapping.check.target = longHost;
  detail.case.lastRun = withPoints(detail.case.lastRun as ConcludedRun, count);
  for (const group of detail.runGroups) group.runs = group.runs.map((run) => withPoints(run, count));
  return detail;
}

function longDomain(): DomainDetail {
  const detail = example<DomainDetail>("domain-undecided");
  detail.domain.name = longHost;
  detail.record.name = `_quittance-challenge.${longHost}`;
  const { lastCheck } = detail;
  if (lastCheck === undefined) throw new Error("the example has no check");
  const servers = Array.from({ length: 8 }, (_, i) => `ns${String(i + 1)}.name-servers-of-a-large-provider.example.net`);
  lastCheck.results = Array.from({ length: 5 }, (_, i) => ({
    vantage: { id: `019e0000-0000-7000-8000-${String(i).padStart(12, "0")}`, name: vantageName(i), class: i === 0 ? "built_in" : "operator" },
    state: "observed",
    outcome: "inconclusive",
    outcomeReason: "authoritative_disagreement",
    nameServers: servers.map((name, j) => ({ name, address: `2001:db8:1234:5678:9abc:def0:1234:${String(j)}`, result: (i + j) % 2 === 0 ? "match" : "no_match", txtRecords: 1 })),
  }));
  return detail;
}

const states: readonly CaseState[] = ["new", "confirmed", "remediating", "verifying", "unverifiable", "closed_verified", "closed_attested", "not_reproduced", "risk_accepted"];

const everyState = (): Case[] => {
  const [first] = example<{ items: Case[] }>("cases-list").items;
  return states.map((state, i) => ({ ...(first as Case), id: `019e0000-0000-7000-8000-${String(i).padStart(12, "0")}`, state, title: `A case that is ${state}` }));
};

/** Every state, each once with the longest time and once with another, and all kinds of next steps beside them. */
const everyStep = (): Case[] => {
  const { items } = example<{ items: Case[] }>("cases-list");
  const steps: readonly Case["nextStep"][] = [
    { actor: "you", move: "claim_fix" },
    { actor: "you", move: "prove_domain" },
    { actor: "you", move: "check_again" },
    { actor: "check", purpose: "verify_fix", running: false, at: "2026-12-27T09:00:00Z" },
    { actor: "other", move: "claim_fix", who: "person", person: { type: "user", id: "019b43ac-0000-7000-8000-000000000001", name: "Daniel Okafor" } },
    { actor: "other", move: "add_vantage_point", who: "operator" },
    { actor: "nobody", reason: "no_recipe" },
  ];
  return Array.from({ length: 2 * states.length }, (_, i) => ({
    ...(items[i % items.length] as Case),
    id: `019e0000-0000-7000-8000-${String(i).padStart(12, "0")}`,
    state: states[Math.floor(i / 2)] as CaseState,
    // At the time of the examples, 23 h 59 m overdue and due in 22 h 40 m.
    dueAt: i % 2 === 0 ? "2026-12-23T07:41:00Z" : "2026-12-25T06:20:00Z",
    fixAttempts: i % 2,
    nextStep: steps[i % steps.length] as Case["nextStep"],
  }));
};

const bad = (): Case => ({ ...(example<{ items: Case[] }>("cases-list").items[0] as Case), title: hostile });

interface Extreme {
  view: string;
  path: string;
  replies: Replies;
  shows: string | RegExp;
}

const seven = manyWitnesses(7);
const all = manyWitnesses(25);
const domain = longDomain();
const vantages = example<VantageList>("vantages-list");
const { id } = seven.case;

const extremes: readonly Extreme[] = [
  { view: "stress list with long names", path: "/cases", replies: { "GET /cases": ok({ items: [seven.case, bad(), ...example<{ items: Case[] }>("cases-list").items.slice(1)] }) }, shows: longTitle },
  { view: "stress panel with long names", path: `/cases?case=${id}`, replies: { "GET /cases": ok({ items: [seven.case] }) }, shows: "Open full case" },
  { view: "stress page with 7 vantage points", path: `/cases/${id}`, replies: { [`GET /cases/${id}`]: ok(seven) }, shows: "Signed record" },
  { view: "stress page with 25 vantage points", path: `/cases/${id}`, replies: { [`GET /cases/${id}`]: ok(all) }, shows: "Signed record" },
  { view: "stress every state", path: "/cases?view=all&sort=title", replies: { "GET /cases": ok({ items: everyState() }) }, shows: "A case that is risk_accepted" },
  { view: "stress every next step", path: "/cases?view=all&sort=title", replies: { "GET /cases": ok({ items: everyStep() }) }, shows: "23 h 59 m overdue" },
  { view: "stress every next step with the panel", path: `/cases?view=all&sort=title&case=${everyStep()[2]?.id ?? ""}`, replies: { "GET /cases": ok({ items: everyStep() }) }, shows: "Open full case" },
  { view: "stress domain with 8 name servers", path: `/domains/${domain.domain.id}`, replies: { [`GET /domains/${domain.domain.id}`]: ok(domain) }, shows: "Last check could not tell" },
  { view: "stress no vantage point", path: "/vantage-points", replies: { "GET /vantages": ok({ items: [], quorum: { m: 2, n: 3, available: 0 } }) }, shows: "No vantage points" },
  {
    view: "stress vantage points with long names",
    path: "/vantage-points",
    replies: { "GET /vantages": ok({ ...vantages, items: Array.from({ length: 30 }, (_, i) => ({ ...vantages.items[i % 4], id: `019e0000-0000-7000-8000-${String(i).padStart(12, "0")}`, name: vantageName(i) })) }) },
    shows: "30 vantage points.",
  },
];

for (const { view, path, replies, shows } of extremes) {
  test(view, async ({ context, page }) => {
    const problems: string[] = [];
    await watch(context, problems);
    page.on("dialog", (dialog) => {
      problems.push(`the page opened a dialog: ${dialog.message()}`);
      void dialog.dismiss();
    });
    await serve(page, { replies });
    await page.goto(path);
    await expect(page.getByText(shows).first()).toBeVisible();
    await page.waitForLoadState("networkidle");
    await inspect(page, view);
    for (const width of [375, 768, 1024, 1200, 1280, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      expect.soft(await spilled(page), `text outside of its cell at ${String(width)} px`).toEqual([]);
    }
    expect(problems, "errors and violations of the policy").toEqual([]);
  });
}

test("what belongs to a verdict is never cut off by a long title", async ({ page }) => {
  const run = { ...(seven.case.lastRun as ConcludedRun), policy: { m: 1, n: 1 }, netguard: "relaxed" as const };
  const lastRun = { ...run, results: run.results.slice(0, 1) };
  for (const [name, marks] of [
    ["both marks", { lastRun, texts: ["Single vantage point", "Relaxed network rules"] }],
    ["one mark", { lastRun: { ...lastRun, netguard: "enforced" }, texts: ["Single vantage point"] }],
  ] as const) {
    await serve(page, { replies: { "GET /cases": ok({ items: [{ ...seven.case, lastRun: marks.lastRun }] }) } });
    await page.goto(`/cases?case=${id}`);
    await expect(page.locator("tr.case .exposure").getByText("Single vantage point")).toBeVisible();
    for (const wide of [false, true]) {
      await setWideFont(page, wide);
      for (const width of [320, 375, 768, 1024, 1200, 1280, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        for (const text of marks.texts) {
          const inside = await page.locator("tr.case .exposure").getByText(text).evaluate((mark) => {
            const [own, cell] = [mark.getBoundingClientRect(), mark.closest("td")?.getBoundingClientRect()];
            return cell !== undefined && own.width > 0 && own.left >= cell.left - 1 && own.right <= cell.right + 1 && own.top >= cell.top - 1 && own.bottom <= cell.bottom + 1;
          });
          expect.soft(inside, `${text} with ${name} at ${String(width)} px${wide ? " in a wide font" : ""}`).toBe(true);
        }
      }
    }
  }
});

test("in every font the case list has the state on one line and the due date over the time left where there is room, below their heads, and breaks no word", async ({ page }) => {
  await serve(page, { replies: { "GET /cases": ok({ items: everyStep() }) } });
  const rows = page.locator("tr.case");
  const cell = (name: string) => page.locator(`td.${name}`);
  for (const path of ["/cases?view=all&sort=title", `/cases?view=all&sort=title&case=${everyStep()[2]?.id ?? ""}`]) {
    await page.goto(path);
    await expect(rows).toHaveCount(18);
    for (const wide of [false, true]) {
      await setWideFont(page, wide);
      for (const width of [320, 375, 768, 1024, 1200, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        const where = `${path} at ${String(width)} px${wide ? " in a wide font" : ""}`;
        expect.soft(await brokenWords(page.locator("td:is(.state, .severity, .due)")), `broken words on ${where}`).toEqual([]);
        if (width >= 1024) {
          const hosts = await page.locator("tr.case .host").evaluateAll((all) => all.map((host) => host.getBoundingClientRect().width));
          expect.soft(Math.min(...hosts), `room for a host name on ${where}`).toBeGreaterThan(25);
          for (const [name, count] of [["state", 1], ["due", width >= 1440 ? 2 : 1]] as const) {
            const shown = await lines(cell(name));
            // Beside the panel the list leaves out the due date, because the panel has it.
            if (name === "due" && width >= 1440 && path.includes("case=")) expect.soft(shown, `due on ${where}`).toEqual([]);
            else expect.soft(shown, `lines of ${name} on ${where}`).toEqual(Array(18).fill(count));
          }
        }
        if (width >= 768) {
          const lefts = (selector: string) => page.locator(selector).first().evaluate((row) => [...row.children].filter((c) => c.checkVisibility()).map((c) => Math.round(c.getBoundingClientRect().left)));
          expect.soft(await lefts("tr.case"), `columns of ${where}`).toEqual(await lefts(".cases thead tr"));
          const heights = await rows.evaluateAll((all) => [...new Set(all.map((row) => Math.round(row.getBoundingClientRect().height)))]);
          expect.soft(heights, `heights of the rows on ${where}`).toHaveLength(1);
        } else {
          // State, severity and the next step, from left to right.
          const [state, severity] = [await cell("state").first().boundingBox(), await cell("severity").first().boundingBox()];
          expect.soft((state?.x ?? 0) + (state?.width ?? 0), `state and severity on ${where}`).toBeLessThan(severity?.x ?? 0);
        }
      }
    }
  }
});

test("in every font a row says the whole next step and what the last run saw", async ({ page }) => {
  const steps: readonly Case["nextStep"][] = [
    { actor: "you", move: "claim_fix" },
    { actor: "you", move: "prove_domain" },
    { actor: "you", move: "check_again" },
    { actor: "you", move: "add_vantage_point" },
    { actor: "check", purpose: "verify_fix", running: false, at: "2026-12-27T09:00:00Z" },
    { actor: "other", move: "claim_fix", who: "role", roles: ["analyst"] },
    { actor: "other", move: "claim_fix", who: "person", person: { type: "user", id: "019b43ac-0000-7000-8000-000000000001", name: "Alexandra Konstantinou" } },
    { actor: "other", move: "check_again", who: "person", person: { type: "user", id: "019b43ac-0000-7000-8000-000000000001", name: "Maximiliana Featherstonehaugh-Wolfeschlegelstein" } },
    { actor: "other", move: "check_again", who: "role", roles: ["analyst"] },
    { actor: "other", move: "prove_domain", who: "role", roles: ["analyst"] },
    { actor: "other", move: "add_vantage_point", who: "operator" },
    { actor: "nobody", reason: "no_recipe" },
  ];
  // As many icons as a row can have beside its text, and other verdicts under each other.
  const seen = example<{ items: Case[] }>("cases-list").items.flatMap(({ lastRun }) => (lastRun === undefined ? [] : [withPoints(lastRun, 3), withPoints(lastRun, 5)]));
  const items = steps.flatMap((nextStep, i) =>
    [0, 1].map((j) => ({
      ...(everyStep()[(2 * i + j) % 18] as Case),
      id: `019e0000-0000-7000-8000-${String(2 * i + j).padStart(12, "0")}`,
      hostname: "reports.example.com",
      nextStep,
      lastRun: seen[(2 * i + j) % seen.length] as ConcludedRun,
    })),
  );
  items.forEach((item) => delete item.block);
  await serve(page, { replies: { "GET /cases": ok({ items }) } });
  const rows = page.locator("tr.case");
  const texts = page.locator("td:is(.next, .seen) :is(.wait, .step, .seen-text), td.next button");
  for (const [path, compact] of [
    ["/cases?view=all&sort=title", false],
    [`/cases?view=all&sort=title&case=${items[1]?.id ?? ""}`, false],
    ["/cases?view=all&sort=title", true],
  ] as const) {
    await page.goto(path);
    await expect(rows).toHaveCount(items.length);
    await expect(page.getByText("Prove reports.example.com").first()).toBeAttached();
    if (compact) await page.getByRole("button", { name: "Compact" }).click();
    for (const wide of [false, true]) {
      await setWideFont(page, wide);
      for (const width of [320, 375, 768, 1024, 1200, 1280, 1400, 1440, 1700]) {
        await page.setViewportSize({ width, height: 1200 });
        const where = `${path} at ${String(width)} px${compact ? ", compact" : ""}${wide ? " in a wide font" : ""}`;
        // Letters can be some pixels higher than their line. A line that is left out is more.
        const cut = await texts.evaluateAll((all) =>
          all
            .filter((element) => getComputedStyle(element).clipPath === "none" && (element.scrollWidth > element.clientWidth || element.scrollHeight > element.clientHeight + 6))
            .map((element) => element.textContent),
        );
        expect.soft([...new Set(cut)], `cut off on ${where}`).toEqual([]);
        expect.soft(await brokenWords(texts), `broken words on ${where}`).toEqual([]);
        expect.soft(Math.max(...(await lines(texts))), `lines on ${where}`).toBeLessThanOrEqual(2);
        const beyond = await page.locator("td.seen .marks").evaluateAll((all) => all.filter((marks) => marks.checkVisibility()).map((marks) => {
          const cell = marks.closest("td")?.getBoundingClientRect();
          return Math.max(...[...marks.children].map((icon) => icon.getBoundingClientRect().right)) - (cell?.right ?? 0);
        }));
        expect.soft(Math.max(0, ...beyond), `icons beyond their cell on ${where}`).toBe(0);
        if (width >= 1024) {
          const heights = await rows.evaluateAll((all) => [...new Set(all.map((row) => Math.round(row.getBoundingClientRect().height)))]);
          expect.soft(heights, `heights of the rows on ${where}`).toHaveLength(1);
        }
      }
    }
  }
});

// No more titles of the cases of the design may be cut than before the columns got the widths of a wide font: DESIGN.md, 6.2.
// The view of all cases has the long labels of the closed ones.
for (const { view, panel, rows, most, mostWide } of [
  { view: "open", panel: false, rows: 16, most: { 1024: 0, 1200: 0, 1280: 0, 1366: 0, 1440: 0, 1920: 0 }, mostWide: 0 },
  { view: "open", panel: true, rows: 16, most: { 1024: 0, 1200: 0, 1280: 0, 1366: 0, 1400: 4, 1440: 0, 1536: 0, 1920: 0 }, mostWide: 7 },
  { view: "all", panel: false, rows: 18, most: { 1024: 0, 1200: 2, 1280: 0, 1366: 0, 1440: 0, 1920: 0 }, mostWide: 0 },
  { view: "all", panel: true, rows: 18, most: { 1024: 0, 1200: 2, 1280: 0, 1366: 0, 1400: 4, 1440: 0, 1536: 0, 1920: 0 }, mostWide: 11 },
]) {
  test(`titles keep their room ${panel ? "beside the panel" : "in the list"} of ${view} cases, before the host names`, async ({ page }) => {
    await serve(page);
    await page.goto(`/cases?view=${view}${panel ? `&case=${fewCases[2]?.id ?? ""}` : ""}`);
    await expect(page.locator("tr.case")).toHaveCount(rows);
    const cut = (name: string) =>
      page.locator(`tr.case .${name}`).evaluateAll((all) => all.filter((element) => element.scrollWidth > element.clientWidth).map((element) => element.textContent));
    if (!(await hasWideFont(page))) {
      for (const [width, limit] of Object.entries(most)) {
        await page.setViewportSize({ width: Number(width), height: 900 });
        expect.soft((await cut("title")).length, `titles cut at ${width} px`).toBeLessThanOrEqual(limit);
        // The panel stands beside the list from 1440 px on, and has the last run and the due date.
        if (panel && Number(width) >= 1440) {
          expect.soft((await page.locator("tr.case .exposure").first().boundingBox())?.width, `the column of the titles at ${width} px`).toBeGreaterThanOrEqual(280);
        }
      }
    }
    await setWideFont(page, true);
    for (const width of Object.keys(most).map(Number)) {
      await page.setViewportSize({ width, height: 900 });
      // The title has a line for itself, so no host name takes room from it.
      const beside = await page.locator("tr.case .exposure").evaluateAll(
        (cells) =>
          cells.filter((cell) => {
            const [title, host] = [cell.querySelector(".title")?.getBoundingClientRect(), cell.querySelector(".host")?.getBoundingClientRect()];
            return title === undefined || host === undefined || host.top < title.bottom - 1;
          }).length,
      );
      expect.soft(beside, `host names beside a title at ${String(width)} px in a wide font`).toBe(0);
      if (width >= 1440) expect.soft((await cut("title")).length, `titles cut at ${String(width)} px in a wide font`).toBeLessThanOrEqual(mostWide);
    }
  });
}

test("on a phone with larger text no title breaks inside of a word", async ({ playwright, baseURL }) => {
  for (const size of [24, 32]) {
    // The setting of the person, and not a style of the page.
    const browser = await playwright.chromium.launch({ args: [`--blink-settings=defaultFontSize=${String(size)}`] });
    const page = await browser.newPage({ viewport: { width: 375, height: 812 } });
    await serve(page);
    await page.goto(`${baseURL ?? ""}/cases`);
    await expect(page.locator("tr.case")).toHaveCount(16);
    for (const wide of [false, true]) {
      await setWideFont(page, wide);
      for (const width of [375, 414]) {
        await page.setViewportSize({ width, height: 812 });
        const where = `at ${String(width)} px with text of ${String((size / 16) * 100)} %${wide ? " in a wide font" : ""}`;
        expect.soft(await brokenWords(page.locator("tr.case .title")), `broken words ${where}`).toEqual([]);
        expect.soft(await page.locator(".cases").evaluate((table) => table.scrollWidth - table.clientWidth), `the list is wider than the page ${where}`).toBeLessThanOrEqual(0);
      }
    }
    await browser.close();
  }
});

test("a fingerprint stays on one line, so that it can be compared", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await serve(page);
  await page.goto("/evidence/ledger?entry=1409");
  const digests = page.getByRole("complementary", { name: "Selected entry" }).getByRole("button", { name: /Copy (fingerprint|key fingerprint)/ });
  await expect(digests.first()).toBeVisible();
  for (const digest of await digests.all()) {
    const lines = await digest.evaluate((button) => {
      const range = document.createRange();
      range.selectNodeContents(button.firstChild as Text);
      return range.getClientRects().length;
    });
    expect(lines).toBe(1);
  }
});

test("a title cannot move the words that stand beside it", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const plain = { ...seven.case, title: "Open port", hostname: "db-legacy.example.com" };
  const { items } = example<{ items: Case[] }>("cases-list");
  const widths: number[] = [];
  for (const title of ["Open port", "Open port\u202e"]) {
    await serve(page, { replies: { "GET /cases": ok({ items: [{ ...(items[0] as Case), title, hostname: plain.hostname }] }) } });
    await page.goto("/cases");
    await page.getByRole("button", { name: /^Claim fix/ }).click();
    const heading = page.getByRole("dialog").getByRole("heading", { level: 2 });
    // Where the last letter of the sentence stands: at its end, and not after the title.
    widths.push(
      await heading.evaluate((element) => {
        const text = element.firstChild as Text;
        const range = document.createRange();
        range.setStart(text, text.length - 1);
        range.setEnd(text, text.length);
        return Math.round(range.getBoundingClientRect().left);
      }),
    );
  }
  expect(widths[1]).toBe(widths[0]);
});

test("a finding, a host name and a token are made with the keyboard alone", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const proven = example<DomainDetail>("domain-proven").domain.id;
  await serve(page, {
    replies: {
      "POST /findings/preview": ok(example("finding-preview-mapped")),
      "POST /findings": problem(422, "validation_failed", "No.", [{ field: "check.port", message: "is not one that the recipe checks" }]),
      [`POST /domains/${proven}/hostnames`]: ok(example("hostname-added"), 201),
      "POST /vantage-enrolment-tokens": ok(example("vantage-enrolment-token"), 201),
    },
  });
  const tab = async (name: string | RegExp, role: "button" | "textbox" | "combobox" | "link" | "checkbox") => {
    const target = page.getByRole(role, { name }).first();
    await expect(target).toBeVisible();
    for (let i = 0; i < 60; i++) {
      if (await target.evaluate((element) => element === document.activeElement)) return;
      await page.keyboard.press("Tab");
    }
    throw new Error(`Tab does not reach ${String(name)}`);
  };

  await page.goto("/cases/new");
  await tab("Target", "textbox");
  await page.keyboard.type("mail.example.com:25");
  await tab("What was found", "textbox");
  await page.keyboard.type("Mail server");
  await tab("Severity", "combobox");
  await page.keyboard.press("l");
  await page.keyboard.press("Control+Enter");
  // The refusal takes the person to the field that it is about.
  await expect(page.getByRole("textbox", { name: "Port" })).toBeFocused();
  await expect(page.getByText("is not one that the recipe checks")).toBeVisible();

  await page.goto(`/domains/${proven}`);
  await tab("Add a host name", "button");
  await page.keyboard.press("Enter");
  await page.keyboard.type("www.example.com");
  await page.keyboard.press("Enter");
  await expect(page.getByText(/was added/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Add a host name" })).toBeFocused();

  await page.goto("/vantage-points");
  await tab("Enrol a vantage point", "button");
  await page.keyboard.press("Enter");
  await page.keyboard.type("vp-tokyo");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog", { name: /Copy the token for/ })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toBeVisible();
  await tab("I have stored the token", "checkbox");
  await page.keyboard.press("Space");
  await tab("Done", "button");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog")).toHaveCount(0);
});
