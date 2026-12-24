import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import type { Meta, Readiness } from "./api/client";
import { App } from "./App";

const meta: Meta = { version: "v1.2.3", goVersion: "go1.27.5", commit: "0123abc", modified: false };
const ready: Readiness = { status: "ready", checks: { database: "ok", migrations: "ok", role: "ok" } };
const notReady: Readiness = {
  status: "not_ready",
  checks: { database: "ok", migrations: "failed", role: "not_checked" },
};

type Answer = () => Response | Promise<Response>;

const json =
  (body: unknown, status = 200, contentType = "application/json"): Answer =>
  () =>
    new Response(JSON.stringify(body), { status, headers: { "Content-Type": contentType } });

/** Replaces the network. Everything above it, including the API client, is the real code. */
function renderApp(answers: { meta: Answer; readiness: Answer }) {
  const routes: Record<string, Answer> = {
    "GET /api/v1/meta": () => answers.meta(),
    "GET /readyz": () => answers.readiness(),
  };
  vi.stubGlobal("fetch", async (request: Request) => {
    const route = `${request.method} ${new URL(request.url).pathname}`;
    const answer = routes[route];
    if (answer === undefined) throw new Error(`unexpected request: ${route}`);
    return answer();
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <App />
    </QueryClientProvider>,
  );
}

const panel = (name: string) => within(screen.getByRole("region", { name }));

test("shows the product name and a loading state until the server answers", async () => {
  const pending: { resolve?: (r: Response) => void } = {};
  renderApp({
    meta: json(meta),
    readiness: () => new Promise((resolve) => (pending.resolve = resolve)),
  });
  expect(screen.getByText("Quittance")).toBeTruthy();
  expect(panel("Readiness").getByRole("status").textContent).toBe("Checking whether the server is ready…");
  expect(panel("Version").getByRole("status").textContent).toBe("Loading the server version…");
  expect(screen.getByRole("button", { name: "Checking…" })).toHaveProperty("disabled", true);

  // One answer does not wait for the other.
  await panel("Version").findByText("v1.2.3");
  expect(panel("Readiness").queryByText("Ready")).toBeNull();
  pending.resolve?.(Response.json(ready));
  await panel("Readiness").findByText("Ready");
});

test("shows the version and readiness reported by the server", async () => {
  renderApp({ meta: json(meta), readiness: json(ready) });
  await panel("Readiness").findByText("Ready");
  expect(panel("Readiness").getAllByText("OK")).toHaveLength(3);
  await panel("Version").findByText("v1.2.3");
  expect(panel("Version").getByText("go1.27.5")).toBeTruthy();
  expect(panel("Version").getByText("0123abc")).toBeTruthy();
  expect(panel("Version").queryByText("Built with uncommitted changes")).toBeNull();
  expect(screen.queryByRole("alert")).toBeNull();
});

test("treats a 503 from /readyz as the answer that the server is not ready", async () => {
  renderApp({ meta: json({ ...meta, modified: true }), readiness: json(notReady, 503) });
  await panel("Readiness").findByText("Not ready");
  expect(panel("Readiness").getByText("Database schema up to date").nextSibling?.textContent).toBe("Failed");
  expect(panel("Readiness").getByText("Database role restricted").nextSibling?.textContent).toBe("Not checked");
  expect(panel("Readiness").queryByRole("alert")).toBeNull();
  await panel("Version").findByText("Built with uncommitted changes");
});

test("shows the problem reported by the server, with its request id", async () => {
  const problem = {
    type: "about:blank",
    title: "Internal Server Error",
    status: 500,
    code: "internal_error",
    detail: "An unexpected error occurred.",
    requestId: "req-1",
  };
  renderApp({ meta: json(problem, 500, "application/problem+json"), readiness: json(ready) });
  const alert = await panel("Version").findByRole("alert");
  expect(alert.textContent).toBe(
    "The server answered with status 500. An unexpected error occurred. Request id: req-1",
  );
  await panel("Readiness").findByText("Ready");
});

test.each<[string, Answer, string]>([
  [
    "an unreachable server",
    () => {
      throw new TypeError("Failed to fetch");
    },
    "The server could not be reached.",
  ],
  [
    "a timeout",
    () => {
      throw new DOMException("timed out", "TimeoutError");
    },
    "The server did not answer in time.",
  ],
  [
    "a 503 page of a proxy",
    () => new Response("<h1>Unavailable</h1>", { status: 503 }),
    "The server answered with status 503. The answer is not in the expected format.",
  ],
  [
    "a web page instead of JSON",
    () => new Response("<h1>Hello</h1>", { status: 200 }),
    "The answer did not come from a Quittance server.",
  ],
  [
    "an unknown check result",
    json({ ...ready, checks: { ...ready.checks, role: "maybe" } }),
    "The server answered with status 200. The answer is not in the expected format.",
  ],
])("reports %s", async (_, readiness, message) => {
  renderApp({ meta: json(meta), readiness });
  const alert = await panel("Readiness").findByRole("alert");
  expect(alert.textContent).toBe(message);
});

test.each<[string, unknown]>([
  ["null", null],
  ["an empty object", {}],
  ["a member of the wrong type", { ...meta, commit: { id: "0123abc" } }],
])("reports a version answer of the wrong shape: %s", async (_, body) => {
  renderApp({ meta: json(body), readiness: json(ready) });
  const alert = await panel("Version").findByRole("alert");
  expect(alert.textContent).toBe(
    "The server answered with status 200. The answer is not in the expected format.",
  );
  await panel("Readiness").findByText("Ready");
});

test("checks again on request and drops an answer that is no longer true", async () => {
  let readiness = json(ready);
  renderApp({ meta: json(meta), readiness: () => readiness() });
  await panel("Readiness").findByText("Ready");

  readiness = () => {
    throw new TypeError("Failed to fetch");
  };
  fireEvent.click(await screen.findByRole("button", { name: "Check again" }));
  await panel("Readiness").findByRole("alert");
  expect(panel("Readiness").queryByText("Ready")).toBeNull();

  readiness = json(ready);
  fireEvent.click(await screen.findByRole("button", { name: "Check again" }));
  await panel("Readiness").findByText("Ready");
  expect(screen.queryByRole("alert")).toBeNull();
});
