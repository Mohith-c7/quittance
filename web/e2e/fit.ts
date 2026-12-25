import { expect, type Locator, type Page } from "@playwright/test";

/*
 * Whether a page has room for its text, also in the fonts of other systems. The interface uses the fonts of the operating
 * system, and those of Linux are wider than Segoe UI. The tests of the components in gallery/ use this too.
 */

/** A wide font that is there without installing anything. The two have nearly the same widths. */
const wide =
  process.platform === "linux"
    ? { text: "DejaVu Sans", data: "DejaVu Sans Mono" }
    : { text: "Verdana", data: "Courier New" };

/** Changes the fonts of a loaded page, or gives it back its own, and fails if the text does not have the new ones. */
export async function setWideFont(page: Page, on: boolean): Promise<void> {
  await page.evaluate(
    ([text, data]) => {
      const { style } = document.documentElement;
      style.setProperty("--font-sans", text);
      style.setProperty("--font-mono", data);
    },
    on ? ([`"${wide.text}"`, `"${wide.data}"`] as const) : ([null, null] as const),
  );
  if (!on) return;
  for (const [use, font] of Object.entries(wide) as [keyof typeof wide, string][]) {
    const widths = await textWidths(page, use);
    // Without the font the two would have the widths of their second choices, which differ.
    expect(widths.first, `this machine has the font ${font}`).toBe(widths.second);
    // Compared with a number, and not with another font: which one a machine has for a generic name is not known, and it
    // can be as wide. Segoe UI and Arial have 10 here, and Cascadia Mono 11.7.
    expect(widths.first, `${font} is a wide font`).toBeGreaterThan(leastWidth[use]);
    expect(widths.page, `the page has the font ${font} for ${use}`).toBe(widths.first);
  }
}

/** How wide the text of `textWidths` is at least in a wide font, in times the size of the text. */
const leastWidth = { text: 11, data: 11.9 };

/** Whether the text of the page is as wide as in the wide font. On Linux that may be so without `setWideFont`. */
export async function hasWideFont(page: Page): Promise<boolean> {
  const widths = await textWidths(page, "text");
  return widths.page > widths.first * 0.95;
}

/**
 * How wide a text is, in times its size: in the font that the page has for text or for data, and in the wide font with two
 * different second choices.
 */
function textWidths(page: Page, use: keyof typeof wide) {
  return page.evaluate(
    ([font, className]) => {
      const probe = document.createElement("span");
      probe.textContent = "Mild wool 0123456789";
      probe.className = className;
      probe.style.cssText = "position: absolute; white-space: nowrap; font-size: 100px";
      document.body.append(probe);
      const width = (family: string) => {
        probe.style.fontFamily = family;
        return probe.getBoundingClientRect().width / 100;
      };
      const result = { page: width(""), first: width(`"${font}", serif`), second: width(`"${font}", monospace`) };
      probe.remove();
      return result;
    },
    [wide[use], use === "data" ? "q-mono" : ""] as const,
  );
}

/**
 * What does not fit at the present width: the page itself, each text that leaves an element that it is in at the side, and
 * each drawing that leaves one at any side. A ring, a mark of an outcome and the chain in a row count as drawings.
 */
function misfits(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const found = new Set<string>();
    const { scrollWidth } = document.documentElement;
    if (scrollWidth > window.innerWidth) found.add(`the page scrolls sideways by ${String(scrollWidth - window.innerWidth)} px`);

    const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    const range = document.createRange();
    while (texts.nextNode() !== null) {
      const text = texts.currentNode;
      if (text.textContent?.trim() === "" || text.parentElement?.checkVisibility({ visibilityProperty: true }) !== true) continue;
      range.selectNodeContents(text);
      const { left, right } = range.getBoundingClientRect();
      const around: Element[] = [];
      for (let element: Element | null = text.parentElement; element !== null; element = element.parentElement) around.push(element);
      const styles = around.map((element) => getComputedStyle(element));
      // Shortened on purpose, or only there for screen readers.
      if (styles.some((style) => style.textOverflow === "ellipsis" || style.clipPath !== "none")) continue;
      const say = (where: string, by: number) => found.add(`"${text.textContent?.trim().slice(0, 40) ?? ""}" leaves ${where} by ${by.toFixed(1)} px`);
      const beyond = Math.max(-left, right - window.innerWidth);
      if (beyond > 1) say("the window", beyond);
      for (const [i, element] of around.entries()) {
        const style = styles[i];
        if (style === undefined || style.display === "inline" || style.display === "contents") continue;
        const box = element.getBoundingClientRect();
        const by = Math.max(box.left - left, right - box.right);
        if (by > 1) {
          say(`<${element.localName} class="${element.getAttribute("class")?.slice(0, 60) ?? ""}">`, by);
          break;
        }
        // It lies over the page, and not in the elements around it.
        if (style.position === "fixed" || style.position === "absolute") break;
      }
    }

    const drawings = [...document.querySelectorAll("svg, .q-step__ring, .q-outcome, .q-steps")];
    for (const drawing of drawings) {
      if (!drawing.checkVisibility({ visibilityProperty: true })) continue;
      const own = drawing.getBoundingClientRect();
      // A row far from the window has only an estimated height until it is drawn.
      const drawn = drawing.checkVisibility({ contentVisibilityAuto: true });
      for (let element = drawing.parentElement; element !== null && element !== document.body; element = element.parentElement) {
        const style = getComputedStyle(element);
        if (style.clipPath !== "none") break;
        if (style.display === "inline" || style.display === "contents") continue;
        const box = element.getBoundingClientRect();
        const scrolls = style.overflowY === "auto" || style.overflowY === "scroll";
        const across = Math.max(box.left - own.left, own.right - box.right);
        const by = scrolls || !drawn ? across : Math.max(across, box.top - own.top, own.bottom - box.bottom);
        if (by > 1) {
          const near = element.closest("li, tr, button, a, section")?.textContent.trim().slice(0, 40) ?? "";
          found.add(`the drawing at "${near}" leaves <${element.localName} class="${element.getAttribute("class")?.slice(0, 60) ?? ""}"> by ${by.toFixed(1)} px`);
          break;
        }
        // It lies over the page, or can be scrolled into sight.
        if (style.position === "fixed" || style.position === "absolute" || scrolls) break;
      }
    }

    // The example in an empty field, and a value that is as short.
    for (const field of document.querySelectorAll<HTMLInputElement>("input[maxlength][placeholder]")) {
      if (field.checkVisibility() && field.maxLength <= 20 && field.scrollWidth > field.clientWidth) found.add(`the field "${field.placeholder}" is too narrow`);
    }
    return [...found];
  });
}

/** Those of DESIGN.md, and 1200 px, where the lists get more columns and the pages a wider second one. */
export const fitWidths = [320, 375, 768, 1024, 1200, 1440] as const;

/** Checks the present view at some widths, and leaves the last one set. */
export async function expectFits(page: Page, view: string, widths: readonly number[]): Promise<void> {
  for (const width of widths) {
    await page.setViewportSize({ width, height: 900 });
    // The page hears of its new size with the next frame, and an open menu then moves to its button.
    await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    expect(await misfits(page), `what does not fit in ${view} at ${String(width)} px`).toEqual([]);
  }
}

/** The size of text that a person sets in the browser. The widths at which the layout changes follow it. */
async function withTextOfTwiceTheSize(page: Page, check: () => Promise<void>): Promise<void> {
  const devtools = await page.context().newCDPSession(page);
  const set = async (standard: number) => {
    await devtools.send("Page.setFontSizes", { fontSizes: { standard } });
    await expect(page.locator("html")).toHaveCSS("font-size", `${String(standard)}px`);
  };
  await set(32);
  await check();
  await set(16);
  await devtools.detach();
}

/** Checks the present view with a wide font, at the normal size of text and at twice that. */
export async function expectFitsInWideFont(page: Page, view: string): Promise<void> {
  await setWideFont(page, true);
  await expectFits(page, `${view} in ${wide.text}`, fitWidths);
  await withTextOfTwiceTheSize(page, () => expectFits(page, `${view} in ${wide.text} at 200 %`, [768, 1024, 1440]));
  await setWideFont(page, false);
}

/** The words of which one part stands on another line than the rest. A word can break after a hyphen, and where the page divides it. */
export function brokenWords(elements: Locator): Promise<string[]> {
  return elements.evaluateAll((all) => {
    const range = document.createRange();
    return all.flatMap((element) => {
      const texts = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
      const found: string[] = [];
      while (texts.nextNode() !== null) {
        if (texts.currentNode.parentElement?.closest(".sr-only") != null || getComputedStyle(element).clipPath !== "none") continue;
        for (const { 0: word, index } of (texts.currentNode.textContent ?? "").matchAll(/[^\s-]+-?/g)) {
          range.setStart(texts.currentNode, index);
          range.setEnd(texts.currentNode, index + word.length);
          if (new Set([...range.getClientRects()].map(({ top }) => top)).size > 1) found.push(word);
        }
      }
      return found;
    });
  });
}

/** On how many lines the text of each element stands. */
export function lines(elements: Locator): Promise<number[]> {
  return elements.evaluateAll((all) =>
    all
      .filter((element) => element.checkVisibility() && getComputedStyle(element).clipPath === "none")
      .map((element) => {
        const middles: number[] = [];
        const texts = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
        const range = document.createRange();
        while (texts.nextNode() !== null) {
          if (texts.currentNode.parentElement?.closest(".sr-only") != null) continue;
          range.selectNodeContents(texts.currentNode);
          for (const { top, height } of range.getClientRects()) {
            // Small and large text on one line have the same middle, more or less.
            const middle = top + height / 2;
            if (height > 0 && !middles.some((other) => Math.abs(other - middle) < height / 2)) middles.push(middle);
          }
        }
        return middles.length;
      }),
  );
}
