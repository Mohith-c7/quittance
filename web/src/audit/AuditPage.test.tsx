import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import type { AuditEvent } from "../api/client";
import { internalError, json, member, never, problem, renderApp, type Routes } from "../test/server";
import { startOfDay } from "./dates";

const base = { occurredAt: "2026-12-24T10:00:00Z", clientIp: "192.0.2.1", requestId: "r" };
const events: AuditEvent[] = [
  {
    ...base,
    id: "1",
    action: "api_key.created",
    actor: { userId: "u", email: "ada@example.com" },
    target: { type: "api_key", id: "k" },
    details: { name: "CI import", prefix: "qtn_abcdefgh", role: "analyst" },
  },
  {
    ...base,
    id: "2",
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

const list = (sent: { route: string; url: URL }[]) => sent.filter((r) => r.route === "GET /api/v1/audit-events");

test("shows that the events are loading", async () => {
  start({ "GET /api/v1/audit-events": never });
  expect((await screen.findByText("Loading audit events…")).closest("[role=status]")).not.toBeNull();
});

test("lists who did what to whom", async () => {
  start();
  const created = within(await screen.findByRole("row", { name: /API key created/ }));
  expect(created.getByText("ada@example.com")).toBeTruthy();
  expect(created.getByText("CI import")).toBeTruthy();
  expect(created.getByText("prefix: qtn_abcdefgh, role: analyst")).toBeTruthy();
  const failed = within(screen.getByRole("row", { name: /Sign-in failed/ }));
  expect(failed.getByText("Not signed in")).toBeTruthy();
  expect(failed.getByText("bo@example.com")).toBeTruthy();
  expect(failed.getByText("reason: wrong password")).toBeTruthy();
});

test("loads older events with the cursor", async () => {
  const { routes, sent } = start({ "GET /api/v1/audit-events": json({ items: events.slice(0, 1), nextCursor: "c2" }) });
  await screen.findByRole("row", { name: /API key created/ });
  routes["GET /api/v1/audit-events"] = json({ items: events.slice(1) });
  await userEvent.click(screen.getByRole("button", { name: "Load more audit events" }));
  await screen.findByRole("row", { name: /Sign-in failed/ });
  expect(screen.getByRole("row", { name: /API key created/ })).toBeTruthy();
  expect(list(sent).at(-1)?.url.searchParams.get("cursor")).toBe("c2");
});

test("filters by event, person and days, and clears the filter", async () => {
  const { routes, sent } = start();
  await screen.findByRole("option", { name: "Bo (bo@example.com)" });
  await userEvent.selectOptions(screen.getByLabelText("Event"), "Sign-in failed");
  await userEvent.selectOptions(screen.getByLabelText("Caused by"), "Bo (bo@example.com)");
  await userEvent.type(screen.getByLabelText("From day"), "2026-12-01");
  await userEvent.type(screen.getByLabelText("To day"), "2026-12-31");
  routes["GET /api/v1/audit-events"] = json({ items: [] });
  await userEvent.click(screen.getByRole("button", { name: "Apply" }));
  await screen.findByText("No event matches the filter.");
  expect(Object.fromEntries(list(sent).at(-1)?.url.searchParams ?? [])).toEqual({
    action: "session.sign_in_failed",
    actorUserId: member.userId,
    from: new Date(2026, 11, 1).toISOString(),
    // The last day is included.
    to: new Date(2027, 0, 1).toISOString(),
  });
  expect(screen.getByLabelText<HTMLSelectElement>("Event").value).toBe("session.sign_in_failed");

  await userEvent.click(screen.getByRole("button", { name: "Clear" }));
  await screen.findByText("There are no events yet.");
  expect(list(sent).at(-1)?.url.search).toBe("");
});

test("shows a filter from the address that the server rejects at its field", async () => {
  const { sent } = start(
    {
      "GET /api/v1/audit-events": problem(422, "validation_failed", "Not valid.", [
        { field: "action", message: "Unknown action." },
      ]),
    },
    "?action=nonsense&from=yesterday",
  );
  await screen.findByText("Unknown action.");
  const event = screen.getByLabelText<HTMLSelectElement>("Event");
  expect(event.value).toBe("nonsense");
  expect(event.getAttribute("aria-invalid")).toBe("true");
  expect(list(sent)[0]?.url.search).toBe("?from=yesterday&action=nonsense");
});

test("explains that the events, or only the members, could not be loaded", async () => {
  start({ "GET /api/v1/audit-events": internalError, "GET /api/v1/members": internalError });
  expect((await screen.findByRole("alert")).textContent).toContain("The audit events could not be loaded.");
  await screen.findByText("The members could not be loaded.");
});

test("the person can be anyone, also in a large organisation", async () => {
  const { sent } = start({
    "GET /api/v1/members": (request) =>
      Response.json(
        new URL(request.url).searchParams.has("cursor")
          ? { items: [{ ...member, userId: "z", displayName: "Zoe" }] }
          : { items: [member], nextCursor: "c2" },
      ),
  });
  await screen.findByRole("option", { name: "Zoe (bo@example.com)" });
  expect(sent.filter((r) => r.route === "GET /api/v1/members")).toHaveLength(2);
});

test("a day begins in the time zone of the user", () => {
  expect(startOfDay("2026-02-28", 1)).toBe(new Date(2026, 2, 1).toISOString());
  expect(startOfDay("nonsense")).toBe("nonsense");
});
