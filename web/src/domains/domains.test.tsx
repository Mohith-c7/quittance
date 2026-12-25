import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { DomainCheck, DomainDetail, NameServerAnswer } from "../api/assets";
import type { RunDetail } from "../api/cases";
import { answer, everythingSession, evidenceRoutes, example, exampleNow, readerSession } from "../test/examples";
import { adminSession, internalError, json, noContent, problem, renderApp, uuid, type Routes } from "../test/server";
import { adviceFor, answerText, proofReason, serverAnswers } from "./words";

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const undecided = example<DomainDetail>("domain-undecided");

function open(name: string, routes: Routes = {}, session = everythingSession, search = "") {
  const detail = example<DomainDetail>(name);
  const path = `/domains/${detail.domain.id}`;
  return {
    detail,
    path,
    ...renderApp(path + search, {
      ...evidenceRoutes(session),
      [`GET /api/v1${path}`]: json(detail),
      [`GET /api/v1${path}/hostnames`]: answer("hostnames-empty"),
      ...routes,
    }),
  };
}

const heading = (name: string | RegExp, level = 1) => screen.findByRole("heading", { level, name });
const steps = async () =>
  within(await screen.findByRole("list", { name: "Steps to prove control" }))
    .getAllByRole("listitem")
    .map((item) => {
      // The drawing is hidden from screen readers, and its number or sign says nothing that the words do not.
      const read = item.cloneNode(true) as HTMLElement;
      for (const drawing of read.querySelectorAll("[aria-hidden=true]")) drawing.remove();
      return read.textContent;
    });

describe("the list of domains", () => {
  test("says what each proof is worth, until when, and how many cases it stops", async () => {
    renderApp("/domains", evidenceRoutes());
    await screen.findByRole("link", { name: "example.net" });
    const table = screen.getByRole("table", { name: "Domains" });
    const rows = within(table).getAllByRole("row").slice(1).map((row) => within(row).getAllByRole("cell").map((cell) => cell.textContent));
    expect(rows).toEqual([
      ["example.net", "Failing", "Valid until21 Mar 2027", "Not published, 24 Dec, 05:02", "Host names4", "Cases stoppedNone"],
      ["example.org", "Not proven", "Valid untilNot valid yet", "Could not tell, 24 Dec, 07:36", "Host names1", "Cases stopped1 case of example.org"],
      ["example.com", "Proven", "Valid until24 Mar 2027", "Published, 24 Dec, 04:10", "Host names9", "Cases stoppedNone"],
    ]);
    expect(within(table).getByRole("link", { name: "1 case of example.org" }).getAttribute("href")).toBe(
      "/cases?view=all&domain=019b4363-b673-7951-8f61-e5b1fa1c2c52&blocked=true",
    );
    // The state of the proof has the colour of its meaning. The last check is no observation of an exposure, so it has none.
    const tone = (word: string) => within(table).getByText(word).className;
    expect(tone("Failing")).toContain("q-tone-danger");
    expect(tone("Not proven")).toContain("q-tone-neutral");
    expect(tone("Proven")).toContain("q-tone-success");
    for (const word of [/^Not published/, /^Could not tell/, /^Published/]) {
      expect(within(table).getByText(word).closest("td")?.innerHTML).not.toMatch(/q-tone-|text-(danger|success|info)/);
    }
    // Those that stop cases are told above the list, with the way to what helps.
    expect(screen.getByText("1 domain has a proof that does not hold, and 1 case is stopped.")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Prove example.org" }).getAttribute("href")).toBe("/domains/019b4363-b673-7951-8f61-e5b1fa1c2c52");
  });

  test("the text of the filter is not in the address, and the proof is", async () => {
    const { sent } = renderApp("/domains", evidenceRoutes());
    await screen.findByRole("link", { name: "example.net" });
    await userEvent.type(screen.getByRole("searchbox", { name: "Filter domains" }), "example.org");
    await waitFor(() => { expect(sent.some(({ url }) => url.searchParams.get("q") === "example.org")).toBe(true); });
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Proof" }), "Expired");
    await waitFor(() => { expect(sent.at(-1)?.url.searchParams.get("proofState")).toBe("expired"); });
    expect(sent.at(-1)?.url.searchParams.get("q")).toBe("example.org");
    expect(screen.getByTestId("address").textContent).toBe("?proof=expired");
  });

  test("first use names the one thing to do, and only to those who may do it", async () => {
    renderApp("/domains", { ...evidenceRoutes(), "GET /api/v1/domains": answer("domains-empty") });
    const empty = (await screen.findByText("No domains yet")).closest("td");
    expect(within(empty as HTMLElement).getAllByRole("button").map((button) => button.textContent)).toEqual(["Add a domain"]);
  });

  test("a viewer reads who can add one", async () => {
    renderApp("/domains", { ...evidenceRoutes(readerSession), "GET /api/v1/domains": answer("domains-empty") });
    expect(await screen.findByText(/Analysts, approvers and admins can add domains\./)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Add a domain" })).toBeNull();
  });

  test("a filter that the server does not know is told", async () => {
    renderApp("/domains?proof=nonsense", { ...evidenceRoutes(), "GET /api/v1/domains": problem(422, "validation_failed", "No.", [{ field: "proofState", message: "is not one of the states" }]) });
    expect(await screen.findByText("The server does not know this filter")).toBeTruthy();
  });
});

describe("adding a domain", () => {
  test("leads to its page with the record, and names the entry", async () => {
    vi.setSystemTime("2026-12-24T06:52:30Z");
    const added = example<DomainDetail>("domain-added");
    const { sent } = renderApp("/domains", {
      ...evidenceRoutes(),
      "POST /api/v1/domains": answer("domain-added"),
      [`GET /api/v1/domains/${added.domain.id}`]: json(added),
      [`GET /api/v1/domains/${added.domain.id}/hostnames`]: answer("hostnames-empty"),
    });
    await userEvent.click(await screen.findByRole("button", { name: "Add a domain" }));
    const form = screen.getByRole("dialog", { name: "Add a domain" });
    await userEvent.type(within(form).getByLabelText("Domain"), "Example.org.");
    await userEvent.click(within(form).getByRole("button", { name: "Add the domain" }));
    await heading("Prove that you control example.org");
    expect(sent.find(({ route }) => route === "POST /api/v1/domains")).toMatchObject({ body: { name: "Example.org." }, csrf: adminSession.csrfToken });
    expect(screen.getByText("example.org added as entry #2104")).toBeTruthy();
    expect(screen.getByRole("link", { name: "See entry #2104" }).getAttribute("href")).toBe("/evidence/ledger?entry=2104");
    expect(await heading("Not checked yet", 2)).toBeTruthy();
    expect(screen.getByText(/The next automatic check is/).textContent).toContain("Create the record first.");
  });

  test.each([
    ["domain-exists", "This domain is in the list already."],
    ["domain-invalid", "must be a domain that an organisation can own, not a public suffix"],
  ])("a refusal is told at the field: %s", async (name, message) => {
    renderApp("/domains", { ...evidenceRoutes(), "POST /api/v1/domains": answer(name) });
    await userEvent.click(await screen.findByRole("button", { name: "Add a domain" }));
    const field = screen.getByLabelText("Domain");
    await userEvent.type(field, "co.uk{Enter}");
    expect(await screen.findByText(message)).toBeTruthy();
    expect(field.getAttribute("aria-invalid")).toBe("true");
  });
});

describe("the proof of a domain", () => {
  test("shows how far it is, the record in parts, and what every name server told every vantage point", async () => {
    open("domain-undecided");
    await heading("Prove that you control example.org");
    expect(await steps()).toEqual([
      "Domain addedrecorded. By Daniel Okafor#2104 24 Dec, 06:52",
      "Record publishedrecorded. Seen on 1 of 2 name servers Checked 24 Dec, 07:36",
      "Quorum agreescould not tell. 1 of 3 vantage points, 2 must agree Not settled yet",
      "Control provennot yet. Not yet Lasts for a limited time, re-checked daily",
    ]);
    expect(screen.getByText("_quittance-challenge.example.org")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Copy record type" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Copy record name" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Copy record value" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Copy instructions for a DNS team" })).toBeTruthy();
    const table = screen.getByRole("table", { name: "What each name server answered" });
    expect(within(table).getAllByRole("columnheader").map((head) => head.textContent)).toEqual(["Name server", "coreBuilt in", "vp-frankfurtOperator", "vp-mumbaiOperator"]);
    const row = (name: RegExp) => within(within(table).getByRole("row", { name })).getAllByRole("cell").map((cell) => cell.textContent);
    expect(row(/^ns1\.example\.org/)).toEqual(["Record found", "Record found", "No answer"]);
    expect(row(/^ns2\.example\.org/)).toEqual(["Record found", "Answered without it", "No answer"]);
    expect(row(/^Result/)).toEqual(["PublishedBoth servers agree", "Could not tellThe name servers disagree", "Could not tellNo name server answered"]);
    expect(screen.getByText("1 of 3 saw the record. Two must agree.")).toBeTruthy();
    expect(within(table).getByRole("link", { name: "vp-mumbai" }).getAttribute("href")).toBe("/vantage-points?vantage=019b49dc-f9ee-78a1-8c49-2845df077b7b");
    expect(screen.getByRole("link", { name: "1 case" }).getAttribute("href")).toContain("blocked=true");
    expect(screen.getByText(/The next automatic check is at 07:51\./)).toBeTruthy();
    expect(document.title).toBe("Prove that you control example.org · Quittance");
  });

  test("a check that is started is followed by itself until the proof holds", async () => {
    let now = example<DomainDetail>("domain-undecided");
    const { path, routes } = open("domain-undecided", { [`GET /api/v1/domains/${undecided.domain.id}`]: () => json(now)(new Request("http://x/")) });
    routes[`POST /api/v1${path}/checks`] = () => {
      now = example<DomainDetail>("domain-check-started");
      return json(now, 202)(new Request("http://x/"));
    };
    await userEvent.click(await screen.findByRole("button", { name: "Check again" }));
    expect((await screen.findByText(/A check is under way since/)).textContent).toContain("24 Dec, 07:40");
    // It cannot be started twice.
    expect(screen.getByRole("button", { name: /Checking…/ }).getAttribute("aria-disabled")).toBe("true");
    const proven = example<DomainDetail>("domain-proven");
    now = { ...proven, domain: { ...proven.domain, id: undecided.domain.id, name: "example.org", hostnames: 0 } };
    expect(await screen.findByRole("heading", { level: 1, name: "example.org is proven until 24 Mar 2027" }, { timeout: 8000 })).toBeTruthy();
    // A proof is of use only for findings, so they are the next step.
    expect(within(screen.getByRole("region", { name: "Next: bring in what was found" })).getByRole("link", { name: "Add a finding" })).toBeTruthy();
  });

  test("too soon after the last check it says when it is possible", async () => {
    const { path, routes } = open("domain-undecided");
    routes[`POST /api/v1${path}/checks`] = () =>
      new Response(JSON.stringify(example("domain-check-too-soon")), { status: 429, headers: { "Content-Type": "application/problem+json", "Retry-After": "40" } });
    await userEvent.click(await screen.findByRole("button", { name: "Check again" }));
    expect((await screen.findByRole("alert")).textContent).toBe("No check was started. This domain was checked a short time ago. Try again in 40 seconds.");
  });

  test("once it is proven, the record is folded away and stays reachable", async () => {
    open("domain-proven");
    await heading("example.com is proven until 24 Mar 2027");
    const summary = screen.getByRole("heading", { level: 2, name: "Keep this record in place" }).closest("details");
    expect(summary?.open).toBe(false);
    expect(await steps()).toContain("Control provenrecorded. Valid until 24 Mar 2027#2109 Re-checked daily");
    // Domains with host names have had their first finding.
    expect(screen.queryByRole("heading", { name: "Next: bring in what was found" })).toBeNull();
  });

  test("a proof that has failed says why nothing is checked, and what to put back", async () => {
    open("domain-failed");
    await heading("The proof of example.net has failed");
    expect(screen.getByText(/missing in the last 3 checks\. Nothing under this domain is checked until the record is back\./)).toBeTruthy();
    expect(screen.getByRole("heading", { level: 2, name: "Put this DNS record back" })).toBeTruthy();
    expect(screen.getByText("No name server has the record.")).toBeTruthy();
    expect(await steps()).toContain("Control provenblocked. Ended, the record is missing#2111 ");
    expect(screen.getByText("3 of 3 found no record. Two must agree.")).toBeTruthy();
  });

  test("with one vantage point every result says so", async () => {
    open("domain-single-vantage-point");
    await heading("example.com is proven until 23 Jan 2027");
    expect(screen.getAllByText("Single vantage point")).toHaveLength(2);
    expect(screen.getByText("1 of 1 saw the record. One vantage point decides alone.")).toBeTruthy();
  });

  test("relaxed network rules stand beside the verdict of a check", async () => {
    const run = example<RunDetail>("run-domain-proof");
    if (run.run.state !== "concluded") throw new Error("the example has no result");
    run.run.netguard = "relaxed";
    open("domain-undecided", { [`GET /api/v1/runs/${run.run.id}`]: json(run) });
    const last = await screen.findByRole("region", { name: "Last check could not tell" });
    expect(await within(last).findByText("Relaxed network rules")).toBeTruthy();
  });

  test("evidence that is open says so once a newer check has taken its place", async () => {
    const run = example<RunDetail>("run-domain-proof");
    const { detail, path, routes, client } = open("domain-undecided", { [`GET /api/v1/runs/${run.run.id}`]: json(run) }, everythingSession, `?run=${run.run.id}`);
    await screen.findByRole("heading", { name: "Signed evidence" });
    await screen.findByText("ownership.dns_txt v1");
    if (detail.lastCheck === undefined) throw new Error("the example has no check");
    detail.lastCheck.summary.runId = uuid(77);
    routes[`GET /api/v1${path}`] = json(detail);
    await act(() => client.invalidateQueries({ predicate: ({ queryKey }) => queryKey[2] === "domain" }));
    expect(await screen.findByRole("heading", { name: "Signed evidence of an earlier check" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Show the signed evidence of this check" }).getAttribute("href")).toContain(uuid(77));
  });

  test("the signed evidence of a check is one link away, with the words of a proof", async () => {
    const run = example<{ run: { id: string } }>("run-domain-proof");
    open("domain-undecided", { [`GET /api/v1/runs/${run.run.id}`]: answer("run-domain-proof") });
    await userEvent.click(await screen.findByRole("link", { name: "Show the signed evidence of this check" }));
    expect(screen.getByTestId("address").textContent).toBe(`?run=${run.run.id}`);
    const frame = await screen.findByRole("region", { name: "Evidence of the run" });
    await within(frame).findByText("ownership.dns_txt v1");
    for (const part of [
      "Could not tell, 1 of 3 vantage points saw it",
      "One vantage point saw the record, and 2 must agree. The run changed nothing about the proof.",
      "value_published",
      "The name servers disagree.",
      "ns2.example.org, 198.51.100.2: Answered without it",
      "Signature valid",
      "The values of TXT records are never stored, only whether one of them matched.",
    ]) {
      expect(frame.textContent).toContain(part);
    }
    // An answer about a proof is never drawn as an exposure.
    expect(frame.textContent).not.toMatch(/Exposed|Not exposed|response body/);
  });

  test("a run of something else is not shown as evidence of this domain", async () => {
    const run = example<{ run: { id: string } }>("run-clean");
    open("domain-undecided", { [`GET /api/v1/runs/${run.run.id}`]: answer("run-clean") }, everythingSession, `?run=${run.run.id}`);
    expect(await screen.findByText("The run in this address does not belong to example.org.")).toBeTruthy();
  });

  test("a viewer sees all of it and can start, add and remove nothing", async () => {
    open("domain-undecided", {}, readerSession);
    await heading("Prove that you control example.org");
    await screen.findByText("No host names yet");
    const names = within(screen.getByRole("main")).getAllByRole("button").map((button) => button.textContent.trim());
    expect(names.every((name) => name.startsWith("Copy"))).toBe(true);
  });

  test("removing it says what stops and what stays, and leads back to the list", async () => {
    const { path, sent } = open("domain-proven", { [`DELETE /api/v1/domains/${example<DomainDetail>("domain-proven").domain.id}`]: noContent });
    await userEvent.click(await screen.findByRole("button", { name: "Remove domain" }));
    const dialog = screen.getByRole("dialog", { name: "Remove example.com?" });
    expect(dialog.textContent).toContain("leaves the list with its 9 host names. Checks under it stop at once, also those that watch closed cases. Cases and evidence stay.");
    await userEvent.click(within(dialog).getByRole("button", { name: "Remove the domain" }));
    await heading("Domains");
    expect(sent.some(({ route }) => route === `DELETE /api/v1${path}`)).toBe(true);
  });
});

describe("host names", () => {
  const routes = (): Routes => ({ [`GET /api/v1/domains/${example<DomainDetail>("domain-proven").domain.id}/hostnames`]: answer("hostnames-list") });

  test("say who added them, their open cases and their last check", async () => {
    open("domain-proven", routes());
    await screen.findByText("build.example.com");
    const table = screen.getByRole("table", { name: "Host names" });
    const cells = within(within(table).getByRole("row", { name: /^build/ })).getAllByRole("cell").map((cell) => cell.textContent);
    expect(cells).toEqual(["build.example.com", "A finding of Asha Rao", "Open cases1 case on build.example.com", "Last checkNot run", "Remove"]);
    expect(screen.getByRole("button", { name: "Show more host names" })).toBeTruthy();
  });

  test("a name outside the domain explains the rule before anything is sent", async () => {
    const { sent } = open("domain-proven", routes());
    await userEvent.click(await screen.findByRole("button", { name: "Add a host name" }));
    const form = screen.getByRole("dialog", { name: "Add a host name to example.com" });
    await userEvent.type(within(form).getByLabelText("Host name"), "www.notexample.com{Enter}");
    expect(within(form).getByText(/Write example\.com itself or a name that ends in \.example\.com\. The proof covers no other name/)).toBeTruthy();
    expect(sent.some(({ route }) => route.startsWith("POST"))).toBe(false);
  });

  test("a name is added, and one with a case cannot be removed", async () => {
    const { path, routes: live } = open("domain-proven", routes());
    live[`POST /api/v1${path}/hostnames`] = answer("hostname-added");
    live[`DELETE /api/v1${path}/hostnames/019b4274-96c0-74a4-85af-767fed73aed6`] = answer("hostname-in-use");
    await userEvent.click(await screen.findByRole("button", { name: "Add a host name" }));
    await userEvent.type(screen.getByLabelText("Host name"), "WWW.example.com.{Enter}");
    expect(await screen.findByText("www.example.com was added")).toBeTruthy();
    await userEvent.click(await screen.findByRole("button", { name: "Remove shop.example.com" }));
    await userEvent.click(screen.getByRole("button", { name: "Remove the host name" }));
    expect((await screen.findByRole("alert")).textContent).toContain("A case is about this host name, so it has to stay.");
  });
});

describe("what to do after a check", () => {
  const server = (name: string, result: NameServerAnswer["result"], txtRecords = 0): NameServerAnswer => ({ name, address: "198.51.100.1", result, txtRecords });
  const check = (verdict: "exposed" | "not_exposed" | "inconclusive", reason: DomainCheck["summary"]["reason"], ...seen: NameServerAnswer[][]): DomainCheck => ({
    summary: { runId: "r", checkedAt: "2026-12-24T07:36:12Z", policy: { m: 2, n: 3 }, verdict, reason },
    results: seen.map((nameServers, i) => ({
      vantage: { id: String(i), name: `vp-${String(i)}`, class: "operator" },
      state: "observed",
      outcome: verdict,
      outcomeReason: "value_absent",
      nameServers,
    })),
  });
  const what = (value: DomainCheck) => {
    const { what: found, todo } = adviceFor(value, "_quittance-challenge.example.org");
    return `${found} ${todo}`;
  };

  test("a name server that lags behind is named, and there is nothing to change", () => {
    expect(what(check("inconclusive", "split", [server("ns1", "match"), server("ns2", "no_match")]))).toBe(
      "ns2 does not serve the record yet. The value on ns1 is correct, so there is nothing to change. Wait until ns2 has the same records, then check again.",
    );
    expect(what(check("inconclusive", "split", [server("ns1", "match"), server("ns2", "match")], [server("ns1", "match"), server("ns2", "no_match")]))).toContain(
      "ns2 does not serve the record everywhere yet.",
    );
  });

  test.each([
    ["an alias", check("not_exposed", "quorum", [server("ns1", "alias")]), /is an alias, and an alias does not count\. Remove the CNAME record/],
    ["another value", check("not_exposed", "quorum", [server("ns1", "no_match", 1)]), /but its value is another one\. Copy the value again/],
    ["no record", check("not_exposed", "quorum", [server("ns1", "no_match")]), /^No name server has the record\. Create it as shown above/],
    ["a server that is not one", check("inconclusive", "insufficient_results", [server("ns1", "not_authoritative")]), /^ns1 does not know the domain, although the DNS names it as its name server\./],
    ["no answer", check("inconclusive", "insufficient_results", [server("ns1", "no_answer")]), /^No name server of the domain answered\./],
    ["no name server", check("inconclusive", "insufficient_results", []), /^No name server of the domain was found\./],
    ["too few vantage points", check("inconclusive", "insufficient_vantages", [server("ns1", "match")]), /^Only 1 vantage point was available, and 2 are needed\. This says nothing about your DNS/],
    ["some without an answer", check("inconclusive", "insufficient_results", [server("ns1", "match")], [server("ns1", "no_answer")]), /^The record is there, but too few vantage points got an answer\./],
    ["all well", check("exposed", "quorum", [server("ns1", "match")]), /^The record is in place\. Keep it there\./],
  ])("%s", (_, value, expected) => {
    expect(what(value)).toMatch(expected);
  });

  test("a check in which nobody looked says nothing about the DNS", async () => {
    const missing = (state: "no_answer" | "revoked"): DomainCheck["results"][number] => ({ vantage: { id: uuid(state === "revoked" ? 1 : 2), name: "vp-a", class: "operator" }, state });
    const nobody = { ...check("inconclusive", "insufficient_results"), results: [missing("no_answer"), missing("revoked")] };
    const failed: DomainCheck = check("inconclusive", "insufficient_results", []);
    for (const result of failed.results) if (result.state === "observed") result.outcomeReason = "vantage_error";
    for (const value of [nobody, failed, { ...failed, results: [...failed.results, missing("no_answer")] }]) {
      expect(what(value)).toMatch(/^No vantage point gave a result\. This says nothing about your DNS, so there is nothing to change there\./);
      expect(adviceFor(value, "x").aboutVantages).toBe(true);
    }
    // One that did look, and found no name server, is enough for the other advice.
    expect(what({ ...nobody, results: [...nobody.results, ...check("inconclusive", "insufficient_results", []).results] })).toMatch(/^No name server of the domain was found\./);

    const detail = example<DomainDetail>("domain-undecided");
    if (detail.lastCheck === undefined) throw new Error("another example");
    detail.lastCheck.results = nobody.results;
    open("domain-undecided", { [`GET /api/v1/domains/${detail.domain.id}`]: json(detail) });
    expect((await steps())[1]).toContain("could not tell. No vantage point gave a result");
    expect(document.querySelector("main")?.textContent).not.toMatch(/No name server/);
  });

  test("a check that got no clear answer is not told as one that was not started", async () => {
    const { path, routes } = open("domain-undecided");
    routes[`POST /api/v1${path}/checks`] = internalError;
    await userEvent.click(await screen.findByRole("button", { name: "Check again" }));
    expect((await screen.findByRole("alert")).textContent).toContain("It is not known whether a check was started.");
  });

  test("a domain and a host name whose adding got no clear answer say where to look", async () => {
    const { path, routes } = open("domain-proven", { "POST /api/v1/domains": internalError });
    routes[`POST /api/v1${path}/hostnames`] = internalError;
    await userEvent.click(await screen.findByRole("button", { name: "Add a host name" }));
    await userEvent.type(screen.getByLabelText("Host name"), "www.example.com{Enter}");
    expect((await screen.findByRole("alert")).textContent).toMatch(/^It is not known whether the host name was added\. .* Look for it in the list before you add it again\.$/);
    cleanup();
    renderApp("/domains", { ...evidenceRoutes(), "POST /api/v1/domains": internalError });
    await userEvent.click(await screen.findByRole("button", { name: "Add a domain" }));
    await userEvent.type(screen.getByLabelText("Domain"), "example.org{Enter}");
    expect((await screen.findByRole("alert")).textContent).toMatch(/^It is not known whether the domain was added\./);
  });

  test("every answer of a name server and every reason of a proof has words", () => {
    expect(Object.values(serverAnswers).every((text) => /^[A-Z]/.test(text))).toBe(true);
    expect(answerText(server("ns1", "no_match", 2))).toBe("Another value");
    const one = [server("ns1", "match")];
    const two = [...one, server("ns2", "match")];
    expect(proofReason({ outcomeReason: "value_published", nameServers: one })).toBe("The only server has it");
    expect(proofReason({ outcomeReason: "value_published", nameServers: two })).toBe("Both servers agree");
    expect(proofReason({ outcomeReason: "value_published", nameServers: [...two, server("ns3", "match")] })).toBe("All servers agree");
    expect(proofReason({ outcomeReason: "value_absent", nameServers: two })).toBe("No server has it");
    expect(proofReason({ outcomeReason: "resolver_failure", nameServers: two })).toBe("No name server answered");
    expect(proofReason({ outcomeReason: "resolver_failure", nameServers: [] })).toBe("No name server found");
    expect(proofReason({ outcomeReason: "vantage_error", nameServers: [] })).toBe("The vantage point had an error");
  });
});
