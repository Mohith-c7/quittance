import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";

import {
  adminSession,
  chooseInAccountMenu,
  internalError,
  json,
  leftBehind,
  never,
  noContent,
  orgA,
  problem,
  renderApp,
  unauthenticated,
  type Routes,
} from "../test/server";

const organization = { id: orgA.id, slug: "acme", name: "Acme", createdAt: "2026-12-24T10:00:00Z" };

const start = (routes: Routes = {}, path = "/") =>
  renderApp(path, {
    "GET /api/v1/session": unauthenticated,
    "GET /api/v1/setup/status": json({ setupNeeded: true }),
    ...routes,
  });

async function fill(repeated = "correct horse battery") {
  await userEvent.type(await screen.findByLabelText("Setup token"), "the-token");
  await userEvent.type(screen.getByLabelText("Organisation name"), "Ácme & Söhne");
  await userEvent.type(screen.getByLabelText("Your name"), "Ada");
  await userEvent.type(screen.getByLabelText("Email"), "ada@example.com");
  await userEvent.type(screen.getByLabelText("Password"), "correct horse battery");
  await userEvent.type(screen.getByLabelText("Repeat the password"), repeated);
}

const submit = () => userEvent.click(screen.getByRole("button", { name: "Set up and sign in" }));

test("a new installation leads to the setup, which then leads into the application", async () => {
  const { sent, client } = start({
    "POST /api/v1/setup": json(organization, 201),
    "POST /api/v1/session": json(adminSession),
  });
  await screen.findByRole("heading", { name: "Set up Quittance" });
  await fill();
  expect(screen.getByLabelText<HTMLInputElement>("Organisation short name").value).toBe("acme-sohne");
  await submit();

  await screen.findByRole("heading", { level: 1, name: "Overview" });
  expect(sent.find((r) => r.route === "POST /api/v1/setup")?.body).toEqual({
    setupToken: "the-token",
    organizationName: "Ácme & Söhne",
    organizationSlug: "acme-sohne",
    displayName: "Ada",
    email: "ada@example.com",
    password: "correct horse battery",
  });
  expect(sent.find((r) => r.route === "POST /api/v1/session")?.body).toEqual({
    email: "ada@example.com",
    password: "correct horse battery",
  });
  await waitFor(() => {
    expect(leftBehind(client)).not.toContain("correct horse battery");
  });
});

test("leads to sign-in with the address filled in if only the sign-in after the setup fails", async () => {
  start({ "POST /api/v1/setup": json(organization, 201), "POST /api/v1/session": internalError });
  await fill();
  await submit();
  await screen.findByRole("heading", { name: "Sign in" });
  expect(screen.getByText("Quittance is set up. Sign in to continue.")).toBeTruthy();
  expect(screen.getByLabelText<HTMLInputElement>("Email").value).toBe("ada@example.com");
});

const setUpNotice = "Quittance is set up. Sign in to continue.";

test("the sign-in page says nothing about the setup to whoever comes after the first admin", async () => {
  start({
    "POST /api/v1/setup": json(organization, 201),
    "POST /api/v1/session": json(adminSession),
    "DELETE /api/v1/session": noContent,
  });
  await fill();
  await submit();
  await chooseInAccountMenu("Sign out");
  await screen.findByRole("heading", { name: "Sign in" });
  expect(screen.queryByText(setUpNotice)).toBeNull();
  expect(screen.getByLabelText<HTMLInputElement>("Email").value).toBe("");
});

test("nor if the first admin had to sign in by hand", async () => {
  const { routes } = start({
    "POST /api/v1/setup": json(organization, 201),
    "POST /api/v1/session": internalError,
    "DELETE /api/v1/session": noContent,
  });
  await fill();
  await submit();
  await screen.findByText(setUpNotice);
  routes["POST /api/v1/session"] = json(adminSession);
  await userEvent.type(screen.getByLabelText("Password"), "correct horse battery");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await chooseInAccountMenu("Sign out");
  await screen.findByRole("heading", { name: "Sign in" });
  expect(screen.queryByText(setUpNotice)).toBeNull();
  expect(screen.getByLabelText<HTMLInputElement>("Email").value).toBe("");
});

test("the sign-in page is closed until the setup is done", async () => {
  start({}, "/sign-in");
  await screen.findByRole("heading", { name: "Set up Quittance" });
});

test("the setup page says that it is closed once the setup is done", async () => {
  start({ "GET /api/v1/setup/status": json({ setupNeeded: false }) }, "/setup");
  await screen.findByRole("heading", { name: "Quittance is set up" });
  expect(screen.queryByRole("textbox")).toBeNull();
  await userEvent.click(screen.getByRole("link", { name: "Go to sign-in" }));
  await screen.findByRole("heading", { name: "Sign in" });
});

test("shows that the state of the installation is loading, or could not be loaded", async () => {
  const { routes, client } = start({ "GET /api/v1/setup/status": never });
  expect((await screen.findByRole("status")).textContent).toBe("Loading Quittance…");
  routes["GET /api/v1/setup/status"] = internalError;
  void client.resetQueries({ queryKey: ["setup"] });
  expect((await screen.findByRole("alert")).textContent).toContain("could not be loaded");
  expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy();
});

test("checks what only the browser can know before it asks the server", async () => {
  const { sent } = start();
  await screen.findByRole("heading", { name: "Set up Quittance" });
  await submit();
  const token = screen.getByLabelText("Setup token");
  expect(screen.getByText("It is in the output of the server when it starts, unless the operator has chosen one.")).toBeTruthy();
  expect(token.getAttribute("aria-invalid")).toBe("true");
  expect(token.getAttribute("aria-describedby")).toMatch(/-error$/);
  expect(document.activeElement).toBe(token);

  await fill("something else");
  await submit();
  await screen.findByText("The passwords are not the same.");
  expect(sent.some((r) => r.route === "POST /api/v1/setup")).toBe(false);
});

test("shows a wrong token and rejected values at their fields", async () => {
  const { routes } = start({ "POST /api/v1/setup": problem(403, "setup_token_invalid", "The setup token is wrong.") });
  await fill();
  await submit();
  const token = screen.getByLabelText("Setup token");
  await waitFor(() => {
    expect(document.activeElement).toBe(token);
  });
  expect(screen.getByText("The setup token is not right. Copy it from the output of the server when it starts.").id).toBe(token.getAttribute("aria-describedby")?.split(" ")[1]);

  routes["POST /api/v1/setup"] = problem(422, "validation_failed", "The request is not valid.", [
    { field: "password", message: "Must have 12 to 256 characters." },
    { field: "surprise", message: "Is odd." },
  ]);
  await submit();
  await screen.findByText("Must have 12 to 256 characters.");
  expect(screen.getByLabelText("Password").getAttribute("aria-invalid")).toBe("true");
  expect(token.getAttribute("aria-invalid")).toBe("false");
  // An error that belongs to no field of the form must not get lost.
  expect(screen.getByRole("alert").textContent).toBe("surprise: Is odd.");
});

test("shows a failure of the server and allows another attempt", async () => {
  start({ "POST /api/v1/setup": internalError });
  await fill();
  await submit();
  expect((await screen.findByRole("alert")).textContent).toContain("Request id: req-1");
  expect(screen.getByRole("button", { name: "Set up and sign in" }).getAttribute("aria-disabled")).toBeNull();
});

test("says so if someone else has done the setup in the meantime", async () => {
  start({ "POST /api/v1/setup": problem(409, "setup_already_completed", "Already set up.") });
  await fill();
  await submit();
  await screen.findByRole("heading", { name: "Quittance is set up" });
  await userEvent.click(screen.getByRole("link", { name: "Go to sign-in" }));
  await screen.findByRole("heading", { name: "Sign in" });
  expect(screen.queryByText("Quittance is set up. Sign in to continue.")).toBeNull();
});
