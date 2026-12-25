import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, test } from "vitest";

import type { FindingPreview } from "../api/cases";
import { analystSession, answer, caseRoutes, example } from "../test/examples";
import { internalError, json, problem, renderApp, type Routes } from "../test/server";
import { emptyDraft, findingOf, requestOf } from "./draft";

/* Input that nobody meant, and answers that say nothing about what was stored. */

const preview = "POST /api/v1/findings/preview";
const create = "POST /api/v1/findings";
const upload = "POST /api/v1/findings/nuclei";

describe("adding a finding", () => {
  const open = (routes: Routes = {}) =>
    renderApp("/cases/new", { ...caseRoutes(analystSession), [preview]: answer("finding-preview-mapped"), ...routes });

  async function fillIn(target: string, title: string): Promise<void> {
    await userEvent.type(await screen.findByLabelText("Target"), target);
    await userEvent.type(screen.getByLabelText("What was found"), title);
    await userEvent.selectOptions(screen.getByLabelText("Severity"), "low");
    if (screen.getByLabelText<HTMLInputElement>("Port").value === "") await userEvent.type(screen.getByLabelText("Port"), "25");
    await userEvent.click(screen.getByRole("button", { name: "Add the finding" }));
  }

  test("a title of spaces is no title: it is named at its field, and no other title is recorded in its place", async () => {
    const { sent } = open({ [create]: answer("finding-created") });
    await fillIn("mail.example.com:25", "   ");
    expect(sent.filter(({ route }) => route === create).map(({ body }) => body)).toEqual([]);
    expect(screen.getByLabelText("What was found").getAttribute("aria-invalid")).toBe("true");
  });

  test("a target of spaces is no target, and the button does not stay silent about it", async () => {
    const { sent } = open({ [create]: answer("finding-created") });
    await fillIn("   ", "Mail server");
    expect(sent.some(({ route }) => route === create)).toBe(false);
    expect(screen.getByLabelText("Target").getAttribute("aria-invalid")).toBe("true");
  });

  test("a claim that no recipe checks needs a title too, and says so", async () => {
    const { sent } = open({ [create]: answer("finding-created") });
    await userEvent.click(await screen.findByRole("radio", { name: "None of these" }));
    await userEvent.type(screen.getByLabelText("Target"), "mail.example.com");
    await userEvent.type(screen.getByLabelText("What was found"), " ");
    await userEvent.selectOptions(screen.getByLabelText("Severity"), "low");
    await userEvent.click(screen.getByRole("button", { name: "Add the finding" }));
    expect(sent.some(({ route }) => route === create)).toBe(false);
    expect(document.activeElement).toBe(screen.getByLabelText("What was found"));
    expect(screen.getByText("Fill in this field.")).toBeTruthy();
  });

  test("what the preview fills in is never part of what is recorded", () => {
    const draft = { ...emptyDraft, target: "mail.example.com", "check.port": "25" };
    expect(requestOf(draft)).toBeDefined();
    expect(findingOf(draft)).toBeUndefined();
    expect(findingOf({ ...draft, title: "Mail server" })).toBeUndefined();
    expect(findingOf({ ...draft, title: "  ", severity: "low" })).toBeUndefined();
    expect(findingOf({ ...draft, title: " Mail server ", severity: "low" })).toMatchObject({ title: "Mail server", severity: "low" });
  });

  test.each([
    ["a failure of the server", internalError, /^It is not known whether the finding was recorded\. The server answered with status 500\. Request id: req-1 Look for it in the cases before you send it again/],
    ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError")), /^It is not known whether the finding was recorded\. The server did not answer in time\. Look for it in the cases/],
  ])("%s does not say that nothing was recorded", async (_, result, told) => {
    open({ [create]: result });
    await fillIn("mail.example.com:25", "Mail server");
    expect((await screen.findByRole("alert")).textContent).toMatch(told);
  });

  test("the preview says of an existing case what the missing proof does to it, whatever its state", async () => {
    const joins = example<Extract<FindingPreview, { acceptable: true }>>("finding-preview-joins");
    if (joins.existingCase === undefined) throw new Error("another example");
    joins.existingCase.state = "confirmed";
    joins.ownership.checksAllowed = false;
    open({ [preview]: json(joins) });
    await userEvent.type(await screen.findByLabelText("Target"), "shop.example.com:25");
    const note = await screen.findByText(/is not proven\./);
    expect(note.parentElement?.textContent).toContain("The checks of that case are stopped until the proof holds.");
    expect(note.parentElement?.textContent).not.toContain("waits as New");
  });

  test("a used-up quota is told in words of the form, and what was typed stays", async () => {
    open({ [create]: problem(409, "open_case_quota_exceeded", "Quota.") });
    await fillIn("mail.example.com:25", "Mail server");
    expect(await screen.findByText(/This would exceed the quota of open cases\. Get some closed first/)).toBeTruthy();
    expect(screen.getByLabelText<HTMLInputElement>("What was found").value).toBe("Mail server");
  });
});

describe("importing a nuclei file", () => {
  test("a file that the browser cannot read any more is told as that, and nothing is sent", async () => {
    const { sent } = renderApp("/cases/import", { ...caseRoutes(analystSession), [upload]: internalError });
    const file = new File(["{}\n"], "a.jsonl");
    file.arrayBuffer = () => Promise.reject(new DOMException("changed", "NotReadableError"));
    await userEvent.upload(await screen.findByLabelText("Results of nuclei"), file);
    await userEvent.click(screen.getByRole("button", { name: "Upload the file" }));
    expect((await screen.findByRole("alert")).textContent).toBe("The file could not be read. Choose it again. Nothing was sent.");
    expect(sent.some(({ route }) => route === upload)).toBe(false);
  });

  test("a refusal for want of a permission says that nothing was stored", async () => {
    renderApp("/cases/import", { ...caseRoutes(analystSession), [upload]: problem(403, "forbidden", "You may not do this.") });
    await userEvent.upload(await screen.findByLabelText("Results of nuclei"), new File(["{}\n"], "a.jsonl"));
    await userEvent.click(screen.getByRole("button", { name: "Upload the file" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Nothing of the file was stored. You may not do this.");
  });

  test("a failure of the server is not told as a refusal", async () => {
    renderApp("/cases/import", { ...caseRoutes(analystSession), [upload]: internalError });
    await userEvent.upload(await screen.findByLabelText("Results of nuclei"), new File(["{}\n"], "a.jsonl"));
    await userEvent.click(screen.getByRole("button", { name: "Upload the file" }));
    expect((await screen.findByRole("alert")).textContent).toContain("It is not known whether the file was stored.");
  });
});
