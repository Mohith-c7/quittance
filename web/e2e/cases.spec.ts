import { expect, test, type Page } from "@playwright/test";

import type { Case, CaseDetail, RunDetail } from "../src/api/cases";
import { example, fewCases, manyCases, withOnePoint } from "./case-answers";
import { brokenWords, setWideFont } from "./fit";
import { expectNoSidewaysScroll, inspect, watch } from "./inspect";
import { analyst, failed, ok, problem, reader, serve, type Replies } from "./serve";

/*
 * The screens of the closure loop in every condition, in a real browser and under the policy of the real server. The answers are
 * those of docs/api/examples (e2e/case-answers.ts), because no server has these operations yet.
 */

const idOf = (name: string) => example<CaseDetail>(name).case.id;
const confirmed = idOf("case-confirmed-disagreement");
const verifying = idOf("case-verifying");
const button = (page: Page, name: string | RegExp) => page.getByRole("button", { name, ...(typeof name === "string" && { exact: true }) });
const forged = example<RunDetail>("run-invalid-signature");

interface Condition {
  view: string;
  path: string;
  cases?: typeof fewCases;
  replies?: Replies;
  act?: (page: Page) => Promise<void>;
  shows: string;
}

const detailOf = (name: string, more: Partial<Condition> = {}): Condition => {
  const detail = example<CaseDetail>(name);
  return { view: name.replace("-", " "), path: `/cases/${detail.case.id}`, replies: { [`GET /cases/${detail.case.id}`]: ok(detail) }, shows: "Signed record", ...more };
};

const conditions: readonly Condition[] = [
  { view: "overview", path: "/", shows: "Needs you first" },
  { view: "overview for a reader", path: "/", replies: { "GET /session": ok(reader), "GET /cases": ok(example("cases-for-viewer")) }, shows: "Closure pipeline" },
  { view: "overview loading", path: "/", replies: { "GET /cases": "never", "GET /cases/counts": "never" }, act: (page) => page.waitForTimeout(500), shows: "Overview" },
  { view: "overview failed", path: "/", replies: { "GET /cases": failed, "GET /cases/counts": failed }, shows: "The overview could not be loaded" },
  { view: "overview without numbers", path: "/", replies: { "GET /cases/counts": failed }, shows: "The numbers of cases could not be loaded." },
  { view: "cases", path: "/cases", shows: "16 cases." },
  { view: "cases compact", path: "/cases", act: (page) => button(page, "Compact").click(), shows: "16 cases." },
  { view: "cases panel", path: `/cases?case=${confirmed}`, shows: "Open full case" },
  { view: "cases panel verifying", path: `/cases?case=${verifying}`, shows: "Third clean run." },
  { view: "cases panel blocked", path: `/cases?case=${idOf("case-blocked")}`, shows: "Your move: prove example.org" },
  { view: "cases many", path: "/cases", cases: manyCases(1204), shows: "The first 100 of" },
  { view: "cases other order", path: "/cases?view=all&sort=-severity", shows: "Sort by who must act" },
  {
    view: "cases filter open",
    path: "/cases?state=confirmed",
    act: (page) => page.locator("summary", { hasText: "State" }).click(),
    shows: "Clear filters",
  },
  { view: "cases for a reader", path: "/cases", replies: { "GET /session": ok(reader), "GET /cases": ok(example("cases-for-viewer")) }, shows: "An analyst fixes it" },
  {
    view: "cases with one vantage point",
    path: `/cases?case=${idOf("case-single-vantage-point")}`,
    replies: { "GET /cases": ok({ items: [example<CaseDetail>("case-single-vantage-point").case] }) },
    shows: "Single vantage point",
  },
  { view: "cases loading", path: "/cases", replies: { "GET /cases": "never" }, act: (page) => page.waitForTimeout(500), shows: "State and proof" },
  { view: "cases first use", path: "/cases", cases: [], shows: "No cases yet" },
  { view: "cases no match", path: "/cases?state=new&severity=info", shows: "No case matches these filters" },
  { view: "cases failed", path: "/cases", replies: { "GET /cases": failed }, shows: "The cases could not be loaded" },
  { view: "cases without numbers", path: "/cases", replies: { "GET /cases/counts": failed }, shows: "The numbers of cases could not be loaded." },
  {
    view: "cases selected",
    path: "/cases",
    act: async (page) => {
      for (const name of ["Select PostgreSQL port open", "Select Backup archive readable"]) await page.getByRole("checkbox", { name }).check();
    },
    shows: "2 cases selected",
  },
  {
    view: "cases bulk form",
    path: "/cases",
    act: async (page) => {
      for (const name of ["Select PostgreSQL port open", "Select Backup archive readable"]) await page.getByRole("checkbox", { name }).check();
      await button(page, "Claim fix for 1 of 2").click();
    },
    shows: "1 case is left out.",
  },
  detailOf("case-verifying"),
  { ...detailOf("case-verifying"), view: "case verifying, run with a disagreement", path: `/cases/${verifying}?run=019b4d8a-d2ca-71ae-8518-d890767f84ba`, shows: "vp-mumbai disagrees:" },
  { ...detailOf("case-verifying"), view: "case verifying, planned run", path: `/cases/${verifying}?run=next`, shows: "Nothing has been observed yet." },
  {
    ...detailOf("case-verifying"),
    view: "case with a signature that is not valid",
    path: `/cases/${verifying}?run=${forged.run.id}`,
    replies: { [`GET /runs/${forged.run.id}`]: ok(forged) },
    shows: "The signature of vp-frankfurt is not valid.",
  },
  detailOf("case-confirmed-disagreement"),
  detailOf("case-blocked"),
  detailOf("case-undecided"),
  detailOf("case-check-again", { view: "case with a run under way", shows: "Under way" }),
  detailOf("case-reopened"),
  detailOf("case-closed-verified"),
  detailOf("case-unverifiable"),
  detailOf("case-single-vantage-point"),
  detailOf("case-too-few-vantage-points"),
  detailOf("case-alias-undecided"),
  { view: "case loading", path: `/cases/${verifying}`, replies: { [`GET /cases/${verifying}`]: "never" }, act: (page) => page.waitForTimeout(500), shows: "Case" },
  { view: "case not found", path: "/cases/nothing", shows: "The case could not be loaded" },
  { view: "claim a fix", path: `/cases/${confirmed}`, act: (page) => page.keyboard.press("f"), shows: "What will be recorded" },
  {
    view: "claim a fix too late",
    path: `/cases/${confirmed}`,
    replies: { [`POST /cases/${confirmed}/fix-claims`]: problem(409, "case_changed", "The case has changed since you read it.") },
    act: async (page) => {
      await page.keyboard.press("f");
      await button(page, "Claim the fix").click();
    },
    shows: "The case changed while you were reading.",
  },
  { view: "add a finding", path: "/cases/new", shows: "What will happen" },
  {
    view: "add a finding, preview",
    path: "/cases/new",
    replies: { "POST /findings/preview": ok(example("finding-preview-joins")) },
    act: async (page) => {
      await page.getByRole("radio", { name: "A known file or page is readable" }).check();
      await page.getByLabel("Target").fill("https://shop.example.com/.git/config");
    },
    shows: "which reports the same.",
  },
  {
    view: "add a finding, missing",
    path: "/cases/new",
    replies: { "POST /findings/preview": ok(example("finding-preview-refused")) },
    act: async (page) => {
      await page.getByLabel("Target").fill("www.example.edu:25");
      await button(page, "Add the finding").click();
    },
    shows: "This target will be refused.",
  },
  { view: "import", path: "/cases/import", shows: "Choose a JSONL file, or drop it here." },
  {
    view: "import done",
    path: "/cases/import",
    replies: { "POST /findings/nuclei": ok(example("nuclei-upload")) },
    act: upload,
    shows: "11 of 16 lines were accepted",
  },
  {
    view: "import refused",
    path: "/cases/import",
    replies: { "POST /findings/nuclei": problem(413, "too_many_lines", "Too many.") },
    act: upload,
    shows: "Nothing of the file was stored.",
  },
  { view: "packs", path: "/evidence/packs", shows: "2 packs." },
  { view: "packs first use", path: "/evidence/packs", replies: { "GET /packs": ok({ items: [] }) }, shows: "No packs yet" },
  { view: "packs no permission", path: "/evidence/packs", replies: { "GET /session": ok(analyst) }, shows: "You cannot open this page" },
  { view: "create a pack", path: "/evidence/packs", act: (page) => button(page, "Create a pack").click(), shows: "What the file will hold" },
  {
    view: "a new pack",
    path: "/evidence/packs",
    replies: { "POST /packs": ok(example("pack-created"), 201) },
    act: async (page) => {
      await button(page, "Create a pack").click();
      await page.getByLabel("First day").fill("2026-12-18");
      await button(page, "Create the pack").click();
    },
    shows: "Check it offline",
  },
];

async function upload(page: Page): Promise<void> {
  await page.getByLabel("Results of nuclei").setInputFiles({ name: "results.jsonl", mimeType: "application/x-ndjson", buffer: Buffer.from('{"template-id":"git-config"}\n') });
  await button(page, "Upload the file").click();
}

for (const { view, path, cases, replies, act, shows } of conditions) {
  test(view, async ({ context, page }) => {
    const problems: string[] = [];
    await watch(context, problems);
    await serve(page, { ...(cases && { cases }), ...(replies && { replies }) });
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    if (path.startsWith("/cases/") && act !== undefined && !/new|import/.test(path)) await expect(page.getByRole("heading", { name: "Signed record" }).or(page.getByText("Case")).first()).toBeVisible();
    await page.waitForLoadState("networkidle");
    await act?.(page);
    await expect(page.getByText(shows).first()).toBeVisible();
    await inspect(page, view);
    expect(problems, "errors and violations of the policy").toEqual([]);
  });
}

test("at least 10 rows are visible at 1440 by 900 px, and 14 with Compact, also with the panel", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await serve(page, { cases: manyCases(300) });
  for (const path of ["/cases", `/cases?case=${manyCases(1)[0]?.id ?? ""}`]) {
    await page.goto(path);
    await expect(page.locator("tr.case").first()).toBeVisible();
    const visible = () => page.locator("tr.case").evaluateAll((rows) => rows.filter((row) => row.getBoundingClientRect().bottom <= window.innerHeight).length);
    expect.soft(await visible(), path).toBeGreaterThanOrEqual(10);
    await button(page, "Compact").click();
    expect.soft(await visible(), `${path}, compact`).toBeGreaterThanOrEqual(14);
    await button(page, "Compact").click();
  }
});

test("with one vantage point as many rows are visible, all of one height, in every font", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  for (const cases of [withOnePoint(fewCases), withOnePoint(manyCases(60))]) {
    await serve(page, { cases });
    for (const path of ["/cases", `/cases?case=${cases[2]?.id ?? ""}`]) {
      await page.goto(path);
      await expect(page.locator("tr.case .verdict-mark").first()).toBeVisible();
      for (const wide of [false, true]) {
        await setWideFont(page, wide);
        const rows = await page.locator("tr.case").evaluateAll((all) => all.map((row) => row.getBoundingClientRect()).map(({ bottom, height }) => ({ bottom, height: Math.round(height) })));
        const where = `${path} with ${String(cases.length)} cases${wide ? " in a wide font" : ""}`;
        expect.soft(rows.filter(({ bottom }) => bottom <= 900).length, `full rows of ${where}`).toBeGreaterThanOrEqual(10);
        expect.soft([...new Set(rows.map(({ height }) => height))], `heights of the rows of ${where}`).toEqual([50]);
        await button(page, "Compact").click();
        const small = await page.locator("tr.case").evaluateAll((all) => all.filter((row) => row.getBoundingClientRect().bottom <= 900).length);
        expect.soft(small, `full rows of ${where}, compact`).toBeGreaterThanOrEqual(14);
        await button(page, "Compact").click();
      }
    }
  }
});

test("a fix is claimed with the keyboard alone, and Back, reload and a copied link restore the view", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.setViewportSize({ width: 1440, height: 900 });
  const replies = await serve(page, { replies: { [`POST /cases/${confirmed}/fix-claims`]: ok(example("fix-claimed")) } });
  await page.goto("/cases");
  await expect(page.locator("tr.case").first()).toBeVisible();
  // Find it: the filter, the first row, its panel.
  await page.keyboard.press("/");
  await page.keyboard.type("cache-eu");
  await expect(page.getByText("1 case.")).toBeVisible();
  await page.keyboard.press("Escape");
  await page.keyboard.press("j");
  const panel = page.getByRole("complementary", { name: "Selected case" });
  await expect(panel).toBeVisible();
  await expect(page.getByRole("link", { name: "Redis Service - Detect" })).toBeFocused();
  // Read the evidence on its page, and come back to the same list.
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { level: 1, name: "Redis Service - Detect" })).toBeVisible();
  await page.goBack();
  await expect(panel).toBeVisible();
  await expect(page.getByRole("searchbox")).toHaveValue("cache-eu");
  await page.reload();
  await expect(panel).toBeVisible();
  await expect(page.getByRole("searchbox")).toHaveValue("cache-eu");
  expect(page.url()).not.toContain("cache-eu");

  await page.keyboard.press("f");
  await expect(page.getByRole("dialog", { name: "Claim that Redis Service - Detect is fixed?" })).toBeVisible();
  replies[`GET /cases/${confirmed}`] = ok(example("fix-claimed"));
  await page.keyboard.press("Control+Enter");
  await expect(page.getByText("Fix claimed as entry #2118")).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);

  await page.goto(`/cases/${verifying}?run=019b4d8a-d2ca-71ae-8518-d890767f84ba`);
  await button(page, "Copy link to this view").click();
  const link = await page.evaluate(() => navigator.clipboard.readText());
  await page.goto("/cases");
  await page.goto(link);
  await expect(page.getByRole("region", { name: "Evidence of the run" })).toContainText("18 Dec, 09:31");
});

test("the panel takes the focus where it lies over the list, and gives it back to the row", async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 800 });
  await serve(page);
  await page.goto("/cases");
  const title = page.getByRole("link", { name: "Git Config File - Detect" });
  await title.click();
  const panel = page.getByRole("complementary", { name: "Selected case" });
  await expect(panel).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await expect(title).toBeFocused();
});

test("a link to an entry and to a run brings them into view and gives them the focus", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await serve(page);
  await page.goto(`/cases/${verifying}`);
  await page.getByRole("list", { name: "From claim to verified closure" }).getByRole("link", { name: "#1841" }).click();
  await expect(page.locator("#entry-1841")).toBeInViewport();
  await expect(page.locator("#entry-1841")).toBeFocused();
  await page.locator("#entry-1846").getByRole("link", { name: "See the run" }).click();
  await expect(page.getByRole("region", { name: "Evidence of the run" })).toBeFocused();
  await expect(page.getByRole("region", { name: "Evidence of the run" })).toContainText("vp-mumbai disagrees:");
});

test("the table of the evidence stays in its frame, and breaks a reason code only after a _, in a wide font", async ({ page }) => {
  await serve(page);
  await page.goto(`/cases/${confirmed}`);
  const receipt = page.getByRole("region", { name: "Evidence of the run" });
  await expect(receipt.getByText("connection_accepted").first()).toBeVisible();
  for (const wide of [false, true]) {
    await setWideFont(page, wide);
    for (const width of [768, 1024, 1280, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      const [beyond, parts] = await receipt.evaluate((section) => {
        const range = document.createRange();
        const table = section.querySelector("table")?.getBoundingClientRect();
        // A code is more than one text, divided where it may break.
        const code = [...section.querySelectorAll("td .q-mono")].find((element) => element.textContent === "connection_accepted");
        const lineOf = [...(code?.childNodes ?? [])].filter((node) => node.nodeType === Node.TEXT_NODE).map((node) => {
          range.selectNodeContents(node);
          return range.getClientRects().length;
        });
        return [(table?.right ?? Infinity) - section.getBoundingClientRect().right, lineOf] as const;
      });
      const where = `${String(width)} px${wide ? " in a wide font" : ""}`;
      expect.soft(beyond, `the table beyond its frame at ${where}`).toBeLessThanOrEqual(0);
      expect.soft(parts, `lines of each part of the code at ${where}`).toEqual([1, 1]);
    }
  }
});

test("no word of the witness table breaks without a hyphen, in every font", async ({ page }) => {
  await serve(page);
  await page.goto(`/cases/${verifying}`);
  const cells = page.locator(".witness :is(td, th)");
  await expect(cells.first()).toBeAttached();
  for (const wide of [false, true]) {
    await setWideFont(page, wide);
    for (const width of [768, 1024, 1100, 1200, 1280, 1400, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      const where = `${String(width)} px${wide ? " in a wide font" : ""}`;
      expect.soft(await brokenWords(cells), `broken words at ${where}`).toEqual([]);
      // A part that begins a line without the hyphen before it.
      const bare = await cells.locator(".hyphen").evaluateAll((all) =>
        all.filter((hyphen) => {
          const [before, after] = [hyphen.previousSibling, hyphen.nextSibling].map((node) => {
            const range = document.createRange();
            range.selectNodeContents(node as Node);
            return range.getBoundingClientRect().top;
          });
          return before !== after && !getComputedStyle(hyphen, "::before").content.includes("\u00ad");
        }).length,
      );
      expect.soft(bare, `words that break without a hyphen at ${where}`).toBe(0);
    }
  }
});

test("the days of the runs do not touch each other on a phone, in a wide font", async ({ page }) => {
  await serve(page);
  await page.goto(`/cases/${verifying}`);
  const heads = page.locator(".witness .run");
  await expect(heads).toHaveCount(7);
  await setWideFont(page, true);
  await page.setViewportSize({ width: 375, height: 900 });
  const days = await heads.evaluateAll((all) =>
    all.map((head) => {
      const range = document.createRange();
      range.selectNodeContents(head.firstChild ?? head);
      const { left, right } = range.getBoundingClientRect();
      return { left, right };
    }),
  );
  for (const [i, { left }] of days.entries()) {
    if (i > 0) expect(left - (days[i - 1]?.right ?? 0), `the space before day ${String(i + 1)}`).toBeGreaterThan(4);
  }
});

test("targets are large enough for a finger on a phone", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await serve(page);
  for (const path of ["/cases", `/cases?case=${confirmed}`, `/cases/${verifying}`, "/cases/new", "/cases/import", "/evidence/packs"]) {
    await page.goto(path);
    await page.waitForLoadState("networkidle");
    const small = await page.evaluate(() =>
      [...document.querySelectorAll("main button, main select, main summary, main a")]
        .filter((element) => element.closest(".sr-only, [aria-hidden=true], p, td .title, tr.case .title") === null)
        .map((element) => ({ name: element.textContent, size: element.getBoundingClientRect() }))
        .filter(({ size }) => size.height > 0 && size.height < 44)
        .map(({ name, size }) => `${name}: ${String(Math.round(size.height))}`),
    );
    expect(small, path).toEqual([]);
  }
});

test("every page fits when the browser is set to text of twice the size", async ({ playwright, baseURL }) => {
  const browser = await playwright.chromium.launch({ args: ["--blink-settings=defaultFontSize=32"] });
  const page = await browser.newPage();
  await serve(page);
  for (const path of ["/cases", `/cases?case=${confirmed}`, `/cases/${verifying}`, "/cases/new", "/cases/import", "/evidence/packs"]) {
    await page.goto(`${baseURL ?? ""}${path}`);
    await page.waitForLoadState("networkidle");
    for (const width of [320, 375, 640, 768, 1024, 1440, 1920]) {
      await page.setViewportSize({ width, height: 900 });
      await expectNoSidewaysScroll(page, `${path} with text of 200 %`);
    }
  }
  await browser.close();
});

test("an open list follows the checks by itself, and the row in use stays under the eye and the pointer", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const cases = manyCases(90).map((c, i): Case => ({ ...c, title: `Case ${String(i)}`, nextStep: i === 0 ? { actor: "check", purpose: "reproduce", running: true } : c.nextStep }));
  const replies = await serve(page, { replies: { "GET /cases": ok({ items: cases }) } });
  await page.goto("/cases?sort=title");
  const link = (i: number) => page.getByRole("link", { name: `Case ${String(i)}`, exact: true });
  const top = async (i: number) => (await link(i).boundingBox())?.y ?? NaN;
  const [first, ...rest] = cases;
  if (first === undefined) throw new Error("there are no cases");

  for (const use of ["focus", "pointer"] as const) {
    if (use === "focus") {
      await link(30).focus();
    } else {
      await page.evaluate(() => { (document.activeElement as HTMLElement).blur(); });
      await link(30).hover();
    }
    const before = await top(30);
    // The answer to the next question: a new row at the top, and the row in use somewhere else.
    const title = `New for the ${use}`;
    const order = [...rest.slice(0, 29), ...rest.slice(30, 60), rest[29] ?? first, ...rest.slice(60)];
    replies["GET /cases"] = ok({ items: [{ ...first, title }, ...(use === "focus" ? order : rest)] });
    await expect(page.getByRole("link", { name: title })).toBeAttached({ timeout: 15_000 });
    expect(Math.abs((await top(30)) - before), `the row with the ${use} has moved`).toBeLessThanOrEqual(1);
    if (use === "focus") await expect(link(30)).toBeFocused();
  }
});

test("another order or view of the list begins at its top, also with the panel of a case open", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 900 });
  const cases = manyCases(90).map((c, i): Case => ({ ...c, title: `Case ${String(i)}` }));
  const replies = await serve(page, { replies: { "GET /cases": ok({ items: cases }) } });
  await page.goto("/cases?sort=title");
  await page.getByRole("link", { name: "Case 3", exact: true }).click();
  await expect(page).toHaveURL(/case=/);
  const first = page.locator("[data-case]").first();

  // The open case is near the end of the next answer.
  replies["GET /cases"] = ok({ items: [...cases].reverse() });
  await page.getByRole("columnheader", { name: "Severity" }).getByRole("button").click();
  await expect(first).toContainText("Case 89");
  expect(await page.evaluate(() => window.scrollY)).toBe(0);
});

test("on a phone the entries in the sentence about a pack stand as close as other words", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await serve(page);
  await page.goto("/evidence/packs");
  await page.getByRole("button", { name: /entries 1 to/ }).click();
  const gaps = await page.getByRole("dialog").locator("dd", { hasText: "all of them without a gap" }).locator("a").evaluateAll((links) =>
    links.map((link) => {
      const range = document.createRange();
      range.selectNodeContents(link);
      return link.getBoundingClientRect().width - range.getBoundingClientRect().width;
    }),
  );
  expect(gaps).toHaveLength(2);
  expect(Math.max(...gaps)).toBeLessThan(1);
});
