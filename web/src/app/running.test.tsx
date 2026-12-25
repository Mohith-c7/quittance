import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import type { DomainDetail } from "../api/assets";
import { answer as exampleAnswer, evidenceRoutes, example, exampleNow } from "../test/examples";
import { problem, renderApp, type Routes } from "../test/server";

beforeEach(() => {
  vi.useFakeTimers({ now: exampleNow, toFake: ["Date"] });
});
afterEach(() => {
  vi.useRealTimers();
});

const { domain } = example<DomainDetail>("domain-proven");
const domainPage = `/domains/${domain.id}`;
const domainRoutes: Routes = {
  [`GET /api/v1${domainPage}`]: exampleAnswer("domain-proven"),
  [`GET /api/v1${domainPage}/hostnames`]: exampleAnswer("hostnames-empty"),
};

interface Form {
  page: string;
  opener: string;
  fields: Record<string, string>;
  send: string;
  route: string;
}

const forms: Form[] = [
  { page: "/evidence/keys", opener: "Replace the key", fields: {}, send: "Replace the key", route: "POST /api/v1/ledger/keys" },
  { page: "/domains", opener: "Add a domain", fields: { Domain: "example.net" }, send: "Add the domain", route: "POST /api/v1/domains" },
  { page: domainPage, opener: "Add a host name", fields: { "Host name": `www.${domain.name}` }, send: "Add the host name", route: `POST /api/v1${domainPage}/hostnames` },
  { page: "/evidence/packs", opener: "Create a pack", fields: { "First day": "2026-12-18" }, send: "Create the pack", route: "POST /api/v1/packs" },
];

// Whoever could close it while the request runs would not learn that the server has refused it.
test.each(forms)("the form behind '$opener' stays until the answer is there, and shows a refusal", async ({ page, opener, fields, send, route }) => {
  let answer: (response: Response) => void = () => undefined;
  renderApp(page, { ...evidenceRoutes(), ...domainRoutes, [route]: () => new Promise<Response>((resolve) => (answer = resolve)) });
  await userEvent.click(await screen.findByRole("button", { name: opener }));
  const form = screen.getByRole("dialog");
  for (const [label, value] of Object.entries(fields)) await userEvent.type(within(form).getByLabelText(label), value);
  await userEvent.click(within(form).getByRole("button", { name: send }));

  await userEvent.keyboard("{Escape}");
  await userEvent.click(within(form).getByRole("button", { name: /^Cancel/ }));
  expect(within(form).queryByRole("alert")).toBeNull();
  expect(form.isConnected).toBe(true);

  const refused = await problem(500, "internal_error", "Something went wrong.")(new Request("http://localhost/"));
  await act(async () => {
    answer(refused);
    await Promise.resolve();
  });
  expect(await within(form).findByRole("alert")).toBeTruthy();
  expect(form.isConnected).toBe(true);
  await userEvent.click(within(form).getByRole("button", { name: /^Cancel/ }));
});
