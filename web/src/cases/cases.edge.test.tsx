import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { Case, CaseCounts, CaseDetail, ConcludedRun, RunDetail } from "../api/cases";
import { analystSession, answer, caseRoutes, example, exampleNow } from "../test/examples";
import { internalError, json, never, problem, renderApp, unauthenticated, type Answer, type Routes } from "../test/server";

/* Races between answers, failures in the middle, and lists and policies larger than those of the examples. */

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const cases = example<{ items: Case[] }>("cases-list").items;
const counts = example<CaseCounts>("cases-counts");
const caseOf = (hostname: string) => cases.find((c) => c.hostname === hostname) as Case;
const confirmed = caseOf("cache-eu.example.com");
const reopened = caseOf("reports.example.com");

const openList = (path = "/cases", routes: Routes = {}) => renderApp(path, { ...caseRoutes(analystSession), ...routes });
const row = async (hostname: string) => (await screen.findByText(hostname, { selector: ".host" })).closest("tr") as HTMLElement;

function openCase(detail: CaseDetail, search = "", routes: Routes = {}) {
  const path = `/cases/${detail.case.id}`;
  const runs = Object.fromEntries(
    detail.runGroups.flatMap((group) => group.runs).map(({ id }): [string, Answer] => [`GET /api/v1/runs/${id}`, internalError]),
  );
  return renderApp(path + search, { ...caseRoutes(analystSession), [`GET /api/v1${path}`]: json(detail), ...runs, ...routes });
}
const evidence = () => screen.findByRole("region", { name: "Evidence of the run" });

describe("several cases at once", () => {
  async function claimBoth(second: Answer) {
    const app = openList("/cases", {
      [`POST /api/v1/cases/${confirmed.id}/fix-claims`]: second,
      [`POST /api/v1/cases/${reopened.id}/fix-claims`]: second,
    });
    for (const { hostname } of [confirmed, reopened]) await userEvent.click(within(await row(hostname)).getByRole("checkbox"));
    await userEvent.click(screen.getByRole("button", { name: "Claim fix for 2" }));
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Claim the fix for 2 cases" }));
    await screen.findByRole("button", { name: "Close" });
    return app;
  }

  test("an answer that does not say what happened is not told as nothing recorded", async () => {
    await claimBoth(internalError);
    const text = screen.getByRole("dialog").textContent;
    // The server may have written the entry before it failed. The form for one case says so too.
    expect(text).not.toContain("Nothing was recorded");
    expect(text).not.toContain("Not recorded");
    expect(text).toMatch(/not known/);
  });

  test("a refusal of all of them is told as nothing recorded", async () => {
    await claimBoth(problem(409, "case_changed", "The case has changed since you read it."));
    expect(screen.getByRole("dialog", { name: "Nothing was recorded" })).toBeTruthy();
  });
});

describe("the list", () => {
  test("a late answer to an earlier filter does not replace the rows of the newer one", async () => {
    let late: (response: Response) => void = () => undefined;
    openList("/cases", {
      "GET /api/v1/cases": (request) => {
        const { searchParams } = new URL(request.url);
        if (searchParams.get("view") === "overdue") return new Promise((resolve) => { late = resolve; });
        return json({ items: searchParams.get("view") === "all" ? [reopened] : cases })(request);
      },
    });
    await row(confirmed.hostname);
    const views = screen.getByRole("navigation", { name: "Views" });
    await userEvent.click(within(views).getByRole("link", { name: /^Overdue/ }));
    await userEvent.click(within(views).getByRole("link", { name: /^All/ }));
    await waitFor(() => { expect(screen.queryByText(confirmed.hostname, { selector: ".host" })).toBeNull(); });
    await act(async () => {
      late(new Response(JSON.stringify({ items: [confirmed] }), { headers: { "Content-Type": "application/json" } }));
      await Promise.resolve();
    });
    expect(screen.queryByText(confirmed.hostname, { selector: ".host" })).toBeNull();
    expect(await row(reopened.hostname)).toBeTruthy();
  });

  test("numbers that are older than the rows never offer 0 more, nor call a part the whole", async () => {
    openList("/cases", {
      "GET /api/v1/cases": json({ items: cases, nextCursor: "more" }),
      "GET /api/v1/cases/counts": json({ ...counts, matching: cases.length - 1 }),
    });
    await screen.findByRole("button", { name: /^Show .* more$/ });
    await waitFor(() => { expect(screen.getByRole("navigation", { name: "Views" }).textContent).toContain("Open7"); });
    expect(screen.getByRole("button", { name: /^Show .* more$/ }).textContent).not.toBe("Show 0 more");
    expect(screen.queryByText(`${String(cases.length)} cases.`)).toBeNull();
  });

  test("above five vantage points a row has only the text", async () => {
    const run = confirmed.lastRun as ConcludedRun;
    const many = Array.from({ length: 7 }, (_, i) => ({ ...run.results[0], vantage: { id: `v${String(i)}`, name: `vp-${String(i)}`, class: "operator" } }));
    openList("/cases", { "GET /api/v1/cases": json({ items: [{ ...confirmed, lastRun: { ...run, policy: { m: 4, n: 7 }, results: many } }] }) });
    const cell = (await row(confirmed.hostname)).querySelector(".seen") as HTMLElement;
    expect(cell.textContent).toBe("7 of 7 exposed");
    expect(cell.querySelectorAll("svg")).toHaveLength(0);
  });

  test("a session that has ended leads to signing in and back to the same list", async () => {
    let signedIn = true;
    const { routes } = openList("/cases?view=yours&severity=critical");
    await row(confirmed.hostname);
    const session = routes["GET /api/v1/session"] as Answer;
    routes["GET /api/v1/session"] = (request) => (signedIn ? session(request) : unauthenticated(request));
    routes["GET /api/v1/cases"] = (request) => (signedIn ? answer("cases-list")(request) : unauthenticated(request));
    routes["POST /api/v1/session"] = (request) => { signedIn = true; return session(request); };
    signedIn = false;
    await userEvent.click(within(screen.getByRole("navigation", { name: "Views" })).getByRole("link", { name: /^All/ }));
    expect(await screen.findByText(/Your session (has )?ended/)).toBeTruthy();
    await userEvent.type(screen.getByLabelText("Email"), "ada@example.com");
    await userEvent.type(screen.getByLabelText("Password"), "a password");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await row(confirmed.hostname)).toBeTruthy();
    expect(screen.getByTestId("address").textContent).toBe("?view=all");
  });
});

describe("the page of a case", () => {
  test("a run of another case in the address is not shown as evidence of this one", async () => {
    const other = example<RunDetail>("run-missing-results");
    const detail = example<CaseDetail>("case-verifying");
    expect(other.caseId).not.toBe(detail.case.id);
    openCase(detail, `?run=${other.run.id}`, { [`GET /api/v1/runs/${other.run.id}`]: json(other) });
    const frame = await evidence();
    await waitFor(() => { expect(within(frame).queryByText(/Loading the evidence/)).toBeNull(); });
    expect((await evidence()).textContent).not.toContain("cache-eu.example.com");
  });

  test("a run that does not exist is told, and the rest of the page stays", async () => {
    openCase(example<CaseDetail>("case-verifying"), "?run=gone", { "GET /api/v1/runs/gone": problem(404, "not_found", "There is no such run.") });
    expect(await screen.findByText("The evidence of this run could not be loaded")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Signed record" })).toBeTruthy();
  });

  test("a policy of seven clean runs has a list and not seven slots", async () => {
    const detail = example<CaseDetail>("case-verifying");
    const { verification } = detail.case;
    if (verification === undefined) throw new Error("the example is not being verified");
    verification.rule.k = 7;
    openCase(detail);
    const progress = await screen.findByRole("region", { name: "Progress to closure" });
    expect(progress.textContent).toContain("2 of 7 clean runs");
    const band = screen.getByRole("list", { name: "From claim to verified closure" });
    expect(band.textContent).toContain("2 of 7 clean runs");
  });

  test("text from a scanner stays text", async () => {
    const detail = example<CaseDetail>("case-verifying");
    detail.case.title = `<img src=x onerror="alert(1)"><a href="javascript:alert(1)">x</a>`;
    openCase(detail);
    await waitFor(() => { expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(detail.case.title); });
    expect(document.querySelector("img, a[href^=javascript]")).toBeNull();
  });

  test("a timeout of a claim says that the outcome is not known", async () => {
    const detail = example<CaseDetail>("case-confirmed-disagreement");
    openCase(detail, "", {
      [`POST /api/v1/cases/${detail.case.id}/fix-claims`]: () => Promise.reject(new DOMException("timed out", "TimeoutError")),
    });
    await userEvent.click(await screen.findByRole("button", { name: /^Claim fix/ }));
    await userEvent.click(screen.getByRole("button", { name: "Claim the fix" }));
    expect((await within(screen.getByRole("dialog")).findByRole("alert")).textContent).toContain("It is not known whether this was recorded.");
  });

  test("a claim that waits for its answer cannot be sent twice", async () => {
    const detail = example<CaseDetail>("case-confirmed-disagreement");
    const route = `POST /api/v1/cases/${detail.case.id}/fix-claims`;
    const { sent } = openCase(detail, "", { [route]: never });
    await userEvent.click(await screen.findByRole("button", { name: /^Claim fix/ }));
    await userEvent.keyboard("{Control>}{Enter}{Enter}{/Control}");
    await userEvent.click(screen.getByRole("button", { name: /Claiming/ }));
    expect(sent.filter((request) => request.route === route)).toHaveLength(1);
  });
});
