import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { LedgerEntryDetail } from "../api/ledger";
import { evidenceRoutes, exampleNow, everythingSession, readerSession, readsCasesOnly } from "../test/examples";
import { checkpoint, ledgerEntry, ledgerKeys, nextKey, verifyingCase } from "../test/ledger-answers";
import { adminSession, internalError, json, notFromQuittance, problem, renderApp, type Routes } from "../test/server";

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const open = (search = "", routes: Routes = {}, session = everythingSession) =>
  renderApp(`/evidence/ledger${search}`, { ...evidenceRoutes(session), ...routes });
const panel = () => screen.findByRole("complementary", { name: "Selected entry" });
const address = () => screen.getByTestId("address").textContent;
/** Labels and values of the panel, without the names of buttons that only screen readers hear. */
const facts = (container: HTMLElement) =>
  Object.fromEntries(within(container).getAllByRole("term").map((term) => [term.textContent, term.nextElementSibling?.textContent ?? ""]));

describe("the ledger", () => {
  test("lists the newest entry first, with who caused it as far as the person may know", async () => {
    open();
    await screen.findByRole("button", { name: "Fix claimed for shop.example.com" });
    const table = screen.getByRole("table", { name: "Entries" });
    const rows = within(table).getAllByRole("row").slice(1).map((row) => within(row).getAllByRole("cell").map((cell) => cell.textContent));
    expect(rows).toHaveLength(12);
    expect(rows[0]?.slice(0, 5)).toEqual(["Entry#2121", "24 Dec, 07:39", "Domain proof", "Proof of example.com renewed", "ByQuittance"]);
    // Nobody has told this person who that is, so the id stays an id.
    expect(rows[5]?.[4]).toBe("ByPerson 019b4fef…550736");
    // The three pages about evidence are a group of the side menu.
    expect(within(within(screen.getByRole("navigation", { name: "Main" })).getByRole("list", { name: "Evidence" })).getAllByRole("link").map((link) => link.textContent)).toEqual([
      "Ledger",
      "Evidence packs",
      "Keys and checkpoints",
    ]);
  });

  test("the filters are in the address, and the last day is included", async () => {
    const { sent } = open("?kind=case-event&from=2026-12-18&to=2026-12-22");
    await screen.findByRole("button", { name: "Fix claimed for shop.example.com" });
    const { searchParams } = sent.find(({ url }) => url.searchParams.has("kind"))?.url ?? new URL("http://x/");
    expect(Object.fromEntries(searchParams)).toMatchObject({ kind: "case-event", from: "2026-12-18T00:00:00.000Z", to: "2026-12-23T00:00:00.000Z" });
    expect(screen.getByText("2 entries.")).toBeTruthy();
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Kind" }), "Policy");
    await screen.findByText("No entry matches these filters");
    expect(screen.getByText("Shown are only entries of the kind Policy from 2026-12-18 to 2026-12-22.")).toBeTruthy();
    await userEvent.click(screen.getAllByRole("button", { name: "Clear filters" })[0] as HTMLElement);
    expect(await screen.findByText("12 entries.")).toBeTruthy();
  });

  test("goes to an entry by its number, and says what the last one is", async () => {
    open();
    const field = await screen.findByLabelText("Go to entry");
    await screen.findByRole("button", { name: /^Policy set: quorum 2 of 3;/ });
    await userEvent.type(field, "9999{Enter}");
    expect(await screen.findByText("The last entry is #2121.")).toBeTruthy();
    await userEvent.clear(field);
    await userEvent.type(field, "#1500{Enter}");
    expect((await panel()).textContent).toContain("Policy set");
    expect(address()).toBe("?entry=1500");
  });

  test("an entry that the list does not have can still be opened, and its neighbours too", async () => {
    open("?entry=2120", {});
    expect(await within(await panel()).findByText("There is no entry #2120")).toBeTruthy();
    await userEvent.keyboard("k");
    expect(address()).toBe("?entry=2121");
    expect(await within(await panel()).findByRole("heading", { name: "Proof of example.com renewed" })).toBeTruthy();
  });

  test("a failure is told, and an address that means nothing opens nothing", async () => {
    open("?entry=all", { "GET /api/v1/ledger/entries": internalError });
    expect(await screen.findByText("The entries could not be loaded")).toBeTruthy();
    expect(screen.queryByRole("complementary")).toBeNull();
  });
});

describe("an entry", () => {
  test("of a run has its verdict, every observation and the way to the run", async () => {
    open("?entry=1846");
    const shown = await panel();
    await within(shown).findByRole("heading", { name: "Exposure on shop.example.com reproduced" });
    await within(shown).findByRole("link", { name: "vp-mumbai" });
    expect(facts(shown)).toMatchObject({ Recorded: "18 Dec, 09:31:12", By: "Quittance", Kind: "Case, reproduction_verdict", About: "shop.example.com", "Old state": "New", "New state": "Confirmed" });
    expect(facts(shown)["Verdict"]).toContain("Exposed, 2 of 3Reproduce the claim. 2 of 3 must agree.");
    expect(facts(shown)["Verdict"]).toMatch(/Exposed, core .*Exposed, vp-frankfurt .*Not exposed, vp-mumbai /);
    expect(within(shown).getByRole("link", { name: "Open the case" }).getAttribute("href")).toBe(`/cases/${verifyingCase}`);
    expect(within(shown).getByRole("link", { name: "See the run" }).getAttribute("href")).toBe(`/cases/${verifyingCase}?run=019b4d8a-d2ca-71ae-8518-d890767f84ba#evidence`);
  });

  test("shows both hashes and the exact envelope, and claims nothing about its signature", async () => {
    const entry = ledgerEntry(1990) as LedgerEntryDetail;
    const written: string[] = [];
    userEvent.setup();
    vi.spyOn(navigator.clipboard, "writeText").mockImplementation((text) => {
      written.push(text);
      return Promise.resolve();
    });
    open("?entry=1990");
    const shown = await panel();
    await userEvent.click(await within(shown).findByRole("button", { name: /Copy entry hash$/ }));
    await userEvent.click(within(shown).getByRole("button", { name: /Copy hash of the entry before it$/ }));
    await userEvent.click(within(shown).getByRole("button", { name: "Copy the envelope as it was signed" }));
    expect(written).toEqual([entry.entryHash, entry.prevEntryHash, atob(entry.envelope)]);
    expect(within(shown).getByRole("link", { name: "#1989" }).getAttribute("href")).toBe("/evidence/ledger?entry=1989");
    expect(facts(shown)["Closing rule"]).toBe("2 of 3 agree, 3 clean runs, over at least 48 h, within 7 days");
    expect(shown.textContent).toContain("This page does not check the signature.");
    expect(shown.textContent).not.toMatch(/Signature valid|verified\b/);
  });

  test("of a closure leads to the runs that it rests on", async () => {
    open("?entry=1823");
    const shown = await panel();
    await within(shown).findByRole("heading", { name: "Case for ftp.example.com closed as verified" });
    expect(["#1722", "#1761", "#1784", "#1822"].map((name) => within(shown).getAllByRole("link", { name })[0]?.getAttribute("href"))).toEqual(
      [1722, 1761, 1784, 1822].map((seq) => `/evidence/ledger?entry=${String(seq)}`),
    );
  });

  test("of a proof leads to the domain, by its name", async () => {
    open("?entry=2111");
    const shown = await panel();
    expect((await within(shown).findByRole("link", { name: "example.net" })).getAttribute("href")).toBe("/domains/019b48da-4b0f-7a63-8903-a2c6300c25bb");
    expect(facts(shown)["Verdict"]).toContain("Not published, 3 of 3");
    expect(within(shown).getByRole("link", { name: "See the run" }).getAttribute("href")).toContain("/domains/019b48da-4b0f-7a63-8903-a2c6300c25bb?run=");
  });

  test("of a key names the vantage point, and a new ledger key has two signatures", async () => {
    open("?entry=3");
    expect((await within(await panel()).findByRole("link", { name: "vp-frankfurt" })).getAttribute("href")).toContain("/vantage-points?vantage=");
    await userEvent.type(screen.getByLabelText("Go to entry"), "1409{Enter}");
    const shown = await panel();
    await within(shown).findByRole("heading", { name: /^Ledger key replaced;/ });
    expect(facts(shown)["Signed by the old key"]).toContain("And by the new key, which it names");
  });

  test("of a policy reads as sentences", async () => {
    open("?entry=1500");
    expect(await within(await panel()).findByText("2 of 3 vantage points must agree.")).toBeTruthy();
  });

  test("with something that this version does not know shows it as it was signed", async () => {
    const entry = structuredClone(ledgerEntry(2101)) as LedgerEntryDetail;
    entry.statement["predicate"] = { ...(entry.statement["predicate"] as object), reason: "a_later_reason", somethingNew: { a: 1 }, severity: 7 };
    open("?entry=2101", { "GET /api/v1/ledger/entries/2101": json(entry) });
    const shown = await panel();
    await within(shown).findByText("Signed statement");
    expect(facts(shown)).toMatchObject({ Reason: "a_later_reason", somethingNew: '{"a":1}', Severity: "7" });
  });
});

describe("nothing of a signed statement is left out", () => {
  const show = async (seq: number, change: (predicate: Record<string, Record<string, unknown>>, entry: LedgerEntryDetail) => void = () => undefined) => {
    const entry = structuredClone(ledgerEntry(seq)) as LedgerEntryDetail;
    change(entry.statement["predicate"] as Record<string, Record<string, unknown>>, entry);
    open(`?entry=${String(seq)}`, { [`GET /api/v1/ledger/entries/${String(seq)}`]: json(entry) });
    const shown = await panel();
    await within(shown).findByText("Signed statement");
    return { shown, facts: facts(shown) };
  };

  test("a verdict has its reason, how many vantage points were available and who runs them", async () => {
    const { facts: decided } = await show(1846);
    expect(decided["Verdict"]).toContain("2 of 3 must agree. Enough vantage points agree. Three vantage points were available.");
    expect(decided["Verdict"]).toContain("Built in");
    expect(decided["Verdict"]).toContain("Operator");
  });

  test.each([
    ["insufficient_results", {}, "Only 1 of 3 could decide, and 2 must agree. Three vantage points were available."],
    ["insufficient_vantages", { eligibleVantages: 1 }, "Only 1 vantage point was available, and 2 are needed."],
    ["split", {}, "The vantage points disagree. 0 of 3 still saw it."],
    ["a_later_reason", {}, "reason: a_later_reason"],
  ])("a verdict that could not tell says why: %s", async (reason, more, told) => {
    const { facts: shown } = await show(2101, (predicate) => { Object.assign(predicate["verdict"] as object, { reason }, more); });
    expect(shown["Verdict"]).toContain(told);
  });

  test("a closure has its rule, and a key its public part", async () => {
    const { facts: closed } = await show(1823);
    expect(closed["Closure"]).toContain("Under the rule: 2 of 3 agree, 3 clean runs, over at least 48 h");
    cleanup();
    const { shown } = await show(3);
    expect(within(shown).getByRole("button", { name: /Copy public key$/ })).toBeTruthy();
  });

  test("members that this version does not know are shown wherever they are", async () => {
    const later = (of: unknown, name: string) => { Object.assign(of as object, { [name]: { from: "later" } }); };
    const value = '{"from":"later"}';
    const closure = await show(1823, ({ closure: c }) => {
      later(c, "inClosure");
      later(c?.["policy"], "inRule");
      later((c?.["runs"] as unknown[])[1], "inRun");
    });
    for (const name of ["inClosure", "inRule", "inRun"]) expect(closure.facts["Closure"]).toContain(`${name}: ${value}`);
    cleanup();
    const policy = await show(1500, ({ policy: p }) => { later(p, "inPolicy"); later(p?.["slaDays"], "inDays"); });
    for (const name of ["inPolicy", "inDays"]) expect(policy.facts["Policy"]).toContain(`${name}: ${value}`);
    cleanup();
    const key = await show(3, ({ key: k }) => { later(k, "inKey"); });
    expect(key.facts["Key"]).toContain(`inKey: ${value}`);
    cleanup();
    const verdict = await show(1846, ({ verdict: v }) => { later((v?.["observations"] as unknown[])[0], "inObservation"); later(v?.["policy"], "inQuorum"); });
    for (const name of ["inObservation", "inQuorum"]) expect(verdict.facts["Verdict"]).toContain(`${name}: ${value}`);
    cleanup();
    const statement = await show(1990, (predicate, entry) => { later(entry.statement, "inStatement"); later(predicate["policySnapshot"], "inSnapshot"); });
    expect(statement.facts["inStatement"]).toBe(value);
    expect(statement.facts["Closing rule"]).toContain(`inSnapshot: ${value}`);
  });

  test("what the head of the panel says is not repeated, unless the statement says something else", async () => {
    const same = await show(1990);
    for (const name of ["ledger", "recordedAt", "actor", "event"]) expect(same.facts).not.toHaveProperty(name);
    cleanup();
    const other = await show(1990, (predicate) => { predicate["actor"] = { ...predicate["actor"], onBehalfOf: "somebody" }; });
    expect(other.facts["actor"]).toContain('"onBehalfOf":"somebody"');
  });

  test("characters that would turn the text round are shown by their number", async () => {
    const { facts: shown } = await show(1990, (predicate) => { Object.assign(predicate, { note: "a\u202eb" }); });
    expect(shown["note"]).toBe("a\\u202eb");
  });
});

describe("keys and checkpoints", () => {
  const openKeys = (routes: Routes = {}, session = everythingSession) => renderApp("/evidence/keys", { ...evidenceRoutes(session), ...routes });
  const current = ledgerKeys[0]?.fingerprint ?? "";

  test("the whole fingerprint is there, with what each key has signed and what the ledger cannot show", async () => {
    openKeys();
    const section = await screen.findByRole("region", { name: "Fingerprint of the ledger key" });
    expect(section.textContent).toContain(current);
    expect(section.textContent).toContain("Give this to your auditor through a channel you both trust");
    const rows = within(screen.getByRole("table", { name: "Keys" })).getAllByRole("row").slice(1).map((row) => row.textContent);
    expect(rows[0]).toContain("#1410 to nowCreated1 Dec, 09:20ReplacedIn use");
    expect(rows[1]).toContain("#1 to #1409");
    const limits = screen.getByRole("region", { name: "What the ledger cannot show" });
    expect(within(limits).getAllByRole("listitem")).toHaveLength(6);
    expect(limits.textContent).toContain("Whoever holds the ledger key and the database could do that.");
  });

  test("the number of an entry is underlined beside words, and gives up the width of a target only in a sentence", async () => {
    openKeys();
    const sentence = within(await screen.findByRole("region", { name: "Fingerprint of the ledger key" })).getByRole("link", { name: "#1410" });
    expect(sentence.classList).toContain("q-link");
    expect(sentence.classList).not.toContain("q-link--alone");
    expect(sentence.className).not.toContain("min-w-");
    const alone = await within(screen.getByRole("contentinfo")).findByRole("link", { name: /^#\d+$/ });
    expect(alone.classList).toContain("q-link");
    expect(alone.classList).toContain("q-link--alone");
    for (const width of ["min-w-6", "max-md:min-w-11"]) expect(alone.classList).toContain(width);
    await userEvent.click(screen.getByRole("button", { name: "Replace the key" }));
    const underlined = within(screen.getByRole("dialog", { name: "Replace the ledger key?" })).getByRole("link", { name: "#1410" });
    expect(underlined.classList).toContain("q-link");
    expect(underlined.classList).not.toContain("q-link--alone");
    for (const width of ["min-w-6", "max-md:min-w-11"]) expect(underlined.classList).toContain(width);
  });

  test("a checkpoint is issued and saved under a name that the command repeats", async () => {
    const names: string[] = [];
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: () => "blob:x", revokeObjectURL: () => undefined }));
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      names.push(this.download);
    });
    const { sent } = openKeys({ [`GET /api/v1/ledger/checkpoints/${checkpoint.id}`]: json({ payloadType: "application/vnd.in-toto+json", payload: "e30=", signatures: [{ sig: "AA==" }] }) });
    await userEvent.click(await screen.findByRole("button", { name: "Download a checkpoint" }));
    expect(await screen.findByText("quittance-checkpoint-2121.json was downloaded")).toBeTruthy();
    expect(names).toEqual(["quittance-checkpoint-2121.json"]);
    expect(screen.getByText("quittance verify pack.json --trusted-key ledger-key.txt --checkpoint quittance-checkpoint-2121.json")).toBeTruthy();
    expect(sent.find(({ route }) => route === "POST /api/v1/ledger/checkpoints")?.csrf).toBe(adminSession.csrfToken);
    click.mockRestore();
  });

  test("an answer that is no checkpoint is not saved as one", async () => {
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    const route = `GET /api/v1/ledger/checkpoints/${checkpoint.id}`;
    const { routes } = openKeys();
    for (const wrong of ["<html>Sign in to the proxy</html>", "{}"]) {
      routes[route] = notFromQuittance(() => new Response(wrong));
      await userEvent.click(await screen.findByRole("button", { name: "Download a checkpoint" }));
      expect((await screen.findByRole("alert")).textContent).toContain("No checkpoint was downloaded. What arrived is not a signed checkpoint.");
    }
    expect(click).not.toHaveBeenCalled();
    click.mockRestore();
  });

  test("replacing the key says what is recorded, what is erased and what stays valid", async () => {
    const { sent, routes } = openKeys({ "POST /api/v1/ledger/keys": json(nextKey, 201) });
    await userEvent.click(await screen.findByRole("button", { name: "Replace the key" }));
    const dialog = screen.getByRole("dialog", { name: "Replace the ledger key?" });
    expect(dialog.textContent).toContain("Its private part is erased. This cannot be undone.");
    expect(sent.some(({ route }) => route.startsWith("POST"))).toBe(false);
    routes["GET /api/v1/ledger/keys"] = json({ items: [nextKey, { ...ledgerKeys[0], retiredAtSeq: 2122, retiredAt: nextKey.createdAt }, ledgerKeys[1]] });
    await userEvent.click(within(dialog).getByRole("button", { name: "Replace the key" }));
    expect(await screen.findByText("Key replaced as entry #2122")).toBeTruthy();
    expect(sent.find(({ route }) => route === "POST /api/v1/ledger/keys")?.body).toEqual({ currentFingerprint: current });
    await waitFor(() => { expect(screen.getByRole("region", { name: "Fingerprint of the ledger key" }).textContent).toContain(nextKey.fingerprint); });
    // The footer of every page names the key too.
    await waitFor(() => { expect(screen.getByRole("contentinfo").textContent).toContain(nextKey.fingerprint.slice(0, 16)); });
  });

  test("another admin was faster", async () => {
    openKeys({ "POST /api/v1/ledger/keys": problem(409, "ledger_key_changed", "The key has changed.") });
    await userEvent.click(await screen.findByRole("button", { name: "Replace the key" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Replace the key" }));
    expect((await within(dialog).findByRole("alert")).textContent).toBe("Somebody else has just replaced the key. Nothing was recorded for you.");
    expect(within(dialog).queryByRole("button", { name: "Replace the key" })).toBeNull();
  });

  test("a viewer gets the fingerprint and a checkpoint, but no other key", async () => {
    openKeys({}, readerSession);
    await screen.findByRole("region", { name: "Fingerprint of the ledger key" });
    expect(screen.getByRole("button", { name: "Download a checkpoint" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Replace the key" })).toBeNull();
  });
});

describe("the bar and the footer", () => {
  test("the footer has the head of the ledger and its key on every page", async () => {
    renderApp("/profile", evidenceRoutes());
    const footer = await screen.findByRole("contentinfo");
    await within(footer).findByRole("link", { name: "#2121" });
    await waitFor(() => { expect(footer.textContent).toBe("Ledger head #2121 24 Dec, 07:39Ledger key ed25519:c6d53707…20d5a1 Copy fingerprint of the ledger keyAll times are UTC."); });
  });

  test("who may not read the ledger is asked for nothing of it", async () => {
    const { sent } = renderApp("/profile", evidenceRoutes(readsCasesOnly));
    expect((await screen.findByRole("contentinfo")).textContent).toBe("All times are UTC.");
    expect(sent.some(({ route }) => route.includes("/ledger/"))).toBe(false);
  });

  test("the destinations are in the order of the design, and only for those who may open them", async () => {
    renderApp("/profile", evidenceRoutes());
    const bar = await screen.findByRole("navigation", { name: "Main" });
    // By their names: the text of the cases also holds the number of those that wait, once it is known.
    const inOrder = [
      ...["Overview", "Cases", "Domains", "Vantage points"],
      ...["Ledger", "Evidence packs", "Keys and checkpoints"],
      ...["People", "API keys", "Audit log", "Policy", "Organisations"],
    ].map((name) => within(bar).getByRole("link", { name }));
    expect(within(bar).getAllByRole("link")).toEqual(inOrder);
  });

  test("the palette has the new pages and actions, and an action opens its form", async () => {
    renderApp("/profile", evidenceRoutes());
    await screen.findByRole("contentinfo");
    await userEvent.keyboard("{Control>}k{/Control}");
    const options = () => screen.getAllByRole("option").map((option) => option.textContent);
    for (const name of ["DomainsPage", "LedgerPage", "Evidence packsPage", "Keys and checkpointsPage", "Vantage pointsPage", "PolicyPage", "Add a domainAction", "Enrol a vantage pointAction", "Change the policyAction", "Download a checkpointAction"]) {
      expect(options()).toContain(name);
    }
    await userEvent.keyboard("enrol{Enter}");
    expect(await screen.findByRole("dialog", { name: "Enrol a vantage point" })).toBeTruthy();
  });

  test("the palette leads to the checkpoint without issuing one", async () => {
    const { sent } = renderApp("/profile", evidenceRoutes());
    await screen.findByRole("contentinfo");
    await userEvent.keyboard("{Control>}k{/Control}");
    await userEvent.keyboard("checkpoint{ArrowDown}{Enter}");
    const button = await screen.findByRole("button", { name: "Download a checkpoint" });
    await waitFor(() => { expect(document.activeElement).toBe(button); });
    expect(sent.some(({ route }) => route.startsWith("POST"))).toBe(false);
  });
});
