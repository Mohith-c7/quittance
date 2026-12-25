import { expect, test, type Page, type Route } from "@playwright/test";

import { hasWideFont, lines, setWideFont } from "./fit";
import { expectNoSidewaysScroll, inspect, watch } from "./inspect";
import { CaseAnswers, fewCases } from "./case-answers";
import * as sample from "./sample";
import { answerFrom, reply } from "./serve";

/*
 * Every screen in every condition of docs/design/DESIGN.md, 6.13, also those that a healthy server with little data
 * does not show. The page and its policy come from the real server; the answers to the page's questions come from
 * e2e/sample.ts. The journey in e2e/journey.spec.ts has the real answers.
 */

type Answer = (route: Route) => Promise<void>;

const json =
  (body: unknown, status = 200): Answer =>
  (route) =>
    reply(route, { status, body });

const problem = (status: number, code: string, detail: string, errors?: { field: string; message: string }[]): Answer =>
  (route) =>
    reply(
      route,
      { status, body: { type: "about:blank", title: "Problem", status, code, detail, requestId: "01a288f0-77c1-7b1c-9a50-2d7a7c1f0e9b", errors } },
      status === 429 ? { "Retry-After": "240" } : {},
    );

const failed = problem(500, "internal_error", "An unexpected error occurred. Quote the request id when reporting it.");
const signedOut = problem(401, "unauthenticated", "Valid credentials are required.");
const never: Answer = () => new Promise(() => undefined);
const list = (items: readonly unknown[], nextCursor?: string) => json({ items, nextCursor });

const healthy: Readonly<Record<string, Answer>> = {
  "GET /api/v1/session": json(sample.operator),
  "GET /api/v1/setup/status": json({ setupNeeded: false }),
  "GET /api/v1/members": list(sample.people),
  "GET /api/v1/api-keys": list(sample.keys),
  "GET /api/v1/audit-events": list(sample.events),
  "GET /api/v1/organizations": list(sample.organizations),
  "GET /api/v1/meta": json(sample.meta),
  "GET /readyz": json(sample.ready),
};

interface Condition {
  view: string;
  path: string;
  answers?: Readonly<Record<string, Answer>>;
  /** Brings the page into the condition. */
  act?: (page: Page) => Promise<void>;
  /** Text that is visible once the condition is there. */
  shows: string;
}

const nobody = { "GET /api/v1/session": signedOut };
const button = (page: Page, name: string) => page.getByRole("button", { name, exact: true });

async function signIn(page: Page): Promise<void> {
  await page.getByLabel("Email").fill("daniel.okafor@example.com");
  await page.getByLabel("Password").fill("not the password");
  await button(page, "Sign in").click();
}

async function fillSetup(page: Page): Promise<void> {
  await page.getByLabel("Organisation name").fill("Example Corp");
  await page.getByLabel("Your name").fill("Daniel Okafor");
  await button(page, "Set up and sign in").click();
}

async function openMemberForm(page: Page, name: string): Promise<void> {
  await page.getByRole("button", { name: "Actions for Asha Rao" }).click();
  await page.getByRole("menuitem", { name }).click();
}

const conditions: readonly Condition[] = [
  { view: "setup", path: "/setup", answers: { ...nobody, "GET /api/v1/setup/status": json({ setupNeeded: true }) }, shows: "Set up Quittance" },
  {
    view: "setup errors",
    path: "/setup",
    answers: { ...nobody, "GET /api/v1/setup/status": json({ setupNeeded: true }) },
    act: fillSetup,
    shows: "Fill in this field.",
  },
  { view: "setup closed", path: "/setup", answers: nobody, shows: "this page is closed for good" },
  { view: "start failed", path: "/", answers: { "GET /api/v1/session": failed }, shows: "Quittance could not be loaded" },
  { view: "sign-in", path: "/sign-in", answers: nobody, shows: "Password" },
  {
    view: "sign-in refused",
    path: "/sign-in",
    answers: { ...nobody, "POST /api/v1/session": problem(401, "invalid_credentials", "Wrong.") },
    act: signIn,
    shows: "The email or password is not right.",
  },
  {
    view: "sign-in limited",
    path: "/sign-in",
    answers: { ...nobody, "POST /api/v1/session": problem(429, "rate_limited", "Too many attempts. Try again later.") },
    act: signIn,
    shows: "Try again in 4 minutes.",
  },
  {
    view: "sign-in after the session ended",
    path: "/organizations",
    act: async (page) => {
      await page.getByRole("heading", { name: "Organisations" }).waitFor();
      await answer(page, nobody);
      await answer(page, { "GET /api/v1/members": signedOut });
      await page.getByRole("link", { name: "People" }).waitFor();
      await page.keyboard.press("Control+K");
      await page.keyboard.type("people");
      await page.keyboard.press("Enter");
    },
    shows: "Your session ended.",
  },
  { view: "forced password", path: "/", answers: { "GET /api/v1/session": json(sample.temporary) }, shows: "Choose a new password" },
  { view: "start operator", path: "/", shows: "PostgreSQL port open to the internet" },
  { view: "server not ready", path: "/organizations", answers: { "GET /readyz": json(sample.notReady, 503), "GET /api/v1/meta": failed }, shows: "Not ready" },
  { view: "start viewer", path: "/", answers: { "GET /api/v1/session": json(sample.viewer) }, shows: "PostgreSQL port open to the internet" },
  { view: "home without organisation", path: "/", answers: { "GET /api/v1/session": json(sample.withoutOrganization) }, shows: "You are not a member of any organisation." },
  { view: "account", path: "/profile", shows: "Single-key shortcuts" },
  {
    view: "account changed",
    path: "/profile",
    answers: { "PUT /api/v1/account/password": json(sample.operator) },
    act: async (page) => {
      await page.getByLabel("Current password").fill("the old password");
      await page.getByLabel("New password", { exact: true }).fill("a new long password");
      await page.getByLabel("Repeat the new password").fill("a new long password");
      await button(page, "Change password").click();
      // Else it would be gone before every width has been looked at.
      await page.getByText("Your password has been changed").hover();
    },
    shows: "Your password has been changed",
  },
  { view: "people", path: "/members", shows: "9 people." },
  { view: "people loading", path: "/members", answers: { "GET /api/v1/members": never }, act: (page) => page.waitForTimeout(400), shows: "Everyone who can sign in" },
  { view: "people failed", path: "/members", answers: { "GET /api/v1/members": failed }, shows: "The people could not be loaded" },
  {
    view: "people more failed",
    path: "/members",
    answers: { "GET /api/v1/members": list(sample.people, "next") },
    act: async (page) => {
      await button(page, "Show more people").waitFor();
      await answer(page, { "GET /api/v1/members": failed });
      await button(page, "Show more people").click();
    },
    shows: "More people could not be loaded.",
  },
  { view: "people no permission", path: "/members", answers: { "GET /api/v1/session": json(sample.viewer) }, shows: "You cannot open this page" },
  { view: "add a person", path: "/members", act: (page) => button(page, "Add a person").click(), shows: "This person" },
  { view: "change role", path: "/members", act: (page) => openMemberForm(page, "Change role…"), shows: "Their sessions in this organisation end now" },
  {
    view: "last admin",
    path: "/members",
    answers: { [`PATCH /api/v1/members/${sample.people[1]?.userId ?? ""}`]: problem(409, "last_admin", "No.") },
    act: async (page) => {
      await openMemberForm(page, "Change role…");
      await page.getByRole("radio", { name: "Viewer" }).check();
      await button(page, "Change role").click();
    },
    shows: "is the last active admin of Example Corp",
  },
  { view: "disable a person", path: "/members", act: (page) => openMemberForm(page, "Disable…"), shows: "2 API keys" },
  { view: "API keys", path: "/api-keys", shows: "3 API keys." },
  { view: "API keys empty", path: "/api-keys", answers: { "GET /api/v1/api-keys": list([]) }, shows: "No API keys yet" },
  { view: "create an API key", path: "/api-keys", act: (page) => button(page, "Create an API key").click(), shows: "Choose the lowest role" },
  {
    view: "a new API key",
    path: "/api-keys",
    answers: { "POST /api/v1/api-keys": json({ apiKey: sample.keys[0], secret: "qtn_sample-key-that-is-not-a-real-secret-012345" }, 201) },
    act: async (page) => {
      await button(page, "Create an API key").click();
      await page.getByLabel("Name").fill("CI import");
      await button(page, "Create the key").click();
    },
    shows: "I have stored the key",
  },
  { view: "revoke an API key", path: "/api-keys", act: (page) => page.getByRole("button", { name: "Revoke CI import" }).click(), shows: "lose access at once" },
  { view: "audit log", path: "/audit-log", shows: "40 events." },
  { view: "audit log more", path: "/audit-log", answers: { "GET /api/v1/audit-events": list(sample.events, "next") }, shows: "The first 40 events." },
  { view: "audit log panel", path: `/audit-log?event=${sample.events[5]?.id ?? ""}`, shows: "The server log has the same ID." },
  { view: "audit log ledger key", path: `/audit-log?event=${sample.events[12]?.id ?? ""}`, shows: "Old key" },
  { view: "audit log policy", path: `/audit-log?event=${sample.events[14]?.id ?? ""}`, shows: "Vantage points in a run" },
  { view: "audit log no match", path: "/audit-log?action=api_key.revoked&from=2026-12-01", answers: { "GET /api/v1/audit-events": list([]) }, shows: "No event matches these filters" },
  {
    view: "audit log refused",
    path: "/audit-log?action=nonsense&from=2026-02-31",
    answers: { "GET /api/v1/audit-events": problem(422, "validation_failed", "No.", [{ field: "action", message: "Unknown action." }]) },
    shows: "These filters cannot be used",
  },
  { view: "audit log partial", path: "/audit-log", answers: { "GET /api/v1/members": failed }, shows: "you cannot filter them by person" },
  { view: "organisations", path: "/organizations", shows: "3 organisations." },
  { view: "create an organisation", path: "/organizations", act: (page) => button(page, "Create an organisation").click(), shows: "You become its first admin." },
  { view: "not found", path: "/nowhere", shows: "Page not found" },
  {
    view: "palette",
    path: "/members",
    act: async (page) => {
      // The key does nothing before the application is there.
      await page.getByText("9 people.").waitFor();
      await page.keyboard.press("Control+K");
      await expect(page.getByRole("combobox", { name: "Type a page, a case or an action" })).toBeFocused();
    },
    shows: "Switch to Laboratory for Applied Measurement and Verification",
  },
  {
    view: "shortcuts",
    path: "/audit-log",
    act: async (page) => {
      await page.getByText("40 events.").waitFor();
      await page.keyboard.press("?");
    },
    shows: "Filter this list",
  },
  {
    view: "account menu",
    path: "/members",
    act: (page) => page.getByRole("button", { name: "Account of Daniel Okafor" }).click(),
    shows: "Sign out",
  },
  {
    view: "navigation",
    path: "/members",
    act: async (page) => {
      await page.setViewportSize({ width: 375, height: 812 });
      await page.getByRole("button", { name: "Menu" }).click();
    },
    shows: "Settings",
  },
];

const cases = new CaseAnswers(fewCases);

/** Answers what no condition says: with the invented server of phases 2 to 4, and never with the real one. */
const answerRest = (page: Page) =>
  page.route(/\/(api\/|readyz)/, async (route) => {
    const { pathname, searchParams } = new URL(route.request().url());
    if (route.request().method() === "GET") await reply(route, answerFrom(cases, pathname.replace("/api/v1", ""), searchParams));
    else await route.abort();
  });

async function answer(page: Page, answers: Readonly<Record<string, Answer>>): Promise<void> {
  for (const [name, reply] of Object.entries(answers)) {
    const [method, path] = name.split(" ");
    await page.route(
      (url) => url.pathname === path,
      (route) => (route.request().method() === method ? reply(route) : route.fallback()),
    );
  }
}

for (const { view, path, answers = {}, act, shows } of conditions) {
  test(view, async ({ context, page, baseURL }) => {
    const problems: string[] = [];
    await watch(context, problems);
    await answerRest(page);
    await answer(page, { ...healthy, ...answers });
    await page.goto(`${baseURL ?? ""}${path}`);
    await act?.(page);
    await expect(page.getByText(shows).first()).toBeVisible();
    await inspect(page, view);
    expect(problems, "errors and violations of the policy").toEqual([]);
  });
}

test("a link to an event far down the list brings its row into sight, and then leaves the page to the person", async ({ page, baseURL }) => {
  await answerRest(page);
  await answer(page, healthy);
  const event = sample.events[37];
  for (const width of [1440, 1024]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`${baseURL ?? ""}/audit-log?event=${event?.id ?? ""}`);
    await expect(page.getByRole("complementary", { name: "Selected event" })).toBeVisible();
    const row = page.getByRole("row").filter({ has: page.locator(`[data-event="${event?.id ?? ""}"]`) });
    await expect(row).toBeInViewport({ ratio: 1 });
    await page.evaluate(() => {
      window.scrollTo(0, 0);
    });
    // Coming back to the window loads the list again.
    const loaded = page.waitForResponse(/audit-events/);
    await page.evaluate(() => {
      window.dispatchEvent(new Event("focus"));
    });
    await loaded;
    await expect(row).not.toBeInViewport();
  }
});

test("a time in a table stays on one line, and the table fits", async ({ page, baseURL }) => {
  await answerRest(page);
  await answer(page, healthy);
  const times = page.locator("td time");
  const fitsWithTimesOnOneLine = () =>
    page.getByRole("table").evaluate((table) => {
      const all = [...table.querySelectorAll<HTMLElement>("td time")];
      for (const time of all) time.style.whiteSpace = "nowrap";
      const fits = table.getBoundingClientRect().right <= (table.parentElement?.getBoundingClientRect().right ?? 0) + 0.5;
      for (const time of all) time.style.whiteSpace = "";
      return fits;
    });
  for (const path of ["/members", "/audit-log", "/organizations", "/api-keys"]) {
    await page.goto(`${baseURL ?? ""}${path}`);
    await times.first().waitFor();
    for (const wide of [false, true]) {
      await setWideFont(page, wide);
      // The font of the system can be the wide one.
      const isWide = await hasWideFont(page);
      for (const width of [768, 1024, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        const where = `${path} at ${String(width)} px${isWide ? " in a wide font" : ""}`;
        expect(Math.max(...(await lines(times))), `lines of a time on ${where}`).toBe(1);
        expect(await fitsWithTimesOnOneLine(), `${where} fits with every time on one line`).toBe(true);
      }
    }
  }
});

test("the times leave the names of the API keys their room at 768 px in a wide font", async ({ page, baseURL }) => {
  await answerRest(page);
  await answer(page, healthy);
  await page.goto(`${baseURL ?? ""}/api-keys`);
  await page.getByText("3 API keys.").waitFor();
  await setWideFont(page, true);
  await page.setViewportSize({ width: 768, height: 900 });
  // The name, the beginning of the key, and who made it: only the longest address takes two lines.
  expect(await lines(page.getByRole("row").getByRole("cell", { name: /Begins with/ }))).toEqual([4, 3, 3]);
  // A column gets what its longest time needs, and not much more.
  const spare = await page.locator("td:has(time)").evaluateAll((cells) => {
    const range = document.createRange();
    const byColumn = new Map<number, number>();
    for (const cell of cells as HTMLTableCellElement[]) {
      range.selectNodeContents(cell.querySelector("time") ?? cell);
      const { paddingLeft, paddingRight } = getComputedStyle(cell);
      const free = cell.getBoundingClientRect().width - parseFloat(paddingLeft) - parseFloat(paddingRight) - range.getBoundingClientRect().width;
      byColumn.set(cell.cellIndex, Math.min(byColumn.get(cell.cellIndex) ?? Infinity, free));
    }
    return [...byColumn.values()];
  });
  expect(spare).toHaveLength(2);
  expect(Math.max(...spare)).toBeLessThan(12);
});

test("what belongs together stays on one line, and clear of the next, in a wide font", async ({ page, baseURL }) => {
  await answerRest(page);
  await answer(page, healthy);
  const open = async (path: string, shows: string) => {
    await page.goto(`${baseURL ?? ""}${path}`);
    await page.getByText(shows).first().waitFor();
    await setWideFont(page, true);
  };

  // The labels in the panel leave room for the values.
  await open(`/audit-log?event=${sample.events[14]?.id ?? ""}`, "Vantage points in a run");
  const digests = page.getByRole("complementary").getByRole("button", { name: /^[0-9a-f]{8}…/ });
  await expect(digests).toHaveCount(2);
  for (const width of [320, 375, 1024, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await lines(digests), `digests in the panel at ${String(width)} px`).toEqual([1, 1]);
  }

  // Below an event its details begin where the event does.
  await open("/audit-log", "40 events.");
  await page.setViewportSize({ width: 1440, height: 900 });
  const event = page.getByRole("button", { name: "Organisation created" }).first();
  const details = event.locator("xpath=following-sibling::span");
  const [above, below] = [await event.boundingBox(), await details.boundingBox()];
  expect(below?.y).toBeGreaterThan((above?.y ?? 0) + 10);
  expect(below?.x).toBeCloseTo(above?.x ?? 0, 0);

  // The day in the message is not cut in two at its hyphens, and the two fields stay equally wide.
  await open("/audit-log?from=2026-02-31", "Write a day that exists");
  for (const width of [320, 768, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await lines(page.getByText("2026-12-24", { exact: true })), `the example of a day at ${String(width)} px`).toEqual([1]);
    const [from, to] = [await page.getByLabel("From").boundingBox(), await page.getByLabel("To", { exact: true }).boundingBox()];
    expect(from?.width).toBeCloseTo(to?.width ?? 0, 0);
  }

  // An address that needs two lines breaks after the @.
  for (const path of ["/", "/profile"]) {
    await answer(page, { "GET /api/v1/session": json(path === "/" ? sample.withoutOrganization : sample.operator) });
    await open(path, path === "/" ? "What you can do" : "Session ends");
    await page.setViewportSize({ width: 320, height: 900 });
    const cut = await page.getByRole("main").getByText("daniel.okafor@example.com").evaluate((element) => {
      const range = document.createRange();
      return [...element.childNodes].filter((node) => {
        range.selectNodeContents(node);
        return node.nodeType === Node.TEXT_NODE && new Set([...range.getClientRects()].map(({ top }) => top)).size > 1;
      }).length;
    });
    expect(cut, `parts of the address that are cut on ${path}`).toBe(0);
  }
});

test("every page fits when the browser is set to text of twice the size", async ({ playwright, baseURL }) => {
  // The setting of the person, and not a style of the page: the widths at which the layout changes follow it too.
  const browser = await playwright.chromium.launch({ args: ["--blink-settings=defaultFontSize=32"] });
  const page = await browser.newPage();
  await answerRest(page);
  await answer(page, healthy);
  for (const path of ["/", "/profile", "/members", "/api-keys", "/audit-log", "/organizations"]) {
    await page.goto(`${baseURL ?? ""}${path}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 })).toHaveCSS("font-size", "48px");
    await page.waitForLoadState("networkidle");
    for (const width of [375, 640, 768, 1024, 1440, 1920]) {
      await page.setViewportSize({ width, height: 900 });
      await expectNoSidewaysScroll(page, `${path} with text of 200 %`);
    }
  }
  await browser.close();
});

test("a table that is wider than its card scrolls in it, and nothing of it is cut off", async ({ playwright, baseURL }) => {
  for (const size of [16, 32]) {
    const browser = await playwright.chromium.launch({ args: [`--blink-settings=defaultFontSize=${String(size)}`] });
    const page = await browser.newPage();
    await answerRest(page);
    await answer(page, healthy);
    for (const path of ["/members", "/api-keys", "/audit-log", "/organizations"]) {
      await page.goto(`${baseURL ?? ""}${path}`);
      await page.locator("table time").first().waitFor();
      await setWideFont(page, true);
      for (const width of [768, 1024, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        const cut = await page.locator("table").evaluateAll((tables) =>
          tables.flatMap((table) => {
            const right = table.getBoundingClientRect().right;
            const found: string[] = [];
            for (let around = table.parentElement; around !== null && around.localName !== "main"; around = around.parentElement) {
              const { overflowX } = getComputedStyle(around);
              // What scrolls shows all of it, and the elements around that have nothing to cut off.
              if (overflowX === "auto" || overflowX === "scroll") break;
              if (overflowX !== "visible" && right > around.getBoundingClientRect().right + 1) found.push(around.className);
            }
            return found;
          }),
        );
        expect.soft(cut, `cut off on ${path} at ${String(width)} px with text of ${String((size / 16) * 100)} %`).toEqual([]);
      }
    }
    await browser.close();
  }
});
