import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import { adminSession, expectBusy, json, never, problem, renderApp, unauthenticated, type Answer } from "../test/server";

const start = (answer: Answer) =>
  renderApp("/sign-in", { "GET /api/v1/session": unauthenticated, "POST /api/v1/session": answer });

async function signIn() {
  await userEvent.type(await screen.findByLabelText("Email"), "ada@example.com");
  // Enter submits: the form works without a mouse.
  await userEvent.type(screen.getByLabelText("Password"), "correct horse battery{Enter}");
}

test("signs in", async () => {
  const { sent } = start(json(adminSession));
  await signIn();
  await screen.findByRole("heading", { level: 1, name: "Overview" });
  expect(sent.find((r) => r.route === "POST /api/v1/session")?.body).toEqual({
    email: "ada@example.com",
    password: "correct horse battery",
  });
});

test("shows that it is signing in, and cannot be submitted twice", async () => {
  const { sent } = start(never);
  await signIn();
  await expectBusy(await screen.findByRole("button", { name: "Signing in…" }), sent);
  await userEvent.type(screen.getByLabelText("Password"), "{Enter}");
  expect(sent.filter((r) => r.route === "POST /api/v1/session")).toHaveLength(1);
});

test("asks for missing values without a request", async () => {
  const { sent } = start(never);
  await userEvent.click(await screen.findByRole("button", { name: "Sign in" }));
  expect(screen.getAllByText("Fill in this field.")).toHaveLength(2);
  expect(sent.some((r) => r.route === "POST /api/v1/session")).toBe(false);
});

test("shows wrong credentials without calling it an ended session", async () => {
  start(problem(401, "invalid_credentials", "The account is disabled."));
  await signIn();
  expect((await screen.findByRole("alert")).textContent).toBe("The email or password is not right.");
  expect(screen.queryByText(/Your session ended/)).toBeNull();
});

test("shows a rejected value at its field", async () => {
  start(
    problem(422, "validation_failed", "The request is not valid.", [
      { field: "email", message: "Must be an email address." },
    ]),
  );
  await signIn();
  await screen.findByText("Must be an email address.");
  expect(document.activeElement).toBe(screen.getByLabelText("Email"));
  expect(screen.queryByRole("alert")).toBeNull();
});

test.each([
  ["1", "Try again in 1 second."],
  ["29", "Try again in 29 seconds."],
  ["300", "Try again in 5 minutes."],
])("says how long to wait after too many attempts (%s)", async (seconds, text) => {
  start(
    () =>
      new Response(JSON.stringify({ type: "about:blank", title: "Too Many Requests", status: 429, code: "rate_limited", detail: "Too many attempts. Try again later." }), {
        status: 429,
        headers: { "Content-Type": "application/problem+json", "Retry-After": seconds },
      }),
  );
  await signIn();
  expect((await screen.findByRole("alert")).textContent).toContain(text);
});

test("shows that the server cannot be reached", async () => {
  start(() => {
    throw new TypeError("Failed to fetch");
  });
  await signIn();
  expect((await screen.findByRole("alert")).textContent).toBe("The server could not be reached.");
});
