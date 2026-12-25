import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import { internalError, json, member, noContent, renderApp } from "../test/server";

const key = {
  id: "f0000000-0000-7000-8000-000000000001",
  name: "CI import",
  prefix: "qtn_abcdefgh",
  role: "analyst",
  createdAt: "2026-12-01T10:00:00Z",
  createdBy: { userId: member.userId, email: "ada@example.com" },
};

/** An answer that waits until the test lets it go. */
function held(answer: (request: Request) => Response | Promise<Response>) {
  let release: () => void = () => undefined;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  return {
    release: () => {
      release();
    },
    answer: async (request: Request) => {
      await gate;
      return answer(request);
    },
  };
}

// DESIGN.md, 6.15: "A failure stays until dismissed." Whoever closes the question while the request is on its way must
// still learn that the key works on: they believe that they have just revoked it.
test("a revocation that fails after its dialog was closed is reported", async () => {
  const revoke = held(internalError);
  renderApp("/api-keys", { "GET /api/v1/api-keys": json({ items: [key] }), [`DELETE /api/v1/api-keys/${key.id}`]: revoke.answer });
  await userEvent.click(await screen.findByRole("button", { name: "Revoke CI import" }));
  await userEvent.click(screen.getByRole("button", { name: "Revoke the key" }));
  await userEvent.keyboard("{Escape}");
  revoke.release();
  expect((await screen.findByRole("alert")).textContent).toMatch(/status 500/);
});

test("a revocation that succeeds after its dialog was closed is reported", async () => {
  const revoke = held(noContent);
  renderApp("/api-keys", { "GET /api/v1/api-keys": json({ items: [key] }), [`DELETE /api/v1/api-keys/${key.id}`]: revoke.answer });
  await userEvent.click(await screen.findByRole("button", { name: "Revoke CI import" }));
  await userEvent.click(screen.getByRole("button", { name: "Revoke the key" }));
  await userEvent.keyboard("{Escape}");
  revoke.release();
  await screen.findByText("The key CI import has been revoked");
});

test("disabling a person that fails after its dialog was closed is reported", async () => {
  const update = held(internalError);
  renderApp("/members", {
    "GET /api/v1/members": json({ items: [member] }),
    [`PATCH /api/v1/members/${member.userId}`]: update.answer,
  });
  await userEvent.click(await screen.findByRole("button", { name: "Actions for Bo" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Disable…" }));
  await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Disable" }));
  await userEvent.keyboard("{Escape}");
  update.release();
  expect((await screen.findByRole("alert")).textContent).toMatch(/status 500/);
});

test("the new API key cannot be lost by closing the form while it is made", async () => {
  const secret = `qtn_${"canary-".repeat(6)}0`;
  const create = held(json({ apiKey: key, secret }, 201));
  renderApp("/api-keys", { "GET /api/v1/api-keys": json({ items: [] }), "POST /api/v1/api-keys": create.answer });
  await userEvent.click(await screen.findByRole("button", { name: "Create an API key" }));
  await userEvent.type(screen.getByLabelText("Name"), "CI import");
  await userEvent.click(screen.getByRole("button", { name: "Create the key" }));
  await userEvent.keyboard("{Escape}{Escape}");
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  create.release();
  expect(await screen.findByText(secret)).toBeTruthy();
});

// React Router opens a page with a slash at its end too.
test.each(["/members", "/members/"])("the settings know which page %s is", async (path) => {
  renderApp(path, { "GET /api/v1/members": json({ items: [member] }) });
  await screen.findByRole("heading", { level: 1, name: "People" });
  const settings = within(screen.getByRole("navigation", { name: "Settings" }));
  expect(settings.getByRole("link", { name: "People" }).getAttribute("aria-current")).toBe("page");
  expect(screen.getByLabelText<HTMLSelectElement>("Settings page").value).not.toBe("");
});
