import { screen, waitFor, within } from "@testing-library/react";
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
  const cy = { ...member, userId: "e", displayName: "Cy", disabledAt: "2026-12-20T10:00:00Z" };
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
    csrf: "csrf-of-ada",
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
    csrf: "csrf-of-ada",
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

  // Another address has not been confirmed.
  await userEvent.type(dialog.getByLabelText("Email"), "x");
  await userEvent.click(dialog.getByRole("button", { name: "The account is theirs, add it" }));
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
  expect(screen.getByRole("dialog")).toBeTruthy();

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

test("says how many API keys remain before and after a member is disabled", async () => {
  const creator = { ...member, activeApiKeys: 2 };
  const { routes } = start({ "GET /api/v1/members": json({ items: [creator] }) });
  const dialog = await openAction("Disable…");
  expect(dialog.getByText(/2 API keys that they created keep working/)).toBeTruthy();
  routes[`PATCH /api/v1/members/${member.userId}`] = json({ ...creator, disabledAt: "2026-12-24T10:00:00Z" });
  await userEvent.click(dialog.getByRole("button", { name: "Disable" }));
  await screen.findByText(/Bo has been disabled\. 2 API keys that they created keep working/);
});
