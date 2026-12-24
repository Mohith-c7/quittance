import AxeBuilder from "@axe-core/playwright";
import { expect, test, type BrowserContext, type Page } from "@playwright/test";

function required(name: string): string {
  const value = process.env[name];
  if (value === undefined || value === "") throw new Error(`${name} is not set; run scripts/e2e.sh`);
  return value;
}

const baseURL = required("QUITTANCE_E2E_URL");
const setupToken = required("QUITTANCE_E2E_SETUP_TOKEN");
const cookieName = required("QUITTANCE_E2E_COOKIE");

const admin = { name: "Ada Admin", email: "ada@example.com", password: "ada has a long password" };
const member = { name: "Max Member", email: "max@example.com", password: "max has a long password" };

const problems: string[] = [];

/** Records everything that a page of the application must not cause. */
async function watch(context: BrowserContext): Promise<void> {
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

/** Checks the current view for accessibility and that it fits the width of a phone and a tablet. */
async function inspect(page: Page, view: string): Promise<void> {
  const size = page.viewportSize();
  for (const width of [375, 768, 1280]) {
    await page.setViewportSize({ width, height: 800 });
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow, `${view} is too wide at ${String(width)} px`).toBeLessThanOrEqual(0);
    const { violations } = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"])
      .analyze();
    const found = violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.html).join(" | ")}`);
    expect(found, `accessibility of ${view} at ${String(width)} px`).toEqual([]);
  }
  if (size !== null) await page.setViewportSize(size);
}

async function signIn(page: Page, email: string, password: string): Promise<void> {
  await page.getByLabel("Email address").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
}

const open = (page: Page, name: string) =>
  page.getByRole("navigation", { name: "Main" }).getByRole("link", { name }).click();

test("from a new installation to an audited API key", async ({ browser, playwright }) => {
  const adminContext = await browser.newContext({ permissions: ["clipboard-read", "clipboard-write"] });
  await watch(adminContext);
  const page = await adminContext.newPage();

  await test.step("the application is served with a strict policy", async () => {
    const response = await page.goto("/");
    const policy = response?.headers()["content-security-policy"] ?? "";
    expect(policy).toContain("default-src 'none'");
    expect(policy).toContain("script-src 'self'");
    expect(policy).toContain("style-src 'self'");
    expect(policy).not.toContain("unsafe");
  });

  await test.step("setup needs the token and works once", async () => {
    await expect(page.getByRole("heading", { name: "Set up Quittance" })).toBeVisible();
    await inspect(page, "setup");
    await page.getByLabel("Setup token").fill("not-the-token");
    await page.getByLabel("Organisation name").fill("Example Ltd");
    await expect(page.getByLabel("Organisation short name")).toHaveValue("example-ltd");
    await page.getByLabel("Your name").fill(admin.name);
    await page.getByLabel("Email address").fill(admin.email);
    await page.getByLabel("Password", { exact: true }).fill(admin.password);
    await page.getByLabel("Repeat the password").fill(admin.password);
    await page.getByRole("button", { name: "Set up" }).click();
    await expect(page.getByText("The setup token is wrong.")).toBeVisible();
    await expect(page.getByLabel("Setup token")).toBeFocused();
    await page.getByLabel("Setup token").fill(setupToken);
    await page.getByRole("button", { name: "Set up" }).click();

    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
    await expect(page.getByLabel("Email address")).toHaveValue(admin.email);
    await page.goto("/setup");
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  });

  await test.step("the admin signs in", async () => {
    await inspect(page, "sign-in");
    await signIn(page, admin.email, "a wrong password");
    await expect(page.getByRole("alert")).toContainText("password is wrong");
    await signIn(page, admin.email, admin.password);
    await expect(page.getByRole("heading", { name: "Home" })).toBeVisible();
    await expect(page.getByRole("region", { name: "Readiness" }).getByText("Ready", { exact: true })).toBeVisible();
    await expect(page.getByRole("region", { name: "Organisation" })).toContainText("Example Ltd");

    const cookies = await adminContext.cookies();
    expect(cookies.map((c) => c.name)).toEqual([cookieName]);
    expect(cookies[0]).toMatchObject({ httpOnly: true, sameSite: "Lax", secure: cookieName.startsWith("__Host-") });
    expect(await page.evaluate(() => [document.cookie, localStorage.length, sessionStorage.length])).toEqual(["", 0, 0]);

    // A reload keeps the session and gets the token for changes again.
    await page.reload();
    await expect(page.getByRole("heading", { name: "Home" })).toBeVisible();
    await inspect(page, "home");
  });

  const temporaryPassword = await test.step("the admin adds a member", async () => {
    await open(page, "Members");
    await page.getByRole("button", { name: "Add member" }).click();
    const dialog = page.getByRole("dialog");
    await inspect(page, "add a member");
    // The server judges the address, and its answer is shown at the field.
    await dialog.getByLabel("Name").fill(member.name);
    await dialog.getByLabel("Email address").fill("not an address");
    await dialog.getByRole("button", { name: "Add member" }).click();
    await expect(dialog.getByText("Must be an email address.")).toBeVisible();
    await dialog.getByLabel("Email address").fill(member.email);
    await dialog.getByRole("button", { name: "Add member" }).click();
    const password = await dialog.getByLabel("Temporary password").inputValue();
    await dialog.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("row", { name: member.name })).toContainText("Viewer");
    await inspect(page, "members");
    return password;
  });

  await test.step("neither Back nor a reload loses a temporary password that may be in use", async () => {
    await page.route("**/api/v1/members", (route) =>
      route.request().method() === "POST" ? route.abort("connectionreset") : route.fallback(),
    );
    await page.getByRole("button", { name: "Add member" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name").fill("Lou Lost");
    await dialog.getByLabel("Email address").fill("lou@example.com");
    await dialog.getByRole("button", { name: "Add member" }).click();
    const secret = dialog.getByLabel("Temporary password for lou@example.com");
    const password = await secret.inputValue();

    await page.evaluate(() => {
      history.back();
    });
    await expect(dialog.getByText("cannot be shown again")).toBeVisible();
    await inspect(page, "the question before closing");
    const question = page.waitForEvent("dialog");
    await page.evaluate(() => {
      // Later, because the page stands still while the browser asks.
      setTimeout(() => {
        location.reload();
      });
    });
    expect((await question).type()).toBe("beforeunload");
    await (await question).dismiss();
    await expect(secret).toHaveValue(password);
    expect(new URL(page.url()).pathname).toBe("/members");

    await dialog.getByRole("button", { name: "Close and lose the password" }).click();
    await expect(dialog).toBeHidden();
    await page.unroute("**/api/v1/members");
    await page.goBack();
    await expect(page.getByRole("heading", { name: "Home" })).toBeVisible();
    await page.goForward();
    await expect(page.getByRole("row", { name: member.name })).toBeVisible();
  });

  await test.step("the last admin can be neither demoted nor disabled", async () => {
    await page.getByRole("button", { name: `Actions for ${admin.name}` }).click();
    await inspect(page, "menu");
    await page.getByRole("menuitem", { name: "Change role…" }).click();
    await page.getByLabel("Role", { exact: true }).selectOption("viewer");
    await page.getByRole("button", { name: "Change role" }).click();
    await expect(page.getByText("must keep at least one active admin")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toBeHidden();
    await expect(page.getByRole("button", { name: `Actions for ${admin.name}` })).toBeFocused();
    await page.keyboard.press("Enter");
    await page.getByRole("menuitem", { name: "Disable…" }).click();
    await page.getByRole("button", { name: "Disable" }).click();
    await expect(page.getByRole("alert")).toContainText("must keep at least one active admin");
    await page.getByRole("button", { name: "Cancel" }).click();
  });

  await test.step("the member must replace the temporary password and then sees only what a viewer may", async () => {
    const context = await browser.newContext();
    await watch(context);
    const memberPage = await context.newPage();
    await memberPage.goto("/members");
    await signIn(memberPage, member.email, temporaryPassword);
    await expect(memberPage.getByRole("heading", { name: "Choose a new password" })).toBeVisible();
    await memberPage.goto("/members");
    await expect(memberPage.getByRole("heading", { name: "Choose a new password" })).toBeVisible();
    // The server insists on it too, not only the application.
    expect((await context.request.get("/api/v1/members")).status()).toBe(403);
    await inspect(memberPage, "forced password change");

    await memberPage.getByLabel("Temporary password").fill(temporaryPassword);
    await memberPage.getByLabel("New password", { exact: true }).fill("short");
    await memberPage.getByLabel("Repeat the new password").fill("short");
    await memberPage.getByRole("button", { name: "Change password" }).click();
    await expect(memberPage.getByText("Must have 12 to 256 characters.")).toBeVisible();
    await memberPage.getByLabel("New password", { exact: true }).fill(member.password);
    await memberPage.getByLabel("Repeat the new password").fill(member.password);
    await memberPage.getByRole("button", { name: "Change password" }).click();

    await expect(memberPage.getByRole("heading", { name: "Home" })).toBeVisible();
    await expect(memberPage.getByRole("navigation", { name: "Main" }).getByRole("link")).toHaveText(["Home"]);
    await memberPage.goto("/members");
    await expect(memberPage.getByRole("heading", { name: "No access" })).toBeVisible();
    await inspect(memberPage, "no access");
    await memberPage.getByRole("button", { name: "Sign out" }).click();
    await expect(memberPage.getByRole("heading", { name: "Sign in" })).toBeVisible();
    expect(await context.cookies()).toEqual([]);
    await context.close();
  });

  // Without cookies, as a program would call.
  const program = await playwright.request.newContext({ baseURL });
  const callWith = async (secret: string) => {
    const response = await program.get("/api/v1/members", { headers: { Authorization: `Bearer ${secret}` } });
    return { status: response.status(), text: await response.text() };
  };

  const secret = await test.step("the admin creates an API key that works", async () => {
    await open(page, "API keys");
    await expect(page.getByText("There are no API keys yet.")).toBeVisible();
    await page.getByRole("button", { name: "Create API key" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name").fill("CI import");
    await dialog.getByLabel("Role").selectOption("admin");
    await dialog.getByRole("button", { name: "Create" }).click();
    const value = await dialog.getByLabel("Secret").inputValue();
    expect(value).toMatch(/^qtn_/);
    await inspect(page, "a new API key");
    await dialog.getByRole("button", { name: "Copy" }).click();
    await expect(dialog.getByText("Copied to the clipboard.")).toBeVisible();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(value);
    await dialog.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("row", { name: "CI import" })).toContainText("Active");
    expect(await page.content()).not.toContain(value);

    const answer = await callWith(value);
    expect(answer.status).toBe(200);
    expect(answer.text).toContain(member.email);
    return value;
  });

  await test.step("the key is rejected once it is revoked", async () => {
    await page.reload();
    await inspect(page, "API keys");
    await page.getByRole("button", { name: "Revoke CI import" }).click();
    await inspect(page, "revoke an API key");
    await page.getByRole("dialog").getByRole("button", { name: "Revoke" }).click();
    await expect(page.getByRole("row", { name: "CI import" })).toContainText("Revoked");
    const answer = await callWith(secret);
    expect(answer.status).toBe(401);
    expect(answer.text).toContain("unauthenticated");
    await program.dispose();
  });

  await test.step("the audit log shows it", async () => {
    await open(page, "Audit log");
    const events = page.getByRole("table", { name: "Audit events" });
    for (const [event, by, concerns] of [
      ["Installation set up", "", "Example Ltd"],
      ["Member added", admin.email, member.email],
      ["Password changed", member.email, member.email],
      ["API key created", admin.email, "CI import"],
      ["API key revoked", admin.email, "CI import"],
    ] as const) {
      const row = events.getByRole("row").filter({ has: page.getByRole("cell", { name: event, exact: true }) });
      await expect(row).toHaveCount(1);
      await expect(row).toContainText(by);
      await expect(row).toContainText(concerns);
    }
    await inspect(page, "audit log");
    await page.getByLabel("Event", { exact: true }).selectOption("API key revoked");
    await page.getByLabel("Caused by").selectOption({ label: `${admin.name} (${admin.email})` });
    await page.getByRole("button", { name: "Apply" }).click();
    await expect(events.getByRole("row")).toHaveCount(2); // One is the header.
    await page.goto("/audit-log?action=nonsense");
    await expect(page.getByText("Unknown action.")).toBeVisible();
  });

  await test.step("the operator creates an organisation and switches to it", async () => {
    await open(page, "Organisations");
    await page.getByRole("button", { name: "Create organisation" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name", { exact: true }).fill("Second Ltd");
    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(page.getByRole("row", { name: "Second Ltd" })).toBeVisible();
    await inspect(page, "organisations");
    await open(page, "Members");
    await expect(page.getByRole("row", { name: member.name })).toBeVisible();
    await page.getByRole("button", { name: /^Switch organisation. Now: Example Ltd/ }).click();
    await page.getByRole("menuitemradio", { name: "Second Ltd" }).click();
    await expect(page.getByRole("button", { name: /^Switch organisation. Now: Second Ltd/ })).toBeVisible();
    await expect(page.getByRole("row", { name: admin.name })).toBeVisible();
    await expect(page.getByRole("row", { name: member.name })).toHaveCount(0);
  });

  await test.step("the menu gives access to every page on a phone", async () => {
    await page.setViewportSize({ width: 375, height: 800 });
    await page.getByRole("button", { name: "Menu" }).click();
    await inspect(page, "navigation");
    await page.setViewportSize({ width: 375, height: 800 });
    await page.getByRole("link", { name: admin.email }).click();
    await expect(page.getByRole("heading", { name: "Profile" })).toBeVisible();
    await expect(page.getByRole("navigation", { name: "Main" })).toBeHidden();
    await inspect(page, "profile");
  });

  await test.step("a session that the server has ended leads to sign-in", async () => {
    await adminContext.clearCookies();
    await page.getByRole("button", { name: "Menu" }).click();
    await page.getByRole("link", { name: "Members" }).click();
    await expect(page.getByText("Your session has ended. Sign in again.")).toBeVisible();
  });

  await test.step("no page violated the policy or logged an error", async () => {
    expect(problems).toEqual([]);
    // That would mean nothing if violations went unnoticed, so cause one.
    await page.evaluate(() => {
      document.head.append(Object.assign(document.createElement("style"), { textContent: "body { color: red }" }));
    });
    await expect.poll(() => problems.join("\n")).toContain("Content-Security-Policy: style-src-elem blocked inline");
  });
  await adminContext.close();
});
