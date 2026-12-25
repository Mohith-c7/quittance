import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { Case, CaseCounts } from "../api/cases";
import { analystSession, answer, evidenceRoutes, everythingSession, example, exampleNow, readerSession, readsCasesOnly } from "../test/examples";
import { internalError, json, never, renderApp, uuid, type Answer, type Routes } from "../test/server";

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const cases = example<{ items: Case[] }>("cases-list").items;
const yours = cases.filter(({ nextStep }) => nextStep.actor === "you");
const counts: CaseCounts = {
  ...example<CaseCounts>("cases-counts"),
  matching: 118,
  views: { open: 65, yours: 31, overdue: 3, on_watch: 42, all: 118 },
  states: { new: 8, confirmed: 18, remediating: 22, verifying: 9, closed_verified: 42, not_reproduced: 6, unverifiable: 4, closed_attested: 0, risk_accepted: 0 },
};
/** The counts of all cases, of those whose checks are stopped, and what the menu asks for, which has other states. */
const countsAnswer: Answer = (request) => {
  const { searchParams } = new URL(request.url);
  if (searchParams.get("blocked") === "true") return json({ ...counts, matching: 7 })(request);
  if (searchParams.get("view") === "all") return json(counts)(request);
  return json({ ...counts, matching: 65, states: { ...counts.states, closed_verified: 0, not_reproduced: 0 } })(request);
};
const list = "GET /api/v1/cases";
const count = "GET /api/v1/cases/counts";
const open = (routes: Routes = {}, session = everythingSession) =>
  renderApp("/", { ...evidenceRoutes(session), [list]: json({ items: yours }), [count]: countsAnswer, ...routes });

const region = (name: string) => screen.findByRole("region", { name });
const heading = () => screen.findByRole("heading", { level: 1, name: "Overview" });
/** Each link of a part with the number that it shows. */
const numbers = async (name: string) =>
  within(await region(name))
    .getAllByRole("link")
    .map((link) => [link.querySelector(".q-stat__value, .q-pipe__value")?.textContent, link.getAttribute("href")]);

describe("the numbers", () => {
  test("each leads to the list that has as many cases", async () => {
    const { sent } = open();
    await screen.findByText("31 cases need you. Three cases are overdue.");
    expect(document.title).toBe("Overview · Quittance");
    expect(await numbers("Summary")).toEqual([
      ["31", "/cases?view=yours"],
      ["3", "/cases?view=overdue"],
      ["9", "/cases?view=all&state=verifying"],
      ["42", "/cases?view=all&state=closed_verified"],
    ]);
    const chain = within(await region("Closure pipeline"));
    await waitFor(() => { expect(chain.getByRole("link", { name: /Ownership/ }).textContent).toContain("7"); });
    expect(chain.getAllByRole("listitem").slice(0, 6).map((item) => [item.querySelector(".q-pipe__value")?.textContent, item.querySelector("a")?.getAttribute("href")])).toEqual([
      ["8", "/cases?view=all&state=new"],
      ["7", "/cases?view=all&blocked=true"],
      ["18", "/cases?view=all&state=confirmed"],
      ["22", "/cases?view=all&state=remediating"],
      ["9", "/cases?view=all&state=verifying"],
      ["42", "/cases?view=all&state=closed_verified"],
    ]);
    expect(chain.getByRole("link", { name: "View all 118 cases" }).getAttribute("href")).toBe("/cases?view=all");
    // The question behind each number is the one that the list asks at that address.
    const asked = sent.filter(({ route }) => route === count).map(({ url }) => url.searchParams.toString());
    expect(asked).toContain("view=all");
    expect(asked).toContain("view=all&blocked=true");
  });

  test("states outside of the chain are named only if a case has them", async () => {
    open();
    const chain = within(await region("Closure pipeline"));
    expect((await chain.findByRole("link", { name: "Not reproduced 6" })).getAttribute("href")).toBe("/cases?view=all&state=not_reproduced");
    expect(chain.getByRole("link", { name: "Unverifiable 4" })).toBeTruthy();
    expect(chain.queryByText(/attested|Risk accepted/)).toBeNull();
  });

  test("nothing that the server does not measure is shown", async () => {
    open();
    await region("Needs you first");
    expect(document.body.textContent).not.toMatch(/Latest runs|Closure by severity|Median/);
  });
});

describe("the cases that need the person first", () => {
  test("are the first five of the view, in its order, and each leads to its case", async () => {
    const many = Array.from({ length: 8 }, (_, i): Case => ({ ...(yours[0] as Case), id: uuid(i + 1), title: `Case ${String(i + 1)}` }));
    const { sent } = open({ [list]: json({ items: many }) });
    const table = await screen.findByRole("table", { name: "Cases that need you first" });
    const rows = within(table).getAllByRole("row").slice(1);
    expect(rows.map((row) => within(row).getAllByRole("link")[0]?.textContent)).toEqual(["Case 1", "Case 2", "Case 3", "Case 4", "Case 5"]);
    expect(within(rows[0] as HTMLElement).getAllByRole("link").map((link) => link.getAttribute("href"))).toEqual([`/cases/${uuid(1)}`]);
    expect(sent.find(({ route }) => route === list)?.url.searchParams.toString()).toBe("view=yours&sort=next&limit=100");
  });

  test("show their state, what is due and the next step in words", async () => {
    open();
    const table = await screen.findByRole("table", { name: "Cases that need you first" });
    const text = within(table).getByRole("row", { name: /cache-eu\.example\.com/ }).textContent;
    for (const part of ["Critical", "Redis Service - Detect", "Confirmed", "12 h 57 m overdue", "Claim fix"]) expect(text).toContain(part);
    expect(within(table).getByRole("row", { name: /api\.example\.org/ }).textContent).toContain("Prove example.org");
  });

  test("none is good news, and the numbers stay", async () => {
    open({ [list]: answer("cases-empty") });
    expect(await screen.findByText("Nothing needs you")).toBeTruthy();
    expect(await region("Summary")).toBeTruthy();
  });
});

describe("the vantage points", () => {
  test("have their state, and what it means for the runs", async () => {
    open();
    const part = within(await region("Vantage points"));
    await part.findByText("vp-frankfurt");
    expect(part.getAllByRole("listitem").map((item) => item.querySelector(".q-status")?.textContent)).toEqual(["Reporting", "Reporting", "Not reporting"]);
    // One that was revoked looks at nothing any more.
    expect(part.queryByText("vp-old")).toBeNull();
    expect(part.getByText(/Two vantage points can take part now, and 2 must agree\./)).toBeTruthy();
  });

  test("are not asked for by somebody who may not read them", async () => {
    const { sent } = open({}, readsCasesOnly);
    await region("Needs you first");
    expect(screen.queryByRole("region", { name: "Vantage points" })).toBeNull();
    expect(sent.some(({ route }) => route === "GET /api/v1/vantages")).toBe(false);
  });

  test("that cannot be loaded leave the rest as it is", async () => {
    open({ "GET /api/v1/vantages": internalError });
    expect(await screen.findByText("The vantage points could not be loaded")).toBeTruthy();
    expect(await screen.findByRole("table", { name: "Cases that need you first" })).toBeTruthy();
  });
});

describe("conditions", () => {
  test("loading keeps the heading", async () => {
    open({ [list]: never, [count]: never });
    await heading();
    expect(screen.getByText("Loading the overview…")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("without a case it leads through the first steps", async () => {
    open({ [list]: answer("cases-empty"), [count]: answer("cases-counts-empty") });
    expect(await screen.findByText("No cases yet")).toBeTruthy();
    expect(await screen.findByRole("list", { name: "First steps" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Summary" })).toBeNull();
  });

  test("a failure of all of it is told once, and can be tried again", async () => {
    const { routes } = open({ [list]: internalError, [count]: internalError });
    expect(await screen.findByText("The overview could not be loaded")).toBeTruthy();
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(screen.getByRole("alert").textContent).toContain("Request id: req-1");
    routes[list] = json({ items: yours });
    routes[count] = countsAnswer;
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("table", { name: "Cases that need you first" })).toBeTruthy();
    expect(await region("Summary")).toBeTruthy();
  });

  test("without the numbers the cases are still there", async () => {
    open({ [count]: internalError });
    expect(await screen.findByText("The numbers of cases could not be loaded.")).toBeTruthy();
    expect(await screen.findByRole("table", { name: "Cases that need you first" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Summary" })).toBeNull();
  });

  test("without the cases the numbers are still there", async () => {
    open({ [list]: internalError });
    expect(await screen.findByText("The cases that need you could not be loaded")).toBeTruthy();
    expect(await region("Summary")).toBeTruthy();
  });

  test("the number of stopped cases alone can be missing, and is not told as none", async () => {
    const { routes } = open({ [count]: (request) => (new URL(request.url).searchParams.has("blocked") ? internalError(request) : countsAnswer(request)) });
    const chain = within(await region("Closure pipeline"));
    await waitFor(() => { expect(chain.getByRole("link", { name: /Ownership/ }).textContent).toContain("Not known"); });
    expect(chain.getByRole("link", { name: /Claim/ }).textContent).toContain("8");
    // The page offers to ask for it again, as for the other numbers.
    expect(screen.getByText("The number of cases with stopped checks could not be loaded.")).toBeTruthy();
    routes[count] = countsAnswer;
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => { expect(chain.getByRole("link", { name: /Ownership/ }).textContent).toContain("7"); });
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });

  test("numbers that could not be read again stay, and are told as such", async () => {
    const { routes, client } = open();
    await region("Summary");
    await screen.findByText("31 cases need you. Three cases are overdue.");
    routes[count] = internalError;
    await act(() => client.invalidateQueries({ predicate: ({ queryKey }) => queryKey.includes("counts") }));
    expect(await screen.findByText("The overview may be out of date.")).toBeTruthy();
    expect((await numbers("Summary"))[0]?.[0]).toBe("31");
  });
});

test("only who may add findings is led to the import", async () => {
  open({}, analystSession);
  await screen.findByText("31 cases need you. Three cases are overdue.");
  expect(within(screen.getByRole("main")).getByRole("link", { name: "Import findings" }).getAttribute("href")).toBe("/cases/import");
});

test("a reader gets no way to add one", async () => {
  open({}, readerSession);
  await screen.findByText("31 cases need you. Three cases are overdue.");
  expect(within(screen.getByRole("main")).queryByRole("link", { name: "Import findings" })).toBeNull();
});
