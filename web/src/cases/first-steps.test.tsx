import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { Domain } from "../api/assets";
import type { Case, CaseDetail } from "../api/cases";
import { analystSession, answer, everythingSession, evidenceRoutes, example, exampleNow, readerSession, readsCasesOnly } from "../test/examples";
import { json, renderApp, type Routes } from "../test/server";

/* How the parts lead to each other: a new organisation to its first case, and a case to its domain, ledger and vantage points. */

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const domain = (name: string) => example<{ items: Domain[] }>("domains-list").items.filter((d) => d.name === name);

describe("a new organisation", () => {
  const open = (domains: Domain[], session = everythingSession, vantages = "vantages-list") =>
    renderApp("/", {
      ...evidenceRoutes(session),
      "GET /api/v1/cases": answer("cases-empty"),
      "GET /api/v1/cases/counts": answer("cases-counts-empty"),
      "GET /api/v1/domains": json({ items: domains }),
      "GET /api/v1/vantages": answer(vantages),
    });
  const steps = async () => within(await screen.findByRole("list", { name: "First steps" })).getAllByRole("listitem");
  const ways = (step: HTMLElement | undefined) => within(step as HTMLElement).queryAllByRole("link").map((link) => [link.textContent, link.getAttribute("href")]);

  test("begins with a domain, because no finding is accepted without one", async () => {
    open([]);
    const [first, second, third] = await steps();
    expect(ways(first)).toEqual([["Add a domain", "/domains"]]);
    expect(second?.textContent).toContain("Two vantage points can take part now, and 2 must agree.");
    expect(ways(second)).toEqual([]);
    expect(ways(third)).toEqual([]);
    expect(third?.textContent).toContain("so the domain comes first");
    await userEvent.click(screen.getByRole("link", { name: "Add a domain" }));
    expect(await screen.findByRole("dialog", { name: "Add a domain" })).toBeTruthy();
  });

  test("goes on with the proof, and may bring in findings already", async () => {
    open(domain("example.org"));
    const [first, , third] = await steps();
    expect(ways(first)).toEqual([["Prove example.org", "/domains/019b4363-b673-7951-8f61-e5b1fa1c2c52"]]);
    expect(ways(third).map(([name]) => name)).toEqual(["Import findings", "Add a finding"]);
  });

  test("and then with a finding", async () => {
    open(domain("example.com"));
    const [first, , third] = await steps();
    expect(first?.textContent).toContain("example.comProven");
    expect(within(third as HTMLElement).getByRole("link", { name: "Import findings" }).className).toContain("q-btn--primary");
  });

  test("needs more vantage points first where too few are there, and an operator gets the way to them", async () => {
    open(domain("example.com"), everythingSession, "vantages-too-few");
    const [, second, third] = await steps();
    expect(second?.textContent).toContain("One vantage point can take part now, and 2 must agree. So no run can decide.");
    expect(within(third as HTMLElement).getByRole("link", { name: "Import findings" }).className).not.toContain("q-btn--primary");
    await userEvent.click(within(second as HTMLElement).getByRole("link", { name: "Add a vantage point" }));
    expect(await screen.findByRole("dialog", { name: "Enrol a vantage point" })).toBeTruthy();
  });

  test("who is no operator is told who can add a vantage point", async () => {
    open([], analystSession, "vantages-too-few");
    const [, second] = await steps();
    expect(ways(second)).toEqual([]);
    expect(second?.textContent).toContain("Operators of this installation can add one.");
  });

  test("a viewer is told who does that", async () => {
    open([], readerSession);
    expect(await screen.findByText(/Analysts, approvers and admins can add findings\./)).toBeTruthy();
    expect(screen.queryByRole("list", { name: "First steps" })).toBeNull();
  });
});

describe("the list of cases for one domain", () => {
  test("asks for those whose checks are stopped, says so, and leads back to all", async () => {
    const id = "019b4363-b673-7951-8f61-e5b1fa1c2c52";
    const { sent } = renderApp(`/cases?view=all&domain=${id}&blocked=true`, { ...evidenceRoutes(), [`GET /api/v1/domains/${id}`]: answer("domain-undecided") });
    expect((await screen.findByRole("link", { name: "example.org" })).getAttribute("href")).toBe(`/domains/${id}`);
    // The menu counts all cases beside them, on every page.
    for (const path of ["/api/v1/cases", "/api/v1/cases/counts"]) {
      const { searchParams } = sent.find(({ url }) => url.pathname === path && url.searchParams.has("domainId"))?.url ?? new URL("http://x/");
      expect(Object.fromEntries(searchParams)).toMatchObject({ view: "all", domainId: id, blocked: "true" });
    }
    await userEvent.click(screen.getByRole("button", { name: "Show those of every domain" }));
    await waitFor(() => { expect(screen.getByTestId("address").textContent).toBe("?view=all"); });
    expect(sent.at(-1)?.url.searchParams.has("blocked")).toBe(false);
  });
});

describe("a case leads", () => {
  const open = (name: string, routes: Routes = {}, session = everythingSession) => {
    const detail = example<CaseDetail>(name);
    return { detail, ...renderApp(`/cases/${detail.case.id}`, { ...evidenceRoutes(session), [`GET /api/v1/cases/${detail.case.id}`]: json(detail), ...routes }) };
  };

  test("to the proof that it waits for", async () => {
    open("case-blocked");
    const step = await screen.findByRole("region", { name: "Next step" });
    const to = "/domains/019b4363-b673-7951-8f61-e5b1fa1c2c52";
    expect(within(step).getByRole("link", { name: "Prove example.org" }).getAttribute("href")).toBe(to);
    expect(screen.getByRole("link", { name: "Go to the proof of example.org" }).getAttribute("href")).toBe(to);
    expect(screen.getByRole("link", { name: "example.org" }).getAttribute("href")).toBe(to);
  });

  test("to entries on its page and to those that only the ledger has", async () => {
    open("case-verifying");
    const chain = await screen.findByRole("list", { name: "From claim to verified closure" });
    expect(within(chain).getByRole("link", { name: "#1841" }).getAttribute("href")).toMatch(/#entry-1841$/);
    expect(within(chain).getByRole("link", { name: "#2109" }).getAttribute("href")).toBe("/evidence/ledger?entry=2109");
    const record = screen.getByRole("region", { name: "Signed record" });
    expect(within(record).getByRole("link", { name: "#2101" }).getAttribute("href")).toBe("/evidence/ledger?entry=2101");
  });

  test("to the vantage points that saw it", async () => {
    open("case-verifying");
    const evidence = await screen.findByRole("region", { name: "Evidence of the run" });
    expect((await within(evidence).findByRole("link", { name: "vp-mumbai" })).getAttribute("href")).toContain("/vantage-points?vantage=");
  });

  test("somebody who may read none of that gets the words without links", async () => {
    open("case-verifying", {}, readsCasesOnly);
    const chain = await screen.findByRole("list", { name: "From claim to verified closure" });
    expect(within(chain).queryByRole("link", { name: "#2109" })).toBeNull();
    expect(chain.textContent).toContain("#2109");
    expect(screen.queryByRole("link", { name: "example.com" })).toBeNull();
    expect(screen.queryByRole("link", { name: "vp-mumbai" })).toBeNull();
  });

  test("an operator to the vantage points, with the form open", async () => {
    const detail = example<CaseDetail>("case-too-few-vantage-points");
    const of: Case = { ...detail.case, nextStep: { actor: "you", move: "add_vantage_point" } };
    open("case-too-few-vantage-points", { [`GET /api/v1/cases/${of.id}`]: json({ ...detail, case: of }) });
    await userEvent.click(await screen.findByRole("link", { name: "Add a vantage point" }));
    expect(await screen.findByRole("dialog", { name: "Enrol a vantage point" })).toBeTruthy();
  });

  test("its row in the list to the page of the domain", async () => {
    renderApp("/cases", { ...evidenceRoutes(), "GET /api/v1/domains/019b4363-b673-7951-8f61-e5b1fa1c2c52": answer("domain-undecided"), "GET /api/v1/domains/019b4363-b673-7951-8f61-e5b1fa1c2c52/hostnames": answer("hostnames-empty") });
    await userEvent.click(await screen.findByRole("link", { name: /^Prove example\.org/ }));
    expect(await screen.findByRole("heading", { level: 1, name: "Prove that you control example.org" })).toBeTruthy();
  });
});
