import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import type { ApiKey } from "../api/client";
import { adminSession, internalError, json, never, noContent, problem, renderApp, type Routes } from "../test/server";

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
  await userEvent.click(await screen.findByRole("button", { name: "Create API key" }));
  const dialog = within(screen.getByRole("dialog"));
  await userEvent.type(dialog.getByLabelText("Name"), "CI import");
  await userEvent.selectOptions(dialog.getByLabelText("Role"), "analyst");
  await userEvent.click(dialog.getByRole("button", { name: "Create" }));
  return dialog;
}

test("shows that the keys are loading", async () => {
  start({ "GET /api/v1/api-keys": never });
  expect((await screen.findByText("Loading API keys…")).closest("[role=status]")).not.toBeNull();
});

test("lists keys; a revoked one cannot be revoked again", async () => {
  start({ "GET /api/v1/api-keys": json({ items: [key, { ...key, id: "2", name: "Old", revokedAt: key.createdAt }] }) });
  const active = within(await screen.findByRole("row", { name: /CI import/ }));
  expect(active.getByText("qtn_abcdefgh…")).toBeTruthy();
  expect(active.getByText("Never")).toBeTruthy();
  const revoked = within(screen.getByRole("row", { name: /Old/ }));
  expect(revoked.getByText("Revoked")).toBeTruthy();
  expect(revoked.queryByRole("button")).toBeNull();
});

test("says that there are no keys", async () => {
  start({ "GET /api/v1/api-keys": empty });
  await screen.findByText("There are no API keys yet.");
});

test("explains that the keys could not be loaded", async () => {
  start({ "GET /api/v1/api-keys": internalError });
  expect((await screen.findByRole("alert")).textContent).toContain("The API keys could not be loaded.");
});

test("creates a key and shows the secret exactly once", async () => {
  const { sent, client } = start({
    "GET /api/v1/api-keys": empty,
    "POST /api/v1/api-keys": json({ apiKey: key, secret }, 201),
  });
  await create();
  const created = within(await screen.findByRole("dialog", { name: "The key CI import has been created" }));
  expect(created.getByLabelText<HTMLInputElement>("Secret").value).toBe(secret);
  expect(created.getByRole("button", { name: "Copy" })).toBeTruthy();
  expect(sent.find((r) => r.route === "POST /api/v1/api-keys")).toMatchObject({
    csrf: "csrf-of-ada",
    body: { name: "CI import", role: "analyst" },
  });
  await userEvent.click(created.getByRole("button", { name: "Done" }));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(document.body.innerHTML).not.toContain(secret);
  // Nor is it kept where a later view could find it.
  await waitFor(() => {
    expect(client.getMutationCache().getAll()).toEqual([]);
  });
});

test("cannot be closed while a key is being created, which would lose the secret", async () => {
  start({ "POST /api/v1/api-keys": never });
  const dialog = await create();
  await dialog.findByRole("button", { name: "Creating…" });
  await userEvent.keyboard("{Escape}");
  expect(screen.getByRole("dialog")).toBeTruthy();
  expect(dialog.getByRole("button", { name: "Cancel" })).toHaveProperty("disabled", true);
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
  await userEvent.click(dialog.getByRole("button", { name: "Create" }));
  expect((await dialog.findByRole("alert")).textContent).toContain("status 500");
});

test("revokes a key only after confirmation, and shows a failure to do so", async () => {
  const route = `DELETE /api/v1/api-keys/${key.id}`;
  const { routes, sent } = start({ [route]: internalError });
  await userEvent.click(await screen.findByRole("button", { name: "Revoke CI import" }));
  const dialog = within(screen.getByRole("dialog", { name: "Revoke the key CI import?" }));
  expect(sent.some((r) => r.route === route)).toBe(false);
  await userEvent.click(dialog.getByRole("button", { name: "Revoke" }));
  await dialog.findByRole("alert");

  routes[route] = noContent;
  routes["GET /api/v1/api-keys"] = json({ items: [{ ...key, revokedAt: "2026-12-24T11:00:00Z" }] });
  await userEvent.click(dialog.getByRole("button", { name: "Revoke" }));
  await screen.findByText("The key CI import has been revoked.");
  await screen.findByText("Revoked");
  expect(sent.findLast((r) => r.route === route)?.csrf).toBe("csrf-of-ada");
  // Its button is gone, so the focus goes to the page and is not lost.
  await waitFor(() => {
    expect(screen.queryByRole("button", { name: "Revoke CI import" })).toBeNull();
  });
});
