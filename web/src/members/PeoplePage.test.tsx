import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";

import { adminSession, internalError, json, leftBehind, member, never, problem, renderApp, type Routes } from "../test/server";

const page = json({ items: [member] });
const start = (routes: Routes = {}) => renderApp("/members", { "GET /api/v1/members": page, ...routes });
const row = async (name: string) => within(await screen.findByRole("row", { name: new RegExp(name) }));

async function openAction(name: string) {
  await userEvent.click(await screen.findByRole("button", { name: "Actions for Bo" }));
  await userEvent.click(await screen.findByRole("menuitem", { name }));
  return within(await screen.findByRole("dialog"));
}

async function add(kind: "new" | "existing") {
  await userEvent.click(await screen.findByRole("button", { name: "Add a person" }));
  const dialog = within(screen.getByRole("dialog", { name: "Add a person" }));
  await userEvent.selectOptions(dialog.getByLabelText("This person"), kind);
  if (kind === "new") await userEvent.type(dialog.getByLabelText("Name"), "Bo");
  await userEvent.type(dialog.getByLabelText("Email"), "bo@example.com");
  await userEvent.click(dialog.getByRole("radio", { name: "Analyst" }));
  await userEvent.click(dialog.getByRole("button", { name: "Add the person" }));
  return dialog;
}

test("shows that the people are loading", async () => {
  start({ "GET /api/v1/members": never });
  expect((await screen.findByText("Loading people…")).closest("[role=status]")).not.toBeNull();
});

test("lists members with their role and state, and loads further pages on request", async () => {
  const cy = { ...member, userId: "d0000000-0000-7000-8000-000000000005", displayName: "Cy", disabledAt: "2026-12-20T10:00:00Z" };
  const { routes, sent } = start({ "GET /api/v1/members": json({ items: [member], nextCursor: "page-2" }) });
  expect((await row("Bo")).getByText("Active")).toBeTruthy();
  expect((await row("Bo")).getAllByText("Viewer")).toHaveLength(1);

  routes["GET /api/v1/members"] = internalError;
  await userEvent.click(screen.getByRole("button", { name: "Show more people" }));
  // What is there already stays.
  await screen.findByRole("alert");
  expect(await row("Bo")).toBeTruthy();

  routes["GET /api/v1/members"] = json({ items: [cy] });
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect((await row("Cy")).getByText("Disabled")).toBeTruthy();
  expect(sent.at(-1)?.url.search).toBe("?limit=100&cursor=page-2");
  expect(screen.queryByRole("button", { name: "Show more people" })).toBeNull();
});

test("says that there is nobody", async () => {
  start({ "GET /api/v1/members": json({ items: [] }) });
  await screen.findByText("Nobody is here yet");
});

test("explains that the people could not be loaded, and tries again", async () => {
  const { routes } = start({ "GET /api/v1/members": internalError });
  expect((await screen.findByRole("alert")).textContent).toContain("The people could not be loaded");
  routes["GET /api/v1/members"] = page;
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  await row("Bo");
  expect(screen.queryByRole("alert")).toBeNull();
});

test("adds a new person and shows the temporary password once", async () => {
  const { sent, client } = start({ "POST /api/v1/members": json({ ...member, role: "analyst" }, 201) });
  const user = userEvent.setup();
  await add("new");
  const created = within(await screen.findByRole("dialog", { name: "Bo has been added" }));
  const password = created.getByLabelText("Temporary password").textContent;
  expect(password).toMatch(/^[a-z2-9-]{24}$/);
  const request = sent.find((r) => r.route === "POST /api/v1/members");
  expect(request).toMatchObject({
    csrf: adminSession.csrfToken,
    body: { email: "bo@example.com", role: "analyst", displayName: "Bo", temporaryPassword: password },
  });

  // DESIGN.md, 5.1: that word is for closed_verified alone, and it would not say what to do.
  expect(screen.getByRole("dialog").textContent).toContain("in person or by phone, not by email");
  expect(screen.getByRole("dialog").textContent).not.toMatch(/\b(safe|secure)/i);

  // Escape must not lose it.
  await user.keyboard("{Escape}");
  expect(screen.getByRole("dialog")).toBeTruthy();
  await user.click(created.getByRole("button", { name: "Copy temporary password" }));
  await created.findByText("Copied to the clipboard.");
  expect(await navigator.clipboard.readText()).toBe(password);
  await user.click(created.getByRole("button", { name: "Done" }));
  expect(screen.getByRole("dialog")).toBeTruthy();
  await user.click(created.getByLabelText("I have stored the password or passed it on"));
  await user.click(created.getByRole("button", { name: "Done" }));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(password).not.toBe("");
  expect(leftBehind(client)).not.toContain(password);
  expect(screen.getByText("Bo has been added as Analyst")).toBeTruthy();
});

test("helps to copy by hand where the browser offers no clipboard", async () => {
  start({ "POST /api/v1/members": json(member, 201) });
  await add("new");
  await screen.findByLabelText("Temporary password");
  vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new DOMException("no", "NotAllowedError"));
  await userEvent.click(screen.getByRole("button", { name: "Copy temporary password" }));
  await screen.findByText(/copy it with the keyboard/);
  const secret = screen.getByLabelText("Temporary password");
  expect(document.activeElement).toBe(secret);
  expect(window.getSelection()?.toString()).toBe(secret.textContent);
});

test("adds a person who has an account, without a password", async () => {
  const { sent } = start({ "POST /api/v1/members": json(member, 201) });
  await add("existing");
  await waitFor(() => {
    expect(screen.queryByRole("dialog")).toBeNull();
  });
  expect(sent.find((r) => r.route === "POST /api/v1/members")?.body).toEqual({
    email: "bo@example.com",
    role: "analyst",
  });
});

test.each<[string, "new" | "existing", number, RegExp]>([
  ["user_exists", "new", 409, /choose “Has an account already”/],
  ["account_unused", "existing", 409, /^From the server\.$/],
  ["user_not_found", "existing", 404, /Choose “Is new to Quittance”/],
  ["member_exists", "existing", 409, /^From the server\.$/],
])("shows %s at the address", async (code, kind, status, text) => {
  start({ "POST /api/v1/members": problem(status, code, "From the server.") });
  const dialog = await add(kind);
  await dialog.findByText(text);
  expect(dialog.getByLabelText("Email").getAttribute("aria-invalid")).toBe("true");
});

test("shows rejected values at their fields, and a failure of the server above them", async () => {
  const { routes } = start({
    "POST /api/v1/members": problem(422, "validation_failed", "Not valid.", [
      { field: "displayName", message: "Must have 1 to 200 characters." },
    ]),
  });
  const dialog = await add("new");
  await dialog.findByText("Must have 1 to 200 characters.");
  expect(dialog.getByLabelText("Name").getAttribute("aria-invalid")).toBe("true");
  routes["POST /api/v1/members"] = internalError;
  await userEvent.click(dialog.getByRole("button", { name: "Add the person" }));
  expect((await dialog.findByRole("alert")).textContent).toContain("status 500");
});

test("changes a role and gives the focus back to the button of the menu", async () => {
  const { routes, sent } = start();
  const dialog = await openAction("Change role…");
  await userEvent.click(dialog.getByRole("radio", { name: "Approver" }));
  const changed = { ...member, role: "approver" };
  routes[`PATCH /api/v1/members/${member.userId}`] = json(changed);
  routes["GET /api/v1/members"] = json({ items: [changed] });
  await userEvent.click(dialog.getByRole("button", { name: "Change role" }));
  await screen.findByText("Bo now has the role Approver");
  expect((await row("Bo")).getByText("Approver")).toBeTruthy();
  expect(sent.find((r) => r.route.startsWith("PATCH"))).toMatchObject({
    csrf: adminSession.csrfToken,
    body: { role: "approver" },
  });
  await waitFor(() => {
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Actions for Bo" }));
  });
});

// The list can be old. Sending the role that it shows would undo what another admin has changed since.
test("sends nothing while the role is the one they have, not even at Enter in the choice", async () => {
  const { sent } = start({ [`PATCH /api/v1/members/${member.userId}`]: json(member) });
  const dialog = await openAction("Change role…");
  const button = dialog.getByRole("button", { name: "Change role", description: "This is the role they have. Choose another one." });
  expect(document.activeElement).toBe(dialog.getByRole("radio", { name: "Viewer" }));
  await userEvent.keyboard("{Enter}");
  await userEvent.click(button);
  expect(sent.some((r) => r.route.startsWith("PATCH"))).toBe(false);
  await userEvent.click(dialog.getByRole("radio", { name: "Analyst" }));
  await userEvent.click(dialog.getByRole("button", { name: "Change role", description: "" }));
  await screen.findByText("Bo now has the role Viewer");
  expect(sent.filter((r) => r.route.startsWith("PATCH")).map((r) => r.body)).toEqual([{ role: "analyst" }]);
});

const lastAdminText =
  "Bo is the last active admin of Acme, and somebody must be able to manage it. Make another person an admin first.";
const lastAdmin = problem(409, "last_admin", "The organisation must keep at least one active admin.");

test("explains why the last admin keeps the role", async () => {
  start({ [`PATCH /api/v1/members/${member.userId}`]: lastAdmin });
  const dialog = await openAction("Change role…");
  await userEvent.click(dialog.getByRole("radio", { name: "Approver" }));
  await userEvent.click(dialog.getByRole("button", { name: "Change role" }));
  await dialog.findByText(lastAdminText);
  expect(dialog.getByRole("radiogroup", { name: "Role" }).getAttribute("aria-invalid")).toBe("true");
  // The error is about the choice, so the focus is there.
  await waitFor(() => {
    expect(document.activeElement).toBe(dialog.getByRole("radio", { checked: true }));
  });
});

test("disables a member after confirmation, unless it is the last admin", async () => {
  const { routes, sent } = start({ [`PATCH /api/v1/members/${member.userId}`]: lastAdmin });
  const dialog = await openAction("Disable…");
  expect(sent.some((r) => r.route.startsWith("PATCH"))).toBe(false);
  await userEvent.click(dialog.getByRole("button", { name: "Disable" }));
  expect((await dialog.findByRole("alert")).textContent).toBe(lastAdminText);

  const disabled = { ...member, disabledAt: "2026-12-24T10:00:00Z" };
  routes[`PATCH /api/v1/members/${member.userId}`] = json(disabled);
  routes["GET /api/v1/members"] = json({ items: [disabled] });
  await userEvent.click(dialog.getByRole("button", { name: "Disable" }));
  await screen.findByText("Bo has been disabled");
  expect(sent.findLast((r) => r.route.startsWith("PATCH"))?.body).toEqual({ disabled: true });

  routes[`PATCH /api/v1/members/${member.userId}`] = json(member);
  const enable = await openAction("Enable…");
  await userEvent.click(enable.getByRole("button", { name: "Enable" }));
  await screen.findByText("Bo has been enabled");
  expect(sent.findLast((r) => r.route.startsWith("PATCH"))?.body).toEqual({ disabled: false });
});

test("a dialog keeps the focus inside, closes with Escape and gives the focus back", async () => {
  start();
  const user = userEvent.setup();
  const button = await screen.findByRole("button", { name: "Add a person" });
  button.focus();
  await user.keyboard("{Enter}");
  const dialog = screen.getByRole("dialog");
  for (let i = 0; i < 12; i++) {
    await user.tab();
    expect(dialog.contains(document.activeElement)).toBe(true);
  }
  await user.keyboard("{Escape}");
  await waitFor(() => {
    expect(document.activeElement).toBe(button);
  });
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("an admin who is not an operator is not offered to add an existing account", async () => {
  const permissions = adminSession.permissions.filter((p) => p !== "member.add_existing");
  const { sent } = start({
    "GET /api/v1/session": json({ ...adminSession, permissions }),
    "POST /api/v1/members": problem(409, "user_exists", "From the server."),
  });
  await userEvent.click(await screen.findByRole("button", { name: "Add a person" }));
  const dialog = within(screen.getByRole("dialog"));
  expect(dialog.queryByLabelText("This person")).toBeNull();
  await userEvent.type(dialog.getByLabelText("Name"), "Bo");
  await userEvent.type(dialog.getByLabelText("Email"), "bo@example.com");
  await userEvent.click(dialog.getByRole("button", { name: "Add the person" }));
  await dialog.findByText(/An operator of this installation can add it/);
  expect(sent.at(-1)?.body).toHaveProperty("temporaryPassword");
});

test("an operator must confirm an account that somebody else created, for exactly that address", async () => {
  const { routes, sent } = start({
    "POST /api/v1/members": problem(409, "account_unconfirmed", "Created by mallory@evil.example."),
  });
  const bodies = () => sent.filter((r) => r.route === "POST /api/v1/members").map((r) => r.body);
  const dialog = await add("existing");
  expect((await dialog.findByRole("alert")).textContent).toContain("mallory@evil.example");
  expect(bodies()).toEqual([{ email: "bo@example.com", role: "analyst" }]);

  // Another address has not been confirmed, and the button says so. It follows what is typed.
  const address = dialog.getByLabelText("Email");
  expect(dialog.getByRole("button", { name: "The account is theirs, add it" })).toBeTruthy();
  await userEvent.type(address, "x");
  expect(dialog.queryByRole("button", { name: "The account is theirs, add it" })).toBeNull();
  await userEvent.type(address, "{Backspace}");
  expect(dialog.getByRole("button", { name: "The account is theirs, add it" })).toBeTruthy();
  await userEvent.type(address, "x");
  await userEvent.click(dialog.getByRole("button", { name: "Add the person" }));
  await waitFor(() => {
    expect(bodies()[1]).toEqual({ email: "bo@example.comx", role: "analyst" });
  });

  routes["POST /api/v1/members"] = json(member, 201);
  await userEvent.click(await dialog.findByRole("button", { name: "The account is theirs, add it" }));
  await waitFor(() => {
    expect(screen.queryByRole("dialog")).toBeNull();
  });
  expect(bodies()[2]).toEqual({ email: "bo@example.comx", role: "analyst", confirmAccount: true });
});

test("keeps the temporary password if the answer is lost", async () => {
  const { routes, sent } = start({
    "POST /api/v1/members": () => Promise.reject(new DOMException("late", "TimeoutError")),
  });
  const passwords = () =>
    sent.filter((r) => r.route === "POST /api/v1/members").map((r) => (r.body as { temporaryPassword: string }).temporaryPassword);
  const dialog = await add("new");
  const secret = await dialog.findByLabelText("Temporary password for bo@example.com");
  expect(secret.textContent).toBe(passwords()[0]);
  await userEvent.keyboard("{Escape}");
  await userEvent.click(dialog.getByRole("button", { name: "Keep it open" }));

  // The server had created the account: the password is still there, and is the one that was sent.
  routes["POST /api/v1/members"] = problem(409, "user_exists", "From the server.");
  await userEvent.click(dialog.getByRole("button", { name: "Add the person" }));
  await dialog.findByText(/has an account already\. If/);
  expect(passwords()[1]).toBe(passwords()[0]);
  expect(dialog.getByLabelText("Temporary password for bo@example.com").textContent).toBe(passwords()[0]);

  // Another person gets another password.
  routes["POST /api/v1/members"] = json(member, 201);
  await userEvent.type(dialog.getByLabelText("Email"), "x");
  await userEvent.click(dialog.getByRole("button", { name: "Add the person" }));
  // Both passwords are shown at the end.
  const created = within(await screen.findByRole("dialog", { name: "Bo has been added" }));
  expect(passwords()[2]).not.toBe(passwords()[0]);
  expect(created.getByLabelText("Temporary password").textContent).toBe(passwords()[2]);
  expect(created.getByLabelText("Temporary password for bo@example.com").textContent).toBe(passwords()[0]);
});

const lost = () => Promise.reject(new DOMException("late", "TimeoutError"));

test.each<[string, (dialog: Awaited<ReturnType<typeof add>>) => Promise<unknown>]>([
  ["Cancel", (dialog) => userEvent.click(dialog.getByRole("button", { name: "Cancel" }))],
  ["Escape", () => userEvent.keyboard("{Escape}")],
  // The backdrop belongs to the dialog itself.
  ["a click outside", () => userEvent.click(screen.getByRole("dialog"))],
])("%s does not lose a password whose outcome is unknown without a second decision", async (_, close) => {
  start({ "POST /api/v1/members": lost });
  const dialog = await add("new");
  const password = (await dialog.findByLabelText("Temporary password for bo@example.com")).textContent;

  await close(dialog);
  expect((await dialog.findByText(/cannot be shown again/)).textContent).toContain("bo@example.com");
  expect(document.activeElement).toBe(dialog.getByRole("button", { name: "Keep it open" }));
  // Trying the same again, or in another way, is not the decision.
  await userEvent.keyboard("{Escape}");
  await userEvent.click(dialog.getByRole("button", { name: "Keep it open" }));
  expect(dialog.queryByText(/cannot be shown again/)).toBeNull();
  expect(dialog.getByLabelText("Temporary password for bo@example.com").textContent).toBe(password);

  await close(dialog);
  await userEvent.click(await dialog.findByRole("button", { name: "Close and lose the password" }));
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("a question that was open before the form was sent is no way to lose the temporary password", async () => {
  let fail: ((error: Error) => void) | undefined;
  const { sent } = start({
    "POST /api/v1/members": () =>
      new Promise((_, reject) => {
        fail = reject;
      }),
  });
  await userEvent.click(await screen.findByRole("button", { name: "Add a person" }));
  const dialog = within(screen.getByRole("dialog", { name: "Add a person" }));
  await userEvent.type(dialog.getByLabelText("Name"), "Bo");
  await userEvent.type(dialog.getByLabelText("Email"), "bo@example.com");
  await userEvent.keyboard("{Escape}");
  expect(dialog.getByRole("alert").textContent).toContain("Close without saving?");

  await userEvent.click(dialog.getByRole("button", { name: "Add the person" }));
  await dialog.findByRole("button", { name: "Adding…" });
  expect(dialog.queryByRole("alert")).toBeNull();
  expect(dialog.queryByRole("button", { name: /^(Close|Discard)$/ })).toBeNull();
  await userEvent.keyboard("{Escape}");
  await userEvent.click(dialog.getByRole("button", { name: "Cancel" }));
  await userEvent.click(screen.getByRole("dialog"));

  // The answer is lost. The password is there, and the old question does not come back beside the one about it.
  fail?.(new DOMException("late", "TimeoutError"));
  const password = (await dialog.findByLabelText("Temporary password for bo@example.com")).textContent;
  expect(sent.find((r) => r.route === "POST /api/v1/members")?.body).toMatchObject({ temporaryPassword: password });
  expect(dialog.queryByText("Close without saving?")).toBeNull();
  await userEvent.keyboard("{Escape}");
  expect(await dialog.findByRole("button", { name: "Close and lose the password" })).toBeTruthy();
});

/** Like the Back button of the browser. */
const goBack = (router: ReturnType<typeof renderApp>["router"]) => act(() => router.navigate(-1));

/** Whether the browser would ask before it reloads the page or closes the tab. */
const asksBeforeUnload = () => !window.dispatchEvent(new Event("beforeunload", { cancelable: true }));

async function startAtHome(routes: Routes) {
  const app = renderApp("/", { "GET /api/v1/members": page, ...routes });
  // The first page of the settings is that of the people.
  await userEvent.click(await screen.findByRole("link", { name: "Settings" }));
  return app;
}

test("leaving the page does not lose a password whose outcome is unknown without a second decision", async () => {
  let fail: ((error: Error) => void) | undefined;
  const { router } = await startAtHome({
    "POST /api/v1/members": () =>
      new Promise((_, reject) => {
        fail = reject;
      }),
  });
  expect(asksBeforeUnload()).toBe(false);
  const dialog = await add("new");

  // While the request is running, the password exists but is not shown yet.
  await goBack(router);
  expect(dialog.getByRole("button", { name: "Adding…" })).toBeTruthy();
  expect(asksBeforeUnload()).toBe(true);
  fail?.(new DOMException("late", "TimeoutError"));
  const secret = await dialog.findByLabelText("Temporary password for bo@example.com");
  const password = secret.textContent;
  expect(dialog.queryByText(/cannot be shown again/)).toBeNull();
  expect(asksBeforeUnload()).toBe(true);

  await goBack(router);
  expect(dialog.getByText(/cannot be shown again/).textContent).toContain("bo@example.com");
  await goBack(router); // Asking twice is not the decision.
  await userEvent.click(dialog.getByRole("button", { name: "Keep it open" }));
  expect(dialog.getByLabelText("Temporary password for bo@example.com").textContent).toBe(password);
  expect(router.state.location.pathname).toBe("/members");

  await goBack(router);
  await userEvent.click(dialog.getByRole("button", { name: "Close and lose the password" }));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(asksBeforeUnload()).toBe(false);
  await goBack(router);
  await screen.findByRole("heading", { level: 1, name: "Cases" });
});

test("leaving the page does not lose the password of a member who has been added", async () => {
  const { router } = await startAtHome({ "POST /api/v1/members": json(member, 201) });
  await add("new");
  const created = within(await screen.findByRole("dialog", { name: "Bo has been added" }));
  await goBack(router);
  expect(asksBeforeUnload()).toBe(true);
  expect(created.getByLabelText("Temporary password")).toBeTruthy();
  await userEvent.click(created.getByLabelText("I have stored the password or passed it on"));
  await userEvent.click(created.getByRole("button", { name: "Done" }));
  expect(asksBeforeUnload()).toBe(false);
  await goBack(router);
  await screen.findByRole("heading", { level: 1, name: "Cases" });
});

test("the page can be left while there is no password to lose", async () => {
  const { router } = await startAtHome({ "POST /api/v1/members": never });
  await add("existing");
  expect(asksBeforeUnload()).toBe(false);
  await goBack(router);
  await screen.findByRole("heading", { level: 1, name: "Cases" });
  expect(screen.queryByRole("dialog")).toBeNull();
});

test.each<["new" | "existing"]>([["new"], ["existing"]])(
  "adding another person (%s) does not lose a password whose outcome is unknown",
  async (kind) => {
    const { routes } = start({ "POST /api/v1/members": lost });
    const form = await add("new");
    await form.findByLabelText("Temporary password for bo@example.com");
    routes["POST /api/v1/members"] = json({ ...member, displayName: "Cy" }, 201);
    await userEvent.selectOptions(form.getByLabelText("This person"), kind);
    await userEvent.type(form.getByLabelText("Email"), "x");
    await userEvent.click(form.getByRole("button", { name: "Add the person" }));

    const dialog = within(await screen.findByRole("dialog", { name: "Cy has been added" }));
    expect(dialog.queryAllByLabelText("Temporary password")).toHaveLength(kind === "new" ? 1 : 0);
    // The confirmation is about the password of Cy only.
    if (kind === "new") await userEvent.click(dialog.getByLabelText("I have stored the password or passed it on"));
    await userEvent.click(dialog.getByRole("button", { name: "Done" }));
    expect(dialog.getByLabelText("Temporary password for bo@example.com")).toBeTruthy();
    await userEvent.click(dialog.getByRole("button", { name: "Close and lose the password" }));
    expect(screen.queryByRole("dialog")).toBeNull();
  },
);

test("says that a change ends the sessions in this organisation only", async () => {
  start();
  const role = await openAction("Change role…");
  expect(role.getByText(/^Their sessions in this organisation end now, and they sign in again/)).toBeTruthy();
  await userEvent.click(role.getByRole("button", { name: "Cancel" }));
  const disable = await openAction("Disable…");
  expect(disable.getByText(/Their sessions in this organisation end/)).toBeTruthy();
});

test("says how many API keys remain before and after a member is disabled", async () => {
  const creator = { ...member, activeApiKeys: 2 };
  const { routes } = start({ "GET /api/v1/members": json({ items: [creator] }) });
  const dialog = await openAction("Disable…");
  expect(dialog.getByText(/2 API keys that they created keep working/)).toBeTruthy();
  routes[`PATCH /api/v1/members/${member.userId}`] = json({ ...creator, disabledAt: "2026-12-24T10:00:00Z" });
  await userEvent.click(dialog.getByRole("button", { name: "Disable" }));
  await screen.findByText(/Bo has been disabled\. 2 API keys that they created keep working/);
});

// The list can take long or never answer. Neither what has failed nor what has been done may wait for it.
test.each<[string, string, () => Promise<unknown>]>([
  ["Change role…", "Change role", () => userEvent.click(screen.getByRole("radio", { name: "Approver" }))],
  ["Disable…", "Disable", () => Promise.resolve()],
])("shows at once that %s has failed, and works again while the list is loading", async (item, button, fill) => {
  const route = `PATCH /api/v1/members/${member.userId}`;
  const { routes, sent } = start({ [route]: internalError });
  const dialog = await openAction(item);
  await fill();
  routes["GET /api/v1/members"] = never;
  await userEvent.click(dialog.getByRole("button", { name: button }));
  expect((await dialog.findByRole("alert")).textContent).toContain("status 500");
  await waitFor(() => {
    expect(sent.at(-1)?.route).toBe("GET /api/v1/members");
  });
  expect(dialog.getByRole("button", { name: "Cancel" }).getAttribute("aria-disabled")).toBeNull();
  await userEvent.click(dialog.getByRole("button", { name: button }));
  await waitFor(() => {
    expect(sent.filter((r) => r.route === route)).toHaveLength(2);
  });
});

test("shows at once that the answer to adding a person is lost, while the list is loading", async () => {
  const { routes } = start({ "POST /api/v1/members": lost });
  await screen.findByRole("row", { name: /Bo/ });
  routes["GET /api/v1/members"] = never;
  const dialog = await add("new");
  await dialog.findByText("The server did not answer in time.");
  expect(dialog.getByLabelText("Temporary password for bo@example.com")).toBeTruthy();
  expect(dialog.getByRole("button", { name: "Add the person" }).getAttribute("aria-disabled")).toBeNull();
});

test("the form closes once a person who has an account is added, while the list is loading", async () => {
  const { routes } = start({ "POST /api/v1/members": json(member, 201) });
  await screen.findByRole("row", { name: /Bo/ });
  routes["GET /api/v1/members"] = never;
  await add("existing");
  await waitFor(() => {
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
