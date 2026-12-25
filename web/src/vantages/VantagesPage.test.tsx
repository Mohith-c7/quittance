import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import type { Vantage, VantageEnrolmentToken, VantageList } from "../api/assets";
import { answer, everythingSession, evidenceRoutes, example, exampleNow, readerSession } from "../test/examples";
import { adminSession, json, leftBehind, noContent, renderApp, type Routes } from "../test/server";
import { clockText, quorumEffect, troubleOf, withoutOne } from "./words";

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const vantages = example<VantageList>("vantages-list").items;
const named = (name: string) => vantages.find((vantage) => vantage.name === name) as Vantage;

const open = (routes: Routes = {}, session = everythingSession, search = "") =>
  renderApp(`/vantage-points${search}`, { ...evidenceRoutes(session), ...routes });
const cells = (name: string) =>
  within(screen.getByRole("button", { name }).closest("tr") as HTMLElement).getAllByRole("cell").map((cell) => cell.textContent);
const panel = () => screen.findByRole("complementary", { name: "Selected vantage point" });

test("lists each with its last report and its checks, and compares them with the policy", async () => {
  open();
  await screen.findByRole("button", { name: "vp-mumbai" });
  expect(cells("core")).toEqual(["core", "Built in", "Reporting", "Last report24 Dec, 07:39", "Checks in 24 h214", "Could not tell in 24 h9"]);
  expect(cells("vp-mumbai")[2]).toBe("Not reporting");
  // Nothing was measured, so there is no 0 that would look like a good result.
  expect(cells("vp-old").slice(2)).toEqual(["Revoked", "Last report11 Dec, 15:59", "Checks in 24 hNone", "Could not tell in 24 hNot measured"]);
  expect(screen.getByText("Two vantage points can take part now, and 2 must agree.").parentElement?.textContent).toContain("All of them have to answer.");
});

test("too few vantage points stop every run, and the page says so and who can help", async () => {
  open({ "GET /api/v1/vantages": answer("vantages-too-few") }, readerSession);
  const note = await screen.findByRole("status", { name: "" }).then(() => screen.findByText("One vantage point can take part now, and 2 must agree."));
  expect(note.parentElement?.textContent).toContain("So no run can decide.");
  expect(note.parentElement?.textContent).toContain("Operators of this installation can add one.");
  expect(cells("vp-osaka")[2]).toBe("ReportingClock is wrong");
  expect(screen.queryByRole("button", { name: "Enrol a vantage point" })).toBeNull();
});

test("a single vantage point is marked as such", async () => {
  open({ "GET /api/v1/vantages": answer("vantages-single") });
  expect(await screen.findByText("One vantage point decides alone.")).toBeTruthy();
  expect(screen.getByText("Single vantage point")).toBeTruthy();
});

test("the panel is in the address, follows j and k, and has the key and the clock", async () => {
  open({}, everythingSession, `?vantage=${named("vp-mumbai").id}`);
  const shown = await panel();
  expect(shown.textContent).toContain("It missed two reports in a row, so it takes part in no run until it reports again.");
  expect(shown.textContent).toContain("412 ms behind the server");
  expect(shown.textContent).toContain("ed25519:88704763…88a37f");
  await userEvent.keyboard("k");
  expect((await panel()).querySelector("h2")?.textContent).toBe("vp-frankfurt");
  await userEvent.keyboard("k");
  // The one inside the server cannot be revoked, so nothing offers it.
  expect((await panel()).querySelector("h2")?.textContent).toBe("core");
  expect(within(await panel()).queryByRole("button", { name: "Revoke" })).toBeNull();
  await userEvent.keyboard("{Escape}");
  expect(screen.queryByRole("complementary")).toBeNull();
  expect(screen.getByTestId("address").textContent).toBe("");
});

test("a new one gets a token that is shown once and is nowhere afterwards", async () => {
  const { token } = example<VantageEnrolmentToken>("vantage-enrolment-token");
  const { sent, client } = open({ "POST /api/v1/vantage-enrolment-tokens": answer("vantage-enrolment-token") });
  await userEvent.click(await screen.findByRole("button", { name: "Enrol a vantage point" }));
  const form = screen.getByRole("dialog", { name: "Enrol a vantage point" });
  const name = within(form).getByLabelText("Name");
  await userEvent.type(name, "VP Tokyo{Enter}");
  expect(name.getAttribute("aria-invalid")).toBe("true");
  expect(sent.some(({ route }) => route.startsWith("POST"))).toBe(false);
  await userEvent.clear(name);
  await userEvent.type(name, "vp-tokyo{Enter}");
  const secret = await screen.findByRole("dialog", { name: "Copy the token for vp-tokyo now" });
  expect(within(secret).getByRole("textbox", { name: "Enrolment token" }).textContent).toBe(token);
  expect(secret.textContent).toContain("It enrols one vantage point, once, until 24 Dec, 08:35.");
  expect(within(secret).getByRole("textbox", { name: "Command for a Linux or macOS shell" }).textContent).toBe(
    [
      `QUITTANCE_VANTAGE_SERVER_URL=${window.location.origin}`,
      `QUITTANCE_VANTAGE_ENROLMENT_TOKEN=${token}`,
      "QUITTANCE_VANTAGE_STATE_FILE=./vp-tokyo.json",
      "QUITTANCE_DNS_RESOLVERS=1.1.1.1,8.8.8.8",
      "quittance vantage",
    ].join(" \\\n"),
  );
  expect(within(secret).getByRole("textbox", { name: "Command for PowerShell on Windows" }).textContent).toBe(
    [
      `$env:QUITTANCE_VANTAGE_SERVER_URL = '${window.location.origin}'`,
      `$env:QUITTANCE_VANTAGE_ENROLMENT_TOKEN = '${token}'`,
      "$env:QUITTANCE_VANTAGE_STATE_FILE = './vp-tokyo.json'",
      "$env:QUITTANCE_DNS_RESOLVERS = '1.1.1.1,8.8.8.8'",
      "quittance vantage",
    ].join("\n"),
  );
  // This page has the address of its own computer, which is of no use on another one.
  expect(secret.textContent).toContain(`${window.location.origin} is this computer only.`);
  await userEvent.keyboard("{Escape}");
  expect(screen.getByRole("dialog")).toBe(secret);
  const done = within(secret).getByRole("button", { name: "Done" });
  await userEvent.click(done);
  expect(screen.getByRole("dialog")).toBe(secret);
  await userEvent.click(within(secret).getByRole("checkbox", { name: "I have stored the token" }));
  await userEvent.click(done);
  expect(screen.queryByRole("dialog")).toBeNull();
  await waitFor(() => { expect(leftBehind(client)).not.toContain(token); });
});

test("a name that is taken is told at the field", async () => {
  open({ "POST /api/v1/vantage-enrolment-tokens": answer("vantage-name-taken") });
  await userEvent.click(await screen.findByRole("button", { name: "Enrol a vantage point" }));
  await userEvent.type(screen.getByLabelText("Name"), "vp-mumbai{Enter}");
  expect(await screen.findByText(/A vantage point or a token that was not used yet has this name\./)).toBeTruthy();
});

test("revoking says how many remain against the policy", async () => {
  const { id } = named("vp-frankfurt");
  const { sent, routes } = open({ [`DELETE /api/v1/vantages/${id}`]: noContent }, everythingSession, `?vantage=${id}`);
  await userEvent.click(within(await panel()).getByRole("button", { name: "Revoke" }));
  const dialog = screen.getByRole("dialog", { name: "Revoke vp-frankfurt?" });
  expect(dialog.textContent).toContain("Without it: One vantage point can take part now, and 2 must agree. So no run can decide.");
  const list = example<VantageList>("vantages-list");
  routes["GET /api/v1/vantages"] = json({ ...list, items: list.items.map((v) => (v.id === id ? { ...v, state: "revoked", revokedAt: "2026-12-24T07:40:00Z" } : v)) });
  await userEvent.click(within(dialog).getByRole("button", { name: "Revoke the vantage point" }));
  expect(await screen.findByText("vp-frankfurt was revoked")).toBeTruthy();
  expect(sent.find(({ route }) => route.startsWith("DELETE"))?.csrf).toBe(adminSession.csrfToken);
  await waitFor(() => { expect(cells("vp-frankfurt")[2]).toBe("Revoked"); });
});

test("the words fit the numbers", () => {
  expect(quorumEffect({ m: 2, n: 3, available: 0 })).toMatchObject({ enough: false, what: "No vantage points can take part now, and 2 must agree." });
  expect(quorumEffect({ m: 2, n: 3, available: 3 }).effect).toBe("Up to 3 take part in each run.");
  expect(quorumEffect({ m: 3, n: 5, available: 4 }).effect).toBe("The policy allows up to 5 in a run.");
  const quorum = { m: 2, n: 3, available: 2 };
  expect(withoutOne(quorum, named("vp-frankfurt")).available).toBe(1);
  // It takes part in no run already, so nothing changes without it.
  expect(withoutOne(quorum, named("vp-mumbai")).available).toBe(2);
  expect(clockText({ state: "unknown" })).toBe("Not measured yet");
  expect(clockText({ state: "in_bounds", offsetMilliseconds: 0 })).toBe("The same as the server");
  expect(clockText({ state: "out_of_bounds", offsetMilliseconds: 91_500 })).toBe("91.5 s ahead of the server");
  expect(troubleOf({ ...named("core"), addressFamilies: ["ipv4"] })).toEqual([
    "It has no route for IPv6, so it can never show that a host name with IPv6 addresses is closed.",
  ]);
  expect(troubleOf(named("vp-old"))).toEqual([]);
});
