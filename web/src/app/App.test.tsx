import { focusManager } from "@tanstack/react-query";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test } from "vitest";

import type { Permission, Session } from "../api/client";
import {
  adminSession,
  internalError,
  json,
  never,
  noContent,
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

const navigation = () => within(screen.getByRole("navigation", { name: "Main" }));
const links = () => navigation().getAllByRole("link").map((link) => link.textContent);
const emptyPage = json({ items: [] });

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
  await screen.findByRole("heading", { name: "Home" });
});

test.each([
  ["an empty object", {}],
  ["a session without organisations", { ...adminSession, organizations: undefined }],
])("does not believe %s to be a session", async (_, body) => {
  renderApp("/", { "GET /api/v1/session": json(body) });
  expect((await screen.findByRole("alert")).textContent).toContain("not in the expected format");
});

test.each(["/", "/profile", "/members", "/api-keys", "/audit-log", "/organizations", "/change-password", "/nowhere"])(
  "%s asks someone without a session to sign in",
  async (path) => {
    const { sent } = renderApp(path, { "GET /api/v1/session": unauthenticated });
    await screen.findByRole("heading", { name: "Sign in" });
    expect(screen.queryByText("Your session has ended. Sign in again.")).toBeNull();
    // Nothing but the question who is signed in and whether there is an installation.
    expect(sent.map((r) => r.route)).toEqual(["GET /api/v1/session", "GET /api/v1/setup/status"]);
  },
);

test.each(["/sign-in", "/setup", "/change-password"])("%s leads someone with a session home", async (path) => {
  renderApp(path);
  await screen.findByRole("heading", { name: "Home" });
});

test("the navigation shows only what the permissions allow", async () => {
  renderApp("/");
  await screen.findByRole("heading", { name: "Home" });
  expect(links()).toEqual(["Home", "Members", "API keys", "Audit log", "Organisations"]);
});

test("someone without permissions gets no links to pages they cannot use", async () => {
  renderApp("/", { "GET /api/v1/session": json(viewerSession) });
  await screen.findByRole("heading", { name: "Home" });
  expect(links()).toEqual(["Home"]);
});

test.each<[string, Permission]>([
  ["/members", "member.read"],
  ["/api-keys", "api_key.read"],
  ["/audit-log", "audit.read"],
  ["/organizations", "organization.list"],
])("%s is closed without %s", async (path, permission) => {
  const permissions = adminSession.permissions.filter((p) => p !== permission);
  const { sent } = renderApp(path, { "GET /api/v1/session": json({ ...adminSession, permissions }) });
  await screen.findByRole("heading", { name: "No access" });
  expect(sent.map((r) => r.route)).toEqual(["GET /api/v1/session"]);
});

test("someone who may read but not manage gets no controls that change something", async () => {
  const session: Session = { ...adminSession, permissions: ["member.read", "api_key.read"] };
  renderApp("/members", {
    "GET /api/v1/session": json(session),
    "GET /api/v1/members": emptyPage,
    "GET /api/v1/api-keys": emptyPage,
  });
  await screen.findByText("This organisation has no members.");
  expect(screen.queryByRole("button", { name: "Add member" })).toBeNull();
  await userEvent.click(navigation().getByRole("link", { name: "API keys" }));
  await screen.findByText("There are no API keys yet.");
  expect(screen.queryByRole("button", { name: "Create API key" })).toBeNull();
});

test("an unknown address says so", async () => {
  renderApp("/nowhere");
  await screen.findByRole("heading", { name: "Page not found" });
});

test("a session that ends while in use leads to sign-in, and then back to the page", async () => {
  const { routes } = renderApp("/members", {
    "GET /api/v1/members": (request) => {
      routes["GET /api/v1/session"] = unauthenticated;
      return unauthenticated(request);
    },
  });
  await screen.findByText("Your session has ended. Sign in again.");

  routes["POST /api/v1/session"] = json(adminSession);
  routes["GET /api/v1/members"] = emptyPage;
  await userEvent.type(screen.getByLabelText("Email address"), "ada@example.com");
  await userEvent.type(screen.getByLabelText("Password"), "correct horse battery");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await screen.findByRole("heading", { name: "Members" });
});

test("a late refusal that concerns an earlier session does not end the current one", async () => {
  const { sent } = renderApp("/members", { "GET /api/v1/members": unauthenticated });
  await screen.findByRole("alert");
  await waitFor(() => {
    expect(sent.filter((r) => r.route === "GET /api/v1/session").length).toBeGreaterThan(1);
  });
  expect(screen.getByRole("heading", { name: "Members" })).toBeTruthy();
});

test("signing out sends the token, forgets the session, and does not lead the next person back", async () => {
  const { routes, sent, client } = renderApp("/members", {
    "GET /api/v1/members": emptyPage,
    "DELETE /api/v1/session": noContent,
  });
  await screen.findByText("This organisation has no members.");
  routes["GET /api/v1/session"] = unauthenticated;
  await userEvent.click(screen.getByRole("button", { name: "Sign out" }));
  await screen.findByRole("heading", { name: "Sign in" });
  expect(sent.find((r) => r.route === "DELETE /api/v1/session")?.csrf).toBe("csrf-of-ada");
  expect(screen.queryByText("Your session has ended. Sign in again.")).toBeNull();
  await waitFor(() => {
    expect(client.getQueryCache().findAll({ queryKey: ["data"] })).toEqual([]);
  });

  routes["POST /api/v1/session"] = json(viewerSession);
  await userEvent.type(screen.getByLabelText("Email address"), "bo@example.com");
  await userEvent.type(screen.getByLabelText("Password"), "correct horse battery");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await screen.findByRole("heading", { name: "Home" });
});

test("a failed sign-out is shown, and the user stays signed in", async () => {
  renderApp("/", { "DELETE /api/v1/session": internalError });
  await userEvent.click(await screen.findByRole("button", { name: "Sign out" }));
  expect((await screen.findByRole("alert")).textContent).toContain("status 500");
  expect(screen.getByRole("heading", { name: "Home" })).toBeTruthy();
});

test("the organisation can be switched if there are several, and its data is loaded afresh", async () => {
  const session: Session = { ...adminSession, organizations: [orgA, orgB] };
  const switched: Session = { ...session, activeOrganization: orgB, csrfToken: "csrf-of-ada" };
  const { sent } = renderApp("/members", {
    "GET /api/v1/session": json(session),
    "PUT /api/v1/session/organization": json(switched),
    "GET /api/v1/members": emptyPage,
  });
  await userEvent.click(await screen.findByRole("button", { name: "Switch organisation. Now: Acme Admin" }));
  await userEvent.click(await screen.findByRole("menuitemradio", { name: "Beta" }));
  await screen.findByRole("button", { name: "Switch organisation. Now: Beta Viewer" });
  const request = sent.find((r) => r.route === "PUT /api/v1/session/organization");
  expect(request).toMatchObject({ csrf: "csrf-of-ada", body: { organizationId: orgB.id } });
  await waitFor(() => {
    expect(sent.filter((r) => r.route === "GET /api/v1/members")).toHaveLength(2);
  });
});

test("a refused switch is shown", async () => {
  renderApp("/", {
    "GET /api/v1/session": json({ ...adminSession, organizations: [orgA, orgB] }),
    "PUT /api/v1/session/organization": problem(404, "organization_unavailable", "You are not a member."),
  });
  await userEvent.click(await screen.findByRole("button", { name: "Switch organisation. Now: Acme Admin" }));
  await userEvent.click(await screen.findByRole("menuitemradio", { name: "Beta" }));
  expect((await screen.findByRole("alert")).textContent).toBe("You are not a member.");
});

test("there is no switcher for a single organisation", async () => {
  renderApp("/");
  await screen.findByRole("heading", { name: "Home" });
  expect(screen.queryByRole("button", { name: /Switch/ })).toBeNull();
});

test("an organisation switched in another window is noticed on return", async () => {
  const { routes } = renderApp("/");
  await screen.findByRole("heading", { name: "Home" });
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
  await userEvent.click(await screen.findByRole("button", { name: "Create organisation" }));
  await userEvent.type(screen.getByLabelText("Name"), "Gamma");
  routes["GET /api/v1/session"] = json({ ...adminSession, csrfToken: "new-csrf" });
  await userEvent.click(screen.getByRole("button", { name: "Create" }));
  await screen.findByText("The token is not valid.");

  routes["POST /api/v1/organizations"] = internalError;
  await userEvent.click(await screen.findByRole("button", { name: "Create" }));
  await screen.findByText(/status 500/);
  expect(sent.filter((r) => r.route === "POST /api/v1/organizations").map((r) => r.csrf)).toEqual([
    "csrf-of-ada",
    "new-csrf",
  ]);
});

test("the token of the session is never stored in the browser", async () => {
  renderApp("/");
  await screen.findByRole("heading", { name: "Home" });
  expect(localStorage).toHaveLength(0);
  expect(sessionStorage).toHaveLength(0);
  expect(document.cookie).toBe("");
  expect(document.documentElement.outerHTML).not.toContain("csrf-of-ada");
});

test("someone in no organisation at the moment can choose their only one", async () => {
  const session = { ...adminSession, activeOrganization: undefined, permissions: ["organization.list"] };
  const { sent } = renderApp("/", {
    "GET /api/v1/session": json(session),
    "PUT /api/v1/session/organization": json(adminSession),
  });
  await screen.findByText("No organisation is chosen. Choose one in the navigation.");
  expect(screen.queryByText("You are not a member of any organisation.")).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: /^Switch organisation\. Now: None/ }));
  const choice = await screen.findByRole("menuitemradio", { name: "Acme" });
  expect(choice.getAttribute("aria-checked")).toBe("false");
  await userEvent.click(choice);
  await screen.findByRole("link", { name: "Members" });
  expect(sent.find((r) => r.route === "PUT /api/v1/session/organization")?.body).toEqual({ organizationId: orgA.id });
});
