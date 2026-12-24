import { afterEach, expect, test, vi } from "vitest";

import document_ from "../../docs/design/DESIGN.md?raw";
import earlyScript from "../public/theme.js?raw";
import { setMedia } from "./test/browser";
import css from "./theme.css?raw";
import { followTheme, themePreference } from "./theme";

type Colors = Readonly<Record<string, string>>;

/** The colour tokens in the first rule of the style sheet that begins with some text. */
function colorsAfter(start: string): Colors {
  const from = css.indexOf(start);
  if (from < 0) throw new Error(`theme.css has no ${start}`);
  const rule = css.slice(from, css.indexOf("}", from));
  return Object.fromEntries(
    [...rule.matchAll(/--color-([\w-]+): (#[0-9a-f]{6});/g)].map(([, name = "", hex = ""]) => [name, hex]),
  );
}

const themes = { light: colorsAfter("@theme static {"), dark: colorsAfter(':root[data-theme="dark"] {') };

/** The rows of the table in the document whose first column is a token. */
function table(heading: string, until: string): string[][] {
  const part = document_.slice(document_.indexOf(heading), document_.indexOf(until));
  return [...part.matchAll(/^\| (`.*) \|$/gm)].map(([, row]) => (row ?? "").split(" | "));
}

test("the tokens are those of the design document, in both themes", () => {
  const expected: Record<"light" | "dark", Record<string, string>> = { light: {}, dark: {} };
  for (const [names = "", light = "", dark = ""] of table("### 2.1 Colour", "Contrast, computed")) {
    const values = (text: string) => [...text.matchAll(/`([^`]+)`/g)].map(([, value]) => value ?? "");
    values(names).forEach((name, i) => {
      expected.light[name] = values(light)[i] ?? "";
      expected.dark[name] = values(dark)[i] ?? "";
    });
  }
  expect(Object.keys(expected.light)).toHaveLength(21);
  expect(themes.light).toEqual(expected.light);
  expect(themes.dark).toEqual(expected.dark);
});

function luminance(hex: string): number {
  const [r = 0, g = 0, b = 0] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [low = 0, high = 0] = [luminance(a), luminance(b)].sort((x, y) => x - y);
  return (high + 0.05) / (low + 0.05);
}

const surfaces = ["surface", "sunken", "ground"];
const tints = ["accent-soft", "exposed-soft", "clear-soft", "unsure-soft", "proven-soft"];

/** What each foreground may lie on, as the column "On" of the document says in words. */
const pairs: Readonly<Record<string, readonly string[]>> = {
  ink: [...surfaces, ...tints],
  "ink-2": [...surfaces, "accent-soft"],
  "ink-3": surfaces,
  accent: [...surfaces, "accent-soft"],
  "on-accent": ["accent", "accent-strong"],
  inverse: ["ink"],
  exposed: [...surfaces, "exposed-soft", "accent-soft"],
  clear: [...surfaces, "clear-soft", "accent-soft"],
  unsure: [...surfaces, "unsure-soft", "accent-soft"],
  proven: [...surfaces, "proven-soft", "accent-soft"],
  "line-strong": surfaces,
};

const contrastRows = table("| Foreground | On |", "- A unit test must recompute").map(
  ([name = "", , light = "", dark = "", needs = ""]) => ({ name: name.replaceAll("`", ""), light, dark, needs: Number(needs) }),
);

test("the contrast table of the document covers every pair", () => {
  expect(contrastRows.map(({ name }) => name).sort()).toEqual(Object.keys(pairs).sort());
});

test.each(contrastRows)("$name has a contrast of at least $needs", ({ name, needs, ...documented }) => {
  for (const theme of ["light", "dark"] as const) {
    const colors = themes[theme];
    const lowest = Math.min(
      ...(pairs[name] ?? []).map((background) => contrast(colors[name] ?? "", colors[background] ?? "")),
    );
    expect(lowest).toBeGreaterThanOrEqual(needs);
    expect(lowest).toBeCloseTo(Number(documented[theme]), 1);
  }
});

const sources = import.meta.glob<string>(["./**/*.{ts,tsx,css}", "!./**/*.test.*", "!./test/**", "!./theme.css", "!./api/schema.gen.ts"], {
  query: "?raw",
  import: "default",
  eager: true,
});

test("no component has a colour, a size of text or a shadow of its own", () => {
  expect(Object.keys(sources).length).toBeGreaterThan(40);
  const raw = /#[0-9a-f]{3,8}\b(?=[;"'\]\s])|\b(?:rgba?|hsla?|oklch|light-dark)\(|(?:text|bg|border|shadow|font|fill|stroke)-\[|(?:font-size|box-shadow): (?!var)/gi;
  const found = Object.entries(sources).flatMap(([file, text]) =>
    [...text.matchAll(raw)].map(([match]) => `${file}: ${match}`),
  );
  // The backdrop of a dialog darkens the page in both themes; it is not a colour of the interface.
  expect(found).toEqual(["./index.css: rgb("]);
});

test("nothing uses Tailwind's own palette, and it is not imported", () => {
  const all = Object.values(sources).join("\n");
  expect(all).not.toMatch(/@import "tailwindcss"|tailwindcss\/theme/);
  expect(all).not.toMatch(
    /-(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-\d/,
  );
});

const dark = "(prefers-color-scheme: dark)";
const shown = () => document.documentElement.dataset["theme"];

let stop: (() => void) | undefined;
afterEach(() => {
  stop?.();
  stop = undefined;
  delete document.documentElement.dataset["theme"];
});

test.each([
  [null, false, "light"],
  [null, true, "dark"],
  ["light", true, "light"],
  ["dark", false, "dark"],
  ["nonsense", true, "dark"],
])("the early script and the application agree: stored %s, system dark %s", (stored, systemIsDark, expected) => {
  if (stored !== null) localStorage.setItem("quittance-theme", stored);
  setMedia(...(systemIsDark ? [dark] : []));
  // The browser runs the file as it is, so the test does too.
  // eslint-disable-next-line @typescript-eslint/no-implied-eval, @typescript-eslint/no-unsafe-call
  new Function(earlyScript)();
  expect(shown()).toBe(expected);
  delete document.documentElement.dataset["theme"];
  stop = followTheme();
  expect(shown()).toBe(expected);
});

test("follows the system until a theme is chosen, and stores nothing for the system", () => {
  stop = followTheme();
  setMedia(dark);
  expect(shown()).toBe("dark");
  themePreference.set("light");
  expect(shown()).toBe("light");
  expect(localStorage.getItem("quittance-theme")).toBe("light");
  themePreference.set("system");
  expect(shown()).toBe("dark");
  expect(localStorage).toHaveLength(0);
});

test("a theme chosen in another window is taken over", () => {
  stop = followTheme();
  localStorage.setItem("quittance-theme", "dark");
  window.dispatchEvent(new StorageEvent("storage", { key: "quittance-theme" }));
  expect(shown()).toBe("dark");
});

test("a choice works for the page when the browser stores nothing", () => {
  stop = followTheme();
  const storage = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("blocked", "SecurityError");
  });
  themePreference.set("dark");
  expect(shown()).toBe("dark");
  storage.mockRestore();
  themePreference.set("system");
});
