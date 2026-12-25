import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { Case, CaseDetail, Pack, RunDetail } from "./api/cases";
import { analystSession, answer, approverSession, caseRoutes, evidenceRoutes, example, exampleNow } from "./test/examples";
import { ledgerEntry, organizationPolicy } from "./test/ledger-answers";
import { json, never, notFromQuittance, renderApp } from "./test/server";

/*
 * Written by the security review of the screens for phases 2 to 4. Each test says what has to hold.
 */

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

const preview = "POST /api/v1/findings/preview";
const create = "POST /api/v1/findings";

describe("text from outside", () => {
  const markup = `"><img src=x onerror=alert(1)><a href="javascript:alert(1)">x</a><script>alert(1)</script>`;

  test("never becomes an element or a link with another scheme (threat model, A7)", async () => {
    const detail = example<CaseDetail>("case-verifying");
    detail.case.title = markup;
    for (const finding of detail.findings.items) Object.assign(finding, { title: `other ${markup}`, sourceRuleId: markup });
    const run = example<RunDetail>("run-clean");
    if (run.run.state !== "concluded") throw new Error("no run");
    for (const result of run.run.results) {
      result.vantage.name = markup;
      if (result.state !== "observed" || result.observation === undefined) continue;
      Object.assign(result.observation, { agentVersion: markup });
      for (const address of result.observation.facts.perAddress ?? []) {
        address.http = { status: 302, locationScheme: "javascript", locationHost: markup };
      }
    }
    renderApp(`/cases/${detail.case.id}?run=${run.run.id}`, {
      ...caseRoutes(analystSession),
      [`GET /api/v1/cases/${detail.case.id}`]: json(detail),
      [`GET /api/v1/runs/${run.run.id}`]: notFromQuittance(json(run)),
    });
    await waitFor(() => { expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(markup); });
    await screen.findAllByText(/which was not followed/);
    expect(document.querySelectorAll("img, script, iframe, object, embed")).toHaveLength(0);
    for (const link of document.querySelectorAll("a")) expect(link.getAttribute("href")).toMatch(/^[/#?]/);
  });
});

describe("adding a finding", () => {
  test("a title of spaces is refused, and no title is made up for it", async () => {
    const { sent } = renderApp("/cases/new", {
      ...caseRoutes(analystSession),
      [preview]: answer("finding-preview-mapped"),
      [create]: never,
    });
    await userEvent.type(await screen.findByLabelText("Target"), "mail.example.com:25");
    await userEvent.type(screen.getByLabelText("What was found"), "   ");
    await userEvent.selectOptions(screen.getByLabelText("Severity"), "low");
    await userEvent.click(screen.getByRole("button", { name: "Add the finding" }));
    expect(sent.filter(({ route }) => route === create).map(({ body }) => body)).toEqual([]);
  });
});

describe("changing the policy", () => {
  test("does not undo the change of another admin that arrives while the review is open", async () => {
    const { routes, sent } = renderApp("/policy/edit", { ...evidenceRoutes(), "PUT /api/v1/policy": never });
    const field = await screen.findByLabelText("High");
    await userEvent.clear(field);
    await userEvent.type(field, "10");
    await userEvent.click(screen.getByRole("button", { name: "Review the change" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getAllByRole("row")).toHaveLength(2);
    // Another admin makes closing stricter. This page hears of it when its window gets the focus back.
    routes["GET /api/v1/policy"] = json({ ...organizationPolicy, version: 2120, policy: { ...organizationPolicy.policy, closureK: 5 } });
    window.dispatchEvent(new Event("visibilitychange"));
    await waitFor(() => { expect(sent.filter(({ route }) => route === "GET /api/v1/policy")).toHaveLength(2); });
    // The column Now of the form behind the dialog has the new number once the answer has arrived.
    await waitFor(() => { expect(document.body.textContent).toContain("5 runs"); });
    await userEvent.click(within(dialog).getByRole("button", { name: "Change the policy" }));
    const body = sent.find(({ route }) => route === "PUT /api/v1/policy")?.body as { version: number; policy: { closureK: number } } | undefined;
    // Either nothing is sent, or the version that was reviewed, which the server refuses.
    if (body !== undefined) expect({ version: body.version, closureK: body.policy.closureK }).toEqual({ version: 1500, closureK: 3 });
  });
});

describe("acting on a case from its page", () => {
  test("names the version that was there when the form was opened", async () => {
    const detail = example<CaseDetail>("case-confirmed-disagreement");
    const path = `GET /api/v1/cases/${detail.case.id}`;
    const { routes, sent } = renderApp(`/cases/${detail.case.id}`, {
      ...caseRoutes(analystSession),
      [path]: json(detail),
      ...Object.fromEntries(detail.runGroups.flatMap(({ runs }) => runs).map(({ id }) => [`GET /api/v1/runs/${id}`, never])),
      [`POST /api/v1/cases/${detail.case.id}/fix-claims`]: never,
    });
    await userEvent.click(await screen.findByRole("button", { name: /^Claim fix/ }));
    const dialog = await screen.findByRole("dialog");
    // A colleague starts work meanwhile, and the page reads the case again by itself.
    const later = structuredClone(detail);
    later.case.version += 7;
    later.case.state = "remediating";
    routes[path] = json(later);
    window.dispatchEvent(new Event("visibilitychange"));
    await waitFor(() => { expect(document.querySelector("main")?.textContent).toContain("Remediating"); });
    expect(dialog.textContent).not.toContain("Remediating");
    await userEvent.click(within(dialog).getByRole("button", { name: "Claim the fix" }));
    expect(sent.find(({ route }) => route.endsWith("/fix-claims"))?.body).toEqual({ version: detail.case.version });
  });
});

describe("an entry of the ledger", () => {
  const show = async (seq: number, change: (predicate: Record<string, unknown>) => void) => {
    const entry = structuredClone(ledgerEntry(seq));
    if (entry === undefined) throw new Error("no entry");
    change(entry.statement["predicate"] as Record<string, unknown>);
    renderApp(`/evidence/ledger?entry=${String(seq)}`, { ...evidenceRoutes(), [`GET /api/v1/ledger/entries/${String(seq)}`]: json(entry) });
    const panel = await screen.findByRole("complementary", { name: "Selected entry" });
    await within(panel).findByText("Signed statement");
    return panel;
  };

  test("leaves out nothing of a signed verdict", async () => {
    const panel = await show(1846, (predicate) => {
      Object.assign(predicate["verdict"] as object, { verdict: "inconclusive", reason: "insufficient_vantages", eligibleVantages: 1, unknownMember: "from a later version" });
    });
    expect.soft(panel.textContent).toMatch(/insufficient_vantages|Too few|available/);
    expect.soft(panel.textContent).toContain("from a later version");
  });

  test("shows a member with any name", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    const panel = await show(1846, (predicate) => {
      predicate["constructor"] = "a member that is called like this";
    });
    expect(panel.textContent).toContain("a member that is called like this");
  });
});

describe("a verdict under relaxed network rules", () => {
  test("says so in the list of cases", async () => {
    const list = example<{ items: Case[] }>("cases-list");
    const row = list.items.find(({ lastRun }) => lastRun !== undefined);
    if (row?.lastRun === undefined) throw new Error("no run");
    row.lastRun.netguard = "relaxed";
    renderApp("/cases", { ...caseRoutes(analystSession), "GET /api/v1/cases": json(list) });
    const shown = (await screen.findByText(row.hostname)).closest("tr");
    expect(shown?.textContent).toMatch(/relaxed network rules/i);
  });

  test("says so in the table of the vantage points, also for a run that is not chosen", async () => {
    const detail = example<CaseDetail>("case-verifying");
    const runs = detail.runGroups.flatMap((group) => group.runs);
    const first = runs[0];
    if (first?.state !== "concluded") throw new Error("no run");
    first.netguard = "relaxed";
    renderApp(`/cases/${detail.case.id}`, {
      ...caseRoutes(analystSession),
      [`GET /api/v1/cases/${detail.case.id}`]: json(detail),
      [`GET /api/v1/runs/${runs.at(-1)?.id ?? ""}`]: never,
    });
    const table = await screen.findByRole("table", { name: "What each vantage point saw" });
    expect(table.textContent).toMatch(/relaxed/i);
  });
});

describe("a pack", () => {
  test("is not saved as evidence if the answer is something else", async () => {
    const pack = example<{ items: Pack[] }>("packs-list").items[0];
    if (pack === undefined) throw new Error("no pack");
    renderApp("/evidence/packs", {
      ...caseRoutes(approverSession),
      "GET /api/v1/packs": answer("packs-list"),
      [`GET /api/v1/packs/${pack.id}/download`]: notFromQuittance(() => new Response("<html>Sign in to the proxy</html>", { headers: { "Content-Type": "text/html" } })),
    });
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: () => "blob:x", revokeObjectURL: () => undefined }));
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    await userEvent.click((await screen.findAllByRole("button", { name: /^Download or verify/ }))[0] as HTMLElement);
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Download the pack" }));
    await screen.findByText(/was downloaded|was not downloaded/);
    expect(click).not.toHaveBeenCalled();
  });
});
