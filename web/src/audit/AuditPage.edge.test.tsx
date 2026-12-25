import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import type { AuditEvent } from "../api/client";
import { json, member, notFromQuittance, renderApp, uuid, type Answer, type Routes } from "../test/server";
import { isDay, startOfDay } from "./dates";

const event = (id: string, action: AuditEvent["action"] = "session.signed_in"): AuditEvent => ({
  id,
  occurredAt: "2026-12-24T10:00:00Z",
  action,
  actor: { userId: member.userId, email: member.email },
  target: { type: "user", id: member.userId, email: member.email },
  details: {},
});

/** Two pages: the first has "new", the second "old". */
const twoPages: Answer = (request) =>
  Response.json(
    new URL(request.url).searchParams.has("cursor")
      ? { items: [event(uuid(2), "session.signed_out")] }
      : { items: [event(uuid(1))], nextCursor: "c2" },
  );

const start = (search: string, routes: Routes = {}) =>
  renderApp(`/audit-log${search}`, {
    "GET /api/v1/audit-events": json({ items: [event(uuid(1))] }),
    "GET /api/v1/members": json({ items: [member] }),
    ...routes,
  });

const asked = (sent: { route: string; url: URL }[]) => sent.filter((r) => r.route === "GET /api/v1/audit-events");

// DESIGN.md, 4.2: "Reload, Back, Forward and a shared link restore the same screen." Newer events push an older one off
// the first page, so a link that was right when it was copied leads to a list without its event soon after.
test("a link to an event that is not on the first page shows the event, or says that it does not", async () => {
  start(`?event=${uuid(2)}`, { "GET /api/v1/audit-events": twoPages });
  await screen.findByRole("row", { name: /Signed in/ });
  await waitFor(() => {
    const panel = screen.queryByRole("complementary", { name: "Selected event" });
    const explained = screen.queryByText(/event .*(not|no longer|older|further)/i);
    expect(panel ?? explained, "neither the event nor a sentence about it").not.toBeNull();
  });
});

/** A log without an end. Every page has one event, with its number as its id. */
const endless: Answer = (request) => {
  const n = Number(new URL(request.url).searchParams.get("cursor") ?? 1);
  return Response.json({ items: [event(uuid(n))], nextCursor: String(n + 1) });
};

test("looks for the event of a link on further pages, and leaves the address as it is", async () => {
  const { sent } = start(`?event=${uuid(4)}`, { "GET /api/v1/audit-events": endless });
  await screen.findByRole("complementary", { name: "Selected event" });
  expect(asked(sent)).toHaveLength(4);
  expect(screen.getByTestId("address").textContent).toBe(`?event=${uuid(4)}`);
});

test("says that the event of a link is not there, and offers both ways on", async () => {
  const { sent } = start(`?event=${uuid(11)}`, { "GET /api/v1/audit-events": endless });
  await screen.findByText("The event in this address is not among the events shown.");
  expect(asked(sent)).toHaveLength(10);
  await userEvent.click(screen.getByRole("button", { name: "Look further back" }));
  await screen.findByRole("complementary", { name: "Selected event" });
  expect(screen.queryByText(/not among the events shown/)).toBeNull();
});

test("an event that does not exist can be removed from the address", async () => {
  start("?event=nonsense");
  await screen.findByText(/This organisation has no such event/);
  expect(screen.queryByRole("button", { name: "Look further back" })).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "Remove it from the address" }));
  expect(screen.getByTestId("address").textContent).toBe("");
  expect(screen.queryByText(/not among the events shown/)).toBeNull();
  expect(document.activeElement).toBe(screen.getByRole("main"));
});

test("an address cannot make the browser load a whole log, but a person can go on", async () => {
  const { sent } = start("?pages=1000000", { "GET /api/v1/audit-events": endless });
  await screen.findByText("The first 10 events.");
  await new Promise((resolve) => setTimeout(resolve, 300));
  expect(asked(sent)).toHaveLength(10);
  await userEvent.click(screen.getByRole("button", { name: "Show more events" }));
  await screen.findByText("The first 11 events.");
  expect(asked(sent)).toHaveLength(11);
});

test.each(["0", "-1", "1.5", "nonsense", "NaN", ""])("asks for one page when the address says pages=%s", async (pages) => {
  const { sent } = start(`?pages=${pages}`, { "GET /api/v1/audit-events": twoPages });
  await screen.findByRole("row", { name: /Signed in/ });
  await screen.findByText("The first 1 event.");
  expect(asked(sent)).toHaveLength(1);
});

const gateway = notFromQuittance(() => new Response("gateway", { status: 502 }));

test("stops at the page that fails, and does not ask again by itself", async () => {
  const { sent } = start("?pages=5", {
    "GET /api/v1/audit-events": (request) =>
      new URL(request.url).searchParams.has("cursor")
        ? gateway(request)
        : Response.json({ items: [event(uuid(1))], nextCursor: "c2" }),
  });
  expect((await screen.findByRole("alert")).textContent).toContain("More events could not be loaded.");
  const before = asked(sent).length;
  await new Promise((resolve) => setTimeout(resolve, 300));
  expect(asked(sent)).toHaveLength(before);
  expect(screen.getByRole("row", { name: /Signed in/ })).toBeTruthy();
});

// The server reads RFC 3339, which has years of four digits.
test.each(["0001-01-01", "2024-02-29", "2026-12-31", "9999-12-31"])("the end of the day %s is a time that the server can read", (day) => {
  expect(isDay(day)).toBe(true);
  expect(startOfDay(day, 1)).toMatch(/^\d{4}-\d{2}-\d{2}T00:00:00\.000Z$/);
});

test.each(["2026-02-29", "2026-13-01", "2026-00-10", "2026-1-1", " 2026-01-01", "2026-01-01T00:00:00Z", "٢٠٢٦-٠١-٠١"])(
  "%s is not a day",
  (text) => {
    expect(isDay(text)).toBe(false);
  },
);

test("keys pressed while typing a day do not move through the list", async () => {
  start("");
  const row = await screen.findByRole("button", { name: "Signed in" });
  const from = screen.getByLabelText("From");
  await userEvent.type(from, "jk?/");
  expect(document.activeElement).toBe(from);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(row).not.toBe(document.activeElement);
  // Escape leaves the field and nothing else.
  await userEvent.keyboard("{Escape}");
  expect(document.activeElement).toBe(document.body);
});

test("an event with nothing but the needed members is shown whole", async () => {
  const bare: AuditEvent = { id: uuid(1), occurredAt: "2026-12-24T10:00:00Z", action: "setup.refused", details: { reason: "a reason that is new" } };
  start(`?event=${uuid(1)}`, { "GET /api/v1/audit-events": json({ items: [bare] }) });
  const panel = within(await screen.findByRole("complementary", { name: "Selected event" }));
  expect(panel.getByText("a reason that is new")).toBeTruthy();
  expect(panel.queryByText("undefined")).toBeNull();
  expect(panel.queryByRole("button", { name: /Copy/ })).toBeNull();
});
