import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";

import noCases from "../../../docs/api/examples/cases-counts-empty.json";
import type { Session } from "../api/client";
import { setMedia } from "../test/browser";
import { adminSession, chooseInAccountMenu, internalError, json, never, orgA, orgB, renderApp, viewerSession } from "../test/server";

const paletteField = () => screen.getByRole("combobox", { name: "Type a page, a case or an action" });
const listed = () => within(screen.getByRole("listbox", { name: "Pages and actions" }));
const options = () => listed().queryAllByRole("option").map((option) => option.textContent);
const selected = () => listed().getByRole("option", { selected: true });

async function openPalette() {
  await userEvent.keyboard("{Control>}k{/Control}");
  return screen.findByRole("dialog", { name: "Go to a page or a case, or start an action" });
}

test("the side menu comes first, with a link that skips it, and the page has one heading and named landmarks", async () => {
  renderApp("/members");
  await screen.findByRole("heading", { level: 1, name: "People" });
  expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
  const skip = screen.getByRole("link", { name: "Skip to content" });
  const main = screen.getByRole("main");
  const header = screen.getByRole("banner");
  expect(skip.getAttribute("href")).toBe(`#${main.id}`);
  expect(skip.compareDocumentPosition(header)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  expect(header.compareDocumentPosition(main)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  expect(within(header).getByText("Acme")).toBeTruthy();
});

test("the palette lists exactly the pages and actions of this person", async () => {
  renderApp("/profile", { "GET /api/v1/session": json({ ...adminSession, organizations: [orgA, orgB] }) });
  await screen.findByRole("heading", { name: "Your account" });
  await openPalette();
  expect(document.activeElement).toBe(paletteField());
  expect(options()).toEqual([
    "OverviewPage",
    "CasesPage",
    "DomainsPage",
    "LedgerPage",
    "Evidence packsPage",
    "Keys and checkpointsPage",
    "Vantage pointsPage",
    "PeoplePage",
    "API keysPage",
    "Audit logPage",
    "PolicyPage",
    "OrganisationsPage",
    "Your accountPage",
    "Cases: Your movePage",
    "Cases: OverduePage",
    "Cases: Closed, on watchPage",
    "Cases: AllPage",
    "Import findingsAction",
    "Add a findingAction",
    "Add a domainAction",
    "Create an evidence packAction",
    "Download a checkpointAction",
    "Enrol a vantage pointAction",
    "Change the policyAction",
    "Add a personAction",
    "Create an API keyAction",
    "Create an organisationAction",
    "Switch to BetaAction",
    "Use the light themeAction",
    "Use the dark themeAction",
    "Show the keyboard shortcutsAction",
    "Sign outAction",
  ]);
});

test("the palette offers a viewer nothing that the viewer may not do", async () => {
  renderApp("/profile", { "GET /api/v1/session": json(viewerSession) });
  await screen.findByRole("heading", { name: "Your account" });
  await userEvent.click(screen.getByRole("button", { name: /^Go to or do…/ }));
  expect(options()).toEqual([
    "OverviewPage",
    "CasesPage",
    "DomainsPage",
    "LedgerPage",
    "Keys and checkpointsPage",
    "Vantage pointsPage",
    "PolicyPage",
    "Your accountPage",
    "Cases: Your movePage",
    "Cases: OverduePage",
    "Cases: Closed, on watchPage",
    "Cases: AllPage",
    "Download a checkpointAction",
    "Use the light themeAction",
    "Use the dark themeAction",
    "Show the keyboard shortcutsAction",
    "Sign outAction",
  ]);
});

test("the palette is used with the keyboard alone, and gives the focus back at Escape", async () => {
  renderApp("/members");
  const add = await screen.findByRole("button", { name: "Add a person" });
  add.focus();
  await openPalette();
  await userEvent.keyboard("account");
  expect(options()).toEqual(["Your accountPage"]);
  expect(paletteField().getAttribute("aria-activedescendant")).toBe(selected().id);
  await userEvent.clear(paletteField());
  await userEvent.keyboard("{ArrowDown}{ArrowDown}{ArrowUp}");
  expect(selected().textContent).toBe("CasesPage");
  await userEvent.keyboard("{ArrowUp}{ArrowUp}");
  expect(selected().textContent).toBe("Sign outAction");
  await userEvent.keyboard("nowhere");
  expect(options()).toEqual([]);
  expect(within(screen.getByRole("dialog")).getByRole("status").textContent).toBe("Nothing matches. Try a host name or a page.");
  await userEvent.keyboard("{Enter}{Escape}");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(document.activeElement).toBe(add);
});

test("an action of the palette opens its form on another page, and writes nothing", async () => {
  const { sent } = renderApp("/profile", { "GET /api/v1/api-keys": json({ items: [] }) });
  await screen.findByRole("heading", { name: "Your account" });
  await openPalette();
  await userEvent.keyboard("create api{Enter}");
  const dialog = await screen.findByRole("dialog", { name: "Create an API key" });
  expect(dialog.contains(document.activeElement)).toBe(true);
  expect(sent.filter(({ route }) => !route.startsWith("GET"))).toEqual([]);
  // Only once: the request for the form is not repeated when it is closed.
  await userEvent.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).toBeNull();

  // Also on the page itself.
  await openPalette();
  await userEvent.keyboard("create api{Enter}");
  await screen.findByRole("dialog", { name: "Create an API key" });
});

test("the palette goes to a page and puts the focus at its beginning", async () => {
  renderApp("/members");
  await screen.findByRole("heading", { name: "People" });
  await openPalette();
  await userEvent.keyboard("account{Enter}");
  await screen.findByRole("heading", { name: "Your account" });
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(document.activeElement).toBe(screen.getByRole("main"));
});

test("Ctrl K does not cover another dialog, which can hold what somebody has typed", async () => {
  renderApp("/members");
  await userEvent.click(await screen.findByRole("button", { name: "Add a person" }));
  await userEvent.keyboard("{Control>}k{/Control}");
  expect(screen.getAllByRole("dialog")).toHaveLength(1);
  expect(screen.queryByRole("combobox", { name: /^Type a page/ })).toBeNull();
});

test("? lists the keys that work here, and only those", async () => {
  renderApp("/members");
  await screen.findByRole("heading", { name: "People" });
  await userEvent.keyboard("?");
  const keys = () => within(screen.getByRole("dialog", { name: "Keyboard shortcuts" })).getAllByRole("term").map((term) => term.textContent);
  expect(keys()).toEqual(["Ctrl K", "Ctrl Enter", "Esc", "?"]);
  await userEvent.click(screen.getByRole("button", { name: "Close" }));
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("the audit log has a key for its filter", async () => {
  renderApp("/audit-log", { "GET /api/v1/audit-events": json({ items: [] }) });
  await screen.findByText("No events yet");
  await userEvent.keyboard("/");
  expect(document.activeElement).toBe(screen.getByLabelText("Event"));
  await userEvent.keyboard("{Escape}");
  await userEvent.keyboard("?");
  expect(within(screen.getByRole("dialog")).getAllByRole("term").map((term) => term.textContent)).toContain("/");
});

test("single keys can be switched off, but Ctrl K and Escape still work", async () => {
  renderApp("/profile");
  const toggle = await screen.findByRole("switch", { name: "Single-key shortcuts" });
  expect(toggle).toHaveProperty("checked", true);
  await userEvent.click(toggle);
  await userEvent.keyboard("?");
  expect(screen.queryByRole("dialog")).toBeNull();
  await openPalette();
  await userEvent.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).toBeNull();
  await chooseInAccountMenu("Keyboard shortcuts");
  expect(screen.getByRole("dialog").textContent).toContain("Single-key shortcuts are switched off.");
  await userEvent.keyboard("{Escape}");
  // The menu is gone, so its button has the focus.
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Account of Ada" }));
});

test("the theme is chosen in the account menu or on the account page, and both agree", async () => {
  setMedia("(prefers-color-scheme: dark)");
  renderApp("/profile");
  expect(await screen.findByRole("radio", { name: "System" })).toHaveProperty("checked", true);
  await chooseInAccountMenu("Light");
  expect(screen.getByRole("radio", { name: "Light" })).toHaveProperty("checked", true);
  expect(localStorage.getItem("quittance-theme")).toBe("light");
  await userEvent.click(screen.getByRole("radio", { name: "System" }));
  expect(localStorage).toHaveLength(0);
});

test("the navigation of a phone opens, closes with Escape, and closes when a page is chosen", async () => {
  renderApp("/profile");
  const menu = await screen.findByRole("button", { name: "Menu" });
  const navigation = document.getElementById(menu.getAttribute("aria-controls") ?? "");
  expect(navigation?.className).toContain("max-lg:hidden");
  await userEvent.click(menu);
  expect(menu.getAttribute("aria-expanded")).toBe("true");
  // The menu comes before its button, so the focus goes to it.
  expect(navigation?.contains(document.activeElement)).toBe(true);
  expect(navigation?.className).not.toContain("max-lg:hidden");
  await userEvent.click(screen.getByLabelText("Current password"));
  await userEvent.keyboard("{Escape}");
  expect(menu.getAttribute("aria-expanded")).toBe("false");
  expect(document.activeElement).toBe(menu);
  await userEvent.click(menu);
  await userEvent.click(within(screen.getByRole("navigation", { name: "Main" })).getByRole("link", { name: "People" }));
  await screen.findByRole("heading", { name: "People" });
  expect(menu.getAttribute("aria-expanded")).toBe("false");
});

test("a page chosen in the settings gets the focus at its beginning, on a phone too", async () => {
  renderApp("/members", { "GET /api/v1/audit-events": json({ items: [] }) });
  await userEvent.click(await screen.findByRole("button", { name: "Menu" }));
  const link = (name: string) => within(screen.getByRole("navigation", { name: "Main" })).getByRole("link", { name });
  await userEvent.click(link("Audit log"));
  await screen.findByRole("heading", { level: 1, name: "Audit log" });
  expect(document.activeElement).toBe(screen.getByRole("main"));
  // The page that is open already closes the menu as well.
  await userEvent.click(screen.getByRole("button", { name: "Menu" }));
  await userEvent.click(link("Audit log"));
  expect(screen.getByRole("button", { name: "Menu" }).getAttribute("aria-expanded")).toBe("false");
  expect(document.activeElement).toBe(screen.getByRole("main"));
});

test("the cases carry the number of those that wait for the person, once it is known", async () => {
  const counts = { ...noCases.body, views: { ...noCases.body.views, open: 40, yours: 1031 } };
  const { sent } = renderApp("/cases", { "GET /api/v1/cases/counts": json(counts) });
  const menu = within(await screen.findByRole("navigation", { name: "Main" }));
  expect(await menu.findByText("1,031")).toBeTruthy();
  // The name of the link stays the name of the page, and the number is described in words.
  const link = menu.getByRole("link", { name: "Cases" });
  expect(document.getElementById(link.getAttribute("aria-describedby") ?? "")?.textContent).toBe("Your move: 1,031");
  // The page and the menu share one question.
  expect(sent.filter(({ route }) => route === "GET /api/v1/cases/counts")).toHaveLength(1);
});

test("without the number of cases there is no badge", async () => {
  renderApp("/profile", { "GET /api/v1/cases/counts": internalError });
  await screen.findByRole("heading", { level: 1, name: "Your account" });
  const link = within(screen.getByRole("navigation", { name: "Main" })).getByRole("link", { name: "Cases" });
  expect(link.textContent).toBe("Cases");
  expect(link.getAttribute("aria-describedby")).toBeNull();
});

test("the bar leads to a new finding and to the list of keys", async () => {
  renderApp("/profile");
  const bar = within(await screen.findByRole("region", { name: "Tools" }));
  expect(bar.getByRole("link", { name: "Add a finding" }).getAttribute("href")).toBe("/cases/new");
  await userEvent.click(bar.getByRole("button", { name: "Keyboard shortcuts" }));
  expect(screen.getByRole("dialog", { name: "Keyboard shortcuts" })).toBeTruthy();
});

test("a sign-out that is on its way is not sent twice", async () => {
  const { sent } = renderApp("/", { "DELETE /api/v1/session": never });
  await chooseInAccountMenu("Sign out");
  await chooseInAccountMenu("Sign out");
  await waitFor(() => {
    expect(sent.filter(({ route }) => route === "DELETE /api/v1/session")).toHaveLength(1);
  });
});

test("the palette switches the organisation", async () => {
  const session: Session = { ...adminSession, organizations: [orgA, orgB] };
  const { sent } = renderApp("/profile", {
    "GET /api/v1/session": json(session),
    "PUT /api/v1/session/organization": json({ ...session, activeOrganization: orgB }),
  });
  await screen.findByRole("heading", { name: "Your account" });
  await openPalette();
  await userEvent.keyboard("beta{Enter}");
  await screen.findByRole("button", { name: "Switch organisation. Now: Beta" });
  expect(sent.find(({ route }) => route.startsWith("PUT"))?.body).toEqual({ organizationId: orgB.id });
});

const both: Session = { ...adminSession, organizations: [orgA, orgB] };
const inB: Session = { ...both, activeOrganization: { ...orgB, role: "admin" } };
const eventsAsked = (sent: { route: string; url: URL }[]) =>
  sent.filter(({ route }) => route === "GET /api/v1/audit-events").map(({ url }) => url.search);

test("the new organisation is not asked for what the address of the previous one names", async () => {
  const { sent } = renderApp("/audit-log?actorUserId=somebody-of-a&pages=3&event=x", {
    "GET /api/v1/session": json(both),
    "GET /api/v1/audit-events": json({ items: [] }),
    "PUT /api/v1/session/organization": json(inB),
  });
  await screen.findByText("No event matches these filters");
  await userEvent.click(screen.getByRole("button", { name: "Switch organisation. Now: Acme" }));
  await userEvent.click(screen.getByRole("menuitemradio", { name: "Beta" }));
  await screen.findByText("No events yet");
  expect(eventsAsked(sent)).toEqual(["?actorUserId=somebody-of-a&limit=100", "?limit=100"]);
  expect(screen.getByTestId("address").textContent).toBe("");
});

test("nor when it was switched in another window", async () => {
  const { routes, sent, client } = renderApp("/audit-log?actorUserId=somebody-of-a", {
    "GET /api/v1/session": json(both),
    "GET /api/v1/audit-events": json({ items: [] }),
  });
  await screen.findByText("No event matches these filters");
  routes["GET /api/v1/session"] = json(inB);
  await client.invalidateQueries({ queryKey: ["session"] });
  await screen.findByText("No events yet");
  expect(eventsAsked(sent)).toEqual(["?actorUserId=somebody-of-a&limit=100", "?limit=100"]);
});

test("organisations with the same name are told apart by their short names", async () => {
  const logged = vi.spyOn(console, "error");
  const twin = { ...orgB, id: "b0000000-0000-7000-8000-000000000009", slug: "beta-2" };
  renderApp("/profile", { "GET /api/v1/session": json({ ...adminSession, organizations: [orgA, orgB, twin] }) });
  await screen.findByRole("heading", { name: "Your account" });
  await userEvent.click(screen.getByRole("button", { name: "Switch organisation. Now: Acme" }));
  const names = within(screen.getByRole("group", { name: "Organisation" })).getAllByRole("menuitemradio");
  expect(names.map((item) => item.dataset["text"])).toEqual(["Acme", "Beta (beta)", "Beta (beta-2)"]);
  await userEvent.keyboard("{Escape}");
  await openPalette();
  await userEvent.keyboard("switch");
  expect(options()).toEqual(["Switch to Beta (beta)Action", "Switch to Beta (beta-2)Action"]);
  expect(logged).not.toHaveBeenCalled();
});
