import { expect, test, type Page, type Route } from "@playwright/test";

import { expectNoSidewaysScroll, inspect, watch } from "./inspect";
import * as sample from "./sample";

/*
 * Every screen in every condition of docs/design/DESIGN.md, 6.13, also those that a healthy server with little data
 * does not show. The page and its policy come from the real server; the answers to the page's questions come from
 * e2e/sample.ts. The journey in e2e/journey.spec.ts has the real answers.
 */

type Answer = (route: Route) => Promise<void>;

const json =
  (body: unknown, status = 200): Answer =>
  (route) =>
    route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

const problem = (status: number, code: string, detail: string, errors?: { field: string; message: string }[]): Answer =>
  (route) =>
    route.fulfill({
      status,
      contentType: "application/problem+json",
      headers: status === 429 ? { "Retry-After": "240" } : {},
      body: JSON.stringify({ type: "about:blank", title: "Problem", status, code, detail, requestId: "01a288f0-77c1-7b1c-9a50-2d7a7c1f0e9b", errors }),
    });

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
      await page.getByRole("combobox", { name: "Settings page" }).or(page.getByRole("link", { name: "People" })).first().waitFor();
      await page.keyboard.press("Control+K");
      await page.keyboard.type("people");
      await page.keyboard.press("Enter");
    },
    shows: "Your session ended.",
  },
  { view: "forced password", path: "/", answers: { "GET /api/v1/session": json(sample.temporary) }, shows: "Choose a new password" },
  { view: "home operator", path: "/", shows: "Ready" },
  { view: "home not ready", path: "/", answers: { "GET /readyz": json(sample.notReady, 503), "GET /api/v1/meta": failed }, shows: "Not ready" },
  { view: "home viewer", path: "/", answers: { "GET /api/v1/session": json(sample.viewer) }, shows: "Your role opens no other page" },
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
    answers: { "POST /api/v1/api-keys": json({ apiKey: sample.keys[0], secret: "sample-key-that-is-not-a-real-secret-0123456789" }, 201) },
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
      await expect(page.getByRole("combobox", { name: "Type a page or an action" })).toBeFocused();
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
    // Without this an answer that is missing above would come from the real server.
    await page.route(/\/(api\/|readyz)/, (route) => route.abort());
    await answer(page, { ...healthy, ...answers });
    await page.goto(`${baseURL ?? ""}${path}`);
    await act?.(page);
    await expect(page.getByText(shows).first()).toBeVisible();
    await inspect(page, view);
    expect(problems, "errors and violations of the policy").toEqual([]);
  });
}

test("a link to an event far down the list brings its row into sight, and then leaves the page to the person", async ({ page, baseURL }) => {
  await page.route(/\/(api\/|readyz)/, (route) => route.abort());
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

test("every page fits when the browser is set to text of twice the size", async ({ playwright, baseURL }) => {
  // The setting of the person, and not a style of the page: the widths at which the layout changes follow it too.
  const browser = await playwright.chromium.launch({ args: ["--blink-settings=defaultFontSize=32"] });
  const page = await browser.newPage();
  await page.route(/\/(api\/|readyz)/, (route) => route.abort());
  await answer(page, healthy);
  for (const path of ["/", "/profile", "/members", "/api-keys", "/audit-log", "/organizations"]) {
    await page.goto(`${baseURL ?? ""}${path}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 })).toHaveCSS("font-size", "44px");
    await page.waitForLoadState("networkidle");
    for (const width of [640, 768, 1024, 1440, 1920]) {
      await page.setViewportSize({ width, height: 900 });
      await expectNoSidewaysScroll(page, `${path} with text of 200 %`);
    }
  }
  await browser.close();
});
