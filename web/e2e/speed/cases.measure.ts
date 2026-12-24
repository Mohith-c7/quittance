import { expect, test, type Page } from "@playwright/test";
import { readFile } from "node:fs/promises";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { cpus, totalmem } from "node:os";
import { extname, join } from "node:path";

import { CaseAnswers, manyCases } from "../case-answers";
import { viewer } from "../sample";

/*
 * Line 30 of docs/design/DESIGN.md, section 10: with 10,000 cases a filter or sort paints in under 200 ms at the 95th
 * percentile, and the panel opens in under 100 ms. The product is served over HTTP from this process, with answers that are
 * ready in memory. So the numbers are those of the application, and a real server adds its own time for the query.
 */

const build = join(import.meta.dirname, "../../../.cache/speed");
const total = 10_000;
const repetitions = 30;
const types: Readonly<Record<string, string>> = { ".css": "text/css", ".js": "text/javascript", ".svg": "image/svg+xml" };

const session = {
  ...viewer,
  permissions: ["policy.read", "case.read", "run.read", "case.work", "finding.create"],
};

let server: Server;
let origin: string;

test.beforeAll(async () => {
  const answers = new CaseAnswers(manyCases(total));
  const bodies = new Map<string, string>();
  const answer = (url: URL): unknown => {
    if (url.pathname === "/api/v1/session") return session;
    if (url.pathname === "/api/v1/cases") return answers.list(url.searchParams);
    if (url.pathname === "/api/v1/cases/counts") return answers.counts(url.searchParams);
    return {};
  };
  server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", origin);
    if (url.pathname.startsWith("/api/")) {
      const body = bodies.get(url.href) ?? JSON.stringify(answer(url));
      bodies.set(url.href, body);
      response.setHeader("Content-Type", "application/json");
      response.end(body);
      return;
    }
    const type = types[extname(url.pathname)];
    void readFile(join(build, type === undefined ? "index.html" : url.pathname)).then((file) => {
      response.setHeader("Content-Type", type ?? "text/html");
      response.end(file);
    });
  });
  // Longer than any wait between two acts, so that opening a connection is in none of the numbers.
  server.keepAliveTimeout = 60_000;
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  origin = `http://127.0.0.1:${String((server.address() as AddressInfo).port)}`;
});

test.afterAll(async () => {
  server.closeAllConnections();
  await new Promise((resolve) => server.close(resolve));
});

/** From the event of the person until the browser has painted what follows from it. Runs in the page. */
async function untilPainted(page: Page, act: string, done: string): Promise<number> {
  // Nobody is faster than this from one act to the next, and by then the page has finished with the last one.
  await page.waitForTimeout(300);
  return page.evaluate(
    async ([doAct, isDone]) => {
      // eslint-disable-next-line @typescript-eslint/no-implied-eval -- the text is from this file, and the page is a copy.
      const act = new Function(doAct) as () => void;
      // eslint-disable-next-line @typescript-eslint/no-implied-eval -- as above.
      const done = new Function(`return (${isDone})`) as () => boolean;
      const begin = performance.now();
      act();
      await new Promise<void>((resolve) => {
        const look = () => {
          if (!done()) return false;
          observer.disconnect();
          // The next frame draws it, and the task after that frame comes when it has been drawn.
          requestAnimationFrame(() => {
            const channel = new MessageChannel();
            channel.port1.onmessage = () => { resolve(); };
            channel.port2.postMessage(null);
          });
          return true;
        };
        const observer = new MutationObserver(look);
        observer.observe(document.body, { subtree: true, childList: true, attributes: true, characterData: true });
        look();
      });
      return performance.now() - begin;
    },
    [act, done] as const,
  );
}

/** The value below which that share of all values lies. */
const percentile = (sorted: readonly number[], share: number) => sorted[Math.min(sorted.length - 1, Math.ceil(sorted.length * share) - 1)] ?? NaN;

/** Without a limit the numbers are only told: the design has none for a list that somebody has made ten times as long. */
function report(name: string, times: number[], limit?: number): void {
  const sorted = times.toSorted((a, b) => a - b);
  const ms = (n: number) => `${n.toFixed(0)} ms`;
  const line = `${name}: median ${ms(percentile(sorted, 0.5))}, 95th percentile ${ms(percentile(sorted, 0.95))}, longest ${ms(sorted.at(-1) ?? NaN)} (n = ${String(sorted.length)}, ${limit === undefined ? "no limit" : `limit ${ms(limit)}`})`;
  console.log(line);
  if (limit !== undefined) expect.soft(percentile(sorted, 0.95), name).toBeLessThan(limit);
}

const settled = `!document.querySelector("table.cases").hasAttribute("aria-busy")`;
/** Looks only at the first row, because the look itself takes time. All rows of an answer appear together. */
const rowsAre = (text: string) =>
  `${settled} && document.querySelector("tr.case")?.textContent.toLowerCase().includes(${JSON.stringify(text.toLowerCase())}) === true`;
const press = (selector: string) => `document.querySelector(${JSON.stringify(selector)}).click()`;

/** Opens the list with an empty cache. The blank page between them matters: a reload would keep the text of the filter. */
async function open(page: Page, path = "/cases"): Promise<void> {
  await page.goto("about:blank");
  await page.goto(`${origin}${path}`);
  await expect(page.getByText(/^The first [\d,]+ of [\d,]+ cases\.$/)).toBeVisible({ timeout: 30_000 });
}

test("filter, sort and panel with 10,000 cases", async ({ page }) => {
  const filter: number[] = [];
  const sort: number[] = [];
  const view: number[] = [];
  const typing: number[] = [];
  const states = ["Confirmed", "New", "Verifying", "Remediating"];
  const texts = ["host-77", "redis", "host-12", "git config"];
  // The first rounds only make the answers ready, so that the work of the invented server is not in the numbers.
  for (let i = -states.length; i < repetitions; i++) {
    const keep = (times: number[], time: number) => {
      if (i >= 0) times.push(time);
    };
    await open(page);
    const state = states.at(i % states.length) ?? "";
    await page.locator("summary", { hasText: "State" }).click();
    keep(
      filter,
      await untilPainted(
        page,
        `[...document.querySelectorAll("fieldset label")].find((label) => label.textContent.startsWith(${JSON.stringify(state)})).querySelector("input").click()`,
        // The first row can be in the chosen state before, so the choice has to be drawn too.
        `document.querySelector("summary span span") !== null && ${rowsAre(state)}`,
      ),
    );
    keep(sort, await untilPainted(page, press("th.due button"), `${settled} && document.querySelector("th.due").getAttribute("aria-sort") === "ascending" && !document.querySelector("tr.group")`));
    keep(view, await untilPainted(page, press(`nav[aria-label=Views] a[href*=on_watch]`), rowsAre("Closed, verified")));
    const text = texts.at(i % texts.length) ?? "";
    await open(page);
    keep(
      typing,
      await untilPainted(
        page,
        `const field = document.querySelector("input[type=search]");
         Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(field, ${JSON.stringify(text)});
         field.dispatchEvent(new Event("input", { bubbles: true }))`,
        rowsAre(text),
      ),
    );
  }
  report("Filter by state", filter, 200);
  report("Sort by due date", sort, 200);
  report("Change the view", view, 200);
  report("Filter by text, with the pause of 200 ms after typing", typing, 400);

  for (const pages of [1, 10]) {
    const panel: number[] = [];
    const next: number[] = [];
    await open(page, `/cases?pages=${String(pages)}`);
    await expect(page.locator("tr.case")).toHaveCount(pages * 100);
    const shows = `document.querySelector("aside h2")?.textContent`;
    for (let i = 0; i < repetitions; i++) {
      panel.push(
        await untilPainted(
          page,
          `document.querySelectorAll("tr.case")[${String(i)}].querySelector("td.severity").click()`,
          `document.querySelector("aside") !== null && location.search.includes("case=")`,
        ),
      );
      const title = await page.locator("tr.case").nth(i + 1).locator(".title").textContent();
      next.push(
        await untilPainted(
          page,
          `document.dispatchEvent(new KeyboardEvent("keydown", { key: "j", bubbles: true }))`,
          `document.querySelectorAll("tr.case")[${String(i + 1)}].hasAttribute("data-selected") && ${shows} === ${JSON.stringify(title)}`,
        ),
      );
      await page.keyboard.press("Escape");
      await expect(page.getByRole("complementary")).toHaveCount(0);
    }
    const limit = pages === 1 ? 100 : undefined;
    report(`Open the panel, ${String(pages * 100)} rows shown`, panel, limit);
    report(`Go on with j, ${String(pages * 100)} rows shown`, next, limit);
  }
  const [cpu] = cpus();
  console.log(`${String(total)} cases, pages of 100. ${cpu?.model.trim() ?? ""}, ${(totalmem() / 2 ** 30).toFixed(1)} GiB.`);
});
