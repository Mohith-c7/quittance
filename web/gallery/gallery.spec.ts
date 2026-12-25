import AxeBuilder from "@axe-core/playwright";
import { expect, test as base, type Locator, type Page } from "@playwright/test";
import { ESLint } from "eslint";
import { spawnSync } from "node:child_process";
import { readFile } from "node:fs/promises";
import { extname, join, relative } from "node:path";

import { expectFits, expectFitsInWideFont, lines, setWideFont } from "../e2e/fit";
import { withoutTargetsUnderStickyBars } from "../e2e/targets";

/*
 * The components in a real browser: what jsdom cannot tell, such as where the focus goes when the browser closes a
 * dialog, and what a style sheet does. The unit tests in src/ui cover the rest.
 */

const build = join(import.meta.dirname, "../../.cache/gallery");

// The policy of internal/httpx/webapp.go. The end-to-end journey checks the one that the server really sends.
const policy =
  "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; " +
  "form-action 'none'; frame-ancestors 'none'";

const types: Readonly<Record<string, string>> = {
  ".css": "text/css",
  ".html": "text/html",
  ".js": "text/javascript",
  ".svg": "image/svg+xml",
};

const test = base.extend<{ problems: string[] }>({
  problems: [
    async ({ context }, use) => {
      const problems: string[] = [];
      await context.route("http://gallery.localhost/**", async (route) => {
        const { pathname } = new URL(route.request().url());
        const name = pathname === "/" ? "/index.html" : pathname;
        await route.fulfill({
          body: await readFile(join(build, name)),
          contentType: types[extname(name)] ?? "application/octet-stream",
          headers: { "Content-Security-Policy": policy },
        });
      });
      context.on("weberror", (error) => problems.push(error.error().message));
      context.on("console", (message) => {
        if (message.type() === "error") problems.push(message.text());
      });
      await use(problems);
      expect(problems, "errors and violations of the policy").toEqual([]);
    },
    { auto: true },
  ],
});

const widths = [320, 375, 768, 1024, 1440];

const overflow = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

const button = (page: Page, name: string) => page.getByRole("button", { name, exact: true });

const style = (locator: Locator, property: string, pseudo?: string) =>
  locator.evaluate((element, [name, of]) => getComputedStyle(element, of).getPropertyValue(name), [
    property,
    pseudo,
  ] as const);

for (const colorScheme of ["light", "dark"] as const) {
  test(`has no accessibility violation and fits every width in the ${colorScheme} theme`, async ({ page }) => {
    await page.emulateMedia({ colorScheme });
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "Component gallery" })).toBeVisible();
    await expect(page.locator("html")).toHaveAttribute("data-theme", colorScheme);
    for (const width of widths) {
      await page.setViewportSize({ width, height: 900 });
      expect(await overflow(page), `sideways scroll at ${String(width)} px`).toBeLessThanOrEqual(0);
      const { violations } = await new AxeBuilder({ page })
        .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"])
        .analyze();
      expect(
        violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.html).join(" | ")}`),
        `axe at ${String(width)} px`,
      ).toEqual([]);
    }
  });
}

test("open dialogs, menus, the panel and messages have no accessibility violation in either theme", async ({ page }) => {
  await page.goto("/");
  const inspect = async (view: string) => {
    for (const colorScheme of ["light", "dark"] as const) {
      await page.emulateMedia({ colorScheme });
      const { violations } = await new AxeBuilder({ page })
        .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"])
        .analyze();
      expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.html).join(" | ")}`), view).toEqual([]);
    }
  };
  for (const name of ["Open a form", "Open a confirmation"]) {
    await button(page, name).click();
    await inspect(name);
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
  }
  await button(page, "Actions").click();
  await inspect("menu");
  await page.keyboard.press("Escape");
  await button(page, "Show a failure").click();
  await button(page, "Show a success").click();
  await page.setViewportSize({ width: 1024, height: 900 });
  await button(page, "Environment file readable").click();
  await inspect("panel and messages");
  await button(page, "Open a secret").click();
  await inspect("secret");
});

test("text of twice the size fits", async ({ page }) => {
  await page.goto("/");
  await page.evaluate(() => {
    document.documentElement.style.fontSize = "200%";
  });
  for (const width of [768, 1024, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await overflow(page), `sideways scroll at ${String(width)} px`).toBeLessThanOrEqual(0);
  }
  await expectFits(page, "the gallery at 200 %", [768, 1024, 1440]);
  await setWideFont(page, true);
  await expectFits(page, "the gallery in a wide font at 200 %", [768, 1024, 1440]);
});

test("everything fits in the wide fonts of other systems", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Component gallery" })).toBeVisible();
  await expectFitsInWideFont(page, "the gallery");
  // What lies over the page has less room.
  await button(page, "Environment file readable").click();
  await expectFitsInWideFont(page, "the panel");
  await button(page, "Close panel").click();
  for (const name of ["Open a form", "Open a confirmation", "Open a secret"]) {
    await button(page, name).click();
    await expectFitsInWideFont(page, name);
    if (name === "Open a secret") break;
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
  }
});

test("the check for a wide font does not depend on the generic ones, and looks at the font for data too", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Component gallery" })).toBeVisible();
  await setWideFont(page, true);
  // On a Linux machine without Liberation Serif the generic font can be DejaVu Serif, which is about as wide.
  const wide = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--font-sans").replaceAll('"', ""));
  const devtools = await page.context().newCDPSession(page);
  await devtools.send("Page.setFontFamilies", { fontFamilies: { serif: wide } });
  await setWideFont(page, true);

  await page.evaluate(() => {
    const sheet = new CSSStyleSheet();
    sheet.insertRule(":root { --font-mono: sans-serif !important; }");
    document.adoptedStyleSheets.push(sheet);
  });
  await expect(setWideFont(page, true)).rejects.toThrow(/for data/);
});

test("the drawings of the chain grow with the text and stay in their rings", async ({ page }) => {
  await page.goto("/");
  const rings = page.locator(".q-step__ring");
  await expect(rings.first()).toBeVisible();
  const sizes = () => rings.evaluateAll((all) => all.map((ring) => [ring.getBoundingClientRect().height, ring.firstElementChild?.getBoundingClientRect().height ?? 0] as const));
  const before = await sizes();
  await page.evaluate(() => {
    document.documentElement.style.fontSize = "200%";
  });
  const after = await sizes();
  expect(after.length).toBeGreaterThan(6);
  for (const [i, [ring, drawing]] of after.entries()) {
    expect(ring, "a ring at 200 %").toBeCloseTo(2 * (before[i]?.[0] ?? 0), 0);
    expect(drawing, "what is in it").toBeLessThan(ring);
  }
});

test("the results lie outside the folder that the suites with a server empty, and every tool ignores them", async () => {
  const web = join(import.meta.dirname, "..");
  const own = test.info().project.outputDir;
  expect(relative(join(web, "test-results"), own)).toMatch(/^\.\./);
  const file = join(own, "a-test/error.ts");
  expect(spawnSync("git", ["check-ignore", "--quiet", file], { cwd: web }).status, "Git ignores them").toBe(0);
  expect(await new ESLint({ cwd: web }).isPathIgnored(file), "ESLint ignores them").toBe(true);
  expect(await readFile(join(web, "../.dockerignore"), "utf8")).toContain(`\nweb/${relative(web, own).replaceAll("\\", "/")}\n`);
});

test("words stay whole at 768 px, and a digest of two lines clear of its neighbours on a phone, in a wide font", async ({ page }) => {
  await page.goto("/");
  await setWideFont(page, true);
  await page.setViewportSize({ width: 768, height: 900 });
  expect(await lines(page.getByRole("heading", { name: /^Reproduction/ }).first()), "a title").toEqual([1]);
  const unreachable = page.getByRole("cell", { name: "Could not tell: Unreachable" });
  await expect(unreachable).toHaveCount(3);
  expect(await lines(unreachable), "a reason").toEqual([1, 1, 1]);
  expect(await lines(page.getByRole("table", { name: "Case states" }).locator("[data-state]")), "states").toEqual(Array(9).fill(1));

  await page.setViewportSize({ width: 320, height: 900 });
  const digest = page.getByRole("button", { name: /Copy ledger key/ });
  expect(await lines(digest)).toEqual([2]);
  const [value, box, next] = await Promise.all([
    digest.evaluate((element) => {
      const range = document.createRange();
      range.selectNodeContents(element.firstChild ?? element);
      const lefts = [...range.getClientRects()].map(({ left }) => Math.round(left));
      return { bottom: range.getBoundingClientRect().bottom, lefts };
    }),
    digest.boundingBox(),
    page.locator("dd", { hasText: /\d\d:\d\d:\d\d/ }).evaluate((element) => element.getBoundingClientRect().top),
  ]);
  expect(new Set(value.lefts).size, "where the lines begin").toBe(1);
  expect(value.bottom, "the end of the digest and the beginning of the next value").toBeLessThanOrEqual(next);
  expect(box?.height).toBeGreaterThanOrEqual(44);
});

test("the theme is set before anything else runs, and follows the system or the choice", async ({ page, context }) => {
  // Without the application only public/theme.js is left.
  await context.route("**/assets/*.js", (route) => route.fulfill({ body: "", contentType: "text/javascript" }));
  const html = page.locator("html");
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto("/");
  await expect(html).toHaveAttribute("data-theme", "dark");
  expect(await style(page.locator("body"), "background-color")).toBe("rgb(15, 20, 28)");
  await page.evaluate(() => {
    localStorage.setItem("quittance-theme", "light");
  });
  await page.reload();
  await expect(html).toHaveAttribute("data-theme", "light");
  await context.unroute("**/assets/*.js");

  await page.reload();
  await button(page, "Theme").click();
  await expect(page.getByRole("menuitemradio", { name: "Light" })).toBeFocused();
  await page.getByRole("menuitemradio", { name: "System" }).click();
  await expect(html).toHaveAttribute("data-theme", "dark");
  expect(await page.evaluate(() => localStorage.length)).toBe(0);
  await page.emulateMedia({ colorScheme: "light" });
  await expect(html).toHaveAttribute("data-theme", "light");
});

test("a dialog takes the focus, keeps it, asks before it loses text, and gives the focus back", async ({ page }) => {
  await page.goto("/");
  const opener = button(page, "Open a form");
  await opener.focus();
  await page.keyboard.press("Enter");
  const dialog = page.getByRole("dialog", { name: "Add a team" });
  const field = dialog.getByLabel("Name");
  await expect(field).toBeFocused();
  for (let i = 0; i < 7; i++) {
    await page.keyboard.press(i < 4 ? "Tab" : "Shift+Tab");
    expect(await dialog.evaluate((element) => element.contains(document.activeElement))).toBe(true);
  }
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(opener).toBeFocused();

  await page.keyboard.press("Enter");
  await field.fill("Platform");
  await page.keyboard.press("Escape");
  await expect(dialog.getByRole("alert")).toContainText("Close without saving?");
  await page.keyboard.press("Escape");
  await expect(dialog.getByRole("alert")).toHaveCount(0);
  await expect(field).toHaveValue("Platform");
  // Outside of it, and through the button, the same question.
  await page.mouse.click(5, 5);
  await dialog.getByRole("button", { name: "Keep editing" }).click();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await dialog.getByRole("button", { name: "Discard" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(opener).toBeFocused();
  await expect(page.getByTestId("saved")).toHaveText("Saved 0 times");

  // Selecting text to the outside is no click there.
  await page.keyboard.press("Enter");
  const box = await field.boundingBox();
  if (box === null) throw new Error("the field is not shown");
  await page.mouse.move(box.x + 20, box.y + 10);
  await page.mouse.down();
  await page.mouse.move(5, 5);
  await page.mouse.up();
  await expect(dialog).toBeVisible();

  await field.fill("Platform");
  await page.keyboard.press("Control+Enter");
  await expect(dialog).toHaveCount(0);
  await expect(page.getByTestId("saved")).toHaveText("Saved 1 times");
});

test("the key that opens a confirmation does not confirm it", async ({ page }) => {
  await page.goto("/");
  await button(page, "Open a confirmation").focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Space");
  await expect(page.getByRole("dialog", { name: "Revoke the key CI import?" })).toBeVisible();
  await expect(page.getByTestId("saved")).toHaveText("Saved 0 times");
  await page.mouse.click(5, 5);
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("a secret survives Escape and clicks outside, and is gone after Done", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/");
  const secret = "sample-key-that-is-not-a-real-secret";
  const opener = button(page, "Open a secret");
  await opener.click();
  const dialog = page.getByRole("dialog", { name: "Copy this API key now" });
  // Chromium closes a dialog at the second Escape, whatever the page says, if it is left to the browser.
  for (let i = 0; i < 3; i++) await page.keyboard.press("Escape");
  await page.mouse.click(5, 5);
  await expect(dialog.getByText(secret)).toBeVisible();
  await dialog.getByRole("button", { name: "Copy API key" }).click();
  await expect(dialog.getByText("Copied to the clipboard.")).toBeAttached();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(secret);
  const done = dialog.getByRole("button", { name: "Done" });
  // Playwright waits for a button with aria-disabled to be enabled; a person does not.
  await done.click({ force: true });
  await expect(dialog).toBeVisible();
  await expect(done).toHaveAccessibleDescription("Confirm that you stored it to close this.");
  await dialog.getByLabel("I have stored the key").check();
  await done.click();
  await expect(dialog).toHaveCount(0);
  await expect(opener).toBeFocused();
  const left = await page.evaluate(() =>
    JSON.stringify([
      document.documentElement.outerHTML,
      location.href,
      history.state,
      ...[localStorage, sessionStorage].flatMap((store) =>
        Array.from({ length: store.length }, (_, i) => store.getItem(store.key(i) ?? "")),
      ),
      document.cookie,
    ]),
  );
  expect(left).not.toContain(secret);
});

test("a menu works with the keyboard, closes at a click outside, and gives the focus back", async ({ page }) => {
  await page.goto("/");
  const opener = button(page, "Actions");
  const role = page.getByRole("menuitem", { name: "Change role…" });
  const disable = page.getByRole("menuitem", { name: "Disable…" });
  await opener.focus();
  await page.keyboard.press("ArrowDown");
  await expect(role).toBeFocused();
  await expect(opener).toHaveAttribute("aria-expanded", "true");
  await page.keyboard.press("ArrowDown");
  await expect(disable).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(role).toBeFocused();
  await page.keyboard.press("d");
  await expect(disable).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(role).toBeHidden();
  await expect(opener).toBeFocused();

  await opener.click();
  const [menu, at] = await Promise.all([page.getByRole("menu").boundingBox(), opener.boundingBox()]);
  if (menu === null || at === null) throw new Error("the menu is not shown");
  expect(Math.abs(menu.x - at.x)).toBeLessThan(2);
  expect(menu.y - (at.y + at.height)).toBeCloseTo(4, 0);
  await page.mouse.click(5, 400);
  await expect(role).toBeHidden();

  // What an item opens gives the focus back to the button of the menu, because the item is gone.
  await opener.focus();
  await page.keyboard.press("Enter");
  // The menu takes the focus once it is open. A key before that would press its button again.
  await expect(role).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog", { name: "Add a team" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(opener).toBeFocused();
});

test("a press right after the one that opens a menu reaches the item, however slow the page is", async ({ page, context }) => {
  await page.goto("/");
  const opener = button(page, "Actions");
  await opener.focus();
  // Which buttons are pressed. An item does nothing here, because opening its dialog each time takes minutes; the test
  // before this one shows that it does.
  await page.evaluate(() => {
    const pressed: string[] = [];
    Object.assign(window, { pressed });
    window.addEventListener(
      "click",
      (event) => {
        if (!(event.target instanceof Element)) return;
        pressed.push(event.target.textContent);
        if (event.target.matches("[role=menuitem]")) event.stopPropagation();
      },
      { capture: true },
    );
  });
  const takePressed = () => page.evaluate(() => (window as unknown as { pressed: string[] }).pressed.splice(0));

  const devtools = await context.newCDPSession(page);
  await devtools.send("Emulation.setCPUThrottlingRate", { rate: 4 });
  const press = (key: string, windowsVirtualKeyCode: number, text?: string) => [
    devtools.send("Input.dispatchKeyEvent", { type: "keyDown", key, code: key, windowsVirtualKeyCode, ...(text !== undefined && { text }) }),
    devtools.send("Input.dispatchKeyEvent", { type: "keyUp", key, code: key, windowsVirtualKeyCode }),
  ];
  const enter = () => press("Enter", 13, "\r");
  for (const { name, times, open, pressed } of [
    { name: "Enter", times: 50, open: enter, pressed: ["Actions", "Change role…"] },
    { name: "ArrowDown", times: 20, open: () => press("ArrowDown", 40), pressed: ["Change role…"] },
    { name: "ArrowUp", times: 20, open: () => press("ArrowUp", 38), pressed: ["Disable…"] },
  ]) {
    for (let i = 0; i < times; i++) {
      // Both are on their way before the page has answered to the first.
      await Promise.all([...open(), ...enter()]);
      await Promise.all(press("Escape", 27));
    }
    expect(await takePressed(), `${name} and Enter`).toEqual(Array.from({ length: times }, () => pressed).flat());
    await expect(opener).toBeFocused();
    await expect(page.getByRole("menu")).toHaveCount(0);
  }
});

test("the key that opens a menu chooses nothing while it is held down, and a second click closes the menu", async ({ page }) => {
  await page.goto("/");
  const opener = button(page, "Actions");
  const first = page.getByRole("menuitem", { name: "Change role…" });
  await opener.focus();
  // Playwright repeats a key that is pressed again without having been released, as a keyboard does.
  for (let i = 0; i < 6; i++) await page.keyboard.down("Enter");
  await expect(first).toBeFocused();
  await page.keyboard.up("Enter");
  await expect(first).toBeFocused();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.keyboard.press("Escape");

  await opener.click();
  await expect(first).toBeFocused();
  await opener.click();
  await expect(first).toBeHidden();
  await expect(opener).toBeFocused();
  await expect(opener).toHaveAttribute("aria-expanded", "false");
});

test("the key that chooses an item does not open the menu again while it is held down", async ({ page }) => {
  await page.goto("/");
  const opener = button(page, "Theme");
  const theme = page.locator("html");
  await opener.focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("End");
  // Playwright repeats a key that is pressed again without having been released, as a keyboard does.
  for (let i = 0; i < 6; i++) await page.keyboard.down("Enter");
  await expect(theme).toHaveAttribute("data-theme", "dark");
  await expect(opener).toBeFocused();
  await expect(page.getByRole("menu")).toHaveCount(0);
  await page.keyboard.up("Enter");
  await expect(page.getByRole("menu")).toHaveCount(0);
  // Pressed anew, it does.
  await page.keyboard.press("Enter");
  await expect(page.getByRole("menuitemradio", { checked: true })).toBeFocused();
});

test("the filters open, apply at once and close with Escape", async ({ page }) => {
  await page.goto("/");
  await page.keyboard.press("/");
  const text = page.getByRole("searchbox", { name: "Filter cases" });
  await expect(text).toBeFocused();
  // While somebody types, the same key is only a character.
  await page.keyboard.type("git/");
  await expect(text).toHaveValue("git/");
  await expect(page.getByText("No case matches these filters").first()).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(text).not.toBeFocused();
  await button(page, "Clear filters").first().click();

  const cases = page.getByRole("table", { name: "Cases", exact: true }).getByRole("row");
  await expect(cases).toHaveCount(4);
  const state = page.locator("summary", { hasText: "State" });
  await state.focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Tab");
  await page.keyboard.press("Space");
  await expect(cases).toHaveCount(2);
  await expect(state).toHaveText("State1 chosen");
  await page.keyboard.press("Escape");
  await expect(state).toBeFocused();
  await expect(page.getByRole("checkbox", { name: /Confirmed/ })).toBeHidden();

  await page.setViewportSize({ width: 375, height: 800 });
  for (const name of ["State", "Severity"]) {
    await page.locator("summary", { hasText: name }).click();
    const list = await page.getByRole("group", { name, exact: true }).boundingBox();
    if (list === null) throw new Error("the list is not shown");
    expect(list.x).toBeGreaterThanOrEqual(0);
    expect(list.x + list.width).toBeLessThanOrEqual(375);
    expect(await overflow(page)).toBeLessThanOrEqual(0);
  }
  // Only one is open at a time.
  await expect(page.getByRole("group", { name: "State", exact: true })).toBeHidden();
});

test("the panel takes the focus only where it lies over the list", async ({ page }) => {
  await page.goto("/");
  const row = button(page, "Environment file readable");
  const panel = page.getByRole("complementary", { name: "Selected case" });
  const inertList = page.locator("[inert]").filter({ hasText: "Environment file readable" });
  await page.setViewportSize({ width: 1440, height: 900 });
  await row.click();
  await expect(row).toBeFocused();
  // The window becomes narrow, and wide again, while the panel is open.
  await page.setViewportSize({ width: 375, height: 900 });
  await expect(inertList).toHaveCount(1);
  await expect(panel).toBeFocused();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(inertList).toHaveCount(0);
  await expect(panel).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);

  for (const width of [1024, 375]) {
    await page.setViewportSize({ width, height: 900 });
    await row.click();
    await expect(panel).toBeFocused();
    await expect(inertList).toHaveCount(width === 375 ? 1 : 0);
    // Once it has slid in.
    if (width === 375) await expect.poll(() => panel.boundingBox()).toMatchObject({ x: 0, y: 0, width: 375, height: 900 });
    await panel.getByRole("button", { name: "Next case" }).click();
    await expect(panel.getByRole("heading")).toHaveText("Git configuration readable");
    await expect(panel.getByRole("button", { name: "Next case" })).toHaveAttribute("aria-disabled", "true");
    await page.keyboard.press("Escape");
    await expect(panel).toHaveCount(0);
    await expect(inertList).toHaveCount(0);
    // The row that the panel had moved to, and not the one that opened it.
    await expect(button(page, "Git configuration readable")).toBeFocused();
  }
});

test("the panel moves only for people who have not asked for less motion", async ({ page }) => {
  await page.goto("/");
  const panel = page.getByRole("complementary", { name: "Selected case" });
  for (const [reducedMotion, name] of [["no-preference", "panel-in"], ["reduce", "none"]] as const) {
    await page.emulateMedia({ reducedMotion });
    await button(page, "Environment file readable").click();
    expect(await style(panel, "animation-name")).toBe(name);
    const act = button(page, "Claim fix");
    expect(await style(act, "transition-duration")).toBe("0s");
    // The panel lies over it, so the pointer goes there without a check.
    await act.evaluate((element) => {
      element.scrollIntoView({ block: "center" });
    });
    await act.hover({ force: true });
    expect(await style(act, "transition-duration")).toBe(reducedMotion === "reduce" ? "0s" : "0.1s");
    await button(page, "Close panel").click();
  }
});

test("forced colours keep the rings, the bars, the overdue label and the focus", async ({ page }) => {
  await page.emulateMedia({ forcedColors: "active", colorScheme: "light" });
  await page.goto("/");
  const text = await style(page.locator("body"), "color");
  const surface = await style(page.locator("body"), "background-color");
  expect(text).not.toBe(surface);
  const rings = page.getByRole("list", { name: "From claim to verified closure" }).locator(".link-drawing");
  await expect(rings).toHaveCount(6);
  for (const ring of await rings.all()) {
    expect(await style(ring.locator(".q-step__ring"), "border-top-color")).toBe(text);
    expect(parseFloat(await style(ring.locator(".q-step__ring"), "border-top-width"))).toBeGreaterThanOrEqual(2);
  }
  expect(await style(rings.first().locator(".q-step__line"), "background-color")).toBe(text);
  const overdue = page.getByText("2 d overdue");
  expect(await style(overdue, "border-top-width")).toBe("1px");
  expect(await style(overdue, "border-top-style")).toBe("solid");
  // Solid and ring still differ, although the browser takes every other background away.
  expect(await style(page.locator(".q-outcome--exposed").first(), "background-color")).toBe(text);
  expect(await style(page.locator(".q-outcome.q-tone-info").first(), "background-color")).not.toBe(text);
  await page.keyboard.press("Tab");
  const focused = page.locator(":focus");
  expect(await style(focused, "outline-style")).toBe("solid");
  expect(await style(focused, "outline-width")).toBe("2px");
});

test("messages are announced; a success leaves, unless somebody reads it, and a failure stays", async ({ page }) => {
  await page.clock.install();
  await page.goto("/");
  await button(page, "Show a failure").click();
  await button(page, "Show a success").click();
  const success = page.getByText("Approval recorded as entry #2118");
  await expect(page.getByRole("status").filter({ has: success })).toBeVisible();
  await success.hover();
  await page.clock.runFor(20_000);
  await expect(success).toBeVisible();
  await page.mouse.move(5, 5);
  await page.clock.runFor(7_000);
  await expect(success).toHaveCount(0);
  await expect(page.getByRole("alert").filter({ hasText: "The approval was not recorded" })).toBeVisible();
  await button(page, "Dismiss").click();
  await expect(page.getByText("The approval was not recorded")).toHaveCount(0);
});

test("targets are large enough for a finger on a phone", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 });
  await page.goto("/");
  const small = await page.evaluate(() =>
    [...document.querySelectorAll("button, select, summary, input:not([type=checkbox])")]
      // The whole label of a radio button can be pressed.
      .map((element) => (element.matches("[type=radio]") ? (element.closest("label") ?? element) : element))
      .map((element) => ({ name: element.textContent, size: element.getBoundingClientRect() }))
      .filter(({ size }) => size.height > 0 && size.height < 44)
      .map(({ name, size }) => `${name}: ${String(size.height)}`),
  );
  expect(small).toEqual([]);
});

for (const font of ["the font of this system", "a wide font"] as const) {
  test(`a target is not too small because a sticky bar lies over it, but it is if the cover does not move, in ${font}`, async ({ page }) => {
    // Wide enough for all buttons of the bar in one row, so that they lie over the whole width of the target.
    await page.setViewportSize({ width: 540, height: 812 });
    await page.goto("/");
    if (font === "a wide font") await setWideFont(page, true);
    await page.getByRole("checkbox", { name: "Select PostgreSQL port 5432 open" }).check();
    const target = button(page, "Git configuration readable");
    const cover = button(page, "Clear selection");
    // The target ends 12 px below the buttons, which is 4 px below the bar. With 8 px or more, axe finds enough distance.
    const by = (await bottom(target)) - (await bottom(cover)) - 12;
    await page.evaluate((top) => { window.scrollBy({ top, behavior: "instant" }); }, by);
    expect((await bottom(target)) - (await bottom(cover))).toBeCloseTo(12, 0);
    const scrolled = await page.evaluate(() => window.scrollY);
    const isTarget = [expect.stringContaining("Git configuration readable")];

    const sticky = await smallTargets(page);
    expect(sticky.byAxe).toEqual(isTarget);
    expect(sticky.kept).toEqual([]);
    expect(await page.evaluate(() => window.scrollY), "the page is scrolled as before").toBe(scrolled);

    // The same bar at the same place, but fixed to the page: no scrolling clears the target.
    await page.getByRole("region", { name: "Bulk actions", exact: true }).evaluate((bar: HTMLElement) => {
      const { top } = bar.getBoundingClientRect();
      bar.style.position = "relative";
      bar.style.bottom = "auto";
      bar.style.top = `${String(top - bar.getBoundingClientRect().top)}px`;
    });
    expect((await bottom(target)) - (await bottom(cover))).toBeCloseTo(12, 0);
    const still = await smallTargets(page);
    expect(still.byAxe).toEqual(isTarget);
    expect(still.kept).toEqual(isTarget);
  });
}

test("a target that is too small stays reported after it was scrolled to the middle", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Component gallery" })).toBeVisible();
  // Not a part of the gallery, because the gallery itself must pass.
  await page.getByRole("main").evaluate((main) => {
    const row = document.createElement("div");
    row.className = "flex";
    for (const name of ["#1", "#2"]) {
      const link = document.createElement("a");
      link.href = `/${name.slice(1)}`;
      link.className = "q-link q-mono inline-flex";
      link.textContent = name;
      row.append(link);
    }
    main.append(row);
  });
  const { byAxe, kept } = await smallTargets(page);
  expect(byAxe).toEqual([expect.stringContaining("#1"), expect.stringContaining("#2")]);
  expect(kept).toEqual(byAxe);
});

const bottom = (locator: Locator) => locator.evaluate((element) => element.getBoundingClientRect().bottom);

/** The targets that axe reports as too small, and those that are left after the second look. */
async function smallTargets(page: Page) {
  const { violations } = await new AxeBuilder({ page }).withRules(["target-size"]).analyze();
  const html = (of: typeof violations) => of.flatMap(({ nodes }) => nodes.map((node) => node.html));
  return { byAxe: html(violations), kept: html(await withoutTargetsUnderStickyBars(page, violations)) };
}
