import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import type { ApiKey } from "../api/client";
import { adminSession, expectBusy, internalError, json, leftBehind, never, noContent, problem, renderApp, type Routes } from "../test/server";

const key: ApiKey = {
  id: "f0000000-0000-7000-8000-000000000005",
  name: "CI import",
  prefix: "qtn_abcdefgh",
  role: "analyst",
  createdBy: { userId: adminSession.user.id, email: "ada@example.com" },
  createdAt: "2026-12-24T10:00:00Z",
};
const secret = `qtn_${"x".repeat(43)}`;
const empty = json({ items: [] });
const start = (routes: Routes = {}) =>
  renderApp("/api-keys", { "GET /api/v1/api-keys": json({ items: [key] }), ...routes });

async function create() {
  await userEvent.click(await screen.findByRole("button", { name: "Create an API key" }));
  const dialog = within(screen.getByRole("dialog"));
  await userEvent.type(dialog.getByLabelText("Name"), "CI import");
  await userEvent.click(dialog.getByRole("radio", { name: "Analyst" }));
  await userEvent.click(dialog.getByRole("button", { name: "Create the key" }));
  return dialog;
}

test("shows that the keys are loading", async () => {
  start({ "GET /api/v1/api-keys": never });
  expect((await screen.findByText("Loading API keys…")).closest("[role=status]")).not.toBeNull();
});

test("lists keys; a revoked one cannot be revoked again", async () => {
  start({ "GET /api/v1/api-keys": json({ items: [key, { ...key, id: "f0000000-0000-7000-8000-000000000006", name: "Old", revokedAt: key.createdAt }] }) });
  const active = within(await screen.findByRole("row", { name: /CI import/ }));
  // What the server stores in clear, so that a key that has leaked can be found and revoked.
  expect(screen.getByRole("columnheader", { name: "Begins with" })).toBeTruthy();
  expect(active.getByRole("cell", { name: "qtn_abcdefgh" })).toBeTruthy();
  expect(active.getByText("Never")).toBeTruthy();
  const revoked = within(screen.getByRole("row", { name: /Old/ }));
  expect(revoked.getByText("Revoked")).toBeTruthy();
  expect(revoked.queryByRole("button")).toBeNull();
});

test("says that there are no keys", async () => {
  start({ "GET /api/v1/api-keys": empty });
  await screen.findByText("No API keys yet");
});

test("explains that the keys could not be loaded", async () => {
  start({ "GET /api/v1/api-keys": internalError });
  expect((await screen.findByRole("alert")).textContent).toContain("The API keys could not be loaded");
});

test("creates a key and shows the secret exactly once", async () => {
  const { sent, client } = start({
    "GET /api/v1/api-keys": empty,
    "POST /api/v1/api-keys": json({ apiKey: key, secret }, 201),
  });
  await create();
  const created = within(await screen.findByRole("dialog", { name: "Copy the key CI import now" }));
  expect(created.getByLabelText("API key").textContent).toBe(secret);
  expect(created.getByRole("button", { name: "Copy API key" })).toBeTruthy();
  // Not even while it is shown does anything hold it that outlives the dialog.
  expect(JSON.stringify(client.getMutationCache().getAll().map((m) => m.state))).not.toContain(secret);
  expect(JSON.stringify(client.getQueryCache().getAll().map((q) => q.state))).not.toContain(secret);
  expect(sent.find((r) => r.route === "POST /api/v1/api-keys")).toMatchObject({
    csrf: adminSession.csrfToken,
    body: { name: "CI import", role: "analyst" },
  });
  await userEvent.keyboard("{Escape}");
  await userEvent.click(created.getByRole("button", { name: "Done" }));
  expect(screen.getByRole("dialog")).toBeTruthy();
  await userEvent.click(created.getByLabelText("I have stored the key"));
  await userEvent.click(created.getByRole("button", { name: "Done" }));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(leftBehind(client)).not.toContain(secret);
  // Nor is it kept where a later view could find it.
  await waitFor(() => {
    expect(client.getMutationCache().getAll()).toEqual([]);
  });
});

test("cannot be closed while a key is being created, which would lose the secret", async () => {
  const { sent } = start({ "POST /api/v1/api-keys": never });
  const dialog = await create();
  await expectBusy(await dialog.findByRole("button", { name: "Creating…" }), sent);
  await userEvent.keyboard("{Escape}");
  expect(screen.getByRole("dialog")).toBeTruthy();
  const cancel = dialog.getByRole("button", { name: "Cancel" });
  expect(document.getElementById(cancel.getAttribute("aria-describedby") ?? "")?.textContent).toMatch(/lose the secret/);
  await userEvent.click(cancel);
  expect(screen.getByRole("dialog")).toBeTruthy();
});

test("a question that was open before the form was sent is no way to lose the secret", async () => {
  let answer: ((response: Response) => void) | undefined;
  start({
    "POST /api/v1/api-keys": () =>
      new Promise((resolve) => {
        answer = resolve;
      }),
  });
  await userEvent.click(await screen.findByRole("button", { name: "Create an API key" }));
  const dialog = within(screen.getByRole("dialog"));
  await userEvent.type(dialog.getByLabelText("Name"), "CI import");
  await userEvent.keyboard("{Escape}");
  expect(dialog.getByRole("alert").textContent).toContain("Close without saving?");

  await userEvent.click(dialog.getByRole("button", { name: "Create the key" }));
  await dialog.findByRole("button", { name: "Creating…" });
  expect(dialog.queryByRole("alert")).toBeNull();
  expect(dialog.queryByRole("button", { name: /^(Close|Discard)$/ })).toBeNull();
  await userEvent.keyboard("{Escape}");
  await userEvent.click(dialog.getByRole("button", { name: "Cancel" }));

  answer?.(Response.json({ apiKey: key, secret }, { status: 201 }));
  expect((await screen.findByLabelText("API key")).textContent).toBe(secret);
});

test("shows rejected values at their fields, and a failure of the server above them", async () => {
  const { routes } = start({
    "POST /api/v1/api-keys": problem(422, "validation_failed", "Not valid.", [
      { field: "name", message: "Must have 1 to 100 characters." },
    ]),
  });
  const dialog = await create();
  await dialog.findByText("Must have 1 to 100 characters.");
  expect(dialog.getByLabelText("Name").getAttribute("aria-invalid")).toBe("true");
  routes["POST /api/v1/api-keys"] = internalError;
  await userEvent.click(dialog.getByRole("button", { name: "Create the key" }));
  expect((await dialog.findByRole("alert")).textContent).toContain("status 500");
});

test("revokes a key only after confirmation, and shows a failure to do so", async () => {
  const route = `DELETE /api/v1/api-keys/${key.id}`;
  const { routes, sent } = start({ [route]: internalError });
  await userEvent.click(await screen.findByRole("button", { name: "Revoke CI import" }));
  const dialog = within(screen.getByRole("dialog", { name: "Revoke the key CI import?" }));
  expect(sent.some((r) => r.route === route)).toBe(false);
  await userEvent.click(dialog.getByRole("button", { name: "Revoke the key" }));
  await dialog.findByRole("alert");

  routes[route] = noContent;
  routes["GET /api/v1/api-keys"] = json({ items: [{ ...key, revokedAt: "2026-12-24T11:00:00Z" }] });
  await userEvent.click(dialog.getByRole("button", { name: "Revoke the key" }));
  await screen.findByText("The key CI import has been revoked");
  await screen.findByText("Revoked");
  expect(sent.findLast((r) => r.route === route)?.csrf).toBe(adminSession.csrfToken);
  // Its button is gone, so the focus goes to the page and is not lost.
  await waitFor(() => {
    expect(screen.queryByRole("button", { name: "Revoke CI import" })).toBeNull();
  });
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(document.activeElement).toBe(screen.getByRole("main"));
});

test("shows at once that a key could not be revoked, and works again while the list is loading", async () => {
  const route = `DELETE /api/v1/api-keys/${key.id}`;
  const { routes, sent } = start({ [route]: internalError });
  await userEvent.click(await screen.findByRole("button", { name: "Revoke CI import" }));
  const dialog = within(screen.getByRole("dialog"));
  routes["GET /api/v1/api-keys"] = never;
  await userEvent.click(dialog.getByRole("button", { name: "Revoke the key" }));
  expect((await dialog.findByRole("alert")).textContent).toContain("status 500");
  await waitFor(() => {
    expect(sent.at(-1)?.route).toBe("GET /api/v1/api-keys");
  });
  routes[route] = noContent;
  await userEvent.click(dialog.getByRole("button", { name: "Revoke the key" }));
  await screen.findByText("The key CI import has been revoked");
  expect(screen.queryByRole("dialog")).toBeNull();
});
