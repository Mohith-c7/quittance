import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { Case, CaseCounts, CaseDetail } from "../api/cases";
import { setMedia } from "../test/browser";
import { analystSession, answer, approverSession, caseRoutes, example, exampleNow, readerSession } from "../test/examples";
import { adminSession, internalError, json, never, problem, renderApp, uuid, type Routes } from "../test/server";


beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const cases = example<{ items: Case[] }>("cases-list").items;
const caseOf = (hostname: string) => {
  const found = cases.find((c) => c.hostname === hostname);
  if (found === undefined) throw new Error(`no case of ${hostname}`);
  return found;
};
const confirmed = caseOf("cache-eu.example.com");
const verifying = caseOf("shop.example.com");

const open = (path = "/cases", routes: Routes = {}, session = analystSession) => renderApp(path, { ...caseRoutes(session), ...routes });
const table = () => screen.findByRole("table", { name: "Cases" });
const row = async (hostname: string) => {
  const cell = await within(await table()).findByText(hostname);
  const found = cell.closest("tr");
  if (found === null) throw new Error("not in a row");
  return found;
};
const address = () => screen.getByTestId("address").textContent;
const panel = () => screen.queryByRole("complementary", { name: "Selected case" });
const lastQuery = (sent: ReturnType<typeof open>["sent"], route = "GET /api/v1/cases") =>
  sent.findLast((request) => request.route === route)?.url.searchParams.toString();

describe("the list", () => {
  test("is the start page, and groups the cases by who has to act", async () => {
    const { sent } = open("/");
    await row("cache-eu.example.com");
    await screen.findByText("Show only these", { exact: false, selector: "a[href*=check]" });
    const shown = within(await table()).getAllByRole("row").slice(1).map((tr) => tr.textContent.replaceAll(/\s+/g, " "));
    expect(document.title).toBe("Cases · Quittance");
    expect(shown.filter((text) => text.includes("Show only these"))).toEqual([
      "Your move4Show only these: Your move",
      "Waiting for a check1Show only these: Waiting for a check",
      "Waiting for someone else1Show only these: Waiting for someone else",
      "No next step1Show only these: No next step",
    ]);
    expect(shown).toHaveLength(4 + cases.length);
    expect(sent.find(({ route }) => route === "GET /api/v1/cases")?.url.searchParams.toString()).toBe("view=open&sort=next&limit=100");
    expect(screen.getByText("7 cases.")).toBeTruthy();
    // Teams, approvals and metrics come later, and nothing here may look as if they existed.
    expect(document.body.textContent).not.toMatch(/Owner|Unowned|Awaiting approval|Overview|Connectors|Teams/);
  });

  test("every row has one next step: an action, or what it waits for and when", async () => {
    open();
    const next = async (hostname: string) => (await row(hostname)).querySelector(".next")?.textContent;
    expect(await next("cache-eu.example.com")).toBe("Claim fix: Redis Service - Detect, cache-eu.example.com");
    expect(await next("reports.example.com")).toMatch(/^Claim fix again/);
    expect(await next("files.example.com")).toMatch(/^Check again/);
    expect(await next("api.example.org")).toBe("Prove example.org: API description readable, api.example.org");
    expect(await next("shop.example.com")).toBe("Check at 09:01");
    expect(await next("vpn-old.example.com")).toBe("Daniel Okafor fixes it");
    expect(await next("build.example.com")).toBe("No recipe checks it");
    const link = within(await row("api.example.org")).getByRole("link", { name: /^Prove example\.org/ });
    expect(link.getAttribute("href")).toBe("/domains/019b4363-b673-7951-8f61-e5b1fa1c2c52");
  });

  test("a row shows severity, state, chain, last run and due date", async () => {
    open();
    const cells = within(await row("cache-eu.example.com")).getAllByRole("cell").map((cell) => cell.textContent);
    expect(cells.slice(1, 7)).toEqual(["Critical", "Redis Service - Detectcache-eu.example.com", "Confirmed", "", "2 of 3 exposed", "12 h 57 m overdue"]);
    expect(within(await row("cache-eu.example.com")).getByRole("img").getAttribute("aria-label")).toMatch(/Reproduction: exposed at quorum; Action: not yet/);
    expect(within(await row("shop.example.com")).getByRole("img").getAttribute("aria-label")).toMatch(/Verification: 2 of 3 clean runs/);
  });

  test("with a policy of one vantage point the row says so", async () => {
    const single = example<CaseDetail>("case-single-vantage-point").case;
    open("/cases", { "GET /api/v1/cases": json({ items: [single] }) });
    expect(within(await row("lab.example.com")).getByText("Single vantage point")).toBeTruthy();
  });

  test("the mark of one vantage point does not depend on a run", async () => {
    const single = example<CaseDetail>("case-single-vantage-point").case;
    delete single.lastRun;
    open("/cases", { "GET /api/v1/cases": json({ items: [single] }) });
    expect(within(await row("lab.example.com")).getByText("Single vantage point")).toBeTruthy();
  });

  test("the views are stored filters with their numbers", async () => {
    const { sent } = open("/cases?severity=high");
    const views = await screen.findByRole("navigation", { name: "Views" });
    await within(views).findByText("9");
    expect(within(views).getAllByRole("link").map((link) => link.textContent)).toEqual(["Open7", "Your move4", "Overdue1", "Closed, on watch1", "All9"]);
    await userEvent.click(within(views).getByRole("link", { name: /Overdue/ }));
    await waitFor(() => { expect(address()).toBe("?view=overdue"); });
    expect(lastQuery(sent)).toBe("view=overdue&sort=next&limit=100");
    expect(document.title).toBe("Cases: Overdue · Quittance");
  });

  test("filters apply at once, are in the address, and can be cleared together", async () => {
    const { sent } = open();
    await row("cache-eu.example.com");
    await userEvent.click(screen.getByText("State", { selector: "summary" }));
    await userEvent.click(screen.getByRole("checkbox", { name: /^Confirmed ?2/ }));
    await userEvent.click(screen.getByRole("checkbox", { name: /^New/ }));
    await waitFor(() => { expect(address()).toBe("?state=confirmed&state=new"); });
    expect(lastQuery(sent)).toBe("view=open&state=confirmed&state=new&sort=next&limit=100");
    expect(lastQuery(sent, "GET /api/v1/cases/counts")).toBe("view=open&state=confirmed&state=new");
    // States of a later phase are no choice while no case has them.
    expect(screen.queryByRole("checkbox", { name: /Risk accepted|attested/ })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    await waitFor(() => { expect(address()).toBe(""); });
  });

  test("the text of the filter waits for a pause, and never gets into the address", async () => {
    const { sent } = open("/cases?severity=high");
    await row("cache-eu.example.com");
    await userEvent.keyboard("/");
    expect(document.activeElement).toBe(screen.getByRole("searchbox", { name: "Filter cases" }));
    const before = sent.length;
    await userEvent.keyboard("shop");
    expect(sent).toHaveLength(before);
    await waitFor(() => { expect(lastQuery(sent)).toBe("view=open&severity=high&q=shop&sort=next&limit=100"); });
    expect(address()).toBe("?severity=high");
  });

  test("a group can be shown alone, and the way back is there", async () => {
    const { sent } = open("/cases?severity=high");
    await userEvent.click(await screen.findByRole("link", { name: "Show only these: Waiting for a check" }));
    await waitFor(() => { expect(address()).toBe("?severity=high&waits=check"); });
    expect(lastQuery(sent)).toContain("nextActor=check");
    const [all] = await screen.findAllByRole("link", { name: "Show every group" });
    if (all === undefined) throw new Error("no way back");
    await userEvent.click(all);
    await waitFor(() => { expect(address()).toBe("?severity=high"); });
  });

  test("another order has no groups, turns round, and is told to screen readers", async () => {
    const { sent } = open();
    await row("cache-eu.example.com");
    const head = () => screen.getByRole("columnheader", { name: "Severity" });
    expect(head().getAttribute("aria-sort")).toBe("none");
    await userEvent.click(within(head()).getByRole("button"));
    await waitFor(() => { expect(lastQuery(sent)).toContain("sort=-severity"); });
    expect(head().getAttribute("aria-sort")).toBe("descending");
    expect(screen.queryByText("Your move", { selector: "b" })).toBeNull();
    await userEvent.click(within(head()).getByRole("button"));
    await waitFor(() => { expect(address()).toBe("?sort=severity"); });
    expect(head().getAttribute("aria-sort")).toBe("ascending");
    await userEvent.click(screen.getByRole("button", { name: "Sort by who must act" }));
    await waitFor(() => { expect(address()).toBe(""); });
  });

  test("a long list comes in pages, and names the groups that it has not reached", async () => {
    const many: CaseCounts = { ...example<CaseCounts>("cases-counts"), matching: 1204, nextActors: { you: 1000, check: 104, other: 100, nobody: 0 } };
    const { sent } = open("/cases", {
      "GET /api/v1/cases": (request) =>
        json(new URL(request.url).searchParams.has("cursor") ? { items: [verifying] } : example("cases-first-page"))(request),
      "GET /api/v1/cases/counts": json(many),
    });
    expect(await screen.findByText("The first 2 of 1,204 cases.")).toBeTruthy();
    const groups = () => [...document.querySelectorAll("tr.group")].map((group) => group.textContent);
    expect(groups()).toEqual(["Your move2 of 1,000Show all 1,000: Your move", "Waiting for a check0 of 104Show all 104: Waiting for a check", "Waiting for someone else0 of 100Show all 100: Waiting for someone else"]);
    await userEvent.click(screen.getByRole("button", { name: "Show 100 more" }));
    await row("shop.example.com");
    expect(lastQuery(sent)).toContain("cursor=eyJzb3J0IjoibmV4dCIsImFmdGVyIjoyfQ");
    expect(address()).toBe("?pages=2");
  });

  test("the density is a choice of this browser", async () => {
    open();
    await userEvent.click(await screen.findByRole("button", { name: "Compact" }));
    expect((await table()).hasAttribute("data-compact")).toBe(true);
    expect(localStorage.getItem("quittance-density")).toBe("compact");
  });
});

describe("while the list is open", () => {
  beforeEach(() => {
    vi.useRealTimers();
    // Those that ask the server again. Everything else goes on by itself.
    vi.useFakeTimers({ now: exampleNow, toFake: ["Date", "setInterval", "clearInterval"] });
  });
  const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
  const counts = example<CaseCounts>("cases-counts");
  const nowVerifying = { ...verifying, id: confirmed.id, title: confirmed.title, hostname: confirmed.hostname };

  test("it shows what the checks find, with its numbers, and leaves the focus where it is", async () => {
    const { routes } = open();
    const title = within(await row("cache-eu.example.com")).getByRole("link", { name: "Redis Service - Detect" });
    title.focus();
    routes["GET /api/v1/cases"] = json({ items: cases.map((c) => (c.id === confirmed.id ? nowVerifying : c)) });
    routes["GET /api/v1/cases/counts"] = json({ ...counts, views: { ...counts.views, all: 12 } });
    await pass(30_000);
    await waitFor(async () => { expect((await row("cache-eu.example.com")).querySelector(".state")?.textContent).toBe("Verifying"); });
    expect(await within(screen.getByRole("navigation", { name: "Views" })).findByText("12")).toBeTruthy();
    expect(document.activeElement).toBe(title);
    expect(title.isConnected).toBe(true);
  });

  test("the panel follows its case, and stays when the case leaves the list", async () => {
    const detail = { ...example<CaseDetail>("case-verifying"), case: nowVerifying };
    const { routes } = open(`/cases?case=${confirmed.id}`);
    await row("cache-eu.example.com");
    const opened = panel();
    expect(opened?.textContent).toContain("Confirmed");
    let send: (response: Response) => void = () => undefined;
    routes[`GET /api/v1/cases/${confirmed.id}`] = () => new Promise<Response>((resolve) => (send = resolve));
    routes["GET /api/v1/cases"] = json({ items: cases.filter(({ id }) => id !== confirmed.id) });
    await pass(30_000);
    await waitFor(() => { expect(document.querySelector(`[data-case="${confirmed.id}"]`)).toBeNull(); });
    expect(panel()).toBe(opened);
    const response = await json(detail)(new Request("http://localhost/"));
    await act(async () => {
      send(response);
      await Promise.resolve();
    });
    await waitFor(() => { expect(panel()?.textContent).toContain("Verifying"); });
    expect(panel()).toBe(opened);
  });

  test("a change at the top of a long list does not take away the row further down that has the focus", async () => {
    const many = Array.from({ length: 80 }, (_, i): Case => ({ ...confirmed, id: uuid(i + 1), title: `Case ${String(i)}`, hostname: `h${String(i)}.example.com` }));
    const { routes } = open("/cases?sort=title", { "GET /api/v1/cases": json({ items: many }) });
    const title = await screen.findByRole("link", { name: "Case 60" });
    title.focus();
    const lost = vi.fn();
    title.addEventListener("blur", lost);
    routes["GET /api/v1/cases"] = json({ items: many.map((c, i) => (i === 2 ? { ...c, title: "Another title" } : c)) });
    await pass(30_000);
    await screen.findByRole("link", { name: "Another title" });
    expect(document.activeElement).toBe(title);
    expect(lost).not.toHaveBeenCalled();
  });
});

describe("conditions", () => {
  test("loading keeps the head, and shows still rows only after a moment", async () => {
    open("/cases", { "GET /api/v1/cases": never });
    await table();
    expect(screen.getByText("Loading cases…")).toBeTruthy();
    expect(document.querySelectorAll("tr.case")).toHaveLength(0);
    await waitFor(() => { expect(document.querySelectorAll("tr.case[aria-hidden]").length).toBeGreaterThan(5); });
    expect(screen.getByRole("columnheader", { name: "Proof so far" })).toBeTruthy();
  });

  test("the rows of the last filter stay until the next ones are there, but not for long", async () => {
    const { routes } = open();
    await row("cache-eu.example.com");
    routes["GET /api/v1/cases"] = never;
    await userEvent.click(screen.getByRole("link", { name: /^All/ }));
    expect((await table()).getAttribute("aria-busy")).toBe("true");
    expect(within(await table()).getByText("cache-eu.example.com")).toBeTruthy();
    await waitFor(() => { expect(screen.queryByText("cache-eu.example.com")).toBeNull(); });
  });

  test("first use says what will be here and how it starts; a reader has no button that would be refused", async () => {
    const empty = { "GET /api/v1/cases": answer("cases-empty"), "GET /api/v1/cases/counts": answer("cases-counts-empty") };
    open("/cases", empty);
    await screen.findByText("No cases yet");
    // A finding needs a domain, so without one the page begins there. first-steps.test.tsx has what follows.
    await within(await table()).findByRole("list", { name: "First steps" });
    expect(within(await table()).getAllByRole("link").map((link) => link.getAttribute("href"))).toEqual(["/domains"]);
  });

  test("a reader is told who can add findings", async () => {
    open("/cases", { "GET /api/v1/cases": answer("cases-empty"), "GET /api/v1/cases/counts": answer("cases-counts-empty") }, readerSession);
    expect(await screen.findByText(/Analysts, approvers and admins can add findings/)).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Import findings" })).toBeNull();
  });

  test("a filter without a match names what is on and how much it hides", async () => {
    open("/cases?state=new&severity=low", { "GET /api/v1/cases": answer("cases-empty") });
    expect(await screen.findByText("No case matches these filters")).toBeTruthy();
    expect(await screen.findByText(/Shown are only cases with the state New, the severity Low\. That hides all 7 cases of this view\./)).toBeTruthy();
  });

  test("an empty view is not an empty product", async () => {
    open("/cases?view=overdue", { "GET /api/v1/cases": answer("cases-empty") });
    expect(await screen.findByText("No case is overdue")).toBeTruthy();
  });

  test("a failure says that nothing changed, with the id of the request, and can be tried again", async () => {
    const { routes } = open("/cases", { "GET /api/v1/cases": internalError });
    expect(await screen.findByText("The cases could not be loaded")).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toContain("Request id: req-1");
    routes["GET /api/v1/cases"] = answer("cases-list");
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    await row("cache-eu.example.com");
  });

  test("without the numbers the rows still work", async () => {
    open("/cases", { "GET /api/v1/cases/counts": internalError });
    await row("cache-eu.example.com");
    expect(await screen.findByText("The numbers of cases could not be loaded.")).toBeTruthy();
    expect(document.querySelector("tr.group")?.textContent).toBe("Your move");
  });

  test("a filter that the server does not know is refused, not ignored", async () => {
    const refused = problem(422, "validation_failed", "Not acceptable.", [{ field: "state", message: "must be a state of a case" }]);
    open("/cases?state=nonsense", { "GET /api/v1/cases": refused, "GET /api/v1/cases/counts": refused });
    expect(await screen.findByText("The server does not know one of these filters")).toBeTruthy();
    expect(screen.getByText("must be a state of a case")).toBeTruthy();
  });
});

describe("the panel", () => {
  test("opens at a press on the row without asking the server, and goes on with the keys", async () => {
    setMedia("(min-width: 87.5rem)");
    const { sent } = open();
    await userEvent.click(await row("cache-eu.example.com"));
    const { length } = sent;
    const aside = panel();
    if (aside === null) throw new Error("no panel");
    expect(address()).toBe(`?case=${confirmed.id}`);
    expect(within(aside).getByRole("heading", { level: 2 }).textContent).toBe("Redis Service - Detect");
    expect(within(aside).getByText("cache-eu.example.com:6379")).toBeTruthy();
    expect(within(aside).getByText("Exposed, 2 of 3 vantage points")).toBeTruthy();
    expect(within(aside).getByText("Not exposed, no answer, path works")).toBeTruthy();
    expect(within(aside).getAllByRole("button").map((button) => button.textContent)).toEqual(["", "", "", "Claim fixf", "Start works"]);
    expect(within(aside).getByRole("link", { name: "Open full case" }).getAttribute("href")).toBe(`/cases/${confirmed.id}`);
    expect(sent).toHaveLength(length);

    await userEvent.keyboard("j");
    expect(address()).toBe(`?case=${caseOf("reports.example.com").id}`);
    expect(document.activeElement?.textContent).toBe("MongoDB port open to the internet");
    await userEvent.keyboard("kk");
    expect(address()).toBe(`?case=${confirmed.id}`);
    await userEvent.keyboard("{Escape}");
    expect(panel()).toBeNull();
    expect(address()).toBe("");
    expect(document.activeElement?.textContent).toBe("Redis Service - Detect");
  });

  test("the title is a link: a press opens the panel, Enter or a held key the page", async () => {
    open();
    const title = within(await row("shop.example.com")).getByRole("link");
    expect(title.getAttribute("href")).toBe(`/cases/${verifying.id}`);
    await userEvent.click(title);
    expect(panel()).not.toBeNull();
    // Chromium gives a press by the keyboard no count, and a new tab is the browser's business.
    expect(fireEvent.click(title, { detail: 1, ctrlKey: true })).toBe(true);
  });

  test("Enter on a title goes to the page of the case", async () => {
    open("/cases", { [`GET /api/v1/cases/${verifying.id}`]: answer("case-verifying"), "GET /api/v1/runs/019b4bf9-8c40-7eb2-8f01-a5bdc4d41b9e": answer("run-clean") });
    const title = within(await row("shop.example.com")).getByRole("link");
    fireEvent.click(title, { detail: 0 });
    expect(await screen.findByRole("heading", { level: 1, name: "Git Config File - Detect" })).toBeTruthy();
  });

  test("a case from the address that the list does not show is loaded, and one that is gone is told", async () => {
    const closed = example<CaseDetail>("case-closed-verified").case;
    open(`/cases?case=${closed.id}`, { [`GET /api/v1/cases/${closed.id}`]: answer("case-closed-verified") });
    expect(await screen.findByRole("complementary", { name: "Selected case" })).toBeTruthy();
    expect(within(await screen.findByRole("complementary")).getByText("Closed, verified")).toBeTruthy();
  });

  test("a case that does not exist is told, and the list stays", async () => {
    open("/cases?case=nothing", { "GET /api/v1/cases/nothing": problem(404, "not_found", "There is no such case.") });
    expect(await screen.findByText("The case in this address could not be opened.")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(address()).toBe("");
    await row("cache-eu.example.com");
  });

  test("a check that could not tell says why, and what each result of the next one would do", async () => {
    open(`/cases?case=${verifying.id}`);
    const aside = await screen.findByRole("complementary");
    expect(aside.textContent).toContain("Only 1 of 3 could decide, and 2 must agree.");
    expect(within(aside).getByRole("heading", { name: "Nothing for you to do" })).toBeTruthy();
    expect(aside.textContent).toContain("The next check runs at 09:01, in 1 h 21 m.");
    expect(aside.textContent).toContain("Third clean run. The case closes as verified and stays on watch.");
    expect(aside.textContent).toContain("If 2 of 3 agree, back to Confirmed. A single sighting restarts the count.");
    expect(within(aside).queryByRole("button", { name: /Claim|Work/ })).toBeNull();
  });
});

describe("acts from the list", () => {
  const claimRoute = `POST /api/v1/cases/${confirmed.id}/fix-claims`;

  test("the button of a row opens a form that tells what will be recorded, and only its button writes", async () => {
    const { sent } = open("/cases", { [claimRoute]: answer("fix-claimed") });
    await userEvent.click(within(await row("cache-eu.example.com")).getByRole("button", { name: /Claim fix/ }));
    const dialog = await screen.findByRole("dialog", { name: "Claim that Redis Service - Detect is fixed?" });
    expect(panel()).toBeNull();
    await within(dialog).findByText("2 of 3 agree, 3 clean runs, over at least 48 h, within 7 days");
    const text = dialog.textContent;
    for (const part of ["cache-eu.example.com:6379", "Exposed, 2 of 3 vantage points", "16 Dec, 18:42", "ByAda", "New stateVerifying", "The claim does not close the case."]) {
      expect(text).toContain(part);
    }
    // The key that opened the form does not confirm it.
    await userEvent.keyboard("{Enter}");
    expect(sent.some(({ route }) => route === claimRoute)).toBe(false);
    await userEvent.click(within(dialog).getByRole("button", { name: "Claim the fix" }));
    expect(await screen.findByText("Fix claimed as entry #2118")).toBeTruthy();
    expect(screen.getByText("Redis Service - Detect is now Verifying. The first run is planned at 07:42.")).toBeTruthy();
    expect(sent.find(({ route }) => route === claimRoute)).toMatchObject({ body: { version: 1790 }, csrf: adminSession.csrfToken });
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("after a claim on the first row every group is there once, before and after the list was read again", async () => {
    const complaints = vi.spyOn(console, "error").mockImplementation(() => undefined);
    const claimed = example<CaseDetail>("fix-claimed");
    let release: () => void = () => undefined;
    const { routes, sent } = open("/cases", { [claimRoute]: answer("fix-claimed") });
    const groups = () => [...document.querySelectorAll("tbody tr")].map((tr) => tr.querySelector("b, .host")?.textContent);
    await userEvent.click(within(await row("cache-eu.example.com")).getByRole("button", { name: /Claim fix/ }));
    // The list answers late, and in the new order.
    const others = cases.filter(({ id }) => id !== confirmed.id);
    const inOrder = ["you", "check", "other", "nobody"].flatMap((actor) => [...(actor === "check" ? [claimed.case] : []), ...others.filter(({ nextStep }) => nextStep.actor === actor)]);
    routes["GET /api/v1/cases"] = () =>
      new Promise((resolve) => {
        release = () => { resolve(new Response(JSON.stringify({ items: inOrder }), { headers: { "Content-Type": "application/json" } })); };
      });
    const before = sent.length;
    await userEvent.click(await screen.findByRole("button", { name: "Claim the fix" }));
    await screen.findByText("Fix claimed as entry #2118");
    await waitFor(() => { expect(sent.slice(before).some(({ route }) => route === "GET /api/v1/cases")).toBe(true); });
    const rowsOf = (first: string, second: string) => [
      "Your move", "reports.example.com", "files.example.com", "api.example.org",
      "Waiting for a check", first, second,
      "Waiting for someone else", "vpn-old.example.com",
      "No next step", "build.example.com",
    ];
    expect(groups()).toEqual(rowsOf("cache-eu.example.com", "shop.example.com"));
    release();
    await waitFor(async () => { expect((await table()).getAttribute("aria-busy")).toBeNull(); });
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(groups()).toEqual(rowsOf("cache-eu.example.com", "shop.example.com"));
    expect(complaints.mock.calls.filter(([text]) => String(text).includes("same key"))).toEqual([]);
    complaints.mockRestore();
  });

  test("a case that is on two pages, because it moved while they were read, is one row", async () => {
    open("/cases?pages=2", {
      "GET /api/v1/cases": (request) =>
        json(new URL(request.url).searchParams.has("cursor") ? { items: [verifying, confirmed] } : { items: [confirmed], nextCursor: "more" })(request),
    });
    await row("shop.example.com");
    expect([...document.querySelectorAll("tr.case .host")].map((host) => host.textContent)).toEqual(["cache-eu.example.com", "shop.example.com"]);
  });

  test("f and s open the forms of the open case, are silent while typing, and nothing is written", async () => {
    const { sent } = open(`/cases?case=${confirmed.id}`);
    await screen.findByRole("complementary");
    await userEvent.keyboard("f");
    expect(await screen.findByRole("dialog", { name: /Claim that/ })).toBeTruthy();
    await userEvent.keyboard("{Escape}");
    await userEvent.keyboard("s");
    expect(await screen.findByRole("dialog", { name: "Start work on Redis Service - Detect?" })).toBeTruthy();
    await userEvent.keyboard("{Escape}");
    await userEvent.type(screen.getByRole("searchbox"), "fs");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(sent.every(({ route }) => route.startsWith("GET"))).toBe(true);
  });

  test("a case that has changed meanwhile keeps the form open and says what it is now", async () => {
    const changed = example<CaseDetail>("case-work-started");
    const { sent } = open("/cases", {
      [claimRoute]: answer("fix-claim-conflict"),
      [`GET /api/v1/cases/${confirmed.id}`]: json(changed),
    });
    await userEvent.click(within(await row("cache-eu.example.com")).getByRole("button", { name: /Claim fix/ }));
    await userEvent.click(await screen.findByRole("button", { name: "Claim the fix" }));
    expect(await screen.findByText(/It is now Remediating\. Nothing was recorded\./)).toBeTruthy();
    expect(screen.getByText("The case changed while you were reading.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Claim the fix" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Show the case" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(sent.filter(({ route }) => route === claimRoute)).toHaveLength(1);
  });

  test("a reader has neither actions, nor their keys, nor boxes for them", async () => {
    open(`/cases?case=${confirmed.id}`, { "GET /api/v1/cases": answer("cases-for-viewer") }, readerSession);
    const aside = await screen.findByRole("complementary");
    expect(within(aside).getByRole("heading", { name: "Waiting for an analyst" })).toBeTruthy();
    expect(screen.queryAllByRole("checkbox", { name: /^Select/ })).toEqual([]);
    expect(within(await table()).queryAllByRole("button", { name: /Claim|Check again/ })).toEqual([]);
    await userEvent.keyboard("fx");
    expect(screen.queryByRole("dialog")).toBeNull();
    await userEvent.keyboard("?");
    const help = await screen.findByRole("dialog", { name: "Keyboard shortcuts" });
    expect(help.textContent).toContain("Next case");
    expect(help.textContent).not.toMatch(/Claim fix|Select the case/);
  });

  test("several cases: the preview names what is left out, and the result what failed", async () => {
    const other = caseOf("reports.example.com");
    const { sent } = open("/cases", {
      [claimRoute]: answer("fix-claimed"),
      [`POST /api/v1/cases/${other.id}/fix-claims`]: answer("fix-claim-conflict"),
    });
    await row("cache-eu.example.com");
    for (const hostname of ["cache-eu.example.com", "reports.example.com", "files.example.com"]) {
      await userEvent.click(within(await row(hostname)).getByRole("checkbox"));
    }
    expect(panel()).toBeNull();
    const bar = screen.getByRole("region", { name: "Bulk actions" });
    expect(bar.textContent).toContain("3 cases selected");
    expect(bar.textContent).toContain("1 New, 2 Confirmed");
    await userEvent.click(within(bar).getByRole("button", { name: "Claim fix for 2 of 3" }));
    const dialog = await screen.findByRole("dialog", { name: "Claim that 2 cases are fixed?" });
    expect(dialog.textContent).toContain("1 case is left out.");
    expect(dialog.textContent).toContain("Backup archive readable, files.example.com: New");
    await userEvent.click(within(dialog).getByRole("button", { name: "Claim the fix for 2 cases" }));
    const result = await screen.findByRole("dialog", { name: "1 case is now being verified" });
    expect(result.textContent).toContain("1 of 2 cases were recorded on the ledger.");
    expect(result.textContent).toContain("MongoDB port open to the internet reports.example.com");
    expect(result.textContent).toContain("The case has changed in the meantime. Open it to see its next step.");
    expect(sent.filter(({ route }) => route.startsWith("POST"))).toHaveLength(2);
    await userEvent.click(within(result).getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("region", { name: "Bulk actions" })).toBeNull();
  });

  test("several cases: what is not known, what was refused and what was recorded are told apart, and all are read again", async () => {
    const [second, third] = [caseOf("reports.example.com"), { ...confirmed, id: uuid(3), hostname: "third.example.com" }];
    const { sent } = open("/cases", {
      "GET /api/v1/cases": json({ items: [...cases, third] }),
      [claimRoute]: answer("fix-claimed"),
      [`POST /api/v1/cases/${second.id}/fix-claims`]: answer("fix-claim-conflict"),
      "POST /api/v1/cases/third/fix-claims": () => Promise.reject(new DOMException("timed out", "TimeoutError")),
    });
    for (const hostname of ["cache-eu.example.com", "reports.example.com", "third.example.com"]) {
      await userEvent.click(within(await row(hostname)).getByRole("checkbox"));
    }
    await userEvent.click(screen.getByRole("button", { name: "Claim fix for 3" }));
    const lists = () => sent.filter(({ route }) => route === "GET /api/v1/cases").length;
    const before = lists();
    await userEvent.click(await screen.findByRole("button", { name: "Claim the fix for 3 cases" }));
    const result = await screen.findByRole("dialog", { name: "1 case is now being verified" });
    expect(within(result).getByRole("status").textContent).toBe("1 of 3 cases were recorded on the ledger. For 1 of 3 cases the server has not said what happened.");
    expect(within(within(result).getByRole("region", { name: "Not known whether recorded" })).getByRole("listitem").textContent).toContain("third.example.com");
    expect(within(within(result).getByRole("region", { name: "Not recorded" })).getByRole("listitem").textContent).toContain("reports.example.com");
    await waitFor(() => { expect(lists()).toBeGreaterThan(before); });
  });

  test("a refusal that arrives while the form is open is told: nothing closes it before", async () => {
    let refuse: () => void = () => undefined;
    open("/cases", {
      [claimRoute]: (request) =>
        new Promise((resolve) => {
          refuse = () => { resolve(problem(409, "no_ownership_proof", "The proof of the domain does not hold.")(request)); };
        }),
    });
    await userEvent.click(within(await row("cache-eu.example.com")).getByRole("button", { name: /Claim fix/ }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Claim the fix" }));
    await userEvent.keyboard("{Escape}");
    const cancel = within(dialog).getByRole("button", { name: "Cancel" });
    expect(cancel.getAttribute("aria-disabled")).toBe("true");
    await userEvent.click(cancel);
    expect(screen.getByRole("dialog")).toBe(dialog);
    refuse();
    expect((await within(dialog).findByRole("alert")).textContent).toBe("The fix was not claimed. The proof of the domain does not hold. Prove the domain first.");
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("characters that turn the direction of a text do not get from a title into the words of a form or the palette", async () => {
    const title = "Open port\u202e";
    const { routes } = open("/cases", { "GET /api/v1/cases": json({ items: [{ ...confirmed, title }, { ...caseOf("files.example.com"), title }] }) });
    for (const hostname of ["cache-eu.example.com", "files.example.com"]) await userEvent.click(within(await row(hostname)).getByRole("checkbox"));
    await userEvent.click(screen.getByRole("button", { name: "Claim fix for 1 of 2" }));
    const bulk = await screen.findByRole("dialog");
    expect(bulk.textContent).toContain("Open port cache-eu.example.com");
    expect(bulk.textContent).toContain("Open port, files.example.com: New");
    await userEvent.keyboard("{Escape}");
    await userEvent.click(within(await row("cache-eu.example.com")).getByRole("button", { name: /Claim fix/ }));
    expect(await screen.findByRole("dialog", { name: "Claim that Open port is fixed?" })).toBeTruthy();
    await userEvent.keyboard("{Escape}");
    routes["GET /api/v1/cases"] = json({ items: [{ ...confirmed, title }] });
    await userEvent.keyboard("{Control>}k{/Control}");
    await userEvent.type(screen.getByRole("combobox", { name: "Type a page, a case or an action" }), "port");
    expect(await screen.findByRole("option", { name: /^Open port, cache-eu\.example\.com/ })).toBeTruthy();
    expect(document.documentElement.outerHTML).not.toContain("\u202e");
  });

  test("x marks the open case, and another list forgets the marks", async () => {
    open(`/cases?case=${confirmed.id}`);
    await screen.findByRole("complementary");
    await userEvent.keyboard("x");
    expect(screen.getByRole("region", { name: "Bulk actions" }).textContent).toContain("1 case selected");
    await userEvent.click(screen.getByRole("link", { name: /^All/ }));
    await waitFor(() => { expect(screen.queryByRole("region", { name: "Bulk actions" })).toBeNull(); });
  });
});

describe("the palette", () => {
  test("offers the acts of the open case first, then pages and views, then cases by name", async () => {
    const { sent } = open(`/cases?case=${confirmed.id}`, {}, approverSession);
    await screen.findByRole("complementary");
    await userEvent.keyboard("{Control>}k{/Control}");
    const field = screen.getByRole("combobox", { name: "Type a page, a case or an action" });
    const options = () => within(screen.getByRole("listbox")).getAllByRole("option").map((option) => option.textContent);
    expect(options().slice(0, 14)).toEqual([
      "Claim fix: Redis Service - DetectAction",
      "Start work: Redis Service - DetectAction",
      "CasesPage",
      "DomainsPage",
      "LedgerPage",
      "Evidence packsPage",
      "Keys and checkpointsPage",
      "Vantage pointsPage",
      "PolicyPage",
      "Your accountPage",
      "Cases: Your movePage",
      "Cases: OverduePage",
      "Cases: Closed, on watchPage",
      "Cases: AllPage",
    ]);
    await userEvent.type(field, "shop");
    expect(await screen.findByRole("option", { name: /Git Config File - Detect, shop\.example\.com/ })).toBeTruthy();
    expect(lastQuery(sent)).toBe("view=all&q=shop&limit=8");
    await userEvent.clear(field);
    await userEvent.type(field, "claim fix{Enter}");
    expect(await screen.findByRole("dialog", { name: /Claim that/ })).toBeTruthy();
    expect(sent.every(({ route }) => route.startsWith("GET"))).toBe(true);
  });
});
