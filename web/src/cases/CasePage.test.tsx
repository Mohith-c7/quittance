import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { CaseDetail, Run, RunDetail, TimelineEntry } from "../api/cases";
import { analystSession, answer, approverSession, caseRoutes, example, exampleNow, readerSession } from "../test/examples";
import { internalError, json, never, problem, renderApp, uuid, type Routes } from "../test/server";
import { witnessesOf } from "./CasePage";

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

/** Opens the page of an example. The evidence of a run is that of an example with the same id, or only what the page knows. */
function open(name: string, { search = "", routes = {}, session = analystSession }: { search?: string; routes?: Routes; session?: typeof analystSession } = {}) {
  const detail = example<CaseDetail>(name);
  const runs = Object.fromEntries(
    detail.runGroups.flatMap((group) => group.runs).map(({ id }): [string, Routes[string]] => [`GET /api/v1/runs/${id}`, internalError]),
  );
  for (const file of ["run-clean", "run-undecided", "run-exposed-disagreement", "run-missing-results", "run-running", "run-single-vantage-point"]) {
    runs[`GET /api/v1/runs/${example<RunDetail>(file).run.id}`] = answer(file);
  }
  const path = `/cases/${detail.case.id}`;
  return { detail, ...renderApp(path + search, { ...caseRoutes(session), [`GET /api/v1${path}`]: json(detail), ...runs, ...routes }) };
}

const heading = (name: string | RegExp) => screen.findByRole("heading", { name });
const evidence = () => screen.findByRole("region", { name: "Evidence of the run" });
/** The words of each link. The sign in its ring is a drawing, which is hidden from screen readers. */
const chain = async () =>
  within(await screen.findByRole("list", { name: "From claim to verified closure" }))
    .getAllByRole("listitem")
    .map((item) => {
      const words = item.cloneNode(true) as HTMLElement;
      for (const drawing of words.querySelectorAll("[aria-hidden=true]")) drawing.remove();
      return words.textContent;
    });
const nextStep = () => screen.findByRole("region", { name: "Next step" });
const address = () => screen.getByTestId("address").textContent;

test("the last entry at the end of the page is never older than those of the case above it", async () => {
  const detail = example<CaseDetail>("case-verifying");
  const entry = (seq: number) => json({ items: [{ seq, kind: "case-event", event: "created", summary: "Case opened", recordedAt: "2026-12-24T07:39:30Z", actor: { type: "system", id: "system", authMethod: "none" }, entryHash: "0".repeat(64) }] });
  const head = "GET /api/v1/ledger/entries";
  // The proof of the domain has a newer entry than the case has.
  const { routes, client } = open("case-verifying", { routes: { [head]: entry(2109) } });
  const footer = await screen.findByRole("contentinfo");
  await within(footer).findByText("#2109");
  routes[head] = entry(2113);
  detail.case.version = 2112;
  routes[`GET /api/v1/cases/${detail.case.id}`] = json(detail);
  await act(() => client.invalidateQueries({ predicate: ({ queryKey }) => queryKey[2] === "case" }));
  await within(footer).findByText("#2113");
});

describe("the chain of a case that waits", () => {
  const change = async (name: string, by: (detail: CaseDetail) => void) => {
    const detail = example<CaseDetail>(name);
    by(detail);
    open(name, { routes: { [`GET /api/v1/cases/${detail.case.id}`]: json(detail) } });
    return chain();
  };
  const link = (detail: CaseDetail, name: string) => {
    const found = detail.case.chain.find((candidate) => candidate.link === name);
    if (found === undefined) throw new Error(`no link ${name}`);
    return found;
  };

  test.each([
    [{ event: "state_changed", reason: "still_exposed" }, "The last fix did not work"],
    [{ event: "state_changed", reason: "verification_stalled" }, "The last attempt ran out of time"],
    [{ event: "regression" }, "The last fix did not last"],
  ] as const)("after an attempt that came to nothing it does not say that there was none: %o", async (stateChange, says) => {
    const links = await change("case-verifying", (detail) => {
      detail.case.state = "confirmed";
      detail.case.stateChange = { ...detail.case.stateChange, ...stateChange };
      detail.case.nextStep = { actor: "you", move: "claim_fix" };
      delete detail.case.verification;
      for (const name of ["action", "verification"]) {
        const found = link(detail, name);
        Object.assign(found, { state: "not_reached", holds: false });
        delete found.entry;
        delete found.at;
      }
    });
    expect(links[3]).toBe(`Actionnot yet. No new fix claimed ${says}`);
    expect(links[4]).toBe("Verificationnot yet. Not started again Begins when a fix is claimed");
  });

  test("a check is under way only while it runs", async () => {
    const inProgress = (running: boolean) => (detail: CaseDetail) => {
      detail.case.state = "new";
      detail.case.nextStep = { actor: "check", purpose: "reproduce", running, ...(!running && { at: "2026-12-24T08:10:00Z" }) };
      const found = link(detail, "reproduction");
      Object.assign(found, { state: "in_progress", holds: false });
    };
    expect((await change("case-verifying", inProgress(false)))[2]).toContain("Check planned#1846 24 Dec, 08:10");
    cleanup();
    expect((await change("case-verifying", inProgress(true)))[2]).toContain("Check under way");
  });
});

describe("a case that is being verified", () => {
  test("shows how far the chain holds, by which entries", async () => {
    open("case-verifying");
    expect(await heading("Git Config File - Detect")).toBeTruthy();
    expect(document.title).toBe("Git Config File - Detect · Quittance");
    expect(await chain()).toEqual([
      "Claimrecorded. nuclei import#1841 18 Dec, 09:12",
      "Ownershiprecorded. example.com proven by DNS#2109 Valid to 24 Mar 2027",
      "Reproductionexposed at quorum. Exposed, 2 of 3 agreed#1846 18 Dec, 09:31",
      "Actionrecorded. Fix claimed by Asha Rao#1990 22 Dec, 08:30, second attempt",
      "Verification2 of 3 clean runs. 2 of 3 clean runs#2101 Next check 24 Dec, 09:01",
      "Closurenot yet. Not closed Stays on watch after closing",
    ]);
    // The server says which links hold: the verification does not yet, so no bar leads to it.
    const joined = [...document.querySelectorAll(".chain .link-drawing")].map((drawing) => drawing.hasAttribute("data-joined"));
    expect(joined).toEqual([true, true, true, false, false, false]);
    // The entry of the ownership belongs to the domain, so it leads into the ledger and not into this record.
    expect(screen.getByRole("link", { name: "#2109" }).getAttribute("href")).toBe("/evidence/ledger?entry=2109");
  });

  test("shows who saw what in each run, who disagreed, and the clean runs", async () => {
    open("case-verifying");
    const table = await screen.findByRole("table", { name: "What each vantage point saw" });
    expect(within(table).getAllByRole("columnheader").map((head) => head.textContent)).toEqual([
      "Reproduction",
      "First fix",
      "Second fix, being verified",
      "Vantage point",
      "18 Dec 09:14",
      "18 Dec 09:31",
      "18 Dec 14:05",
      "22 Dec 09:00",
      "23 Dec 09:00",
      "23 Dec 21:00",
      "Today 09:01planned",
    ]);
    const cells = (name: RegExp) => within(within(table).getByRole("row", { name })).getAllByRole("cell").map((cell) => cell.textContent);
    expect(cells(/^vp-mumbai/)[1]).toBe("Not exposed: Access denieddisagrees");
    expect(cells(/^Verdict/)).toEqual(["Could not tell", "Exposed", "Exposed", "Not exposed", "Not exposed", "Could not tell", "In 1 h 21 m"]);
    expect(cells(/^Clean runs/)).toEqual(["", "", "Back to 0", "1 of 3", "2 of 3", "Still 2 of 3", "3 of 3 if clean"]);
  });

  test("has the progress to closure and what each result would do", async () => {
    open("case-verifying");
    const progress = await screen.findByRole("region", { name: "Progress to closure" });
    expect(within(progress).getByText("46 h 39 m of 48 h")).toBeTruthy();
    expect(within(progress).getByText("5 d left")).toBeTruthy();
    expect(within(progress).getAllByRole("listitem").map((slot) => slot.textContent)).toEqual(["22 Dec, 09:00#1994", "23 Dec, 09:00#2063", "24 Dec, 09:01planned"]);
    expect((await nextStep()).textContent).toContain("Nothing for you to do");
    expect(within(await nextStep()).queryAllByRole("button")).toEqual([]);
  });

  test("the newest finished run is chosen, another one is in the address, and its evidence is complete", async () => {
    open("case-verifying", { search: "" });
    const table = await screen.findByRole("table", { name: "What each vantage point saw" });
    const pressed = () => within(table).getAllByRole("button").filter((button) => button.getAttribute("aria-pressed") === "true").map((button) => button.textContent);
    expect(pressed()).toEqual(["23 Dec 21:00"]);
    await userEvent.click(within(table).getByRole("button", { name: "18 Dec 09:31" }));
    expect(address()).toBe("?run=019b4d8a-d2ca-71ae-8518-d890767f84ba");
    const frame = await evidence();
    await within(frame).findByText("https://shop.example.com:443");
    const text = frame.textContent;
    for (const part of [
      "18 Dec, 09:31",
      "Exposed, 2 of 3 vantage points",
      "Reproduce the claim",
      "Entry #1846",
      "Two vantage points saw the exposure, and 2 must agree. The claim is confirmed.",
      "vp-mumbai disagrees: it was refused, which means not observable from there.",
      "http.path_exposed v1",
      "/.git/config, expect 200, rule git-config",
      "2 of 3 must agree",
      "Status 200, 312 bytes. Rule git-config matched.",
      "Status 403. The body was not read.",
      "The path may still be public elsewhere.",
      "content_matched",
      "access_denied",
      "Signature valid",
      "The response body is never stored. Only its length and digest are kept.",
    ]) {
      expect(text).toContain(part);
    }
    // One digest of an envelope for each vantage point, and one of a body where one was read.
    expect(within(frame).getAllByRole("button", { name: /Copy envelope digest of/ })).toHaveLength(3);
    expect(within(frame).getAllByRole("button", { name: /Copy body digest/ })).toHaveLength(2);
    await userEvent.click(within(table).getByRole("button", { name: /23 Dec 21:00/ }));
    expect(address()).toBe("");
  });

  test("before the server has answered, the frame shows what the page knows already", async () => {
    open("case-verifying", { routes: { "GET /api/v1/runs/019b4bf9-8c40-7eb2-8f01-a5bdc4d41b9e": never } });
    const frame = await evidence();
    expect(frame.textContent).toContain("Only 1 of 3 could decide, and 2 must agree. The run does not count towards closure, and it does not reset the 2 clean runs.");
    expect(frame.textContent).toContain("server_error");
  });

  test("evidence that cannot be loaded is told, and the verdict stays", async () => {
    open("case-verifying");
    const frame = await evidence();
    expect(await within(frame).findByText("What the vantage points recorded could not be loaded")).toBeTruthy();
    expect(frame.textContent).toContain("Could not tell, 0 of 3 vantage points saw it");
  });

  test("the planned run can be chosen, and says that nothing was observed yet", async () => {
    open("case-verifying");
    await userEvent.click(await screen.findByRole("button", { name: /Today 09:01/ }));
    expect((await evidence()).textContent).toContain("Nothing has been observed yet.");
    expect(address()).toBe("?run=next");
  });

  test("the record has every entry with its number, both states, and links to its runs", async () => {
    const { detail } = open("case-verifying");
    const record = await screen.findByRole("region", { name: "Signed record" });
    const entries = () => [...record.querySelectorAll("li[id]")].map((entry) => entry.id);
    expect(entries()).toEqual(detail.timeline.items.map(({ entry }) => `entry-${String(entry)}`));
    expect(record.querySelector("#entry-1846")?.textContent).toContain("#1846Reproduced, 2 of 3 agreed. New to Confirmed");
    expect(record.querySelector("#entry-1852")?.textContent).toContain("Asha Rao started work. Confirmed to Remediating");
    expect(record.textContent).toContain("Missing numbers belong to other cases or to the organisation.");
    expect(within(record).getAllByRole("button", { name: /Copy digest of entry/ })).toHaveLength(11);
    const entry = record.querySelector<HTMLElement>("#entry-1846");
    if (entry === null) throw new Error("no entry");
    await userEvent.click(within(entry).getByRole("link", { name: "See the run" }));
    expect(address()).toBe("?run=019b4d8a-d2ca-71ae-8518-d890767f84ba");
    await waitFor(async () => { expect(document.activeElement).toBe(await evidence()); });
  });

  test("a number in the chain leads to its entry", async () => {
    open("case-verifying");
    const links = within(await screen.findByRole("list", { name: "From claim to verified closure" }));
    await userEvent.click(links.getByRole("link", { name: "#1846" }));
    await waitFor(() => { expect(document.activeElement?.id).toBe("entry-1846"); });
  });

  test("the limits are the server's, in words", async () => {
    open("case-verifying");
    await heading("What this evidence cannot show");
    expect(screen.getByText(/All vantage points belong to this installation/)).toBeTruthy();
    expect(screen.getByText(/The path may still be public elsewhere/, { selector: "li" })).toBeTruthy();
    expect(screen.queryByText(/Only the port was checked/)).toBeNull();
  });
});

describe("other cases", () => {
  test("to be fixed: the next step leads, with the acts that this person may do", async () => {
    open("case-confirmed-disagreement");
    const step = await nextStep();
    expect(within(step).getByRole("heading", { level: 2 }).textContent).toBe("Your move: claim the fix");
    expect(within(step).getAllByRole("button").map((button) => button.textContent)).toEqual(["Claim fixf", "Start works"]);
    // The next step comes before the chain in the document, for phones and for screen readers.
    const band = screen.getByRole("list", { name: "From claim to verified closure" });
    expect(step.compareDocumentPosition(band) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getAllByText(/12 h 57 m overdue/)).toHaveLength(1);
    // Two findings share it, each with its own words.
    expect(screen.getByText(/“Redis port open to the internet”/)).toBeTruthy();
  });

  test("blocked: a note above the chain says which proof is missing and since when", async () => {
    open("case-blocked");
    expect(await screen.findByText(/No check runs since/)).toBeTruthy();
    expect(screen.getByText(/Nobody has proven yet that the organisation controls example\.org\./)).toBeTruthy();
    expect((await chain())[1]).toBe("Ownershipblocked. example.org not proven No check runs without it");
    expect(within(await nextStep()).getByRole("heading").textContent).toBe("Your move: prove example.org");
    expect(within(await nextStep()).queryAllByRole("button")).toEqual([]);
    expect(screen.getByText("Not run. No vantage point has looked yet.")).toBeTruthy();
  });

  test("reopened: the next step begins with the run that opened it again", async () => {
    open("case-reopened");
    const step = await nextStep();
    expect(step.textContent).toContain("Reopened. The case was closed as verified, and then a quorum saw the exposure again.");
    expect(within(step).getByRole("link", { name: "See the run" }).getAttribute("href")).toContain("#evidence");
    expect(within(step).getByRole("button", { name: /Claim fix again/ })).toBeTruthy();
  });

  test("a fix that did not work, and one that ran out of time, are told too", async () => {
    const detail = example<CaseDetail>("case-confirmed-disagreement");
    detail.case.stateChange = { ...detail.case.stateChange, event: "state_changed", reason: "still_exposed" };
    const path = `/api/v1/cases/${detail.case.id}`;
    const { routes, client } = open("case-confirmed-disagreement", { routes: { [`GET ${path}`]: json(detail) } });
    expect((await nextStep()).textContent).toContain("The last fix did not work.");
    detail.case.stateChange = { ...detail.case.stateChange, reason: "verification_stalled" };
    routes[`GET ${path}`] = json(detail);
    await act(() => client.invalidateQueries());
    await waitFor(async () => { expect((await nextStep()).textContent).toContain("The last attempt ran out of time."); });
  });

  test("closed as verified: the whole chain holds, and it is still watched", async () => {
    open("case-closed-verified");
    const links = await chain();
    expect(links[2]).toContain("Exposed, 3 of 3 agreed");
    expect(links[4]).toContain("3 clean runs#1822 Over 48 h");
    expect(links[5]).toBe("Closureclosed, verified. Closed, verified#1823 17 Dec, 13:30");
    expect(document.querySelectorAll(".chain [data-joined]")).toHaveLength(5);
    expect((await nextStep()).textContent).toContain("The next check of the closed case runs at 13:30, in 5 h 50 m.");
    expect((await nextStep()).textContent).toContain("The case opens again as Confirmed.");
  });

  test("undecided: check again is the move, and the reason is told", async () => {
    const { detail, sent } = open("case-undecided", {
      routes: { [`POST /api/v1/cases/${example<CaseDetail>("case-undecided").case.id}/reproductions`]: answer("case-check-again") },
    });
    const step = await nextStep();
    expect(step.textContent).toContain("The automatic retries are used up. The vantage points disagree. 1 of 3 still saw it.");
    await userEvent.click(within(step).getByRole("button", { name: "Check again" }));
    const dialog = await screen.findByRole("dialog", { name: "Check Backup archive readable again?" });
    expect(dialog.textContent).toContain("What will happen");
    await userEvent.click(within(dialog).getByRole("button", { name: "Check again" }));
    expect(await screen.findByText("The result for Backup archive readable becomes the next entry.")).toBeTruthy();
    expect(sent.find(({ route }) => route.startsWith("POST"))?.body).toEqual({ version: detail.case.version });
    // The page follows without a reload: the run is there, and nobody has to act.
    expect((await nextStep()).textContent).toContain("A check is under way. Its result decides");
    const running = await screen.findByRole("button", { name: /under way$/ });
    await userEvent.click(running);
    const frame = await evidence();
    expect(await within(frame).findByText(/Two vantage points have not answered yet/)).toBeTruthy();
  });

  test("a check too soon is refused with the time to wait", async () => {
    const { detail } = open("case-undecided", {
      routes: { [`POST /api/v1/cases/${example<CaseDetail>("case-undecided").case.id}/reproductions`]: answer("case-check-again-too-soon") },
    });
    expect(detail.case.state).toBe("new");
    await userEvent.click(await screen.findByRole("button", { name: "Check again" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Check again" }));
    expect((await within(dialog).findByRole("alert")).textContent).toBe("No check was started. This host name was checked a short time ago.");
  });

  test("a used-up quota is told as that, and not as too many attempts", async () => {
    const id = example<CaseDetail>("case-undecided").case.id;
    open("case-undecided", {
      routes: {
        [`POST /api/v1/cases/${id}/reproductions`]: () =>
          new Response(JSON.stringify({ type: "about:blank", title: "Too Many Requests", status: 429, code: "run_quota_exceeded", detail: "The organisation has started as many runs as its policy allows." }), {
            status: 429,
            headers: { "Content-Type": "application/problem+json", "Retry-After": "7200" },
          }),
      },
    });
    await userEvent.click(await screen.findByRole("button", { name: "Check again" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Check again" }));
    expect((await within(dialog).findByRole("alert")).textContent).toBe("No check was started. The quota of runs is used up. Try again in 2 hours.");
  });

  test("an act that has to wait keeps its button and says why", async () => {
    const detail = example<CaseDetail>("case-undecided");
    detail.case.actions = detail.case.actions.map((entry) =>
      entry.action === "check_again" ? { action: "check_again", allowed: false, reason: "check_spacing", retryAt: "2026-12-24T07:41:00Z" } : entry,
    );
    open("case-undecided", { routes: { [`GET /api/v1/cases/${detail.case.id}`]: json(detail) } });
    const button = await screen.findByRole("button", { name: "Check again" });
    expect(button.getAttribute("aria-disabled")).toBe("true");
    expect(screen.getByText("This host name was checked only just now. It is possible again at 07:41.")).toBeTruthy();
    await userEvent.click(button);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("too few vantage points: only an operator can help, and says so", async () => {
    open("case-too-few-vantage-points");
    const step = await nextStep();
    expect(within(step).getByRole("heading").textContent).toBe("Waiting for an operator");
    expect(step.textContent).toContain("Two vantage points have to agree, and fewer are available, so no run can decide.");
  });

  test("unverifiable: says that no recipe can check it, and never suggests otherwise", async () => {
    open("case-unverifiable");
    expect((await nextStep()).textContent).toContain("No recipe checks what this template reports. So Quittance can neither confirm the claim nor show that it is gone.");
    expect(screen.getByText("No recipe. No vantage point can check this claim.")).toBeTruthy();
    expect(screen.getByText(/nothing here confirms or refutes it/)).toBeTruthy();
    expect((await chain())[2]).toContain("No recipe");
  });

  test("work: started and withdrawn, each with its own form", async () => {
    const started = example<CaseDetail>("case-work-started");
    const path = `/api/v1/cases/${started.case.id}`;
    const { sent } = open("case-confirmed-disagreement", {
      routes: { [`POST ${path}/work`]: answer("case-work-started"), [`POST ${path}/work-withdrawals`]: answer("case-work-withdrawn") },
    });
    await userEvent.click(await screen.findByRole("button", { name: /Start work/ }));
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Start work" }));
    expect(await screen.findByText("Work started as entry #2118")).toBeTruthy();
    expect((await chain())[3]).toContain("in progress. ");
    await userEvent.click(await screen.findByRole("button", { name: "Withdraw work" }));
    const dialog = await screen.findByRole("dialog", { name: "Withdraw the work on Redis Service - Detect?" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Withdraw the work" }));
    expect(await screen.findByText(/^Work withdrawn as entry/)).toBeTruthy();
    expect(sent.filter(({ route }) => route.startsWith("POST")).map(({ body }) => body)).toEqual([{ version: 1790 }, { version: 2118 }]);
  });

  test("with one vantage point the label stands beside every verdict and the progress", async () => {
    open("case-single-vantage-point");
    const table = await screen.findByRole("table", { name: "What each vantage point saw" });
    expect(within(table).getAllByText("Single vantage point")).toHaveLength(2);
    expect(within(await screen.findByRole("region", { name: "Progress to closure" })).getByText("Single vantage point")).toBeTruthy();
    expect(within(await evidence()).getByText("Single vantage point")).toBeTruthy();
    expect(screen.getByText(/One vantage point decided alone/)).toBeTruthy();
  });

  test("with one vantage point the record, the chain and the head say so too", async () => {
    open("case-single-vantage-point");
    const record = await screen.findByRole("region", { name: "Signed record" });
    const marked = [...record.querySelectorAll("li[id]")].filter((entry) => entry.textContent.includes("Single vantage point")).map((entry) => entry.querySelector("b")?.textContent);
    expect(marked.join(" ")).toMatch(/^First clean run, .* claimed the fix\. Reproduced,$/);
    const links = await chain();
    expect(links[2]).toContain("Single vantage point");
    expect(links[4]).toContain("Single vantage point");
    // None of these rests on what a vantage point saw.
    for (const i of [0, 1, 3, 5]) expect(links[i]).not.toContain("Single vantage point");
  });

  test("a closure by one vantage point keeps its mark when later checks have more", async () => {
    const detail = example<CaseDetail>("case-closed-verified");
    const { closure, timeline } = detail;
    if (closure === undefined || detail.case.lastRun?.policy.n !== 3) throw new Error("another example");
    Object.assign(closure.rule, { m: 1, n: 1 });
    Object.assign(timeline.items.find(({ event }) => event === "closed_verified")?.rule ?? {}, { m: 1, n: 1 });
    open("case-closed-verified", { routes: { [`GET /api/v1/cases/${detail.case.id}`]: json(detail) } });
    const links = await chain();
    expect(links[4]).toContain("Single vantage point");
    expect(links[5]).toContain("Single vantage point");
    expect(within(document.querySelector<HTMLElement>("h1")?.parentElement ?? document.body).getByText("Single vantage point")).toBeTruthy();
    expect(document.getElementById("entry-1823")?.textContent).toContain("Single vantage point");
  });

  test("relaxed network rules are told in the chain and the record as well", async () => {
    const detail = example<CaseDetail>("case-verifying");
    for (const run of detail.runGroups.flatMap((group) => group.runs)) if (run.state === "concluded") run.netguard = "relaxed";
    open("case-verifying", { routes: { [`GET /api/v1/cases/${detail.case.id}`]: json(detail) } });
    const links = await chain();
    expect(links[2]).toContain("Relaxed network rules");
    expect(links[4]).toContain("Relaxed network rules");
    expect(document.getElementById("entry-1846")?.textContent).toContain("Relaxed network rules");
    expect(document.getElementById("entry-1990")?.textContent).not.toContain("Relaxed network rules");
    expect(within(screen.getByRole("region", { name: "Progress to closure" })).getByText("Relaxed network rules")).toBeTruthy();
  });

  test("a case that is being verified while its checks are stopped does not say that one is under way", async () => {
    const detail = example<CaseDetail>("case-verifying");
    delete detail.case.verification?.nextRunAt;
    detail.ownership = { ...detail.ownership, state: "expired", checksAllowed: false };
    detail.case.block = { reason: "no_ownership_proof", since: "2026-12-24T06:00:00Z", ownership: detail.ownership };
    detail.case.nextStep = { actor: "you", move: "prove_domain" };
    const path = `GET /api/v1/cases/${detail.case.id}`;
    const { routes, client } = open("case-verifying", { routes: { [path]: json(detail) } });
    expect((await chain())[4]).toContain("2 of 3 clean runs#2101 Checks are stopped");
    delete detail.case.block;
    routes[path] = json(detail);
    await act(() => client.invalidateQueries());
    await waitFor(async () => { expect((await chain())[4]).toContain("No check is planned"); });
    detail.case.nextStep = { actor: "check", purpose: "verify_fix", running: true };
    routes[path] = json(detail);
    await act(() => client.invalidateQueries());
    await waitFor(async () => { expect((await chain())[4]).toContain("Check under way"); });
  });

  test("an attempt that has no run yet has its own name in the planned column", async () => {
    const detail = example<CaseDetail>("case-closed-verified");
    detail.runGroups = [
      { ...(detail.runGroups[0] as CaseDetail["runGroups"][number]), attempt: 2 },
      { purpose: "regression", attempt: 2, runs: [] },
    ];
    for (const run of detail.runGroups[0]?.runs ?? []) run.attempt = 2;
    open("case-closed-verified", { routes: { [`GET /api/v1/cases/${detail.case.id}`]: json(detail) } });
    const table = await screen.findByRole("table", { name: "What each vantage point saw" });
    expect(within(table).getAllByRole("columnheader").slice(0, 2).map((head) => head.textContent)).toEqual(["Second fix, verified", "On watch, second time"]);
  });

  test("two vantage points with one name, one after the other, are two rows that can be told apart", async () => {
    const detail = example<CaseDetail>("case-verifying");
    const runs = detail.runGroups.flatMap((group) => group.runs);
    const old = runs[0]?.results.find(({ vantage }) => vantage.name === "vp-mumbai");
    if (old === undefined) throw new Error("another example");
    old.vantage = { ...old.vantage, id: "019b0000-0000-7000-8000-000000000001" };
    expect(new Set(witnessesOf(runs).map(({ id }) => id)).size).toBe(4);
    const complaints = vi.spyOn(console, "error").mockImplementation(() => undefined);
    open("case-verifying", { routes: { [`GET /api/v1/cases/${detail.case.id}`]: json(detail) } });
    const table = await screen.findByRole("table", { name: "What each vantage point saw" });
    expect(within(table).getAllByRole("rowheader", { name: /^vp-mumbai/ }).map((head) => head.textContent)).toEqual(["vp-mumbai operator", "vp-mumbai operator, revoked"]);
    expect(complaints.mock.calls.filter(([text]) => String(text).includes("same key"))).toEqual([]);
    complaints.mockRestore();
  });

  test("a signature that is not valid is an alert above the chain", async () => {
    const forged = example<RunDetail>("run-invalid-signature");
    open("case-verifying", { search: `?run=${forged.run.id}`, routes: { [`GET /api/v1/runs/${forged.run.id}`]: json(forged) } });
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("The signature of vp-frankfurt is not valid.");
    expect(within(await evidence()).getByText("Signature not valid")).toBeTruthy();
    expect(within(await evidence()).getAllByText("Signature valid")).toHaveLength(2);
  });

  test("observations under relaxed network rules say so beside the verdict", async () => {
    const detail = example<CaseDetail>("case-verifying");
    const last = detail.runGroups.at(-1)?.runs.at(-1);
    if (last?.state !== "concluded") throw new Error("no run");
    last.netguard = "relaxed";
    open("case-verifying", { routes: { [`GET /api/v1/cases/${detail.case.id}`]: json(detail) } });
    expect(within(await evidence()).getByText("Relaxed network rules")).toBeTruthy();
  });
});

describe("what does not fit in one answer", () => {
  test("earlier runs come from the server when somebody goes back to them", async () => {
    const detail = example<CaseDetail>("case-reopened");
    const newest = detail.runGroups.flatMap((group) => group.runs);
    const older: Run[] = Array.from({ length: 24 }, (_, i) => ({
      ...(newest[0] as Run),
      id: uuid(i),
      createdAt: new Date(Date.UTC(2026, 10, 24 + i, 14, 10)).toISOString(),
    }));
    const all = [...older, ...newest].reverse();
    const { sent } = open("case-reopened", { routes: { [`GET /api/v1/cases/${detail.case.id}/runs`]: json({ items: all }) } });
    const table = await screen.findByRole("table", { name: "What each vantage point saw" });
    const first = () => within(table).getAllByRole("button")[0]?.textContent;
    expect(first()).toBe("18 Dec 14:10");
    expect(sent.some(({ route }) => route.endsWith("/runs"))).toBe(false);
    await userEvent.click(screen.getByRole("button", { name: "Earlier runs (24)" }));
    expect(await screen.findByRole("button", { name: "Earlier runs (17)" })).toBeTruthy();
    expect(first()).toBe("11 Dec 14:10");
    await userEvent.click(screen.getByRole("button", { name: "Later runs (7)" }));
    expect(first()).toBe("18 Dec 14:10");
  });

  test("older entries are loaded below the others", async () => {
    const { detail } = open("case-reopened", {
      routes: { [`GET /api/v1/cases/${example<CaseDetail>("case-reopened").case.id}/timeline`]: json({ items: [older(1301), older(1290)] }) },
    });
    expect(detail.timeline.nextCursor).toBeDefined();
    expect(await screen.findByRole("button", { name: "Show older entries" })).toBeTruthy();
    expect(document.querySelector("[data-last]")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Show older entries" }));
    await waitFor(() => { expect(document.getElementById("entry-1290")).not.toBeNull(); });
    expect(document.querySelector("[data-last]")?.id).toBe("entry-1290");
    expect(screen.queryByRole("button", { name: "Show older entries" })).toBeNull();
  });

  const older = (entry: number): TimelineEntry => ({
    entry,
    event: "finding_added",
    at: "2026-11-24T08:20:00Z",
    actor: { type: "user", id: "1", name: "Bo" },
    entryHash: "0".repeat(64),
    source: "manual",
    severity: "low",
  });

  test("the record can be limited to runs and changes of the state", async () => {
    open("case-reopened");
    const record = await screen.findByRole("region", { name: "Signed record" });
    expect(record.querySelector("#entry-2089")).not.toBeNull();
    await userEvent.click(within(record).getByRole("button", { name: "Runs and state changes" }));
    expect(record.querySelector("#entry-2089")).toBeNull();
    expect(record.querySelector("#entry-2090")).not.toBeNull();
  });
});

describe("an act without a clear answer", () => {
  const timeout = () => Promise.reject(new DOMException("timed out", "TimeoutError"));
  const before = example<CaseDetail>("case-confirmed-disagreement");
  const path = `/api/v1/cases/${before.case.id}`;

  async function claim(routes: Routes) {
    const app = open("case-confirmed-disagreement", { routes: { [`POST ${path}/fix-claims`]: timeout, ...routes } });
    await userEvent.click(await screen.findByRole("button", { name: /^Claim fix/ }));
    const dialog = await screen.findByRole("dialog");
    return { ...app, dialog, press: () => userEvent.click(within(dialog).getByRole("button", { name: "Claim the fix" })) };
  }

  test("reads the case again, and offers no second attempt once it has changed", async () => {
    const { dialog, press, routes } = await claim({});
    routes[`GET ${path}`] = answer("fix-claimed");
    await press();
    await waitFor(() => { expect(within(dialog).getByRole("alert").textContent).toContain("The case has changed and is now Verifying. That can be your own act."); });
    expect(within(dialog).getByRole("alert").textContent).toContain("It is not known whether this was recorded.");
    expect(within(dialog).queryByRole("button", { name: "Claim the fix" })).toBeNull();
    await userEvent.click(within(dialog).getByRole("button", { name: "Show the case" }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("offers a second attempt while the case is the same, and a refusal of that one does not say that nothing was recorded", async () => {
    const { dialog, press, routes, sent } = await claim({});
    await press();
    await waitFor(() => { expect(within(dialog).getByRole("alert").textContent).toContain("The case is still Confirmed and has no new entry, so you can try again."); });
    // The first attempt was recorded after all.
    routes[`POST ${path}/fix-claims`] = answer("fix-claim-conflict");
    routes[`GET ${path}`] = answer("fix-claimed");
    await press();
    await waitFor(() => { expect(within(dialog).getByRole("alert").textContent).toContain("It is now Verifying."); });
    expect(within(dialog).getByRole("alert").textContent).not.toMatch(/Nothing was recorded|while you were reading/);
    expect(within(dialog).getByRole("alert").textContent).toContain("an earlier one had no clear answer, so the change can be your own.");
    // Both name the version that the person has seen, so the server can refuse the second.
    expect(sent.filter(({ route }) => route.endsWith("/fix-claims")).map(({ body }) => body)).toEqual([{ version: before.case.version }, { version: before.case.version }]);
  });
});

describe("who may do what", () => {
  test("only who may export packs is led to one, with the first day of the case", async () => {
    open("case-verifying", { session: approverSession, routes: { "GET /api/v1/packs": answer("packs-empty") } });
    await userEvent.click(await screen.findByRole("link", { name: "Export a pack from 18 Dec" }));
    const dialog = await screen.findByRole("dialog", { name: "Create an evidence pack" });
    expect(within(dialog).getByLabelText<HTMLInputElement>("First day").value).toBe("2026-12-18");
    expect(within(dialog).getByLabelText<HTMLInputElement>("Last day").value).toBe("2026-12-24");
  });

  test("others are told who can", async () => {
    open("case-verifying");
    expect(await screen.findByText("An approver or an admin can export one.")).toBeTruthy();
    expect(screen.queryByRole("link", { name: /Export a pack/ })).toBeNull();
  });

  test("a reader sees everything and gets no act", async () => {
    const detail = example<CaseDetail>("case-confirmed-disagreement");
    detail.case.actions = detail.case.actions.map(({ action }) => ({ action, allowed: false, reason: "forbidden" }));
    detail.case.nextStep = { actor: "other", move: "claim_fix", who: "role", roles: ["admin", "approver", "analyst"] };
    open("case-confirmed-disagreement", { session: readerSession, routes: { [`GET /api/v1/cases/${detail.case.id}`]: json(detail) } });
    const step = await nextStep();
    expect(step.textContent).toBe("Waiting for an analystThe case goes on when an analyst claims the fix. Your role only reads cases.");
  });

  test("a case that does not exist is told on its own page", async () => {
    renderApp("/cases/nothing", { ...caseRoutes(), "GET /api/v1/cases/nothing": problem(404, "not_found", "There is no such case.") });
    expect(await screen.findByText("The case could not be loaded")).toBeTruthy();
    expect(screen.getByRole("heading", { level: 1, name: "Case" })).toBeTruthy();
  });
});
