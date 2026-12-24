import { expect, test, type Page } from "@playwright/test";

import type { DomainDetail, VantageList } from "../src/api/assets";
import type { Case, CaseDetail, CaseState, ConcludedRun, Run } from "../src/api/cases";
import { example } from "./case-answers";
import { inspect, watch } from "./inspect";
import { ok, problem, serve, type Replies } from "./serve";

/*
 * The largest and the strangest values that the contract allows: long names, many vantage points and name servers, none at
 * all, every state in one list, and text that wants to be more than text.
 */

const longHost = `${"a-very-long-label-of-a-host-name-that-nobody-shortened".slice(0, 60)}.${"b".repeat(63)}.${"c".repeat(63)}.example.com`;
const longTitle = "Administration interface of the legacy document management system readable without signing in, including the export of every customer record since 2009, as reported by the external penetration test of autumn";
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

const everyState = (): Case[] => {
  const [first] = example<{ items: Case[] }>("cases-list").items;
  const states: readonly CaseState[] = ["new", "confirmed", "remediating", "verifying", "unverifiable", "closed_verified", "closed_attested", "not_reproduced", "risk_accepted"];
  return states.map((state, i) => ({ ...(first as Case), id: `019e0000-0000-7000-8000-${String(i).padStart(12, "0")}`, state, title: `A case that is ${state}` }));
};

const bad = (): Case => ({ ...(example<{ items: Case[] }>("cases-list").items[0] as Case), title: hostile, hostname: hostile });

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
    for (const width of [375, 768, 1024, 1280, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      expect.soft(await spilled(page), `text outside of its cell at ${String(width)} px`).toEqual([]);
    }
    expect(problems, "errors and violations of the policy").toEqual([]);
  });
}

test("what belongs to a verdict is never cut off by a long title", async ({ page }) => {
  const run = { ...(seven.case.lastRun as ConcludedRun), policy: { m: 1, n: 1 }, netguard: "relaxed" as const };
  await serve(page, { replies: { "GET /cases": ok({ items: [{ ...seven.case, lastRun: { ...run, results: run.results.slice(0, 1) } }] }) } });
  await page.goto(`/cases?case=${id}`);
  for (const width of [320, 375, 768, 1024, 1280, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    for (const text of ["Single vantage point", "Relaxed network rules"]) {
      const inside = await page.locator("tr.case .exposure").getByText(text).evaluate((mark) => {
        const [own, cell] = [mark.getBoundingClientRect(), mark.closest("td")?.getBoundingClientRect()];
        return cell !== undefined && own.width > 0 && own.left >= cell.left - 1 && own.right <= cell.right + 1;
      });
      expect.soft(inside, `${text} at ${String(width)} px`).toBe(true);
    }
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
