import { screen, within } from "@testing-library/react";
import { expect, test } from "vitest";

import { adminSession, internalError, json, meta, never, ready, renderApp, viewerSession } from "../test/server";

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

// Until phase 1 this page was the whole application, and its tests expected that JSON of another service, from a proxy
// for example, spoils only the panel concerned. The same must hold for the page inside the application.
test.each(
  [
    { name: "Readiness", route: "GET /readyz", other: "Version", otherText: "v1.2.3", wrong: { ...ready, checks: null } },
    { name: "Version", route: "GET /api/v1/meta", other: "Readiness", otherText: "Ready", wrong: { ...meta, version: 7 } },
  ].flatMap((panelCase) =>
    [200, 503].flatMap((status) =>
      [{}, null, [], "down", panelCase.wrong].map((body) => ({ ...panelCase, status, body, text: JSON.stringify(body) })),
    ),
  ),
)("$name reports status $status with JSON of the wrong shape: $text", async ({ name, route, other, otherText, status, body }) => {
  renderApp("/", { [route]: json(body, status) });
  await screen.findByRole("heading", { name: "Home" });
  expect((await panel(name).findByRole("alert")).textContent).toBe(
    `The server answered with status ${String(status)}. The answer is not in the expected format.`,
  );
  await panel(other).findByText(otherText);
  expect(screen.getAllByRole("alert")).toHaveLength(1);
  expect(panel("Signed in").getByText("ada@example.com")).toBeTruthy();
  expect(screen.getByText("Quittance")).toBeTruthy();
});

test("an operator without an organisation is told so", async () => {
  // JSON has no undefined, so the member is absent.
  renderApp("/", { "GET /api/v1/session": json({ ...adminSession, activeOrganization: undefined, organizations: [] }) });
  await screen.findByRole("heading", { name: "Home" });
  expect(screen.getAllByText("You are not a member of any organisation.")).toHaveLength(2);
});
