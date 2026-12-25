import { focusManager } from "@tanstack/react-query";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test } from "vitest";

import type { Permission, Session } from "../api/client";
import {
  adminSession,
  chooseInAccountMenu,
  internalError,
  json,
  never,
  noContent,
  notFromQuittance,
  orgA,
  orgB,
  problem,
  renderApp,
  unauthenticated,
  viewerSession,
} from "../test/server";

afterEach(() => {
  focusManager.setFocused(undefined);
});

const navigation = (name: string) => within(screen.getByRole("navigation", { name }));
/** The pages of the side menu, by group. The pages at the top have no heading. */
const menu = () =>
  navigation("Main")
    .getAllByRole("list")
    .map((list) => [
      document.getElementById(list.getAttribute("aria-labelledby") ?? "")?.textContent ?? "",
      ...within(list).getAllByRole("link").map((link) => link.querySelector(".truncate")?.textContent),
    ]);
const emptyPage = json({ items: [] });
const newToken = "another-token-that-is-as-long-as-a-real-one-is";

test("shows that it is loading until the session is known", () => {
  renderApp("/", { "GET /api/v1/session": never });
  expect(screen.getByRole("status").textContent).toBe("Loading Quittance…");
  expect(screen.queryByRole("navigation")).toBeNull();
});

test("explains that the session could not be loaded, and tries again", async () => {
  const { routes } = renderApp("/", { "GET /api/v1/session": internalError });
  expect((await screen.findByRole("alert")).textContent).toContain("Request id: req-1");
  routes["GET /api/v1/session"] = json(adminSession);
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  await screen.findByRole("heading", { level: 1, name: "Overview" });
});

test.each([
  ["an empty object", {}],
  ["a session without organisations", { ...adminSession, organizations: undefined }],
])("does not believe %s to be a session", async (_, body) => {
  renderApp("/", { "GET /api/v1/session": notFromQuittance(json(body)) });
  expect((await screen.findByRole("alert")).textContent).toContain("not in the expected format");
});

test.each(["/", "/profile", "/members", "/api-keys", "/audit-log", "/organizations", "/change-password", "/nowhere"])(
  "%s asks someone without a session to sign in",
  async (path) => {
    const { sent } = renderApp(path, { "GET /api/v1/session": unauthenticated });
    await screen.findByRole("heading", { name: "Sign in" });
    expect(screen.queryByText(/Your session ended/)).toBeNull();
    // Nothing but the question who is signed in and whether there is an installation.
    expect(sent.map((r) => r.route)).toEqual(["GET /api/v1/session", "GET /api/v1/setup/status"]);
  },
);

test.each(["/sign-in", "/setup", "/change-password"])("%s leads someone with a session to the start page", async (path) => {
  renderApp(path);
  await screen.findByRole("heading", { level: 1, name: "Overview" });
});

test("the navigation shows only what the permissions allow", async () => {
  renderApp("/members");
  await screen.findByRole("heading", { name: "People" });
  expect(menu()).toEqual([
    ["", "Overview", "Cases", "Domains", "Vantage points"],
    ["Evidence", "Ledger", "Evidence packs", "Keys and checkpoints"],
    ["Settings", "People", "API keys", "Audit log", "Policy", "Organisations"],
  ]);
  expect(navigation("Main").getAllByRole("link", { current: "page" }).map((link) => link.textContent)).toEqual(["People"]);
});

test("a viewer gets no links to pages they cannot use", async () => {
  renderApp("/members", { "GET /api/v1/session": json(viewerSession) });
  await screen.findByRole("heading", { name: "People" });
  expect(menu()).toEqual([
    ["", "Overview", "Cases", "Domains", "Vantage points"],
    ["Evidence", "Ledger", "Keys and checkpoints"],
    ["Settings", "Policy"],
  ]);
  expect(screen.queryByRole("link", { name: "Add a finding" })).toBeNull();
});

test("someone in no organisation gets no links to the pages of one", async () => {
  renderApp("/members", { "GET /api/v1/session": json({ ...viewerSession, activeOrganization: undefined, organizations: [], permissions: [] }) });
  await screen.findByRole("heading", { name: "People" });
  expect(navigation("Main").queryAllByRole("link")).toEqual([]);
  expect(screen.queryByText("Evidence")).toBeNull();
  expect(screen.queryByText("Settings")).toBeNull();
});

test.each<[string, Permission, string, string]>([
  ["/members", "member.read", "People", "The page is for admins. Ask an admin of Acme if you need it."],
  ["/api-keys", "api_key.read", "API keys", "The page is for admins. Ask an admin of Acme if you need it."],
  ["/audit-log", "audit.read", "Audit log", "The page is for admins. Ask an admin of Acme if you need it."],
  ["/organizations", "organization.list", "Organisations", "It is for operators of this installation, and you are not one."],
])("%s is closed without %s, and says who can help", async (path, permission, title, help) => {
  const permissions = adminSession.permissions.filter((p) => p !== permission);
  const { sent } = renderApp(path, { "GET /api/v1/session": json({ ...adminSession, permissions }) });
  await screen.findByRole("heading", { name: title });
  expect(screen.getByText("You cannot open this page").parentElement?.textContent).toContain(help);
  // Besides the session only what the side menu of every page shows.
  expect(sent.map((r) => r.route).toSorted()).toEqual(["GET /api/v1/cases/counts", "GET /api/v1/ledger/entries", "GET /api/v1/ledger/keys", "GET /api/v1/session"]);
});

test("someone who may read but not manage gets no controls that change something", async () => {
  const session: Session = { ...adminSession, permissions: ["member.read", "api_key.read"] };
  renderApp("/members", {
    "GET /api/v1/session": json(session),
    "GET /api/v1/members": emptyPage,
    "GET /api/v1/api-keys": emptyPage,
  });
  await screen.findByText("Nobody is here yet");
  expect(screen.queryByRole("button", { name: "Add a person" })).toBeNull();
  await userEvent.click(navigation("Main").getByRole("link", { name: "API keys" }));
  await screen.findByText("No API keys yet");
  expect(screen.queryByRole("button", { name: /create/i })).toBeNull();
});

test("an unknown address says so", async () => {
  renderApp("/nowhere");
  await screen.findByRole("heading", { name: "Page not found" });
  expect(screen.getByRole("link", { name: "Go to the start page" }).getAttribute("href")).toBe("/");
});

test("a session that ends while in use leads to sign-in, and then back to the page", async () => {
  const { routes } = renderApp("/members", {
    "GET /api/v1/members": (request) => {
      routes["GET /api/v1/session"] = unauthenticated;
      return unauthenticated(request);
    },
  });
  await screen.findByText(/Your session ended/);

  routes["POST /api/v1/session"] = json(adminSession);
  routes["GET /api/v1/members"] = emptyPage;
  await userEvent.type(screen.getByLabelText("Email"), "ada@example.com");
  await userEvent.type(screen.getByLabelText("Password"), "correct horse battery");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await screen.findByRole("heading", { name: "People" });
});

test("a late refusal that concerns an earlier session does not end the current one", async () => {
  const { sent } = renderApp("/members", { "GET /api/v1/members": unauthenticated });
  await screen.findByRole("alert");
  await waitFor(() => {
    expect(sent.filter((r) => r.route === "GET /api/v1/session").length).toBeGreaterThan(1);
  });
  expect(screen.getByRole("heading", { name: "People" })).toBeTruthy();
});

test("signing out sends the token, forgets the session, and does not lead the next person back", async () => {
  const { routes, sent, client } = renderApp("/members", {
    "GET /api/v1/members": emptyPage,
    "DELETE /api/v1/session": noContent,
  });
  await screen.findByText("Nobody is here yet");
  routes["GET /api/v1/session"] = unauthenticated;
  await chooseInAccountMenu("Sign out");
  await screen.findByRole("heading", { name: "Sign in" });
  expect(sent.find((r) => r.route === "DELETE /api/v1/session")?.csrf).toBe(adminSession.csrfToken);
  expect(screen.queryByText(/Your session ended/)).toBeNull();
  await waitFor(() => {
    expect(client.getQueryCache().findAll({ queryKey: ["data"] })).toEqual([]);
  });

  routes["POST /api/v1/session"] = json(viewerSession);
  await userEvent.type(screen.getByLabelText("Email"), "bo@example.com");
  await userEvent.type(screen.getByLabelText("Password"), "correct horse battery");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await screen.findByRole("heading", { level: 1, name: "Overview" });
});

test("a failed sign-out is shown, and the user stays signed in", async () => {
  renderApp("/", { "DELETE /api/v1/session": internalError });
  await chooseInAccountMenu("Sign out");
  expect((await screen.findByRole("alert")).textContent).toContain("status 500");
  expect(screen.getByRole("heading", { level: 1, name: "Overview" })).toBeTruthy();
});

test("the organisation can be switched if there are several, and its data is loaded afresh", async () => {
  const session: Session = { ...adminSession, organizations: [orgA, orgB] };
  const switched: Session = { ...session, activeOrganization: orgB, csrfToken: adminSession.csrfToken };
  const { sent } = renderApp("/members", {
    "GET /api/v1/session": json(session),
    "PUT /api/v1/session/organization": json(switched),
    "GET /api/v1/members": emptyPage,
  });
  await userEvent.click(await screen.findByRole("button", { name: "Switch organisation. Now: Acme" }));
  await userEvent.click(await screen.findByRole("menuitemradio", { name: "Beta" }));
  await screen.findByRole("button", { name: "Switch organisation. Now: Beta" });
  const request = sent.find((r) => r.route === "PUT /api/v1/session/organization");
  expect(request).toMatchObject({ csrf: adminSession.csrfToken, body: { organizationId: orgB.id } });
  await waitFor(() => {
    expect(sent.filter((r) => r.route === "GET /api/v1/members")).toHaveLength(2);
  });
});

test("a refused switch is shown", async () => {
  renderApp("/", {
    "GET /api/v1/session": json({ ...adminSession, organizations: [orgA, orgB] }),
    "PUT /api/v1/session/organization": problem(404, "organization_unavailable", "You are not a member."),
  });
  await userEvent.click(await screen.findByRole("button", { name: "Switch organisation. Now: Acme" }));
  await userEvent.click(await screen.findByRole("menuitemradio", { name: "Beta" }));
  expect((await screen.findByRole("alert")).textContent).toContain("You are not a member.");
});

test("there is no switcher for a single organisation", async () => {
  renderApp("/");
  await screen.findByRole("heading", { level: 1, name: "Overview" });
  expect(screen.queryByRole("button", { name: /Switch/ })).toBeNull();
});

test("an organisation switched in another window is noticed on return", async () => {
  const { routes } = renderApp("/");
  await screen.findByRole("heading", { level: 1, name: "Overview" });
  routes["GET /api/v1/session"] = json({ ...adminSession, activeOrganization: orgB });
  focusManager.setFocused(false);
  focusManager.setFocused(true);
  expect(await screen.findAllByText("Beta")).not.toHaveLength(0);
});

test("a refused token makes the application ask for the current session", async () => {
  const { routes, sent } = renderApp("/organizations", {
    "GET /api/v1/organizations": emptyPage,
    "POST /api/v1/organizations": problem(403, "csrf_token_invalid", "The token is not valid."),
  });
  await userEvent.click(await screen.findByRole("button", { name: "Create an organisation" }));
  await userEvent.type(screen.getByLabelText("Name"), "Gamma");
  routes["GET /api/v1/session"] = json({ ...adminSession, csrfToken: newToken });
  await userEvent.click(screen.getByRole("button", { name: "Create the organisation" }));
  await screen.findByText("The token is not valid.");

  routes["POST /api/v1/organizations"] = internalError;
  await userEvent.click(await screen.findByRole("button", { name: "Create the organisation" }));
  await screen.findByText(/status 500/);
  expect(sent.filter((r) => r.route === "POST /api/v1/organizations").map((r) => r.csrf)).toEqual([
    adminSession.csrfToken,
    newToken,
  ]);
});

test("the token of the session is never stored in the browser", async () => {
  renderApp("/");
  await screen.findByRole("heading", { level: 1, name: "Overview" });
  expect(localStorage).toHaveLength(0);
  expect(sessionStorage).toHaveLength(0);
  expect(document.cookie).toBe("");
  expect(document.documentElement.outerHTML).not.toContain(adminSession.csrfToken);
});

test("someone in no organisation at the moment can choose their only one", async () => {
  const session = { ...adminSession, activeOrganization: undefined, permissions: ["organization.list"] };
  const { sent } = renderApp("/", {
    "GET /api/v1/session": json(session),
    "PUT /api/v1/session/organization": json(adminSession),
    "GET /api/v1/organizations": emptyPage,
  });
  await screen.findByText("No organisation is chosen. Choose one in the side menu.");
  expect(screen.queryByText("You are not a member of any organisation.")).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "Switch organisation. Now: No organisation" }));
  const choice = await screen.findByRole("menuitemradio", { name: "Acme" });
  expect(choice.getAttribute("aria-checked")).toBe("false");
  await userEvent.click(choice);
  await screen.findByRole("heading", { level: 1, name: "Overview" });
  expect(sent.find((r) => r.route === "PUT /api/v1/session/organization")?.body).toEqual({ organizationId: orgA.id });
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
    "GET /api/v1/organizations": emptyPage,
  });
  await screen.findByRole("heading", { level: 1, name: "Home" });
  expect(document.title).toBe("Home · Quittance");
  expect(screen.getAllByText("You are not a member of any organisation.")).toHaveLength(1);
});
