import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

type Violation = Awaited<ReturnType<AxeBuilder["analyze"]>>["violations"][number];

/**
 * The findings of axe without the targets that are only too small because a sticky bar lies over a part of them at the
 * present scroll position. Such a bar always covers something, and a person can scroll it clear. What it covers depends on the
 * height of the text, and so on the fonts of the system. Each target that is reported is therefore looked at once more in
 * the middle of the window, and stays reported unless axe then finds that it has its size or its distance. The tests of the
 * components in gallery/ prove both.
 */
export async function withoutTargetsUnderStickyBars(page: Page, violations: readonly Violation[]): Promise<Violation[]> {
  const left: Violation[] = [];
  for (const violation of violations) {
    if (violation.id !== "target-size") {
      left.push(violation);
      continue;
    }
    const nodes: Violation["nodes"] = [];
    for (const node of violation.nodes) if (!(await isLargeEnoughInTheMiddle(page, node.target))) nodes.push(node);
    if (nodes.length > 0) left.push({ ...violation, nodes });
  }
  return left;
}

/** Leaves everything scrolled as it was. */
async function isLargeEnoughInTheMiddle(page: Page, target: Violation["nodes"][number]["target"]): Promise<boolean> {
  const [selector] = target;
  // A target in a frame or a shadow tree has more than one selector. The application has neither.
  if (target.length !== 1 || typeof selector !== "string") return false;
  const scrolled = await page.locator(selector).evaluateHandle((element) => {
    const before: { element: Element; left: number; top: number }[] = [];
    for (let around = element.parentElement; around !== null; around = around.parentElement) {
      before.push({ element: around, left: around.scrollLeft, top: around.scrollTop });
    }
    element.scrollIntoView({ block: "center", behavior: "instant" });
    return before;
  });
  const { violations, passes } = await new AxeBuilder({ page }).include(selector).withRules(["target-size"]).analyze();
  await scrolled.evaluate((before) => {
    for (const { element, left, top } of before) element.scrollTo({ left, top, behavior: "instant" });
  });
  await scrolled.dispose();
  return violations.length === 0 && passes.length > 0;
}
