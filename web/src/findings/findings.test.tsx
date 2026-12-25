import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, test, vi } from "vitest";

import type { CreatedFinding } from "../api/cases";
import { analystSession, answer, caseRoutes, example, exampleRequest, readerSession } from "../test/examples";
import { adminSession, expectBusy, internalError, never, problem, renderApp, type Routes } from "../test/server";
import { emptyDraft, fromTarget, problemsOf, requestOf } from "./draft";

const preview = "POST /api/v1/findings/preview";
const create = "POST /api/v1/findings";
const upload = "POST /api/v1/findings/nuclei";

describe("the draft of a finding", () => {
  test("a target fills in what it says about the check", () => {
    expect(fromTarget("https://shop.example.com:8443/.git/config")).toEqual({ "check.scheme": "https", "check.port": "8443", "check.path": "/.git/config" });
    expect(fromTarget("HTTP://shop.example.com/")).toEqual({ "check.scheme": "http" });
    expect(fromTarget("mail.example.com:25")).toEqual({ "check.port": "25" });
    expect(fromTarget("mail.example.com")).toEqual({});
    expect(fromTarget("https://")).toEqual({});
  });

  test("is a request once nothing is missing, and names what is wrong", () => {
    const port = { ...emptyDraft, target: " mail.example.com ", "check.port": "25" };
    expect(requestOf(emptyDraft)).toBeUndefined();
    expect(requestOf(port)).toMatchObject({ target: "mail.example.com", check: { kind: "port", port: 25 } });
    expect(requestOf({ ...port, "check.port": "70000" })).toBeUndefined();
    expect(Object.keys(problemsOf({ ...port, "check.port": "70000" }))).toEqual(["check.port"]);
    expect(Object.keys(problemsOf({ ...port, kind: "path_with_text", "check.path": "a?b", "check.port": "" }))).toEqual(["check.path"]);
    // What becomes of a claim that no recipe checks depends on its title.
    expect(requestOf({ ...emptyDraft, target: "a.example.com", kind: "none" })).toBeUndefined();
    expect(requestOf({ ...emptyDraft, target: "a.example.com", kind: "none", title: "Weak passwords" })?.check).toEqual({ kind: "none" });
  });
});

describe("adding a finding", () => {
  const open = (routes: Routes = {}, session = analystSession) =>
    renderApp("/cases/new", { ...caseRoutes(session), [preview]: answer("finding-preview-mapped"), ...routes });
  const happens = () => screen.findByRole("complementary", { name: "What will happen" });

  test("shows the check before anything is recorded, then opens the case", async () => {
    const created = example<CreatedFinding>("finding-created");
    const { sent } = open({ [create]: answer("finding-created"), [`GET /api/v1/cases/${created.case.id}`]: never });
    await userEvent.type(await screen.findByLabelText("Target"), "mail.example.com:25");
    // The port of the target is the one to check.
    expect(screen.getByLabelText<HTMLInputElement>("Port").value).toBe("25");
    const aside = await happens();
    await within(aside).findByText("tcp.port_open v1");
    expect(aside.textContent).toContain("Opens a new case");
    expect(aside.textContent).toContain("New. It is added to example.com.");
    expect(aside.textContent).toContain("What answers behind it is not checked.");
    expect(sent.some(({ route }) => route === create)).toBe(false);

    await userEvent.type(screen.getByLabelText("What was found"), "Mail server reachable from everywhere");
    await userEvent.selectOptions(screen.getByLabelText("Severity"), "low");
    await userEvent.click(screen.getByRole("button", { name: "Add the finding" }));
    expect(await screen.findByText("Finding recorded as entry #2120")).toBeTruthy();
    expect(sent.find(({ route }) => route === create)).toMatchObject({ body: exampleRequest("finding-created"), csrf: adminSession.csrfToken });
    await waitFor(() => { expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Case"); });
  });

  test("a finding that joins a case says so before and after", async () => {
    const joined = example<CreatedFinding>("finding-joined");
    const { sent } = open({
      [preview]: answer("finding-preview-joins"),
      [create]: answer("finding-joined"),
      [`GET /api/v1/cases/${joined.case.id}`]: never,
    });
    await userEvent.click(await screen.findByRole("radio", { name: "A known file or page is readable" }));
    // The usual place of the file, until somebody writes another one.
    expect(screen.getByLabelText<HTMLInputElement>("Path").value).toBe("/.git/config");
    await userEvent.type(screen.getByLabelText("Target"), "https://shop.example.com/.git/config");
    const aside = await happens();
    expect((await within(aside).findByRole("link", { name: "Git Config File - Detect" })).getAttribute("href")).toBe(`/cases/${joined.case.id}`);
    await userEvent.type(screen.getByLabelText("What was found"), "Git configuration readable");
    await userEvent.selectOptions(screen.getByLabelText("Severity"), "medium");
    await userEvent.click(screen.getByRole("button", { name: "Add the finding" }));
    expect(await screen.findByText(/It joined the case “Git Config File - Detect”/)).toBeTruthy();
    expect(sent.find(({ route }) => route === create)?.body).toEqual(exampleRequest("finding-joined"));
  });

  test("a claim that no recipe checks, one that waits for a proof, and a target that will be refused", async () => {
    const { routes } = open({ [preview]: answer("finding-preview-unverifiable") });
    await userEvent.click(await screen.findByRole("radio", { name: "None of these" }));
    expect(screen.queryByLabelText("Port")).toBeNull();
    await userEvent.type(screen.getByLabelText("Target"), "build.example.com");
    await userEvent.type(screen.getByLabelText("What was found"), "Weak password policy");
    const aside = await happens();
    expect(await within(aside).findByText("No recipe can check this, so the case will be Unverifiable.")).toBeTruthy();

    routes[preview] = answer("finding-preview-waits-for-proof");
    await userEvent.type(screen.getByLabelText("Target"), "x");
    expect(await within(aside).findByText("example.org is not proven.")).toBeTruthy();

    routes[preview] = answer("finding-preview-refused");
    await userEvent.type(screen.getByLabelText("Target"), "y");
    expect(await within(aside).findByText("This target will be refused.")).toBeTruthy();
    expect(aside.textContent).toContain("The host name is under none of your domains.");
  });

  test("the choice for certificates is not offered while the server does not offer the recipe", async () => {
    open();
    expect((await screen.findAllByRole("radio")).map((radio) => (radio as HTMLInputElement).value)).toEqual(["port", "path_with_matcher", "path_with_text", "alias", "none"]);
  });

  test("what is missing is named at its field, and the refusal of the server too", async () => {
    const { sent } = open({ [create]: answer("finding-invalid") });
    await userEvent.click(await screen.findByRole("button", { name: "Add the finding" }));
    expect(screen.getAllByText("Fill in this field.")).toHaveLength(4);
    expect(document.activeElement).toBe(screen.getByLabelText("Target"));
    expect(sent.some(({ route }) => route === create)).toBe(false);
    await userEvent.type(screen.getByLabelText("Target"), "203.0.113.9:25");
    await userEvent.type(screen.getByLabelText("What was found"), "Mail server");
    await userEvent.selectOptions(screen.getByLabelText("Severity"), "low");
    await userEvent.click(screen.getByRole("button", { name: "Add the finding" }));
    expect(await screen.findByText("must be a host name, not an IP address")).toBeTruthy();
    expect(screen.getByLabelText("Target").getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByLabelText<HTMLInputElement>("What was found").value).toBe("Mail server");
  });

  test("a preview that fails does not stand in the way", async () => {
    open({ [preview]: internalError });
    await userEvent.type(await screen.findByLabelText("Target"), "mail.example.com:25");
    expect(await screen.findByText("There is no preview now.")).toBeTruthy();
  });

  test("a reader is told who may, and gets no form", async () => {
    open({}, readerSession);
    expect(await screen.findByText(/The page is for analysts, approvers and admins\./)).toBeTruthy();
    expect(screen.queryByRole("textbox")).toBeNull();
  });
});

describe("importing a nuclei file", () => {
  const open = (routes: Routes = {}) => renderApp("/cases/import", { ...caseRoutes(), ...routes });
  const file = (content = '{"template-id":"git-config"}\n{"template-id":"dotenv"}\n') => new File([content], "results.jsonl");
  const choose = async (chosen: File) => { await userEvent.upload(await screen.findByLabelText("Results of nuclei"), chosen, { applyAccept: false }); };
  const button = () => screen.getByRole("button", { name: "Upload the file" });

  test("says before the upload what is dropped, then what became of every line", async () => {
    const { sent } = open({ [upload]: answer("nuclei-upload") });
    expect(await screen.findByText("Requests, responses and extracted results are dropped and never stored.")).toBeTruthy();
    expect(button().getAttribute("aria-disabled")).toBe("true");
    await choose(file());
    expect(screen.getByText(/^results\.jsonl, \d+ bytes$/)).toBeTruthy();
    await userEvent.click(button());
    expect(await screen.findByText("11 of 16 lines were accepted")).toBeTruthy();
    const result = screen.getByRole("region", { name: "Result" });
    expect(within(result).getAllByRole("term").map((label) => [label.textContent, label.nextSibling?.textContent])).toEqual([["New cases", "8"], ["Joined to cases", "3"], ["Rejected", "5"]]);
    expect(within(result).getByText("A case reports the same already")).toBeTruthy();
    const rows = within(screen.getByRole("table", { name: "Rejected lines" })).getAllByRole("row").slice(1).map((row) => row.textContent);
    expect(rows[0]).toBe("3The host name is under none of your domains");
    expect(rows).toHaveLength(5);
    const [request] = sent.filter(({ route }) => route === upload);
    expect(request).toMatchObject({ csrf: adminSession.csrfToken, body: '{"template-id":"git-config"}\n{"template-id":"dotenv"}\n' });
  });

  test("the list of rejected lines is saved without anything of the lines", async () => {
    open({ [upload]: answer("nuclei-upload") });
    await choose(file("the content of a line"));
    await userEvent.click(button());
    const saved: Blob[] = [];
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: (blob: Blob) => (saved.push(blob), "blob:x"), revokeObjectURL: () => undefined }));
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    await userEvent.click(await screen.findByRole("button", { name: "Download the list" }));
    const text = await saved[0]?.text();
    expect(text?.split("\r\n").slice(0, 2)).toEqual(["line,reason,meaning", '3,outside_organisation_domains,"The host name is under none of your domains"']);
    expect(text).not.toContain("the content of a line");
    click.mockRestore();
  });

  test("a file without an accepted line is no success", async () => {
    open({ [upload]: answer("nuclei-upload-all-rejected") });
    await choose(file());
    await userEvent.click(button());
    expect(await screen.findByText("No line was accepted")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Show the open cases" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Import another file" }));
    expect(await screen.findByLabelText("Results of nuclei")).toBeTruthy();
  });

  test("a file can be dropped, and one that is too large is not sent", async () => {
    const { sent } = open();
    const field = await screen.findByLabelText("Results of nuclei");
    const area = field.parentElement;
    if (area === null) throw new Error("no area");
    const large = file();
    Object.defineProperty(large, "size", { value: 11 * 1024 * 1024 });
    fireEvent.drop(area, { dataTransfer: { files: { 0: large, length: 1 } } });
    expect(await screen.findByText(/The file has 11\.5 MB, and at most 10 MiB are accepted/)).toBeTruthy();
    await userEvent.click(button());
    expect(sent.some(({ route }) => route === upload)).toBe(false);
  });

  test("a refusal says that nothing was stored; a failure in between that nobody knows", async () => {
    const { routes } = open({ [upload]: answer("nuclei-upload-too-many-lines") });
    await choose(file());
    await userEvent.click(button());
    expect((await screen.findByRole("alert")).textContent).toBe("Nothing of the file was stored. The file has more than 20,000 lines. Split it and upload the parts.");
    routes[upload] = problem(409, "open_case_quota_exceeded", "Quota.");
    await userEvent.click(button());
    await waitFor(() => { expect(screen.getByRole("alert").textContent).toContain("Get some closed first"); });
    routes[upload] = () => Promise.reject(new TypeError("network"));
    await userEvent.click(button());
    await waitFor(() => { expect(screen.getByRole("alert").textContent).toContain("It is not known whether the file was stored."); });
  });

  test("cannot be sent twice", async () => {
    const { sent } = open({ [upload]: never });
    await choose(file());
    await userEvent.click(button());
    await expectBusy(screen.getByRole("button", { name: "Uploading…" }), sent);
  });
});
