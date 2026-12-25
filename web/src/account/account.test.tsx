import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import type { Session } from "../api/client";
import {
  adminSession,
  chooseInAccountMenu,
  expectBusy,
  internalError,
  json,
  never,
  noContent,
  problem,
  renderApp,
  unauthenticated,
} from "../test/server";

const temporary: Session = {
  ...adminSession,
  user: { ...adminSession.user, mustChangePassword: true },
  permissions: [],
};

async function change(currentLabel: string, repeated = "a new long password") {
  await userEvent.type(await screen.findByLabelText(currentLabel), "the old password");
  await userEvent.type(screen.getByLabelText("New password"), "a new long password");
  await userEvent.type(screen.getByLabelText("Repeat the new password"), repeated);
  await userEvent.click(screen.getByRole("button", { name: "Change password" }));
}

test.each(["/", "/members", "/profile"])("%s is closed until a temporary password is replaced", async (path) => {
  const { sent } = renderApp(path, {
    "GET /api/v1/session": json(temporary),
    "PUT /api/v1/account/password": json({ ...adminSession, csrfToken: "second-token-that-is-as-long-as-a-real-one-is" }),
  });
  await screen.findByRole("heading", { name: "Choose a new password" });
  expect(screen.queryByRole("navigation")).toBeNull();
  await change("Temporary password");
  await screen.findByRole("heading", { level: 1, name: "Overview" });
  expect(sent.find((r) => r.route === "PUT /api/v1/account/password")).toMatchObject({
    csrf: adminSession.csrfToken,
    body: { currentPassword: "the old password", newPassword: "a new long password" },
  });
});

test("someone with a temporary password can sign out instead", async () => {
  const { routes } = renderApp("/", {
    "GET /api/v1/session": json(temporary),
    "DELETE /api/v1/session": internalError,
  });
  await userEvent.click(await screen.findByRole("button", { name: "Sign out" }));
  expect((await screen.findByRole("alert")).textContent).toContain("status 500");
  routes["DELETE /api/v1/session"] = noContent;
  routes["GET /api/v1/session"] = unauthenticated;
  await userEvent.click(screen.getByRole("button", { name: "Sign out" }));
  await screen.findByRole("heading", { name: "Sign in" });
});

test("the account page shows the account and its roles", async () => {
  renderApp("/profile");
  await screen.findByRole("heading", { name: "Your account" });
  expect(screen.getByText("Role in Acme").nextSibling?.textContent).toBe("Admin");
  expect(screen.getByText("Operator").nextSibling?.textContent).toBe("Yes, of this installation");
  expect(screen.getAllByText("ada@example.com").length).toBeGreaterThan(0);
});

test("changing the password in the profile uses the new session and empties the form", async () => {
  const { routes, sent } = renderApp("/profile", {
    "PUT /api/v1/account/password": json({ ...adminSession, csrfToken: "second-token-that-is-as-long-as-a-real-one-is" }),
    "DELETE /api/v1/session": never,
  });
  await change("Current password");
  await screen.findByText("Your password has been changed");
  expect(screen.getByLabelText<HTMLInputElement>("New password").value).toBe("");
  routes["GET /api/v1/session"] = never;
  await chooseInAccountMenu("Sign out");
  await waitFor(() => {
    expect(sent.find((r) => r.route === "DELETE /api/v1/session")?.csrf).toBe("second-token-that-is-as-long-as-a-real-one-is");
  });
});

test("shows a wrong current password, a rejected new one and different repetitions at their fields", async () => {
  const { routes, sent } = renderApp("/profile", {
    "PUT /api/v1/account/password": problem(403, "current_password_incorrect", "The current password is wrong."),
  });
  await change("Current password", "something else");
  await screen.findByText("The passwords are not the same.");
  expect(sent.some((r) => r.route === "PUT /api/v1/account/password")).toBe(false);

  await userEvent.clear(screen.getByLabelText("Repeat the new password"));
  await userEvent.type(screen.getByLabelText("Repeat the new password"), "a new long password{Enter}");
  await screen.findByText("The current password is wrong.");
  expect(screen.getByLabelText("Current password").getAttribute("aria-invalid")).toBe("true");

  routes["PUT /api/v1/account/password"] = problem(422, "validation_failed", "Not valid.", [
    { field: "newPassword", message: "Must differ from the current password." },
  ]);
  await userEvent.click(screen.getByRole("button", { name: "Change password" }));
  await screen.findByText("Must differ from the current password.");
  expect(screen.getByLabelText("New password").getAttribute("aria-invalid")).toBe("true");
});

test("shows a failure of the server and that a change is in progress", async () => {
  const { routes, sent } = renderApp("/profile", { "PUT /api/v1/account/password": internalError });
  await change("Current password");
  expect((await screen.findByRole("alert")).textContent).toContain("status 500");
  routes["PUT /api/v1/account/password"] = never;
  await userEvent.click(screen.getByRole("button", { name: "Change password" }));
  await expectBusy(await screen.findByRole("button", { name: "Changing…" }), sent);
});
