import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";

import { setWideFont } from "./fit";
import { inspect, watch } from "./inspect";
import { CaseAnswers, fewCases } from "./case-answers";
import * as sample from "./sample";
import { answerFrom, ok, problem, reply } from "./serve";

/*
 * What e2e/screens.spec.ts does not look at: other widths for axe, the size of targets on the real pages, every key on
 * every page, where the focus and the selected row are, and the history. As there, the page and its policy come from
 * the real server and the answers from e2e/sample.ts.
 */

const list = (items: readonly unknown[], nextCursor?: string) => ({ items, nextCursor });
const healthy: Readonly<Record<string, unknown>> = {
  "/api/v1/session": sample.operator,
  "/api/v1/setup/status": { setupNeeded: false },
  "/api/v1/members": list(sample.people),
  "/api/v1/api-keys": list(sample.keys),
  "/api/v1/audit-events": list(sample.events),
  "/api/v1/organizations": list(sample.organizations),
  "/api/v1/meta": sample.meta,
  "/readyz": sample.ready,
};

const routes = [
  { path: "/", heading: "Home", there: "Ready" },
  { path: "/profile", heading: "Your account", there: "Single-key shortcuts" },
  { path: "/members", heading: "People", there: "9 people." },
  { path: "/api-keys", heading: "API keys", there: "3 API keys." },
  { path: "/audit-log", heading: "Audit log", there: "40 events." },
  { path: "/organizations", heading: "Organisations", there: "3 organisations." },
  { path: "/nowhere", heading: "Page not found", there: "Page not found" },
] as const;

/** Answers every question of the page, and records everything that is not a question. */
async function start(page: Page, answers: Readonly<Record<string, unknown>> = {}): Promise<string[]> {
  const writes: string[] = [];
  const all = { ...healthy, ...answers };
  await page.route(/\/(api\/|readyz)/, async (route) => {
    const request = route.request();
    const { pathname } = new URL(request.url());
    if (request.method() !== "GET") {
      writes.push(`${request.method()} ${pathname}`);
      await route.abort();
      return;
    }
    const { searchParams } = new URL(request.url());
    await reply(route, pathname in all ? ok(all[pathname]) : answerFrom(cases, pathname.replace("/api/v1", ""), searchParams));
  });
  return writes;
}

const cases = new CaseAnswers(fewCases);
const session = "**/api/v1/session";

async function open(page: Page, baseURL: string | undefined, { path, there }: { path: string; there: string }) {
  await page.unroute(session);
  // Whoever is in an organisation starts with the overview, which e2e/cases.spec.ts looks at.
  if (path === "/") await page.route(session, (route) => reply(route, ok(sample.withoutOrganization)));
  await page.goto(`${baseURL ?? ""}${path}`);
  await expect(page.getByText(there).first()).toBeVisible();
}

test("axe finds nothing at the widths between a phone and a desk either", async ({ page, baseURL }) => {
  await start(page);
  for (const route of routes) {
    await open(page, baseURL, route);
    for (const width of [768, 1024]) {
      await page.setViewportSize({ width, height: 1024 });
      for (const colorScheme of ["light", "dark"] as const) {
        await page.emulateMedia({ colorScheme });
        const { violations } = await new AxeBuilder({ page })
          .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"])
          .analyze();
        const found = violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.html).join(" | ")}`);
        expect(found, `${route.path} at ${String(width)} px, ${colorScheme}`).toEqual([]);
      }
    }
  }
});

test("every page has its title, one main heading and headings in order", async ({ page, baseURL }) => {
  await start(page);
  for (const route of routes) {
    await open(page, baseURL, route);
    await expect(page).toHaveTitle(`${route.heading} · Quittance`);
    const levels = await page.locator("h1, h2, h3, h4").evaluateAll((all) => all.map((h) => Number(h.tagName.slice(1))));
    expect(levels.filter((level) => level === 1), route.path).toHaveLength(1);
    levels.forEach((level, i) => {
      expect(level - (levels[i - 1] ?? 0), `${route.path}: ${levels.join(" ")}`).toBeLessThanOrEqual(1);
    });
  }
});

// DESIGN.md, 9: 24 px, and 44 px below 768 px. A title link is exempt where its row has an equal button of 44 px.
for (const { width, height, least } of [
  { width: 375, height: 812, least: 44 },
  { width: 1440, height: 900, least: 24 },
]) {
  test(`every target on every page is at least ${String(least)} px at ${String(width)} px`, async ({ page, baseURL }) => {
    await page.setViewportSize({ width, height });
    await start(page);
    const small: string[] = [];
    for (const route of [...routes, { path: `/audit-log?event=${sample.events[0]?.id ?? ""}`, there: "The server log has the same ID." }]) {
      await open(page, baseURL, route);
      const found = await page
        .locator("a[href], button, select, input:not([type=radio], [type=checkbox]), label:has(input)")
        .evaluateAll(
          (all, atLeast) =>
            all
              .filter((element) => element.checkVisibility() && !element.classList.contains("sr-only"))
              // DESIGN.md, 9: a link inside a sentence is exempt. One that is alone in its paragraph is not.
              .filter((element) => !element.matches("p > a:not([class])") || element.parentElement?.textContent.trim() === element.textContent.trim())
              .filter((element) => element.closest("li")?.querySelector(":scope > div:last-child > :is(a, button)") == null || element.closest("div:last-child > :is(a, button)") === element)
              .map((element) => ({ rect: element.getBoundingClientRect(), text: element.textContent.trim() || element.ariaLabel }))
              // Rounding of the browser.
              .filter(({ rect }) => rect.height < atLeast - 0.5 || rect.width < atLeast - 0.5)
              .map(({ rect, text }) => `${String(text)} ${rect.width.toFixed(0)}x${rect.height.toFixed(0)}`),
          least,
        );
      small.push(...found.map((text) => `${route.path}: ${text}`));
    }
    expect(small).toEqual([]);
  });
}

test("no single key writes, on any page", async ({ page, baseURL }) => {
  const writes = await start(page);
  const keys = Array.from({ length: 94 }, (_, i) => String.fromCharCode(33 + i));
  for (const route of routes) {
    await open(page, baseURL, route);
    for (const key of [...keys, "Delete", "Backspace"]) {
      await page.keyboard.press(key);
      const dialog = page.getByRole("dialog");
      // This one goes to a field, where every other key is silent.
      if (key === "/") await page.keyboard.press("Escape");
      if (key === "?") {
        await expect(dialog).toContainText("Keyboard shortcuts");
        await page.keyboard.press("Escape");
      }
      await expect(dialog).toHaveCount(0);
    }
    expect(new URL(page.url()).pathname).toBe(route.path);
  }
  expect(writes).toEqual([]);
});

test("the switch turns single keys off, and Ctrl K and Escape still work", async ({ page, baseURL }) => {
  await start(page);
  await open(page, baseURL, routes[1]);
  await page.getByRole("switch", { name: "Single-key shortcuts" }).uncheck();
  await open(page, baseURL, routes[4]);
  await page.keyboard.press("j");
  await page.keyboard.press("/");
  await page.keyboard.press("?");
  expect(await page.evaluate(() => document.activeElement === document.body)).toBe(true);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.keyboard.press("Control+K");
  await expect(page.getByRole("combobox", { name: "Type a page, a case or an action" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("the palette, once it is open", async ({ context, page, baseURL }) => {
  const problems: string[] = [];
  await watch(context, problems);
  await start(page);
  await open(page, baseURL, routes[2]);
  await page.keyboard.press("Control+K");
  await expect(page.getByRole("combobox", { name: "Type a page, a case or an action" })).toBeFocused();
  await inspect(page, "the open palette");
  await page.keyboard.type("zzz");
  await expect(page.getByText("Nothing matches. Try a host name or a page.")).toBeVisible();
  await inspect(page, "the palette without a match");
  // Nothing is chosen, so Enter does nothing.
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog")).toBeVisible();
  expect(problems).toEqual([]);
});

test("the selected row stays in view while the keys move the panel through the list", async ({ page, baseURL }) => {
  await start(page);
  for (const size of [
    { width: 1440, height: 900 },
    { width: 1200, height: 800 },
  ]) {
    await page.setViewportSize(size);
    await open(page, baseURL, routes[4]);
    await page.getByRole("button", { name: "API key created" }).first().click();
    await expect(page.getByRole("complementary", { name: "Selected event" })).toBeVisible();
    for (let i = 1; i <= 25; i++) {
      const id = sample.events[i]?.id ?? "";
      await page.keyboard.press("j");
      await expect(page).toHaveURL(new RegExp(`event=${id}`));
      await expect(page.locator(`[data-event="${id}"]`), `row ${String(i + 1)} at ${String(size.width)} px`).toBeInViewport({ timeout: 2000 });
    }
  }
});

test("the focus is always visible and never behind the bar or the head of the table", async ({ page, baseURL }) => {
  await page.setViewportSize({ width: 1440, height: 500 });
  await start(page);
  await open(page, baseURL, routes[4]);
  const check = () =>
    page.evaluate(() => {
      const element = document.activeElement;
      if (element === null || element === document.body) return null;
      const { left, top, width, height } = element.getBoundingClientRect();
      const at = document.elementFromPoint(left + Math.min(width / 2, 20), top + height / 2);
      const { outlineStyle, outlineWidth } = getComputedStyle(element);
      return {
        name: element.textContent.slice(0, 40),
        covered: at === null || !(element.contains(at) || at.contains(element)),
        outline: `${outlineStyle} ${outlineWidth}`,
      };
    });
  const bad: unknown[] = [];
  for (const key of ["Tab", "Shift+Tab"]) {
    for (let i = 0; i < 45; i++) {
      await page.keyboard.press(key);
      const state = await check();
      if (state !== null && (state.covered || state.outline !== "solid 2px")) bad.push({ key, i, ...state });
    }
  }
  expect(bad).toEqual([]);
});

test("Back leaves the list after as many steps as the person can see", async ({ page, baseURL }) => {
  await start(page);
  await open(page, baseURL, routes[2]);
  await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Audit log" }).click();
  await expect(page.getByText("40 events.")).toBeVisible();
  const panel = page.getByRole("complementary", { name: "Selected event" });
  for (const n of [0, 1, 2]) {
    await page.locator(`[data-event="${sample.events[n]?.id ?? ""}"]`).click();
    await expect(panel).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(panel).toBeHidden();
  }
  // Each step back must change something, else Back seems broken.
  for (let steps = 0; steps < 8; steps++) {
    const before = page.url();
    await page.goBack();
    expect(page.url(), `step ${String(steps + 1)} back changes nothing`).not.toBe(before);
    if (new URL(page.url()).pathname === "/members") return;
  }
  throw new Error("Back does not leave the list");
});

test("a new key is nowhere once its dialog is closed", async ({ page, baseURL }) => {
  const secret = "qtn_canary-0123456789-canary-0123456789-canary-";
  await start(page);
  await page.route("**/api/v1/api-keys", async (route) => {
    if (route.request().method() === "POST") await reply(route, ok({ apiKey: sample.keys[0], secret }, 201));
    else await route.fallback();
  });
  const logged: string[] = [];
  page.on("console", (message) => logged.push(message.text()));
  await open(page, baseURL, routes[3]);
  await page.getByRole("button", { name: "Create an API key" }).click();
  await page.getByLabel("Name").fill("CI import");
  await page.getByRole("button", { name: "Create the key" }).click();
  await expect(page.getByText(secret)).toBeVisible();
  const find = () =>
    page.evaluate(() =>
      JSON.stringify([
        document.title,
        location.href,
        history.state,
        document.cookie,
        Object.entries(localStorage),
        Object.entries(sessionStorage),
        document.documentElement.outerHTML,
        [...document.querySelectorAll("input, textarea")].map((field) => (field as HTMLInputElement).value),
      ]),
    );
  // While it is shown it is in the dialog and nowhere else.
  expect((await find()).split(secret)).toHaveLength(2);
  await page.getByLabel("I have stored the key").check();
  await page.getByRole("button", { name: "Done" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(await find()).not.toContain(secret);
  await page.goto(`${baseURL ?? ""}/members`);
  await page.goBack();
  await expect(page.getByText("3 API keys.")).toBeVisible();
  expect(await find()).not.toContain(secret);
  expect(logged.join("\n")).not.toContain(secret);
});

const actionsOf = (page: Page, name: string) => page.getByRole("button", { name: `Actions for ${name}` });

test("the key that opens a form does not send it while it is held down", async ({ page, baseURL }) => {
  const writes = await start(page);
  await open(page, baseURL, routes[2]);
  await actionsOf(page, "Mei Lin").focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("menuitem", { name: "Change role…" })).toBeFocused();
  // Playwright repeats a key that is pressed again without having been released, as a keyboard does.
  for (let i = 0; i < 6; i++) await page.keyboard.down("Enter");
  await page.keyboard.up("Enter");
  const dialog = page.getByRole("dialog", { name: "Change the role of Mei Lin" });
  await expect(dialog).toBeVisible();
  expect(writes).toEqual([]);

  // A form that nobody has filled in does not complain about it either.
  await open(page, baseURL, routes[3]);
  await page.getByRole("button", { name: "Create an API key" }).focus();
  for (let i = 0; i < 6; i++) await page.keyboard.down("Enter");
  await page.keyboard.up("Enter");
  await expect(page.getByRole("dialog").getByLabel("Name")).toBeFocused();
  await expect(page.getByText("Fill in this field.")).toHaveCount(0);
});

test("Tab goes round in a dialog that begins with a choice", async ({ page, baseURL }) => {
  await start(page);
  await open(page, baseURL, routes[2]);
  // An admin has the last of the roles.
  await actionsOf(page, "Mei Lin").click();
  await page.getByRole("menuitem", { name: "Change role…" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("radio", { name: "Admin" })).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(dialog.getByRole("radio", { name: "Admin" })).toBeFocused();
});

test("on a narrow screen the pages of the settings are chosen from the side menu with the keyboard alone", async ({ page, baseURL }) => {
  await page.setViewportSize({ width: 720, height: 900 });
  await start(page);
  await open(page, baseURL, routes[2]);
  const menu = page.getByRole("navigation", { name: "Main" });
  const opener = page.getByRole("button", { name: "Menu" });
  // Escape closes it, and the focus is where it was.
  await opener.focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("banner").getByRole("link")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
  await expect(opener).toBeFocused();
  for (const { path, heading } of [routes[3], routes[4], { path: "/policy", heading: "Policy" }, routes[5]]) {
    await opener.focus();
    await page.keyboard.press("Enter");
    const link = menu.getByRole("link", { name: heading });
    for (let i = 0; i < 20 && !(await link.evaluate((element) => element === document.activeElement)); i++) await page.keyboard.press("Tab");
    await expect(link).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("heading", { level: 1, name: heading })).toBeVisible();
    expect(new URL(page.url()).pathname).toBe(path);
    await expect(menu).toBeHidden();
    await expect(page.locator("main")).toBeFocused();
  }
});

test("the field of the palette stays where it is while the results change", async ({ page, baseURL }) => {
  await start(page);
  for (const width of [375, 1440]) {
    await page.setViewportSize({ width, height: 812 });
    await open(page, baseURL, routes[2]);
    await page.keyboard.press("Control+K");
    const field = page.getByRole("combobox", { name: "Type a page, a case or an action" });
    await expect(field).toBeFocused();
    const results = page.getByRole("listbox", { name: "Pages and actions" }).getByRole("option");
    const top = async () => (await field.boundingBox())?.y;
    const before = await top();
    await page.keyboard.type("sign");
    await expect(results).toHaveCount(1);
    expect(await top()).toBe(before);
    await page.keyboard.type("zzz");
    await expect(results).toHaveCount(0);
    expect(await top()).toBe(before);
  }
});

test("a dialog does not move the page aside where the scroll bar takes room", async ({ playwright, baseURL }) => {
  const browser = await playwright.chromium.launch({ ignoreDefaultArgs: ["--hide-scrollbars"] });
  const page = await browser.newPage({ viewport: { width: 1440, height: 700 } });
  await start(page);
  await open(page, baseURL, routes[4]);
  // Else this would prove nothing.
  expect(await page.evaluate(() => window.innerWidth - document.documentElement.clientWidth)).toBeGreaterThan(0);
  // A locator by role would not find it behind the dialog.
  const right = () => page.getByRole("region", { name: "Tools", includeHidden: true }).locator("button[aria-haspopup=menu]").evaluate((element) => element.getBoundingClientRect().right);
  const before = await right();
  await page.keyboard.press("?");
  await expect(page.getByRole("dialog")).toBeVisible();
  expect(await right()).toBe(before);
  await browser.close();
});

test("the pages before the application have a card of 400 px", async ({ page, baseURL }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await start(page);
  for (const [path, setupNeeded] of [["/setup", true], ["/sign-in", false]] as const) {
    await page.route("**/api/v1/session", (route) => reply(route, problem(401, "unauthenticated", "Valid credentials are required.")));
    await page.route("**/api/v1/setup/status", (route) => reply(route, ok({ setupNeeded })));
    await page.goto(`${baseURL ?? ""}${path}`);
    await expect(page.getByLabel("Email")).toBeVisible();
    expect((await page.locator(".q-guest__card").boundingBox())?.width, path).toBe(400);
    // The large fields are as high as the large button below them.
    for (const control of [page.getByLabel("Email"), page.locator("form button[type=submit]")]) expect((await control.boundingBox())?.height, path).toBe(40);
  }
});

/** On how many lines each piece of text in a cell stands. */
const linesOf = (page: Page, cells: string) =>
  page.locator(cells).evaluateAll((all) =>
    all.map((cell) => {
      const range = document.createRange();
      const lines = (node: Node) => {
        range.selectNodeContents(node);
        return new Set([...range.getClientRects()].map(({ top }) => Math.round(top))).size;
      };
      const texts: Node[] = [];
      const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
      while (walker.nextNode() !== null) texts.push(walker.currentNode);
      return { text: cell.textContent, lines: lines(cell), broken: texts.some((text) => lines(text) > 1) };
    }),
  );

test("addresses in the audit log stand on one line where there is room, and break only after a colon", async ({ page, baseURL }) => {
  await start(page);
  await open(page, baseURL, routes[4]);
  const address = "tbody td:nth-child(5) > div";
  for (const wide of [false, true]) {
    await setWideFont(page, wide);
    const font = wide ? "a wide font" : "the font of the system";
    await page.setViewportSize({ width: 1440, height: 900 });
    const network = await linesOf(page, address);
    expect(network.some(({ text }) => text === "2001:db8:85a3:8d3:1319:8a2e:370:7348")).toBe(true);
    expect(network.filter(({ lines }) => lines !== 1), `network addresses at 1440 px in ${font}`).toEqual([]);
    await page.setViewportSize({ width: 1200, height: 900 });
    expect((await linesOf(page, address)).filter(({ broken }) => broken), `network addresses at 1200 px in ${font}`).toEqual([]);
    // The email of the longest name of the samples does not fit on one line anywhere.
    for (const width of [1024, 1200, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      const emails = [...(await linesOf(page, "tbody td:nth-child(2) > div")), ...(await linesOf(page, "tbody td:nth-child(4) > div"))];
      expect(emails.filter(({ text, lines }) => text.length <= 25 && lines !== 1), `emails at ${String(width)} px in ${font}`).toEqual([]);
    }
  }
});
