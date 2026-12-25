import { focusManager } from "@tanstack/react-query";
import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import type { OrganizationPolicy } from "../api/client";
import { evidenceRoutes, exampleNow } from "../test/examples";
import { organizationPolicy } from "../test/ledger-answers";
import { internalError, json, problem, renderApp, type Routes } from "../test/server";
import { draftOf, unitField, withEdit } from "./fields";

/* Two admins at once. What one of them did not touch must not undo what the other has changed. */

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  focusManager.setFocused(undefined);
  vi.useRealTimers();
});

const open = (routes: Routes = {}) => renderApp("/policy/edit", { ...evidenceRoutes(), ...routes });
/** What the other admin has made of it: five clean runs in place of three. */
const theirs: OrganizationPolicy = { ...organizationPolicy, version: 2120, policy: { ...organizationPolicy.policy, closureK: 5 } };

async function changeHigh(): Promise<void> {
  const field = await screen.findByLabelText("High");
  await userEvent.clear(field);
  await userEvent.type(field, "10");
}
const review = () => userEvent.click(screen.getByRole("button", { name: "Review the change" }));
const changedSettings = async () =>
  within(await screen.findByRole("dialog"))
    .getAllByRole("rowheader")
    .map((cell) => cell.textContent);

test("after a refusal because of another change, only what this person wrote is proposed", async () => {
  const { routes } = open({ "PUT /api/v1/policy": problem(409, "policy_changed", "The policy has changed.") });
  await changeHigh();
  await review();
  expect(await changedSettings()).toEqual(["Due, high"]);
  routes["GET /api/v1/policy"] = json(theirs);
  await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Change the policy" }));
  await screen.findByText("5 runs");
  await review();
  expect(await changedSettings()).toEqual(["Due, high"]);
});

const comeBack = () => {
  act(() => { focusManager.setFocused(false); });
  act(() => { focusManager.setFocused(true); });
};

test("a change of somebody else is told as soon as the page knows of it, also before anything is sent", async () => {
  const { routes } = open();
  await changeHigh();
  expect(screen.queryByRole("alert")).toBeNull();
  routes["GET /api/v1/policy"] = json(theirs);
  comeBack();
  expect((await screen.findByRole("alert")).textContent).toContain("Somebody else has changed the policy meanwhile. Nothing of yours was recorded.");
  expect(screen.getByLabelText("High")).toHaveProperty("value", "10");
  // Nobody touched this one here, so it follows.
  expect(screen.getByLabelText("Clean runs to close a case")).toHaveProperty("value", "5");
});

test("a change of the quotas alone, which has no version of its own, is noticed too", async () => {
  const { routes } = open();
  await changeHigh();
  routes["GET /api/v1/policy"] = json({ ...organizationPolicy, quotas: { ...organizationPolicy.quotas, maxHostnames: 7 } });
  comeBack();
  await screen.findByRole("alert");
  await review();
  expect(await changedSettings()).toEqual(["Due, high"]);
});

test("a comparison that is out of date cannot be confirmed, and the next one can", async () => {
  const { routes, sent } = open({ "PUT /api/v1/policy": json({ ...theirs, version: 2121 }) });
  await changeHigh();
  await review();
  const dialog = await screen.findByRole("dialog");
  routes["GET /api/v1/policy"] = json(theirs);
  comeBack();
  expect(await within(dialog).findByText(/this comparison is out of date/)).toBeTruthy();
  await userEvent.click(within(dialog).getByRole("button", { name: "Change the policy" }));
  expect(sent.some(({ route }) => route.startsWith("PUT"))).toBe(false);
  await userEvent.click(within(dialog).getByRole("button", { name: "Back to the form" }));
  await review();
  expect(await changedSettings()).toEqual(["Due, high"]);
  await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Change the policy" }));
  await screen.findByText("Policy changed as entry #2121");
  expect(screen.queryByText(/Somebody else has changed/)).toBeNull();
  expect(sent.find(({ route }) => route.startsWith("PUT"))?.body).toMatchObject({ version: 2120, policy: { closureK: 5 } });
});

test("after an attempt without a clear answer a change can be one's own, and is not told as somebody else's", async () => {
  const { routes } = open({ "PUT /api/v1/policy": internalError });
  await changeHigh();
  await review();
  const dialog = await screen.findByRole("dialog");
  routes["GET /api/v1/policy"] = json({ ...organizationPolicy, version: 2120, policy: { ...organizationPolicy.policy, slaDays: { ...organizationPolicy.policy.slaDays, high: 10 } } });
  await userEvent.click(within(dialog).getByRole("button", { name: "Change the policy" }));
  expect((await within(dialog).findByRole("alert")).textContent).toContain("It is not known whether the policy was changed.");
  await within(dialog).findByText(/this comparison is out of date/);
  await userEvent.click(within(dialog).getByRole("button", { name: "Back to the form" }));
  expect(screen.getByRole("alert").textContent).toContain("The policy has changed meanwhile. That can be your own change");
  await review();
  expect(screen.getByText(/Nothing is different from the policy in force/)).toBeTruthy();
});

test("a time that somebody has written keeps its unit when the one in force gets another", () => {
  const name = "policy.closureMinIntervalSeconds";
  const hours = draftOf(organizationPolicy);
  const edits = withEdit({}, hours, name, "72");
  expect(edits).toEqual({ [name]: "72", [unitField(name)]: "h" });
  const seconds = draftOf({ ...organizationPolicy, policy: { ...organizationPolicy.policy, closureMinIntervalSeconds: 90 } });
  expect(seconds[unitField(name)]).toBe("s");
  expect({ ...seconds, ...edits }).toMatchObject({ [name]: "72", [unitField(name)]: "h" });
  // Back to what is in force is no change, and other edits stay.
  expect(withEdit({ ...edits, "policy.closureK": "4" }, hours, name, "48")).toEqual({ "policy.closureK": "4" });
});

test("a policy that is read again while the form is open does not turn untouched fields into changes", async () => {
  const { routes, sent } = open({ "PUT /api/v1/policy": json({ ...theirs, version: 2121 }) });
  await changeHigh();
  routes["GET /api/v1/policy"] = json(theirs);
  comeBack();
  await screen.findByText("5 runs");
  await review();
  await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Change the policy" }));
  await screen.findByRole("heading", { level: 1, name: "Policy" });
  // With the version of the other admin the server has no reason to refuse this, so nobody would notice.
  expect(sent.find(({ route }) => route === "PUT /api/v1/policy")?.body).toMatchObject({ version: 2120, policy: { closureK: 5, slaDays: { high: 10 } } });
});
