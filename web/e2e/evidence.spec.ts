import { expect, test, type Page } from "@playwright/test";

import type { DomainDetail } from "../src/api/assets";
import { checkpoint } from "../src/test/ledger-answers";
import { example } from "./case-answers";
import { lines, setWideFont } from "./fit";
import { expectNoSidewaysScroll, inspect, watch } from "./inspect";
import { analyst, failed, ok, problem, reader, serve, type Replies } from "./serve";

/*
 * Domains, vantage points, the policy and the ledger in every condition, in a real browser and under the policy of the real
 * server. The answers are invented (e2e/serve.ts), because no server has these operations yet.
 */

const idOf = (name: string) => example<DomainDetail>(name).domain.id;
const undecided = `/domains/${idOf("domain-undecided")}`;
const proven = `/domains/${idOf("domain-proven")}`;
const button = (page: Page, name: string | RegExp) => page.getByRole("button", { name, ...(typeof name === "string" && { exact: true }) });

interface Condition {
  view: string;
  path: string;
  replies?: Replies;
  act?: (page: Page) => Promise<void>;
  shows: string;
}

const domain = (view: string, file: string, shows: string): Condition => ({
  view,
  path: `/domains/${idOf(file)}`,
  replies: { [`GET /domains/${idOf(file)}`]: ok(example(file)) },
  shows,
});
const review = (page: Page) => button(page, "Review the change").click();

const conditions: readonly Condition[] = [
  { view: "domains", path: "/domains", shows: "3 domains." },
  { view: "domains for a reader", path: "/domains", replies: { "GET /session": ok(reader) }, shows: "3 domains." },
  { view: "domains first use", path: "/domains", replies: { "GET /domains": ok({ items: [] }) }, shows: "No domains yet" },
  { view: "domains no match", path: "/domains?proof=expired", shows: "No domain matches these filters" },
  { view: "domains failed", path: "/domains", replies: { "GET /domains": failed }, shows: "The domains could not be loaded" },
  { view: "domains loading", path: "/domains", replies: { "GET /domains": "never" }, act: (page) => page.waitForTimeout(500), shows: "Domains" },
  { view: "domains no permission", path: "/domains", replies: { "GET /session": ok({ ...reader, permissions: ["case.read"] }) }, shows: "You cannot open this page" },
  { view: "add a domain", path: "/domains", act: (page) => button(page, "Add a domain").click(), shows: "What will be recorded" },
  domain("domain undecided", "domain-undecided", "ns2.example.org does not serve the record everywhere yet."),
  domain("domain added", "domain-added", "Create the record first."),
  domain("domain check under way", "domain-check-started", "A check is under way since"),
  domain("domain proven", "domain-proven", "Keep this record in place"),
  domain("domain failed", "domain-failed", "Put this DNS record back"),
  domain("domain with one vantage point", "domain-single-vantage-point", "Single vantage point"),
  { view: "domain evidence", path: `${undecided}?run=${example<{ run: { id: string } }>("run-domain-proof").run.id}`, shows: "The values of TXT records are never stored" },
  { view: "domain not found", path: "/domains/nothing", shows: "The domain could not be loaded" },
  {
    view: "add a host name",
    path: proven,
    act: async (page) => {
      await button(page, "Add a host name").click();
      await page.getByRole("textbox", { name: "Host name" }).fill("www.example.edu");
      await button(page, "Add the host name").click();
    },
    shows: "The proof covers no other name",
  },
  { view: "remove a domain", path: proven, act: (page) => button(page, "Remove domain").click(), shows: "Checks under it stop at once" },
  { view: "vantage points", path: "/vantage-points", shows: "4 vantage points." },
  { view: "vantage points panel", path: "/vantage-points?vantage=019b49dc-f9ee-78a1-8c49-2845df077b7b", shows: "It missed two reports in a row" },
  { view: "vantage points too few", path: "/vantage-points", replies: { "GET /session": ok(reader), "GET /vantages": ok(example("vantages-too-few")) }, shows: "So no run can decide." },
  { view: "vantage points single", path: "/vantage-points", replies: { "GET /vantages": ok(example("vantages-single")) }, shows: "One vantage point decides alone." },
  { view: "vantage points failed", path: "/vantage-points", replies: { "GET /vantages": failed }, shows: "The vantage points could not be loaded" },
  { view: "enrol a vantage point", path: "/vantage-points", act: (page) => button(page, "Enrol a vantage point").click(), shows: "What will happen" },
  {
    view: "enrolment token",
    path: "/vantage-points",
    replies: { "POST /vantage-enrolment-tokens": ok(example("vantage-enrolment-token"), 201) },
    act: async (page) => {
      await button(page, "Enrol a vantage point").click();
      await page.getByLabel("Name").fill("vp-tokyo");
      await button(page, "Create the token").click();
    },
    shows: "On the other machine",
  },
  {
    view: "revoke a vantage point",
    path: "/vantage-points?vantage=019b4a09-2af4-70df-8d0a-6a298b250c41",
    act: (page) => button(page, "Revoke").click(),
    shows: "Without it:",
  },
  { view: "policy", path: "/policy", shows: "2 of 3 vantage points must agree." },
  { view: "policy for a reader", path: "/policy", replies: { "GET /session": ok(reader) }, shows: "Only an admin can change the policy." },
  { view: "policy failed", path: "/policy", replies: { "GET /policy": failed }, shows: "The policy could not be loaded" },
  { view: "change the policy", path: "/policy/edit", shows: "Review the change" },
  {
    view: "change the policy, refused",
    path: "/policy/edit",
    act: async (page) => {
      await page.getByLabel("Take part in a run at most").fill("4");
      await review(page);
    },
    shows: "Write at least 3.",
  },
  {
    view: "change the policy, one vantage point",
    path: "/policy/edit",
    act: async (page) => {
      await page.getByLabel("Must agree").fill("1");
      await page.getByLabel("Take part in a run at most").fill("1");
      await page.getByLabel("Host names at most").fill("250");
      await review(page);
    },
    shows: "Every result will be marked Single vantage point.",
  },
  { view: "ledger", path: "/evidence/ledger", shows: "12 entries." },
  { view: "ledger for an analyst", path: "/evidence/ledger", replies: { "GET /session": ok(analyst) }, shows: "12 entries." },
  { view: "ledger entry of a run", path: "/evidence/ledger?entry=1846", shows: "Signature and chain" },
  { view: "ledger entry of a closure", path: "/evidence/ledger?entry=1823", shows: "Signature and chain" },
  { view: "ledger entry of the policy", path: "/evidence/ledger?entry=1500", shows: "Signature and chain" },
  { view: "ledger entry of a key", path: "/evidence/ledger?entry=1409", shows: "And by the new key" },
  { view: "ledger entry of a proof", path: "/evidence/ledger?entry=2111", shows: "Signature and chain" },
  { view: "ledger no match", path: "/evidence/ledger?kind=policy-event&from=2026-12-20", shows: "No entry matches these filters" },
  { view: "ledger failed", path: "/evidence/ledger", replies: { "GET /ledger/entries": failed }, shows: "The entries could not be loaded" },
  { view: "keys", path: "/evidence/keys", shows: "What the ledger cannot show" },
  { view: "keys failed", path: "/evidence/keys", replies: { "GET /ledger/keys": problem(500, "internal_error", "The keys do not match the ledger.") }, shows: "The keys could not be loaded" },
  { view: "replace the key", path: "/evidence/keys", act: (page) => button(page, "Replace the key").click(), shows: "Its private part is erased." },
  {
    view: "checkpoint",
    path: "/evidence/keys",
    replies: { "POST /ledger/checkpoints": ok(checkpoint, 201) },
    act: (page) => button(page, "Download a checkpoint").click(),
    shows: "Check a pack with it",
  },
  { view: "first steps", path: "/", replies: { ...noCases(), "GET /domains": ok({ items: [] }) }, shows: "so the domain comes first" },
  { view: "first steps after the domain", path: "/", replies: noCases(), shows: "Import findings" },
];

function noCases(): Replies {
  return { "GET /cases": ok(example("cases-empty")), "GET /cases/counts": ok(example("cases-counts-empty")) };
}

for (const { view, path, replies, act, shows } of conditions) {
  test(view, async ({ context, page }) => {
    const problems: string[] = [];
    await watch(context, problems);
    await serve(page, { ...(replies && { replies }) });
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.waitForLoadState("networkidle");
    await act?.(page);
    await expect(page.getByText(shows).first()).toBeVisible();
    await inspect(page, view);
    expect(problems, "errors and violations of the policy").toEqual([]);
  });
}

const pages = ["/domains", undecided, proven, "/vantage-points", "/policy", "/policy/edit", "/evidence/ledger", "/evidence/ledger?entry=1846", "/evidence/keys"];

test("the ledger is read with the keyboard alone, and Back and a reload restore it", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await serve(page);
  await page.goto("/evidence/ledger?kind=case-event");
  await expect(button(page, "Fix claimed for shop.example.com")).toBeVisible();
  await page.keyboard.press("j");
  await expect(button(page, "Case opened for api.example.org")).toBeFocused();
  await page.keyboard.press("Enter");
  const panel = page.getByRole("complementary", { name: "Selected entry" });
  await expect(panel).toContainText("Case opened for api.example.org");
  await page.keyboard.press("j");
  await expect(panel).toContainText("Verification run for shop.example.com could not tell");
  expect(page.url()).toContain("kind=case-event&entry=2101");
  await panel.getByRole("link", { name: "See the run" }).focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("region", { name: "Evidence of the run" })).toBeFocused();
  await page.goBack();
  await expect(panel).toContainText("Verification run for shop.example.com could not tell");
  await page.reload();
  await expect(panel).toBeVisible();
  // The panel does not wait for the list, and only a row that is there can get the focus back.
  const row = button(page, "Verification run for shop.example.com could not tell");
  await expect(row).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await expect(row).toBeFocused();
});

test("a time among other words has the room of all of them, in a wide font", async ({ page }) => {
  await serve(page);
  const cells = page.getByRole("cell").filter({ has: page.locator("time") });
  // The verdict of the last check of a domain has its time below it.
  for (const [path, shows, most, mostAtDesk] of [["/domains", "3 domains.", 2, 2], ["/evidence/packs", "2 packs.", 2, 1]] as const) {
    await page.goto(path);
    await expect(page.getByText(shows)).toBeVisible();
    await setWideFont(page, true);
    await page.setViewportSize({ width: 768, height: 900 });
    expect(Math.max(...(await lines(cells))), path).toBeLessThanOrEqual(most);
    await page.setViewportSize({ width: 1024, height: 900 });
    expect(Math.max(...(await lines(cells))), path).toBe(mostAtDesk);
  }
});

test("the parts of the record are copied one by one, and as instructions", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await serve(page);
  await page.goto(undecided);
  const copied = () => page.evaluate(() => navigator.clipboard.readText());
  await button(page, "Copy record name").click();
  expect(await copied()).toBe("_quittance-challenge.example.org");
  await button(page, "Copy record value").click();
  const { value } = example<DomainDetail>("domain-undecided").record;
  expect(await copied()).toBe(value);
  await button(page, "Copy instructions for a DNS team").click();
  expect(await copied()).toContain(`Name: _quittance-challenge.example.org. Value: ${value}.`);
});

test("targets are large enough for a finger on a phone", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await serve(page);
  for (const path of [...pages, "menu"]) {
    if (path === "menu") {
      // The ledger head and the key are at the foot of the side menu.
      await page.goto("/domains");
      await page.getByRole("button", { name: "Menu" }).click();
      await expect(page.getByRole("contentinfo").getByRole("button", { name: /Copy fingerprint/ })).toBeVisible();
    } else {
      await page.goto(path);
    }
    await page.waitForLoadState("networkidle");
    const small = await page.evaluate(() =>
      [...document.querySelectorAll("main button, main select, main summary, main a, main input, #navigation a, #navigation button")]
        .filter((element) => element.closest(".sr-only, [aria-hidden=true], p") === null)
        .map((element) => ({ name: element.textContent || element.getAttribute("name"), size: element.getBoundingClientRect() }))
        .filter(({ size }) => size.height > 0 && size.height < 44)
        .map(({ name, size }) => `${name ?? ""}: ${String(Math.round(size.height))}`),
    );
    expect(small, path).toEqual([]);
  }
});

test("every page fits when the browser is set to text of twice the size", async ({ playwright, baseURL }) => {
  const browser = await playwright.chromium.launch({ args: ["--blink-settings=defaultFontSize=32"] });
  const page = await browser.newPage();
  await serve(page);
  for (const path of pages) {
    await page.goto(`${baseURL ?? ""}${path}`);
    await page.waitForLoadState("networkidle");
    for (const width of [375, 640, 768, 1024, 1440, 1920]) {
      await page.setViewportSize({ width, height: 900 });
      await expectNoSidewaysScroll(page, `${path} with text of 200 %`);
    }
  }
  await browser.close();
});
