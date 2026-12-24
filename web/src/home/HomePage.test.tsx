import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import { adminSession, internalError, json, meta, never, ready, renderApp, viewerSession } from "../test/server";

const region = (name: string) => within(screen.getByRole("region", { name }));
const tasks = () =>
  region("What you can do")
    .getAllByRole("listitem")
    .map((item) => within(item).getAllByRole("link")[0]?.textContent);

test("shows who is signed in, the organisation, what an operator can do, and the server", async () => {
  renderApp("/");
  await screen.findByRole("heading", { level: 1, name: "Acme" });
  // The title follows the heading in an effect of its own, which can come a moment later.
  await waitFor(() => { expect(document.title).toBe("Acme · Quittance"); });
  const you = region("Signed in");
  expect(you.getByText("ada@example.com")).toBeTruthy();
  expect(you.getByText("Role").nextSibling?.textContent).toContain("Admin");
  expect(tasks()).toEqual(["People", "API keys", "Audit log", "Organisations", "Your account"]);
  await region("Server").findByText("Ready");
  await region("Version").findByText("v1.2.3");
});

test("a task opens its form on its page", async () => {
  const { sent } = renderApp("/");
  await userEvent.click(await screen.findByRole("button", { name: "Add a person" }));
  await screen.findByRole("dialog", { name: "Add a person" });
  expect(screen.getByRole("heading", { level: 1, name: "People" })).toBeTruthy();
  expect(sent.filter(({ route }) => !route.startsWith("GET"))).toEqual([]);
});

test("someone who may only look is led to the pages and not to their forms", async () => {
  renderApp("/", { "GET /api/v1/session": json({ ...adminSession, permissions: ["member.read"] }) });
  await screen.findByRole("heading", { level: 1, name: "Acme" });
  expect(tasks()).toEqual(["People", "Your account"]);
  expect(screen.queryByRole("button", { name: "Add a person" })).toBeNull();
  await userEvent.click(screen.getByRole("link", { name: "Open the people" }));
  await screen.findByRole("heading", { name: "People" });
});

test("a viewer sees the account and who can help, and no server", async () => {
  const { sent } = renderApp("/", { "GET /api/v1/session": json(viewerSession) });
  await screen.findByRole("heading", { level: 1, name: "Beta" });
  expect(tasks()).toEqual(["Your account"]);
  expect(screen.getByText(/An admin of Beta can change it/)).toBeTruthy();
  expect(screen.queryByRole("region", { name: "Server" })).toBeNull();
  // Whoever cannot act on the server is not asked to wait for it either.
  expect(sent.map(({ route }) => route)).toEqual(["GET /api/v1/session"]);
});

test("shows the server as loading or failed without hiding the rest", async () => {
  renderApp("/", { "GET /api/v1/meta": never, "GET /readyz": internalError });
  await screen.findByRole("heading", { level: 1, name: "Acme" });
  expect(region("Version").getByRole("status").textContent).toBe("Loading the server version…");
  await region("Server").findByRole("alert");
  expect(tasks()).toHaveLength(5);
  expect(region("Signed in").getByText("Role").nextSibling?.textContent).toContain("Admin");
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
  renderApp("/", { [route]: json(body, status) });
  await screen.findByRole("heading", { level: 1, name: "Acme" });
  expect((await region(name).findByRole("alert")).textContent).toBe(
    `The server answered with status ${String(status)}. The answer is not in the expected format.`,
  );
  await region(other).findByText(otherText);
  expect(screen.getAllByRole("alert")).toHaveLength(1);
  expect(region("Signed in").getByText("ada@example.com")).toBeTruthy();
  expect(within(screen.getByRole("banner")).getByText("Quittance")).toBeTruthy();
});

test("an operator without an organisation is told so", async () => {
  // JSON has no undefined, so the member is absent.
  renderApp("/", {
    "GET /api/v1/session": json({
      ...adminSession,
      activeOrganization: undefined,
      organizations: [],
      permissions: ["organization.list", "organization.create"],
    }),
  });
  await screen.findByRole("heading", { level: 1, name: "Home" });
  expect(screen.getByText("You are not a member of any organisation.")).toBeTruthy();
  expect(tasks()).toEqual(["Organisations", "Your account"]);
});
