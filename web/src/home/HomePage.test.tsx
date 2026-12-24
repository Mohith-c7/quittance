import { screen, within } from "@testing-library/react";
import { expect, test } from "vitest";

import { adminSession, internalError, json, never, renderApp, viewerSession } from "../test/server";

const panel = (name: string) => within(screen.getByRole("region", { name }));

test("shows who is signed in, the organisation and the server", async () => {
  renderApp("/");
  await screen.findByRole("heading", { name: "Home" });
  expect(document.title).toBe("Home · Quittance");
  expect(panel("Signed in").getByText("ada@example.com")).toBeTruthy();
  expect(panel("Organisation").getByText("Admin")).toBeTruthy();
  await panel("Version").findByText("v1.2.3");
  await panel("Readiness").findByText("Ready");
});

test("shows the server as loading or failed without hiding the rest", async () => {
  renderApp("/", {
    "GET /api/v1/session": json(viewerSession),
    "GET /api/v1/meta": never,
    "GET /readyz": internalError,
  });
  await screen.findByRole("heading", { name: "Home" });
  expect(panel("Version").getByRole("status").textContent).toBe("Loading the server version…");
  await panel("Readiness").findByRole("alert");
  expect(panel("Organisation").getByText("Viewer")).toBeTruthy();
});

test("an operator without an organisation is told so", async () => {
  // JSON has no undefined, so the member is absent.
  renderApp("/", { "GET /api/v1/session": json({ ...adminSession, activeOrganization: undefined, organizations: [] }) });
  await screen.findByRole("heading", { name: "Home" });
  expect(screen.getAllByText("You are not a member of any organisation.")).toHaveLength(2);
});
