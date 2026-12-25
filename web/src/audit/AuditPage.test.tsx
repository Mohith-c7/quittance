import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";

import type { AuditEvent } from "../api/client";
import { setMedia } from "../test/browser";
import { adminSession, internalError, json, member, never, orgA, problem, renderApp, uuid, type Routes } from "../test/server";
import { startOfDay } from "./dates";

const base = { occurredAt: "2026-12-24T10:00:00Z", clientIp: "192.0.2.1", requestId: "r" };
const events: AuditEvent[] = [
  {
    ...base,
    id: uuid(1),
    action: "api_key.created",
    actor: { userId: adminSession.user.id, email: "ada@example.com" },
    target: { type: "api_key", id: uuid(31) },
    details: { name: "CI import", prefix: "qtn_abcdefgh", role: "analyst" },
  },
  {
    ...base,
    id: uuid(2),
    action: "session.sign_in_failed",
    target: { type: "user", id: member.userId, email: member.email },
    details: { reason: "wrong_password" },
  },
];

const start = (routes: Routes = {}, search = "") =>
  renderApp(`/audit-log${search}`, {
    "GET /api/v1/audit-events": json({ items: events }),
    "GET /api/v1/members": json({ items: [member] }),
    ...routes,
  });

/** The query of the address of the page. */
const address = () => screen.getByTestId("address").textContent;
const list = (sent: { route: string; url: URL }[]) => sent.filter((r) => r.route === "GET /api/v1/audit-events");

test("shows that the events are loading", async () => {
  start({ "GET /api/v1/audit-events": never });
  expect((await screen.findByText("Loading events…")).closest("[role=status]")).not.toBeNull();
});

test("says what is recorded, the ledger and the policy too, above the list and while it is empty", async () => {
  start({ "GET /api/v1/audit-events": json({ items: [] }) });
  const empty = await screen.findByText(/will be listed here/);
  for (const text of [empty, screen.getByText(/Nobody can change or delete an entry here/)]) {
    for (const kind of ["sign-in", "people", "API keys", "organisations", "policy", "ledger"]) {
      expect(text.textContent).toContain(kind);
    }
  }
});

test("lists who did what to whom; how a key begins is left to the panel", async () => {
  start();
  const created = within(await screen.findByRole("row", { name: /API key created/ }));
  expect(created.getByText("ada@example.com")).toBeTruthy();
  expect(created.getByText("CI import")).toBeTruthy();
  expect(created.getByText("Analyst")).toBeTruthy();
  expect(document.body.textContent).not.toContain("qtn_");
  const failed = within(screen.getByRole("row", { name: /Sign-in failed/ }));
  expect(failed.getByText("Not signed in")).toBeTruthy();
  expect(failed.getByText("bo@example.com")).toBeTruthy();
  expect(failed.getByText("Wrong password")).toBeTruthy();
  expect(screen.getByText(/^2 events/).closest("[role=status]")).not.toBeNull();
});

test("loads older events with the cursor, and has in its address how many pages are shown", async () => {
  const { sent } = start({
    "GET /api/v1/audit-events": (request) =>
      Response.json(
        new URL(request.url).searchParams.has("cursor")
          ? { items: events.slice(1) }
          : { items: events.slice(0, 1), nextCursor: "c2" },
      ),
  });
  await screen.findByRole("row", { name: /API key created/ });
  expect(screen.getByText("The first 1 event.")).toBeTruthy();
  await userEvent.click(screen.getByRole("button", { name: "Show more events" }));
  await screen.findByRole("row", { name: /Sign-in failed/ });
  expect(screen.getByRole("row", { name: /API key created/ })).toBeTruthy();
  expect(list(sent).at(-1)?.url.searchParams.get("cursor")).toBe("c2");
  expect(address()).toBe("?pages=2");
  expect(screen.queryByRole("button", { name: "Show more events" })).toBeNull();
});

test("shows as many pages as the address says", async () => {
  const { sent } = start(
    {
      "GET /api/v1/audit-events": (request) =>
        Response.json(
          new URL(request.url).searchParams.has("cursor")
            ? { items: events.slice(1) }
            : { items: events.slice(0, 1), nextCursor: "c2" },
        ),
    },
    "?pages=3",
  );
  await screen.findByRole("row", { name: /Sign-in failed/ });
  // There are only two.
  expect(list(sent)).toHaveLength(2);
});

test("more events load at a press also after the list could not be refreshed", async () => {
  const pages: Routes[string] = (request) =>
    Response.json(
      new URL(request.url).searchParams.has("cursor")
        ? { items: events.slice(1) }
        : { items: events.slice(0, 1), nextCursor: "c2" },
    );
  const { routes, client } = start({ "GET /api/v1/audit-events": pages });
  await screen.findByRole("row", { name: /API key created/ });
  routes["GET /api/v1/audit-events"] = internalError;
  void client.refetchQueries({ queryKey: ["data"] });
  await screen.findByText("The events below may be out of date.");
  routes["GET /api/v1/audit-events"] = pages;
  await userEvent.click(screen.getByRole("button", { name: "Show more events" }));
  await screen.findByRole("row", { name: /Sign-in failed/ });
  expect(screen.queryByText("The events below may be out of date.")).toBeNull();
  expect(address()).toBe("?pages=2");
});

test("every load begins without still rows, also after a filter has changed", async () => {
  const { routes } = start();
  await screen.findByRole("row", { name: /API key created/ });
  await new Promise((resolve) => setTimeout(resolve, 400));
  routes["GET /api/v1/audit-events"] = never;
  await userEvent.selectOptions(screen.getByLabelText("Event"), "Sign-in failed");
  await screen.findByText("Loading events…");
  const still = () => document.querySelectorAll("tr[aria-hidden]").length;
  expect(still()).toBe(0);
  await waitFor(() => {
    expect(still()).toBe(5);
  });
});

test("each filter applies at once, and the filters can be cleared", async () => {
  const { routes, sent } = start({}, `?pages=2&event=${uuid(1)}`);
  await screen.findByRole("option", { name: "Bo (bo@example.com)" });
  await userEvent.selectOptions(screen.getByLabelText("Event"), "Sign-in failed");
  // Another list begins at its first page and has no selected event.
  expect(address()).toBe("?action=session.sign_in_failed");
  await userEvent.selectOptions(screen.getByLabelText("Person"), "Bo (bo@example.com)");
  await userEvent.type(screen.getByLabelText("From"), "2026-12-01");
  routes["GET /api/v1/audit-events"] = json({ items: [] });
  await userEvent.type(screen.getByLabelText("To"), "2026-12-31");
  await screen.findByText("No event matches these filters");
  expect(Object.fromEntries(list(sent).at(-1)?.url.searchParams ?? [])).toEqual({
    limit: "100",
    action: "session.sign_in_failed",
    actorUserId: member.userId,
    from: "2026-12-01T00:00:00.000Z",
    // The last day is included.
    to: "2027-01-01T00:00:00.000Z",
  });
  expect(screen.getByLabelText<HTMLSelectElement>("Event").value).toBe("session.sign_in_failed");
  expect(
    screen.getByText(
      "The event is Sign-in failed, one person is chosen, the first day is 2026-12-01 and the last day is 2026-12-31.",
    ),
  ).toBeTruthy();

  const [clear] = screen.getAllByRole("button", { name: "Clear filters" });
  if (clear === undefined) throw new Error("there is no button that clears the filters");
  await userEvent.click(clear);
  await screen.findByText("No events yet");
  expect(address()).toBe("");
  expect(screen.getByLabelText<HTMLInputElement>("From").value).toBe("");
  expect(document.activeElement).toBe(screen.getByLabelText("Event"));
});

test("says that a day does not exist when the person leaves the field, and asks the server nothing", async () => {
  const { sent } = start();
  await screen.findByRole("row", { name: /API key created/ });
  const from = screen.getByLabelText("From");
  await userEvent.type(from, "2026-02-31");
  expect(from.getAttribute("aria-invalid")).toBe("false");
  await userEvent.tab();
  expect(from.getAttribute("aria-invalid")).toBe("true");
  expect(document.getElementById(from.getAttribute("aria-describedby") ?? "")?.textContent).toBe(
    "Write a day that exists, such as 2026-12-24.",
  );
  expect(list(sent)).toHaveLength(1);
  await userEvent.clear(from);
  expect(from.getAttribute("aria-invalid")).toBe("false");
});

test("explains a filter from the address that the server rejects, and offers a way out", async () => {
  const { routes, sent } = start(
    {
      "GET /api/v1/audit-events": problem(422, "validation_failed", "Not valid.", [
        { field: "action", message: "Unknown action." },
      ]),
    },
    "?action=nonsense&from=yesterday",
  );
  const alert = within(await screen.findByRole("alert"));
  expect(alert.getByText(/names an event that does not exist/)).toBeTruthy();
  // The filters show what is applied, and the head of the table stays.
  expect(screen.getByLabelText<HTMLSelectElement>("Event").value).toBe("nonsense");
  expect(screen.getByLabelText("From").getAttribute("aria-invalid")).toBe("true");
  expect(screen.getByRole("columnheader", { name: "Target" })).toBeTruthy();
  expect(list(sent)[0]?.url.search).toBe("?from=yesterday&limit=100&action=nonsense");
  routes["GET /api/v1/audit-events"] = json({ items: events });
  await userEvent.click(alert.getByRole("button", { name: "Clear filters" }));
  await screen.findByRole("row", { name: /API key created/ });
});

test("the panel shows all of an event, follows the keys, and gives the focus back", async () => {
  start();
  const opener = await screen.findByRole("button", { name: "API key created" });
  await userEvent.click(opener);
  const panel = () => within(screen.getByRole("complementary", { name: "Selected event" }));
  expect(address()).toBe(`?event=${uuid(1)}`);
  expect(panel().getByRole("heading", { name: "API key created" })).toBeTruthy();
  expect(panel().getByRole("button", { name: /Copy request ID/ }).textContent).toContain("r");
  expect(panel().getByText("The server log has the same ID.")).toBeTruthy();
  expect(panel().getByText("Begins with").nextSibling?.textContent).toBe("qtn_abcdefgh");

  await userEvent.keyboard("j");
  expect(address()).toBe(`?event=${uuid(2)}`);
  expect(panel().getByRole("heading", { name: "Sign-in failed" })).toBeTruthy();
  // There is no other.
  await userEvent.keyboard("j");
  expect(address()).toBe(`?event=${uuid(2)}`);
  await userEvent.click(panel().getByRole("button", { name: "Previous event" }));
  expect(address()).toBe(`?event=${uuid(1)}`);
  await userEvent.keyboard("{Escape}");
  expect(screen.queryByRole("complementary")).toBeNull();
  expect(address()).toBe("");
  expect(document.activeElement).toBe(opener);

  // Without the panel the same keys go from row to row, and Enter opens.
  await userEvent.keyboard("j");
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Sign-in failed" }));
  await userEvent.keyboard("k{Enter}");
  expect(address()).toBe(`?event=${uuid(1)}`);
});

test("the keys bring the next row into view, and the focus goes along if it is in the list", async () => {
  setMedia("(min-width: 87.5rem)");
  start();
  await userEvent.click(await screen.findByRole("button", { name: "API key created" }));
  const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
  await userEvent.keyboard("j");
  const next = screen.getByRole("button", { name: "Sign-in failed" });
  expect(document.activeElement).toBe(next);
  expect(scroll.mock.contexts).toEqual([next.closest("tr")]);
  expect(scroll).toHaveBeenCalledExactlyOnceWith({ block: "nearest" });
  await userEvent.keyboard("{Enter}");
  expect(address()).toBe(`?event=${uuid(2)}`);
  // The buttons of the panel scroll too, and keep the focus.
  const previous = screen.getByRole("button", { name: "Previous event" });
  await userEvent.click(previous);
  expect(document.activeElement).toBe(previous);
  expect(scroll).toHaveBeenCalledTimes(2);
});

test("a row opens at a click anywhere in it, and an address with an event opens it", async () => {
  start({}, `?event=${uuid(2)}`);
  await screen.findByRole("complementary", { name: "Selected event" });
  await userEvent.click(screen.getByRole("cell", { name: "CI import" }));
  expect(address()).toBe(`?event=${uuid(1)}`);
});

test("an address with an event brings its row into sight once, and a press does not", async () => {
  const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
  const { client } = start({}, `?event=${uuid(2)}`);
  await screen.findByRole("complementary", { name: "Selected event" });
  const row = screen.getByRole("row", { name: /Sign-in failed/ });
  expect(scroll.mock.contexts).toEqual([row]);
  expect(scroll).toHaveBeenCalledExactlyOnceWith({ block: "center" });

  // The list is loaded again whenever the person comes back to the window. That must not move the page.
  await act(() => client.refetchQueries({ queryKey: ["data"] }));
  await userEvent.click(screen.getByRole("cell", { name: "CI import" }));
  expect(address()).toBe(`?event=${uuid(1)}`);
  expect(scroll).toHaveBeenCalledTimes(1);
});

test("Back to an address with an event brings its row into sight again", async () => {
  const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
  const { router } = start({}, `?event=${uuid(2)}`);
  await screen.findByRole("complementary", { name: "Selected event" });
  await userEvent.selectOptions(screen.getByLabelText("Event"), "Sign-in failed");
  expect(address()).toBe("?action=session.sign_in_failed");
  expect(scroll).toHaveBeenCalledTimes(1);
  await act(() => router.navigate(-1));
  await screen.findByRole("complementary", { name: "Selected event" });
  expect(scroll).toHaveBeenCalledTimes(2);
});

test("an event on a later page is brought into sight once its page is there", async () => {
  const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
  start(
    {
      "GET /api/v1/audit-events": (request) =>
        Response.json(
          new URL(request.url).searchParams.has("cursor")
            ? { items: events.slice(1) }
            : { items: events.slice(0, 1), nextCursor: "c2" },
        ),
    },
    `?event=${uuid(2)}`,
  );
  await screen.findByRole("complementary", { name: "Selected event" });
  expect(scroll.mock.contexts).toEqual([screen.getByRole("row", { name: /Sign-in failed/ })]);
});

test("explains what the ledger and the policy record, also when an API key did it", async () => {
  const organization = { type: "organization", id: orgA.id } as const;
  const [older, newer] = ["ed25519:" + "a".repeat(64), "ed25519:" + "b".repeat(64)];
  start({
    "GET /api/v1/audit-events": json({
      items: [
        { ...base, id: uuid(3), action: "ledger.key_rotated", actor: { userId: adminSession.user.id, email: "ada@example.com" }, target: organization, details: { seq: "7", from: older, to: newer } },
        { ...base, id: uuid(4), action: "ledger.checkpoint_issued", target: organization, details: { seq: "8", checkpointId: uuid(41), apiKeyId: uuid(31) } },
        { ...base, id: uuid(5), action: "policy.changed", target: organization, details: { seq: "9", "policy.quorumM": "2 -> 3", "policy.fourEyes": "false -> true" } },
      ],
    }),
  });
  const panel = () => within(screen.getByRole("complementary", { name: "Selected event" }));
  const fact = (label: string) => panel().getByText(label).nextSibling?.textContent;

  const rotated = within(await screen.findByRole("row", { name: /Ledger key replaced/ }));
  expect(rotated.getByText("Entry #7")).toBeTruthy();
  await userEvent.click(rotated.getByRole("button"));
  expect(fact("Ledger entry")).toBe("#7");
  expect(fact("Old key")).toContain("ed25519:aaaaaaaa…aaaaaa");
  expect(fact("New key")).toContain("ed25519:bbbbbbbb…bbbbbb");
  expect(panel().queryByText("Old role")).toBeNull();

  const issued = within(screen.getByRole("row", { name: /Ledger checkpoint issued/ }));
  expect(issued.getByText("An API key")).toBeTruthy();
  expect(issued.queryByText("Not signed in")).toBeNull();

  await userEvent.click(screen.getByRole("button", { name: "Policy changed" }));
  expect(fact("Vantage points that must agree")).toBe("2 to 3");
  expect(fact("Approval by another person")).toBe("no to yes");
});

test("explains what is recorded about domains, findings and packs", async () => {
  const domain = { type: "domain", id: uuid(51) } as const;
  start({
    "GET /api/v1/audit-events": json({
      items: [
        { ...base, id: uuid(6), action: "hostname.added", target: domain, details: { hostname: "shop.example.com" } },
        { ...base, id: uuid(7), action: "domain.added", target: domain, details: { domain: "example.com", seq: "12", restoredHostnames: "3" } },
        {
          ...base,
          id: uuid(8),
          action: "finding.file_uploaded",
          target: { type: "organization", id: orgA.id },
          details: { sha256: "c".repeat(64), accepted: "31", rejected: "2", openedCases: "28", newHostnames: "4" },
        },
        {
          ...base,
          id: uuid(9),
          action: "pack.created",
          target: { type: "pack", id: uuid(52) },
          details: { fromEntry: "4", toEntry: "90", headEntry: "95", from: "2026-12-01T00:00:00Z", to: "2026-12-24T07:40:55.483Z" },
        },
      ],
    }),
  });
  const panel = () => within(screen.getByRole("complementary", { name: "Selected event" }));
  const fact = (label: string) => panel().getByText(label).nextSibling?.textContent;
  const row = (name: RegExp) => within(screen.getByRole("row", { name }));

  await screen.findByRole("row", { name: /Host name added/ });
  expect(row(/Host name added/).getByText("shop.example.com")).toBeTruthy();
  expect(row(/Domain added/).getByText("example.com")).toBeTruthy();
  expect(row(/Findings imported/).getByText("31 accepted, 2 rejected")).toBeTruthy();
  expect(row(/Evidence pack created/).getByText("Entries #4 to #90")).toBeTruthy();

  await userEvent.click(screen.getByRole("button", { name: "Domain added" }));
  expect(fact("Host names that came back")).toBe("3");
  await userEvent.click(screen.getByRole("button", { name: "Findings imported" }));
  expect(["Lines accepted", "Lines rejected", "Cases opened", "New host names"].map(fact)).toEqual(["31", "2", "28", "4"]);
  expect(fact("Digest of the file")).toContain("cccc");
  await userEvent.click(screen.getByRole("button", { name: "Evidence pack created" }));
  expect(fact("Until")).toBe("24 Dec, 07:40");
  expect(fact("Ledger head")).toBe("#95");
  expect(panel().queryByText("Old role")).toBeNull();
});

test("a command on the server is not somebody who was not signed in", async () => {
  start({
    "GET /api/v1/audit-events": json({
      items: [{ id: uuid(3), occurredAt: base.occurredAt, action: "user.password_reset", target: { type: "user", id: member.userId, email: "bo@example.com" }, details: {} }],
    }),
  });
  const row = within(await screen.findByRole("row", { name: /Password reset/ }));
  expect(row.getByText("Command on the server")).toBeTruthy();
});

test("explains that the events, or only the members, could not be loaded", async () => {
  start({ "GET /api/v1/audit-events": internalError, "GET /api/v1/members": internalError });
  expect((await screen.findByRole("alert")).textContent).toContain("The events could not be loaded");
  await screen.findByText("The people could not be loaded.");
});

test("the person can be anyone, also in a large organisation", async () => {
  const { sent } = start({
    "GET /api/v1/members": (request) =>
      Response.json(
        new URL(request.url).searchParams.has("cursor")
          ? { items: [{ ...member, userId: uuid(26), displayName: "Zoe" }] }
          : { items: [member], nextCursor: "c2" },
      ),
  });
  await screen.findByRole("option", { name: "Zoe (bo@example.com)" });
  expect(sent.filter((r) => r.route === "GET /api/v1/members")).toHaveLength(2);
});

test("a day begins at midnight in UTC, wherever the user is", () => {
  expect(startOfDay("2026-02-28")).toBe("2026-02-28T00:00:00.000Z");
  expect(startOfDay("2026-02-28", 1)).toBe("2026-03-01T00:00:00.000Z");
  expect(startOfDay("2026-02-31")).toBe("2026-02-31");
  expect(startOfDay("nonsense")).toBe("nonsense");
});
