import { expect, test, type Locator, type Page } from "@playwright/test";

import { inspect, watch } from "./inspect";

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

async function signIn(page: Page, email: string, password: string): Promise<void> {
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
}

/** Presses Tab until something has the focus, as a person without a mouse does. */
async function tabTo(page: Page, target: Locator): Promise<void> {
  for (let i = 0; i < 40; i++) {
    if (await target.evaluate((element) => element === document.activeElement)) return;
    await page.keyboard.press("Tab");
  }
  throw new Error(`Tab does not reach ${String(target)}`);
}

/** Types into a field that Tab reaches. */
async function typeInto(page: Page, field: Locator, text: string): Promise<void> {
  await tabTo(page, field);
  await page.keyboard.type(text);
}

const open = async (page: Page, name: string) => {
  await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name }).click();
  await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
};

const chooseInAccountMenu = async (page: Page, person: string, name: string) => {
  await page.getByRole("button", { name: `Account of ${person}` }).click();
  await page.getByRole("menuitem", { name }).click();
};

test("from a new installation to an audited API key", async ({ browser, playwright }) => {
  const adminContext = await browser.newContext({ permissions: ["clipboard-read", "clipboard-write"] });
  await watch(adminContext, problems);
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
    await page.getByLabel("Email").fill(admin.email);
    await page.getByLabel("Password", { exact: true }).fill(admin.password);
    await page.getByLabel("Repeat the password").fill(admin.password);
    await page.getByRole("button", { name: "Set up and sign in" }).click();
    await expect(page.getByText("The setup token is not right.")).toBeVisible();
    await expect(page.getByLabel("Setup token")).toBeFocused();
    await page.getByLabel("Setup token").fill(setupToken);
    await page.getByRole("button", { name: "Set up and sign in" }).click();

    // Whoever has just chosen the password is signed in with it.
    // The work begins with the overview, which says what comes before the first case.
    await expect(page.getByRole("heading", { level: 1, name: "Overview" })).toBeVisible();
    const steps = page.getByRole("list", { name: "First steps" }).getByRole("listitem");
    await expect(steps).toHaveCount(3);
    await expect(steps.nth(0).getByRole("link", { name: "Add a domain" })).toBeVisible();
    // The server has one vantage point of its own, and the policy that a new organisation gets wants two.
    await expect(steps.nth(1)).toContainText("One vantage point can take part now, and 2 must agree.");
    await expect(steps.nth(1).getByRole("link", { name: "Add a vantage point" })).toBeVisible();
    await expect(steps.nth(2)).toContainText("so the domain comes first");
    await inspect(page, "first steps");
    await chooseInAccountMenu(page, admin.name, "Sign out");
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
    await page.goto("/setup");
    await expect(page.getByRole("heading", { name: "Quittance is set up" })).toBeVisible();
    await inspect(page, "setup is closed");
    await page.getByRole("link", { name: "Go to sign-in" }).click();
  });

  await test.step("the admin signs in with the keyboard alone, and only then gets the application", async () => {
    const scripts: string[] = [];
    page.on("request", (request) => {
      if (request.resourceType() === "script") scripts.push(new URL(request.url()).pathname);
    });
    await page.goto("/audit-log?action=setup.completed");
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
    await inspect(page, "sign-in");
    expect(scripts.filter((path) => path.includes("Pages"))).toEqual([]);
    await typeInto(page, page.getByLabel("Email"), admin.email);
    await typeInto(page, page.getByLabel("Password"), "a wrong password");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("alert")).toHaveText("The email or password is not right.");
    await page.keyboard.press("Control+A");
    await page.keyboard.type(admin.password);
    await page.keyboard.press("Enter");
    // Back at the address that was asked for, with its filter.
    await expect(page.getByRole("heading", { name: "Audit log" })).toBeVisible();
    await expect(page.getByText("1 event.", { exact: true })).toBeVisible();
    expect(scripts.filter((path) => path.includes("Pages"))).toHaveLength(1);
    await expect(page.getByRole("banner")).toContainText("Example Ltd");

    const cookies = await adminContext.cookies();
    expect(cookies.map((c) => c.name)).toEqual([cookieName]);
    expect(cookies[0]).toMatchObject({ httpOnly: true, sameSite: "Lax", secure: cookieName.startsWith("__Host-") });
    expect(await page.evaluate(() => [document.cookie, localStorage.length, sessionStorage.length])).toEqual(["", 0, 0]);

    // A reload keeps the session and gets the token for changes again.
    await page.reload();
    await expect(page.getByText("1 event.", { exact: true })).toBeVisible();
  });

  const temporaryPassword = await test.step("the admin adds a member with the keyboard alone", async () => {
    await page.keyboard.press("Control+K");
    await inspect(page, "palette");
    await page.keyboard.type("add a person");
    await page.keyboard.press("Enter");
    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText("Add a person");
    await inspect(page, "add a person");
    // The server judges the address, and its answer is shown at the field.
    await typeInto(page, dialog.getByLabel("Name"), member.name);
    await typeInto(page, dialog.getByLabel("Email"), "not an address");
    await page.keyboard.press("Control+Enter");
    await expect(dialog.getByText("Must be an email address.")).toBeVisible();
    await expect(dialog.getByLabel("Email")).toBeFocused();
    await page.keyboard.press("Control+A");
    await page.keyboard.type(member.email);
    await tabTo(page, dialog.getByRole("radio", { name: "Viewer" }));
    await page.keyboard.press("ArrowDown");
    await expect(dialog.getByRole("radio", { name: "Analyst" })).toBeChecked();
    await page.keyboard.press("ArrowUp");
    await tabTo(page, dialog.getByRole("button", { name: "Add the person" }));
    await page.keyboard.press("Enter");
    const password = (await dialog.getByLabel("Temporary password", { exact: true }).textContent()) ?? "";
    expect(password).toHaveLength(24);
    await tabTo(page, dialog.getByLabel("I have stored the password or passed it on"));
    await page.keyboard.press("Space");
    await tabTo(page, dialog.getByRole("button", { name: "Done" }));
    await page.keyboard.press("Enter");
    await expect(dialog).toBeHidden();
    await expect(page.getByRole("row", { name: member.name })).toContainText("Viewer");
    await inspect(page, "people");
    return password;
  });

  await test.step("neither Back nor a reload loses a temporary password that may be in use", async () => {
    await page.route("**/api/v1/members", (route) =>
      route.request().method() === "POST" ? route.abort("connectionreset") : route.fallback(),
    );
    await page.getByRole("button", { name: "Add a person" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name").fill("Lou Lost");
    await dialog.getByLabel("Email").fill("lou@example.com");
    await dialog.getByRole("button", { name: "Add the person" }).click();
    const secret = dialog.getByLabel("Temporary password for lou@example.com");
    const password = (await secret.textContent()) ?? "";
    expect(password).toHaveLength(24);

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
    await expect(secret).toHaveText(password);
    expect(new URL(page.url()).pathname).toBe("/members");

    await dialog.getByRole("button", { name: "Close and lose the password" }).click();
    await expect(dialog).toBeHidden();
    await page.unroute("**/api/v1/members");
    await page.goBack();
    await expect(page.getByRole("heading", { level: 1, name: "Audit log" })).toBeVisible();
    await page.goForward();
    await expect(page.getByRole("row", { name: member.name })).toBeVisible();
  });

  await test.step("the last admin can be neither demoted nor disabled", async () => {
    await page.getByRole("button", { name: `Actions for ${admin.name}` }).click();
    await inspect(page, "menu");
    await page.getByRole("menuitem", { name: "Change role…" }).click();
    await page.getByRole("radio", { name: "Viewer" }).check();
    await page.getByRole("button", { name: "Change role" }).click();
    await expect(page.getByText(`${admin.name} is the last active admin of Example Ltd`)).toBeVisible();
    await inspect(page, "change a role");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toBeHidden();
    await expect(page.getByRole("button", { name: `Actions for ${admin.name}` })).toBeFocused();
    await page.keyboard.press("Enter");
    await page.getByRole("menuitem", { name: "Disable…" }).click();
    await page.getByRole("button", { name: "Disable" }).click();
    await expect(page.getByRole("alert")).toContainText("is the last active admin of Example Ltd");
    await page.getByRole("button", { name: "Cancel" }).click();
  });

  await test.step("the member must replace the temporary password and then sees only what a viewer may", async () => {
    const context = await browser.newContext();
    await watch(context, problems);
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

    await expect(memberPage.getByRole("heading", { level: 1, name: "Overview" })).toBeVisible();
    await expect(memberPage.getByText("Analysts, approvers and admins can add findings.")).toBeVisible();
    // What every member may read (docs/security/permissions.md), and nothing else.
    const destinations = memberPage.getByRole("navigation", { name: "Main" }).getByRole("link");
    // The link to the cases has the number of the view "Your move" beside its name.
    await expect(destinations).toHaveText(["Overview", /^Cases\d*$/, "Domains", "Vantage points", "Ledger", "Keys and checkpoints", "Policy"]);
    await expect(memberPage.getByRole("region", { name: "Server" })).toHaveCount(0);
    await inspect(memberPage, "first steps of a viewer");
    await destinations.filter({ hasText: "Ledger" }).click();
    await expect(memberPage.getByRole("heading", { name: "Ledger", level: 1 })).toBeVisible();
    await expect(memberPage.getByRole("contentinfo")).toContainText("Ledger head #");
    await inspect(memberPage, "ledger of a viewer");
    await destinations.filter({ hasText: "Policy" }).click();
    await expect(memberPage.getByRole("heading", { name: "Policy", level: 1 })).toBeVisible();
    await expect(memberPage.getByText("Only an admin can change the policy.")).toBeVisible();
    await expect(memberPage.getByRole("link", { name: "Change the policy" })).toHaveCount(0);
    await inspect(memberPage, "policy of a viewer");
    await memberPage.goto("/members");
    await expect(memberPage.getByText("You cannot open this page")).toBeVisible();
    await inspect(memberPage, "no permission");
    await chooseInAccountMenu(memberPage, member.name, "Sign out");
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
    await expect(page.getByText("No API keys yet")).toBeVisible();
    await page.getByRole("button", { name: "Create an API key" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name").fill("CI import");
    await dialog.getByRole("radio", { name: "Admin" }).check();
    await dialog.getByRole("button", { name: "Create the key" }).click();
    const value = (await dialog.getByLabel("API key", { exact: true }).textContent()) ?? "";
    expect(value).toMatch(/^qtn_/);
    await inspect(page, "a new API key");
    await dialog.getByRole("button", { name: "Copy API key" }).click();
    await expect(dialog.getByRole("button", { name: "Copied API key" })).toBeVisible();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(value);
    // Neither Escape nor a click outside loses it.
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await page.mouse.click(5, 5);
    await expect(dialog.getByText(value)).toBeVisible();
    await dialog.getByLabel("I have stored the key").check();
    await dialog.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("row", { name: "CI import" })).toContainText("Active");
    // The list shows how the key begins, as the server stores it, and not one character more.
    await expect(page.getByRole("row", { name: "CI import" })).toContainText(value.slice(0, 12));
    expect(await page.content()).not.toContain(value.slice(0, 13));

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
    await page.getByRole("dialog").getByRole("button", { name: "Revoke the key" }).click();
    await expect(page.getByRole("row", { name: "CI import" })).toContainText("Revoked");
    const answer = await callWith(secret);
    expect(answer.status).toBe(401);
    expect(answer.text).toContain("unauthenticated");
    await program.dispose();
  });

  await test.step("the audit log shows it", async () => {
    await open(page, "Audit log");
    const events = page.getByRole("table", { name: "Events" });
    for (const [event, by, concerns] of [
      ["Installation set up", "", "Example Ltd"],
      ["Person added", admin.email, member.email],
      ["Password changed", member.email, member.email],
      ["API key created", admin.email, "CI import"],
      ["API key revoked", admin.email, "CI import"],
    ] as const) {
      const row = events.getByRole("row").filter({ has: page.getByRole("button", { name: event, exact: true }) });
      await expect(row).toHaveCount(1);
      await expect(row).toContainText(by);
      await expect(row).toContainText(concerns);
    }
    await inspect(page, "audit log");

    // The same with the keyboard: a filter, a row, its panel, the next one, and back.
    const total = await events.getByRole("row").count();
    await page.keyboard.press("j");
    await page.keyboard.press("Enter");
    const panel = page.getByRole("complementary", { name: "Selected event" });
    await expect(panel.getByRole("heading", { name: "API key revoked" })).toBeVisible();
    await expect(panel).toContainText(`Begins with${secret.slice(0, 12)}`);
    expect(await page.content()).not.toContain(secret.slice(0, 13));
    await page.keyboard.press("j");
    await expect(panel.getByRole("heading", { name: "API key created" })).toBeVisible();
    await inspect(page, "an event");
    const link = page.url();
    await page.reload();
    await expect(panel.getByRole("heading", { name: "API key created" })).toBeVisible();
    expect(page.url()).toBe(link);
    await page.keyboard.press("Escape");
    await expect(panel).toBeHidden();
    await expect(events.getByRole("button", { name: "API key created" })).toBeFocused();

    await page.getByLabel("Event", { exact: true }).selectOption("API key revoked");
    await page.getByLabel("Person", { exact: true }).selectOption({ label: `${admin.name} (${admin.email})` });
    await expect(events.getByRole("row")).toHaveCount(2); // One is the header.
    await page.goBack();
    await page.goBack();
    await expect(events.getByRole("row")).toHaveCount(total);
    await page.goto("/audit-log?action=nonsense");
    await expect(page.getByText("These filters cannot be used")).toBeVisible();
  });

  await test.step("the operator creates an organisation and switches to it", async () => {
    await open(page, "Organisations");
    await page.getByRole("button", { name: "Create an organisation" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name", { exact: true }).fill("Second Ltd");
    await dialog.getByRole("button", { name: "Create the organisation" }).click();
    await expect(page.getByRole("row", { name: "Second Ltd" })).toBeVisible();
    await expect(page.getByRole("region", { name: "Server" }).getByText("Ready", { exact: true })).toBeVisible();
    await inspect(page, "organisations");
    await open(page, "People");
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
    await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Audit log" }).click();
    await expect(page.getByRole("navigation", { name: "Main" })).toBeHidden();
    await expect(page.getByRole("heading", { name: "Audit log" })).toBeVisible();
    await chooseInAccountMenu(page, admin.name, "Your account");
    await expect(page.getByRole("heading", { name: "Your account" })).toBeVisible();
    await inspect(page, "your account");
  });

  await test.step("a chosen theme is there before the application is", async () => {
    await page.emulateMedia({ colorScheme: "light" });
    await page.getByRole("radio", { name: "Dark" }).check();
    await page.route("**/assets/*.js", (route) => route.abort());
    await page.reload();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await page.unroute("**/assets/*.js");
    await page.reload();
    await page.getByRole("radio", { name: "System" }).check();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    expect(await page.evaluate(() => localStorage.length)).toBe(0);
  });

  await test.step("the gallery of components is not a part of the product", async () => {
    for (const address of ["/gallery", "/gallery/", "/gallery/index.html", "/gallery.html"]) {
      await page.goto(address);
      await expect(page.getByRole("heading", { name: "Page not found" })).toBeVisible();
    }
    await inspect(page, "page not found");
    expect((await page.request.get("/assets/gallery.js")).status()).toBe(404);
  });

  await test.step("a session that the server has ended leads to sign-in", async () => {
    await adminContext.clearCookies();
    await page.getByRole("button", { name: "Menu" }).click();
    await page.getByRole("link", { name: "People" }).click();
    await expect(page.getByText("Your session ended.")).toBeVisible();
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
