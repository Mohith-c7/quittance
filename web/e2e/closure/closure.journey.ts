import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { readFile } from "node:fs/promises";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { extname, join } from "node:path";

import { expectNoSidewaysScroll, watch } from "../inspect";
import { World } from "./world";

/*
 * The whole way through the product: an organisation without anything proves a domain, brings in a finding, sees it
 * confirmed, claims the fix and gets a verified closure. The product is the real build, and the invented server in
 * world.ts has a memory. Keys are used wherever a person would use them.
 */

const build = join(import.meta.dirname, "../../../.cache/closure");
const types: Readonly<Record<string, string>> = { ".css": "text/css", ".js": "text/javascript", ".svg": "image/svg+xml" };

/** The policy of internal/httpx/webapp.go, read from there, so that this can never be more generous than the server. */
async function contentSecurityPolicy(): Promise<string> {
  const source = await readFile(join(import.meta.dirname, "../../../internal/httpx/webapp.go"), "utf8");
  const parts = /webContentSecurityPolicy = ((?:"[^"]*"(?:\s*\+\s*)?)+)/.exec(source)?.[1]?.match(/"[^"]*"/g);
  if (parts == null) throw new Error("the policy of the server was not found");
  return parts.map((part) => part.slice(1, -1)).join("");
}

let server: Server;
let origin: string;

test.beforeAll(async () => {
  const policy = await contentSecurityPolicy();
  expect(policy).toContain("default-src 'none'");
  server = createServer((request, response) => {
    const { pathname } = new URL(request.url ?? "/", "http://localhost");
    const type = types[extname(pathname)];
    readFile(join(build, type === undefined ? "index.html" : pathname)).then(
      (file) => {
        response.setHeader("Content-Type", type ?? "text/html");
        response.setHeader("Content-Security-Policy", policy);
        response.end(file);
      },
      () => {
        response.statusCode = 404;
        response.end();
      },
    );
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  origin = `http://127.0.0.1:${String((server.address() as AddressInfo).port)}`;
});

test.afterAll(async () => {
  server.closeAllConnections();
  await new Promise((resolve) => server.close(resolve));
});

const pictures = process.env["QUITTANCE_E2E_PICTURES"];

/** Presses Tab until something has the focus, as a person without a mouse does. */
async function tabTo(page: Page, target: Locator): Promise<void> {
  await expect(target).toBeVisible();
  for (let i = 0; i < 60; i++) {
    if (await target.evaluate((element) => element === document.activeElement)) return;
    await page.keyboard.press("Tab");
  }
  throw new Error(`Tab does not reach ${String(target)}`);
}

for (const theme of ["light", "dark"] as const) {
  test(`from an empty organisation to a verified closure, ${theme}`, async ({ browser }) => {
    const context = await browser.newContext({ baseURL: origin, colorScheme: theme, viewport: { width: 1440, height: 900 } });
    const problems: string[] = [];
    await watch(context, problems);
    const page = await context.newPage();
    const world = new World();
    await page.clock.setFixedTime(world.now);
    await page.route(/\/api\/v1\//, async (route) => {
      const request = route.request();
      const url = new URL(request.url());
      const { status, body } = world.answer(request.method(), url.pathname.replace("/api/v1", ""), url.searchParams, request.postDataJSON());
      await route.fulfill({ status, contentType: status >= 400 ? "application/problem+json" : "application/json", body: JSON.stringify(body) });
    });

    let step = 0;
    /** Looks at the page in this theme as on a desk and as on a phone. */
    const look = async (name: string) => {
      step++;
      await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
      for (const size of [{ width: 375, height: 812 }, { width: 1440, height: 900 }]) {
        await page.setViewportSize(size);
        await expectNoSidewaysScroll(page, name);
        if (pictures !== undefined) await page.screenshot({ path: `${pictures}/closure-${String(step).padStart(2, "0")}-${name.replaceAll(" ", "-")}-${String(size.width)}-${theme}.png` });
        const { violations } = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"]).analyze();
        expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.html).join(" | ")}`), `accessibility of ${name} at ${String(size.width)} px`).toEqual([]);
      }
    };
    const heading = (name: string | RegExp) => page.getByRole("heading", { level: 1, name });
    /** Time has passed and the person comes back to the page. */
    const comeBack = async () => {
      await page.clock.setFixedTime(world.now);
      await page.reload();
    };

    await test.step("sign in with the keyboard", async () => {
      await page.goto("/");
      await tabTo(page, page.getByLabel("Email"));
      await page.keyboard.type("daniel.okafor@example.com");
      await tabTo(page, page.getByLabel("Password"));
      await page.keyboard.type("a long password for the journey");
      await page.keyboard.press("Enter");
      await expect(heading("Cases")).toBeVisible();
    });

    await test.step("the empty organisation offers the first step and nothing else", async () => {
      const steps = page.getByRole("list", { name: "First steps" });
      await expect(steps.getByRole("link")).toHaveText(["Add a domain"]);
      await expect(page.getByRole("contentinfo")).toContainText("Ledger head #5");
      await look("first steps");
      await tabTo(page, steps.getByRole("link", { name: "Add a domain" }));
      await page.keyboard.press("Enter");
    });

    await test.step("add a domain with the keyboard", async () => {
      await expect(page.getByLabel("Domain", { exact: true })).toBeFocused();
      await page.keyboard.type("example.org");
      await page.keyboard.press("Control+Enter");
      await expect(heading("Prove that you control example.org")).toBeVisible();
      await expect(page.getByText("example.org added as entry #6")).toBeVisible();
      await look("domain added");
    });

    await test.step("the record is not on every name server yet, and the page says which one lags behind", async () => {
      world.recordOn = ["ns1.example.org"];
      await page.getByRole("button", { name: "Check now" }).click();
      await expect(page.getByText(/A check is under way since/)).toBeVisible();
      await expect(page.getByText("ns2.example.org does not serve the record yet.")).toBeVisible();
      await look("domain undecided");
    });

    await test.step("both have it, and the page turns to the proof by itself", async () => {
      world.recordOn = ["ns1.example.org", "ns2.example.org"];
      await tabTo(page, page.getByRole("button", { name: "Check again" }));
      await page.keyboard.press("Enter");
      await expect(heading("example.org is proven until 15 Mar 2027")).toBeVisible();
      await look("domain proven");
    });

    await test.step("add a finding from the palette", async () => {
      await page.keyboard.press("Control+k");
      await page.keyboard.type("add a finding");
      await page.keyboard.press("Enter");
      await expect(heading("Add a finding")).toBeVisible();
      await tabTo(page, page.getByLabel("Target"));
      await page.keyboard.type("https://shop.example.org/.git/config");
      await tabTo(page, page.getByLabel("What was found"));
      await page.keyboard.type("Git configuration readable");
      await tabTo(page, page.getByLabel("Severity"));
      await page.keyboard.type("High");
      await page.getByRole("radio", { name: "A known file or page is readable" }).check();
      await expect(page.getByText("Opens a new case")).toBeVisible();
      await expect(page.getByText("The check starts by itself once the finding is recorded.")).toBeVisible();
      await look("finding");
      await page.getByRole("button", { name: "Add the finding" }).press("Enter");
      await expect(heading("Git configuration readable")).toBeVisible();
      await expect(page.getByRole("region", { name: "Next step" })).toContainText("Nothing for you to do");
      await look("case new");
    });

    await test.step("a quorum sees it from outside, and one vantage point disagrees", async () => {
      world.letNextRunHappen();
      await comeBack();
      await expect(page.getByRole("region", { name: "Next step" })).toContainText("Your move: claim the fix");
      const evidence = page.getByRole("region", { name: "Evidence of the run" });
      await expect(evidence).toContainText("Exposed, 2 of 3 vantage points");
      await expect(evidence).toContainText("vp-mumbai disagrees:");
      await expect(evidence.getByText("Signature valid")).toHaveCount(3);
      await look("case confirmed");
    });

    await test.step("claim the fix with two keys", async () => {
      world.exposed = false;
      world.now += 3 * 3_600_000;
      await comeBack();
      await expect(heading("Git configuration readable")).toBeVisible();
      await page.keyboard.press("f");
      const form = page.getByRole("dialog", { name: "Claim that Git configuration readable is fixed?" });
      await expect(form).toContainText("The claim does not close the case.");
      await look("claim");
      await page.keyboard.press("Control+Enter");
      await expect(page.getByText("Fix claimed as entry #10")).toBeVisible();
      await expect(page.getByRole("region", { name: "Progress to closure" })).toBeVisible();
    });

    await test.step("clean runs come together over two days, and nothing closes before", async () => {
      for (const done of [1, 2]) {
        world.letNextRunHappen();
        await comeBack();
        await expect(page.getByRole("list", { name: "From claim to verified closure" })).toContainText(`${String(done)} of 3 clean runs`);
        await expect(page.getByText("Closed, verified")).toHaveCount(0);
      }
      await expect(page.getByRole("region", { name: "Next step" })).toContainText("The case closes as verified and stays on watch.");
      await look("case verifying");
    });

    await test.step("the third run closes the case as verified", async () => {
      world.letNextRunHappen();
      await comeBack();
      await expect(page.locator("main").getByText("Closed, verified").first()).toBeVisible();
      const chain = page.getByRole("list", { name: "From claim to verified closure" });
      await expect(chain).toContainText("3 clean runs");
      await look("case closed");
    });

    await test.step("the closure leads to the ledger, its runs and back", async () => {
      const record = page.getByRole("region", { name: "Signed record" });
      await tabTo(page, record.getByRole("link", { name: "#14" }));
      await page.keyboard.press("Enter");
      const panel = page.getByRole("complementary", { name: "Selected entry" });
      await expect(panel).toContainText("Case for shop.example.org closed as verified");
      for (const seq of ["#9", "#11", "#12", "#13"]) await expect(panel.getByRole("link", { name: seq, exact: true }).first()).toBeVisible();
      await look("ledger");
      await page.keyboard.press("j");
      await expect(panel).toContainText("Clean verification run for shop.example.org");
      await tabTo(page, panel.getByRole("link", { name: "See the run" }));
      await page.keyboard.press("Enter");
      await expect(page.getByRole("region", { name: "Evidence of the run" })).toContainText("This is clean run 3 of 3.");
    });

    await test.step("the case is on watch, and its domain and host name know it", async () => {
      await page.goto("/cases?view=on_watch");
      await expect(page.locator("tr.case")).toHaveCount(1);
      await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Domains" }).click();
      await page.getByRole("link", { name: "example.org", exact: true }).click();
      await expect(page.getByRole("table", { name: "Host names" })).toContainText("shop.example.org");
      await look("domain with a host name");
    });

    expect(problems, "errors and violations of the policy").toEqual([]);
    // An answer that the journey did not expect would be a 404 that some page has hidden.
    expect(world.requests.filter((request) => request.startsWith("POST"))).toEqual([
      "POST /session",
      "POST /domains",
      `POST /domains/019d0000-0000-7000-8000-000000000001/checks`,
      `POST /domains/019d0000-0000-7000-8000-000000000001/checks`,
      ...world.requests.filter((request) => request === "POST /findings/preview"),
      "POST /findings",
      "POST /cases/019d0000-0000-7000-8000-000000000002/fix-claims",
    ]);
    await context.close();
  });
}
