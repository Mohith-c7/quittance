import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import type { Session } from "../api/client";
import { permissionsOf } from "../test/permissions";
import { adminSession, internalError, json, meta, never, notFromQuittance, orgB, ready, renderApp, viewerSession, type Routes } from "../test/server";

const region = (name: string) => within(screen.getByRole("region", { name }));
const tasks = () =>
  region("What you can do")
    .getAllByRole("listitem")
    .map((item) => within(item).getAllByRole("link")[0]?.textContent);

/** Whoever is in an organisation starts with the overview of its cases. JSON has no undefined, so the member is absent. */
const nowhere = (isOperator: boolean): Session => {
  const { user, csrfToken, expiresAt } = adminSession;
  return { user: { ...user, isOperator }, organizations: [], permissions: permissionsOf(undefined, isOperator), csrfToken, expiresAt };
};
const open = (routes: Routes = {}, session = nowhere(true)) => renderApp("/", { "GET /api/v1/session": json(session), ...routes });

test("shows who is signed in, what an operator can do, and the server", async () => {
  open();
  await screen.findByRole("heading", { level: 1, name: "Home" });
  // The title follows the heading in an effect of its own, which can come a moment later.
  await waitFor(() => { expect(document.title).toBe("Home · Quittance"); });
  const you = region("Signed in");
  expect(you.getByText("ada@example.com")).toBeTruthy();
  expect(you.getByText("Operator").nextSibling?.textContent).toContain("Yes");
  expect(tasks()).toEqual(["Organisations", "Your account"]);
  await region("Server").findByText("Ready");
  await region("Version").findByText("v1.2.3");
});

test.each(["admin", "approver", "analyst", "viewer"] as const)("%s starts with the overview of the cases and not here", async (role) => {
  renderApp("/", { "GET /api/v1/session": json({ ...viewerSession, activeOrganization: { ...orgB, role }, permissions: permissionsOf(role) }) });
  await screen.findByRole("heading", { level: 1, name: "Overview" });
});

test("a task opens its form on its page", async () => {
  const { sent } = open({ "GET /api/v1/organizations": json({ items: [] }) });
  await userEvent.click(await screen.findByRole("button", { name: "Create an organisation" }));
  await screen.findByRole("dialog", { name: "Create an organisation" });
  expect(screen.getByRole("heading", { level: 1, name: "Organisations" })).toBeTruthy();
  expect(sent.filter(({ route }) => !route.startsWith("GET"))).toEqual([]);
});

test("someone who may only look is led to the pages and not to their forms", async () => {
  open({ "GET /api/v1/organizations": json({ items: [] }) }, { ...nowhere(true), permissions: ["organization.list"] });
  await screen.findByRole("heading", { level: 1, name: "Home" });
  expect(tasks()).toEqual(["Organisations", "Your account"]);
  expect(screen.queryByRole("button", { name: "Create an organisation" })).toBeNull();
  await userEvent.click(screen.getByRole("link", { name: "Open the organisations" }));
  await screen.findByRole("heading", { level: 1, name: "Organisations" });
});

test("somebody else sees the account and who can help, and no server", async () => {
  const { sent } = open({}, nowhere(false));
  await screen.findByRole("heading", { level: 1, name: "Home" });
  expect(tasks()).toEqual(["Your account"]);
  expect(screen.getByText(/An admin of one can add you/)).toBeTruthy();
  expect(screen.queryByRole("region", { name: "Server" })).toBeNull();
  // Whoever cannot act on the server is not asked to wait for it either.
  expect(sent.map(({ route }) => route)).toEqual(["GET /api/v1/session"]);
});

test("shows the server as loading or failed without hiding the rest", async () => {
  open({ "GET /api/v1/meta": never, "GET /readyz": internalError });
  await screen.findByRole("heading", { level: 1, name: "Home" });
  expect(region("Version").getByRole("status").textContent).toBe("Loading the server version…");
  await region("Server").findByRole("alert");
  expect(tasks()).toHaveLength(2);
  expect(region("Signed in").getByText("Operator").nextSibling?.textContent).toContain("Yes");
});

// Until phase 1 this page was the whole application, and its tests expected that JSON of another service, from a proxy
// for example, spoils only the part concerned. The same must hold for the page inside the application.
test.each(
  [
    { name: "Server", route: "GET /readyz", other: "Version", otherText: "v1.2.3", wrong: { ...ready, checks: null } },
    { name: "Version", route: "GET /api/v1/meta", other: "Server", otherText: "Ready", wrong: { ...meta, version: 7 } },
  ].flatMap((part) =>
    [200, 503].flatMap((status) =>
      [{}, null, [], "down", part.wrong].map((body) => ({ ...part, status, body, text: JSON.stringify(body) })),
    ),
  ),
)("$name reports status $status with JSON of the wrong shape: $text", async ({ name, route, other, otherText, status, body }) => {
  open({ [route]: notFromQuittance(json(body, status)) });
  await screen.findByRole("heading", { level: 1, name: "Home" });
  expect((await region(name).findByRole("alert")).textContent).toBe(
    `The server answered with status ${String(status)}. The answer is not in the expected format.`,
  );
  await region(other).findByText(otherText);
  expect(screen.getAllByRole("alert")).toHaveLength(1);
  expect(region("Signed in").getByText("ada@example.com")).toBeTruthy();
  expect(within(screen.getByRole("banner")).getByText("Quittance")).toBeTruthy();
});

test("an operator without an organisation is told so", async () => {
  open();
  await screen.findByRole("heading", { level: 1, name: "Home" });
  expect(screen.getByText("You are not a member of any organisation.")).toBeTruthy();
});
