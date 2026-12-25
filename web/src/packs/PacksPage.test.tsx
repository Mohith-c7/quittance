import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import type { Pack } from "../api/cases";
import { analystSession, answer, approverSession, caseRoutes, example, exampleNow } from "../test/examples";
import { adminSession, internalError, json, notFromQuittance, renderApp, type Answer, type Routes } from "../test/server";

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const open = (routes: Routes = {}, session = approverSession) =>
  renderApp("/evidence/packs", { ...caseRoutes(session), "GET /api/v1/packs": answer("packs-list"), ...routes });
/** The examples of a pack and of its file belong to two packs, so this one has the size and the digest of the file. */
const file = new TextEncoder().encode(JSON.stringify(example("pack-file")));
const digestOf = async (bytes: Uint8Array<ArrayBuffer>) => Buffer.from(await crypto.subtle.digest("SHA-256", bytes)).toString("hex");
const pack: Pack = { ...example<Pack>("pack-created"), sizeBytes: file.length, sha256: await digestOf(file) };
const download = `GET /api/v1/packs/${pack.id}/download`;
const sendFile: Answer = () => new Response(file, { headers: { "Content-Type": "application/json" } });
/** Two packs of the same entries have names that differ, so that the command never checks the older file. */
const name = `quittance-pack-1826-2121-${pack.sha256.slice(0, 8)}.json`;
const command = `quittance verify ${name} --trusted-key ${pack.ledgerKey}`;

test("lists the packs with their period, range, size, maker and digest", async () => {
  open();
  await screen.findByText("2.9 MB");
  const table = screen.getByRole("table", { name: "Packs" });
  const rows = within(table).getAllByRole("row").slice(1);
  const cells = (i: number) => within(rows[i] as HTMLElement).getAllByRole("cell").map((cell) => cell.textContent);
  expect(cells(0).slice(0, 5)).toEqual(["18 Dec, 00:00 to 24 Dec, 07:46", "#1826 to #2121", "Size2.9 MB", "Created byDaniel Okafor", "Created24 Dec, 07:46"]);
  // Whole days are told by the last day that is in them.
  expect(cells(1)[0]).toBe("1 Nov to 30 NovSingle vantage point");
  expect(within(screen.getByRole("navigation", { name: "Main" })).getByRole("link", { name: "Evidence packs" }).getAttribute("aria-current")).toBe("page");
});

test("a new pack covers whole days, and comes with its download and the exact command", async () => {
  const { sent } = open({ "POST /api/v1/packs": json(pack, 201), [download]: sendFile });
  await userEvent.click(await screen.findByRole("button", { name: "Create a pack" }));
  const form = await screen.findByRole("dialog", { name: "Create an evidence pack" });
  expect(form.textContent).toContain("Every ledger entry of these days without a gap, so also those about other cases");
  await userEvent.type(within(form).getByLabelText("First day"), "2026-12-18");
  await userEvent.click(within(form).getByRole("button", { name: "Create the pack" }));
  const ready = await screen.findByRole("dialog", { name: "The pack is ready" });
  expect(sent.find(({ route }) => route === "POST /api/v1/packs")).toMatchObject({
    body: { from: "2026-12-18T00:00:00.000Z", to: "2026-12-25T00:00:00.000Z" },
    csrf: adminSession.csrfToken,
  });
  expect(within(ready).getByText(command)).toBeTruthy();
  expect(ready.textContent).toContain("from a channel that both of you trust, and not from the message with the pack");

  const saved: Blob[] = [];
  vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: (blob: Blob) => (saved.push(blob), "blob:x"), revokeObjectURL: () => undefined }));
  const names: string[] = [];
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
    names.push(this.download);
  });
  await userEvent.click(within(ready).getByRole("button", { name: "Download the pack" }));
  expect(await screen.findByText(`${name} was downloaded`)).toBeTruthy();
  // The name is the one in the command.
  expect(names).toEqual([name]);
  expect(saved).toHaveLength(1);
  click.mockRestore();
});

test("a file that is not the pack is not saved, whatever is different about it", async () => {
  const other = file.slice();
  other[other.length - 2] = 0x20;
  const { routes } = open({ "POST /api/v1/packs": json(pack, 201) });
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
  await userEvent.click(await screen.findByRole("button", { name: "Create a pack" }));
  const form = await screen.findByRole("dialog");
  await userEvent.type(within(form).getByLabelText("First day"), "2026-12-18");
  await userEvent.click(within(form).getByRole("button", { name: "Create the pack" }));
  const ready = await screen.findByRole("dialog", { name: "The pack is ready" });
  for (const wrong of [new TextEncoder().encode("<html>Sign in to the proxy</html>"), other]) {
    routes[download] = notFromQuittance(() => new Response(wrong));
    await userEvent.click(within(ready).getByRole("button", { name: "Download the pack" }));
    expect((await within(ready).findByRole("alert")).textContent).toContain("The pack was not downloaded. What arrived is not this pack, because its size or its SHA-256 is another one.");
  }
  expect(click).not.toHaveBeenCalled();
  click.mockRestore();
});

test("a pack whose making got no clear answer is not told as a failure", async () => {
  open({ "POST /api/v1/packs": internalError });
  await userEvent.click(await screen.findByRole("button", { name: "Create a pack" }));
  const form = await screen.findByRole("dialog");
  await userEvent.type(within(form).getByLabelText("First day"), "2026-12-18");
  await userEvent.click(within(form).getByRole("button", { name: "Create the pack" }));
  const alert = await within(form).findByRole("alert");
  expect(alert.textContent).toMatch(/^It is not known whether the pack was made\. .*Request id: req-1 Look for it in the list before you create it again\.$/);
});

test("a pack from the list can be downloaded and checked later, and a failure changes nothing", async () => {
  open({ "GET /api/v1/packs": json({ items: [pack] }), [`GET /api/v1/packs/${pack.id}/download`]: internalError });
  await userEvent.click(await screen.findByRole("button", { name: /entries 1826 to 2121/ }));
  const dialog = await screen.findByRole("dialog", { name: "Evidence pack" });
  expect(within(dialog).getByText(command)).toBeTruthy();
  await userEvent.click(within(dialog).getByRole("button", { name: "Download the pack" }));
  expect((await within(dialog).findByRole("alert")).textContent).toContain("The pack was not downloaded.");
});

test("days that make no sense, and a period without entries, are told at the field", async () => {
  const { sent } = open({ "POST /api/v1/packs": answer("pack-empty-period") });
  await userEvent.click(await screen.findByRole("button", { name: "Create a pack" }));
  const form = await screen.findByRole("dialog");
  const first = within(form).getByLabelText("First day");
  const submit = within(form).getByRole("button", { name: "Create the pack" });
  await userEvent.click(submit);
  expect(within(form).getByText("Write a day that exists as YYYY-MM-DD.")).toBeTruthy();
  await userEvent.type(first, "2026-12-31");
  await userEvent.click(submit);
  expect(within(form).getByText("The last day is before the first day.")).toBeTruthy();
  expect(sent.some(({ route }) => route.startsWith("POST"))).toBe(false);
  await userEvent.clear(first);
  await userEvent.type(first, "2025-01-01");
  await userEvent.click(submit);
  await waitFor(() => { expect(within(form).getByLabelText("Last day").getAttribute("aria-invalid")).toBe("true"); });
  expect(form.textContent).toContain("The ledger has no entry in this period.");
});

test("first use says what a pack is for", async () => {
  open({ "GET /api/v1/packs": answer("packs-empty") });
  expect(await screen.findByText("No packs yet")).toBeTruthy();
});

test("who may not export sees who can, and no way to it in the bar", async () => {
  open({}, analystSession);
  expect(await screen.findByText(/The page is for approvers and admins\./)).toBeTruthy();
  // The ledger is for them, so its group stays in the menu, without a way to this page.
  expect(within(screen.getByRole("navigation", { name: "Main" })).getByRole("link", { name: "Ledger" })).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Evidence packs" })).toBeNull();
});
