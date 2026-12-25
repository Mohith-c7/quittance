import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { OrganizationPolicy } from "../api/client";
import { evidenceRoutes, exampleNow, everythingSession, readerSession } from "../test/examples";
import { organizationPolicy } from "../test/ledger-answers";
import { adminSession, json, problem, renderApp, type Routes } from "../test/server";
import { draftOf, problemsIn, settingsIn, unitField } from "./fields";
import { formatSeconds, quorumProblem } from "./words";

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const open = (path: string, routes: Routes = {}, session = everythingSession) => renderApp(path, { ...evidenceRoutes(session), ...routes });

async function write(label: string, text: string): Promise<void> {
  const field = await screen.findByLabelText(label);
  await userEvent.clear(field);
  await userEvent.type(field, text);
}
const review = () => userEvent.click(screen.getByRole("button", { name: "Review the change" }));

describe("the policy", () => {
  test("is read as sentences, with the entry that put it in force", async () => {
    open("/policy");
    await screen.findByText("2 of 3 vantage points must agree.");
    for (const sentence of [
      "A claimed fix closes the case as verified after 3 clean runs over at least 48 h.",
      "If that does not happen within 7 days, the case goes back to Confirmed.",
      "A closed case is checked again every day.",
      "The proof of a domain ends after 90 days without a renewal.",
      "An approval must come from another person than the proposal.",
      "This version has no proposals yet, so nothing depends on this rule today.",
      "A confirmed case is due after 7 days if it is critical, 14 days if high, 30 days if medium and 90 days if low. A case of severity info has no due date.",
      "At most 100 host names and 1,000 open cases.",
      "Between two checks of the same host name are at least 1 minute.",
    ]) {
      expect(screen.getByText(sentence)).toBeTruthy();
    }
    expect(screen.getByRole("link", { name: "#1500" }).getAttribute("href")).toBe("/evidence/ledger?entry=1500");
    expect(within(screen.getByRole("navigation", { name: "Settings" })).getByRole("link", { name: "Policy" }).getAttribute("aria-current")).toBe("page");
  });

  test("of one vantage point says so", async () => {
    open("/policy", { "GET /api/v1/policy": json({ ...organizationPolicy, policy: { ...organizationPolicy.policy, quorumM: 1, quorumN: 1 } }) });
    expect(await screen.findByText("One vantage point decides alone.")).toBeTruthy();
    expect(screen.getByText("Single vantage point")).toBeTruthy();
  });

  test("can be changed only by those who may", async () => {
    open("/policy", {}, readerSession);
    expect(await screen.findByText("Only an admin can change the policy.")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Change the policy" })).toBeNull();
  });

  test("its form is closed to the others", async () => {
    open("/policy/edit", {}, readerSession);
    expect(await screen.findByText("You cannot open this page")).toBeTruthy();
  });
});

describe("changing the policy", () => {
  test("shows old and new side by side, what keeps its rules, and records it", async () => {
    const changed: OrganizationPolicy = { ...organizationPolicy, version: 2122, policy: { ...organizationPolicy.policy, quorumM: 3, quorumN: 4, closureMinIntervalSeconds: 259_200 } };
    const { sent } = open("/policy/edit", { "PUT /api/v1/policy": json(changed) });
    await write("Must agree", "3");
    await write("Take part in a run at most", "4");
    await write("The clean runs span at least", "72");
    await review();
    const dialog = await screen.findByRole("dialog", { name: "Change the policy of Acme?" });
    const rows = within(dialog).getAllByRole("row").map((row) => [...row.children].map((cell) => cell.textContent));
    expect(rows).toEqual([
      ["Setting", "Now", "New"],
      ["Must agree", "2 vantage points", "3 vantage points"],
      ["Take part in a run at most", "3 vantage points", "4 vantage points"],
      ["The clean runs span at least", "48 h", "72 h"],
    ]);
    expect(dialog.textContent).toContain("Cases that are being verified keep the policy that was fixed when their fix was claimed.");
    expect(dialog.textContent).toContain("An entry with the whole new policy");
    expect(sent.some(({ route }) => route.startsWith("PUT"))).toBe(false);
    await userEvent.click(within(dialog).getByRole("button", { name: "Change the policy" }));
    expect(await screen.findByText("Policy changed as entry #2122")).toBeTruthy();
    expect(await screen.findByText("3 of 4 vantage points must agree.")).toBeTruthy();
    const { quotas } = organizationPolicy;
    const request = sent.find(({ route }) => route === "PUT /api/v1/policy");
    // Exactly these members: the server refuses others.
    expect(request?.body).toEqual({ version: 1500, policy: changed.policy, quotas });
    expect(request?.csrf).toBe(adminSession.csrfToken);
  });

  test("one vantage point needs a confirmation of its own", async () => {
    const alone: OrganizationPolicy = { ...organizationPolicy, version: 2122, policy: { ...organizationPolicy.policy, quorumM: 1, quorumN: 1 } };
    const { sent } = open("/policy/edit", { "PUT /api/v1/policy": json(alone) });
    await write("Must agree", "1");
    await write("Take part in a run at most", "1");
    await review();
    const dialog = await screen.findByRole("dialog");
    expect(dialog.textContent).toContain("Every result will be marked Single vantage point.");
    const change = within(dialog).getByRole("button", { name: "Change the policy" });
    expect(change.getAttribute("aria-disabled")).toBe("true");
    await userEvent.click(change);
    expect(sent.some(({ route }) => route.startsWith("PUT"))).toBe(false);
    await userEvent.click(within(dialog).getByRole("checkbox", { name: "I want one vantage point to decide alone" }));
    await userEvent.click(change);
    await waitFor(() => { expect(sent.some(({ route }) => route.startsWith("PUT"))).toBe(true); });
  });

  test("a pair of numbers that allows two truths is refused with the reason", async () => {
    open("/policy/edit");
    await write("Take part in a run at most", "4");
    await review();
    const field = screen.getByLabelText("Must agree");
    expect(field.getAttribute("aria-invalid")).toBe("true");
    expect(document.activeElement).toBe(field);
    expect(screen.getByText("With 2 of 4, one group could see the exposure while another does not, and both would be right. Write at least 3.")).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("nothing is recorded for a policy that is the same", async () => {
    open("/policy/edit");
    await screen.findByLabelText("Must agree");
    await review();
    expect(screen.getByText(/Nothing is different from the policy in force/)).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("somebody else's change is shown, and what was written stays", async () => {
    const { routes } = open("/policy/edit", { "PUT /api/v1/policy": problem(409, "policy_changed", "The policy has changed.") });
    await write("Clean runs to close a case", "4");
    await review();
    routes["GET /api/v1/policy"] = json({ ...organizationPolicy, version: 2120, policy: { ...organizationPolicy.policy, closureK: 5 } });
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Change the policy" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Somebody else has changed the policy meanwhile. Nothing of yours was recorded.");
    expect(await screen.findByText("5 runs")).toBeTruthy();
    expect(screen.getByLabelText("Clean runs to close a case")).toHaveProperty("value", "4");
  });

  test("what the server refuses is told at the field", async () => {
    open("/policy/edit", { "PUT /api/v1/policy": problem(422, "validation_failed", "No.", [{ field: "quotas.maxHostnames", message: "is below the number of host names in use" }]) });
    await write("Host names at most", "2");
    await review();
    const dialog = await screen.findByRole("dialog");
    // Quotas are no part of the evidence, so no entry is promised for them.
    expect(dialog.textContent).toContain("In the audit log. They are no part of the evidence.");
    expect(dialog.textContent).not.toContain("An entry with the whole new policy");
    await userEvent.click(within(dialog).getByRole("button", { name: "Change the policy" }));
    expect(await screen.findByText("is below the number of host names in use")).toBeTruthy();
    expect(screen.getByLabelText("Host names at most").getAttribute("aria-invalid")).toBe("true");
  });
});

describe("the rules between the numbers", () => {
  test("every legal pair is accepted and every other one refused", () => {
    for (let n = 1; n <= 25; n++) {
      for (let m = 1; m <= 25; m++) {
        const legal = m <= n && (n === 1 || 2 * m > n);
        expect(quorumProblem({ m, n }) === undefined, `${String(m)} of ${String(n)}`).toBe(legal);
      }
    }
  });

  test("the form gives back exactly the policy that it was filled with", () => {
    const odd = { policy: { ...organizationPolicy.policy, recheckIntervalSeconds: 5401, closureMinIntervalSeconds: 0 }, quotas: { ...organizationPolicy.quotas, minCheckSpacingSeconds: 90 } };
    const draft = draftOf(odd);
    expect(draft["policy.recheckIntervalSeconds"]).toBe("5401");
    expect(draft[unitField("policy.recheckIntervalSeconds")]).toBe("s");
    expect(settingsIn(draft, organizationPolicy)).toEqual(odd);
    expect(problemsIn(draft, odd)).toEqual({});
  });

  test("an attempt has to be long enough for its clean runs, and numbers have limits", () => {
    const at = (changes: Record<string, string>) => problemsIn({ ...draftOf(organizationPolicy), ...changes }, organizationPolicy);
    expect(at({ "policy.verificationWindowSeconds": "2" })["policy.verificationWindowSeconds"]).toContain("The clean runs alone take 2 days");
    expect(
      at({ "policy.closureK": "100", "policy.closureMinIntervalSeconds": "0", "policy.verificationWindowSeconds": "1", "quotas.minCheckSpacingSeconds": "30" })["policy.verificationWindowSeconds"],
    ).toContain("100 runs with 30 minutes between them take 49 h 30 m");
    expect(at({ "policy.proofValiditySeconds": "91" })["policy.proofValiditySeconds"]).toBe("Write a value from 2 days to 90 days.");
    expect(at({ "policy.slaDays.low": "" })["policy.slaDays.low"]).toBe("Write a whole number.");
    expect(at({ "quotas.maxOpenCases": "1.5" })["quotas.maxOpenCases"]).toBe("Write a whole number.");
  });

  test("times are exact", () => {
    expect([1, 45, 60, 5400, 86_400, 172_800, 90_000].map((seconds) => formatSeconds(seconds))).toEqual(["1 second", "45 seconds", "1 minute", "1 h 30 m", "1 day", "2 days", "25 h"]);
  });
});
