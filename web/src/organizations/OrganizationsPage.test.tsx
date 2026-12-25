import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import type { Session } from "../api/client";
import { adminSession, internalError, json, never, orgA, orgB, problem, renderApp, type Routes } from "../test/server";
import { slugFrom } from "./slug";

const acme = { id: orgA.id, slug: "acme", name: "Acme", createdAt: "2026-12-24T10:00:00Z" };
const beta = { ...acme, id: orgB.id, slug: "beta-corp", name: "Beta Corp." };
const start = (routes: Routes = {}) =>
  renderApp("/organizations", { "GET /api/v1/organizations": json({ items: [acme] }), ...routes });

async function create() {
  await userEvent.click(await screen.findByRole("button", { name: "Create an organisation" }));
  const dialog = within(screen.getByRole("dialog"));
  await userEvent.type(dialog.getByLabelText("Name"), "Beta Corp.");
  await userEvent.click(dialog.getByRole("button", { name: "Create the organisation" }));
  return dialog;
}

test("shows that the organisations are loading", async () => {
  start({ "GET /api/v1/organizations": never });
  expect((await screen.findByText("Loading organisations…")).closest("[role=status]")).not.toBeNull();
});

test("says that there are none, or that they could not be loaded", async () => {
  const { routes } = start({ "GET /api/v1/organizations": internalError });
  expect((await screen.findByRole("alert")).textContent).toContain("The organisations could not be loaded");
  routes["GET /api/v1/organizations"] = json({ items: [] });
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  await screen.findByText("There are no organisations");
});

test("creates an organisation, which can then be switched to", async () => {
  const { routes, sent } = start({ "POST /api/v1/organizations": json(beta, 201) });
  await screen.findByRole("row", { name: /acme/ });
  routes["GET /api/v1/organizations"] = json({ items: [acme, beta] });
  routes["GET /api/v1/session"] = json({
    ...adminSession,
    organizations: [orgA, { id: beta.id, slug: beta.slug, name: beta.name, role: "admin" }],
  });
  await create();
  await screen.findByRole("row", { name: /beta-corp/ });
  await screen.findByRole("button", { name: "Switch organisation. Now: Acme" });
  expect(sent.find((r) => r.route === "POST /api/v1/organizations")).toMatchObject({
    csrf: adminSession.csrfToken,
    body: { name: "Beta Corp.", slug: "beta-corp" },
  });
});

test("keeps a short name that the user has chosen, and shows errors at the fields", async () => {
  const { routes } = start({ "POST /api/v1/organizations": problem(409, "slug_taken", "Another has this slug.") });
  const dialog = await create();
  await dialog.findByText("Another organisation has this short name.");
  const slug = dialog.getByLabelText<HTMLInputElement>("Short name");
  expect(slug.getAttribute("aria-invalid")).toBe("true");
  await userEvent.clear(slug);
  await userEvent.type(slug, "mine");
  await userEvent.type(dialog.getByLabelText("Name"), " more");
  expect(slug.value).toBe("mine");

  routes["POST /api/v1/organizations"] = problem(422, "validation_failed", "Not valid.", [
    { field: "name", message: "Must have 1 to 200 characters." },
  ]);
  await userEvent.click(dialog.getByRole("button", { name: "Create the organisation" }));
  await dialog.findByText("Must have 1 to 200 characters.");

  routes["POST /api/v1/organizations"] = internalError;
  await userEvent.click(dialog.getByRole("button", { name: "Create the organisation" }));
  expect((await dialog.findByRole("alert")).textContent).toContain("status 500");
});

test.each([
  ["Acme", "acme"],
  ["  Zürich – Büro 7! ", "zurich-buro-7"],
  ["漢字", ""],
  [`${"a".repeat(62)} b`, "a".repeat(62)],
])("suggests a short name for %s", (name, slug) => {
  expect(slugFrom(name)).toBe(slug);
});

test("tells an operator whose work begins with the cases how the server is", async () => {
  const session: Session = { ...adminSession, permissions: [...adminSession.permissions, "case.read"] };
  renderApp("/organizations", { "GET /api/v1/session": json(session), "GET /api/v1/organizations": json({ items: [] }) });
  expect(await screen.findByRole("heading", { name: "Server" })).toBeTruthy();
  expect(await screen.findByText("Ready")).toBeTruthy();
});
