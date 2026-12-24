import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import { adminSession, internalError, json, never, renderApp, viewerSession } from "../test/server";

const region = (name: string) => within(screen.getByRole("region", { name }));
const tasks = () =>
  region("What you can do")
    .getAllByRole("listitem")
    .map((item) => within(item).getAllByRole("link")[0]?.textContent);

test("shows who is signed in, the organisation, what an operator can do, and the server", async () => {
  renderApp("/");
  await screen.findByRole("heading", { level: 1, name: "Acme" });
  expect(document.title).toBe("Acme · Quittance");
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
});
