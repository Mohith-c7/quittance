import AxeBuilder from "@axe-core/playwright";
import { expect, type BrowserContext, type Page } from "@playwright/test";

import { expectFits, expectFitsInWideFont, fitWidths, setWideFont } from "./fit";
import { withoutTargetsUnderStickyBars } from "./targets";

/** Set to a directory to keep pictures of every view for a design review. */
const pictures = process.env["QUITTANCE_E2E_PICTURES"];

/** The three sizes of docs/design/DESIGN.md, section 10. */
const sizes = [
  { width: 1440, height: 900 },
  { width: 768, height: 1024 },
  { width: 375, height: 812 },
] as const;

/** Records everything that a page of the application must not cause. */
export async function watch(context: BrowserContext, problems: string[]): Promise<void> {
  await context.exposeFunction("reportViolation", (text: string) => {
    problems.push(`Content-Security-Policy: ${text}`);
  });
  await context.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (event) => {
      const report = (window as unknown as { reportViolation: (text: string) => void }).reportViolation;
      report(`${event.violatedDirective} blocked ${event.blockedURI} at ${event.sourceFile}`);
    });
  });
  context.on("weberror", (error) => problems.push(`uncaught: ${error.error().message}`));
  context.on("console", (message) => {
    // The browser itself logs answers such as the 401 that says that nobody is signed in.
    if (message.type() === "error" && !message.text().startsWith("Failed to load resource")) {
      problems.push(`console: ${message.text()}`);
    }
  });
}

/**
 * Checks the current view in both themes: nothing scrolls sideways from 320 px on, and axe finds nothing at 1440 and
 * 375 px. Then whether it fits in the font of this system and in the wider ones of others. Leaves the size, the theme and the font as they were.
 */
export async function inspect(page: Page, view: string): Promise<void> {
  const before = page.viewportSize();
  // The theme changes colours only.
  for (const width of [320, 640, 1024, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await expectNoSidewaysScroll(page, view);
  }
  for (const size of sizes) {
    await page.setViewportSize(size);
    await expectNoSidewaysScroll(page, view);
    for (const theme of ["dark", "light"] as const) {
      await page.emulateMedia({ colorScheme: theme });
      await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
      if (pictures !== undefined) {
        const name = `${view.replaceAll(/[^A-Za-z0-9]+/g, "-")}-${String(size.width)}-${theme}`;
        await page.screenshot({ path: `${pictures}/${name}.png` });
      }
      if (size.width === 768) continue;
      const { violations } = await new AxeBuilder({ page })
        .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"])
        .analyze();
      const found = (await withoutTargetsUnderStickyBars(page, violations)).map((v) => `${v.id}: ${v.nodes.map((n) => n.html).join(" | ")}`);
      expect(found, `accessibility of ${view} at ${String(size.width)} px, ${theme}`).toEqual([]);
    }
  }
  if (pictures !== undefined) {
    await setWideFont(page, true);
    for (const size of sizes) {
      await page.setViewportSize(size);
      await page.screenshot({ path: `${pictures}/${view.replaceAll(/[^A-Za-z0-9]+/g, "-")}-${String(size.width)}-wide-font.png` });
    }
    await setWideFont(page, false);
  }
  await expectFits(page, view, fitWidths);
  await expectFitsInWideFont(page, view);
  if (before !== null) await page.setViewportSize(before);
}

export async function expectNoSidewaysScroll(page: Page, view: string): Promise<void> {
  const [width, content] = await page.evaluate(() => [window.innerWidth, document.documentElement.scrollWidth] as const);
  expect(content, `the content of ${view} is too wide for ${String(width)} px`).toBeLessThanOrEqual(width);
}
