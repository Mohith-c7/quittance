import { QueryClientProvider, type QueryClient } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, Outlet, RouterProvider, useLocation } from "react-router";
import { expect, vi } from "vitest";

import noCases from "../../../docs/api/examples/cases-counts-empty.json";
import vantages from "../../../docs/api/examples/vantages-list.json";
import type { Member, Meta, Readiness, Session } from "../api/client";
import { createQueryClient } from "../app/queryClient";
import { routes as appRoutes } from "../app/routes";
// The application loads these when it needs them. Here they are ready before a test begins, or the first one of a file
// waits for them to be compiled, which takes longer than findBy… waits when the machine is busy.
import "../account/ForcedPasswordPage";
import "../app/Pages";
import "../setup/SetupPage";
import { brokenAnswers } from "./broken";
import { breaksContract } from "./contract";
import { ledgerKeys, listEntries } from "./ledger-answers";
import { permissionsOf } from "./permissions";

export type Answer = (request: Request) => Response | Promise<Response>;

/** What the server answers, by method and path. A test may change it while the application runs. */
export type Routes = Record<string, Answer>;

export const json =
  (body: unknown, status = 200, contentType = "application/json"): Answer =>
  () =>
    new Response(JSON.stringify(body), { status, headers: { "Content-Type": contentType } });

const foreign = new WeakSet<Response>();

/** An answer that no Quittance server gives: that of a proxy, or of a server with a fault. Every other one has to keep the contract. */
export const notFromQuittance =
  (answer: Answer): Answer =>
  async (request) => {
    const response = await answer(request);
    foreign.add(response);
    return response;
  };

export const noContent: Answer = () => new Response(null, { status: 204 });

export const problem = (
  status: number,
  code: string,
  detail: string,
  errors?: { field: string; message: string }[],
): Answer =>
  json(
    { type: "about:blank", title: "Title", status, code, detail, requestId: "req-1", errors },
    status,
    "application/problem+json",
  );

export const unauthenticated = problem(401, "unauthenticated", "Valid credentials are required.");
export const internalError = problem(500, "internal_error", "An unexpected error occurred.");
export const never: Answer = () => new Promise<Response>(() => undefined);

/** An id in the form that the server gives. */
export const uuid = (n: number) => `00000000-0000-7000-8000-${String(n).padStart(12, "0")}`;

export const orgA = { id: "a0000000-0000-7000-8000-000000000001", slug: "acme", name: "Acme", role: "admin" } as const;
export const orgB = { id: "b0000000-0000-7000-8000-000000000002", slug: "beta", name: "Beta", role: "viewer" } as const;

export const adminSession: Session = {
  user: {
    id: "c0000000-0000-7000-8000-000000000003",
    email: "ada@example.com",
    displayName: "Ada",
    isOperator: true,
    mustChangePassword: false,
  },
  activeOrganization: orgA,
  organizations: [orgA],
  permissions: permissionsOf("admin", true),
  csrfToken: "csrf-of-ada-which-is-as-long-as-a-real-one-0",
  expiresAt: "2026-12-24T20:00:00Z",
};

export const viewerSession: Session = {
  ...adminSession,
  user: { ...adminSession.user, isOperator: false },
  activeOrganization: orgB,
  organizations: [orgB],
  permissions: permissionsOf("viewer"),
};

export const member: Member = {
  userId: "d0000000-0000-7000-8000-000000000004",
  email: "bo@example.com",
  displayName: "Bo",
  role: "viewer",
  createdAt: "2026-12-01T10:00:00Z",
  activeApiKeys: 0,
};

export const meta: Meta = { version: "v1.2.3", goVersion: "go1.27.5", commit: "0123abc", modified: false };
export const ready: Readiness = { status: "ready", checks: { database: "ok", migrations: "ok", role: "ok" } };

/** Checks that a button says that it is busy, and that pressing it does nothing. */
export async function expectBusy(button: HTMLElement, sent: SentRequest[]): Promise<void> {
  expect(button.getAttribute("aria-disabled")).toBe("true");
  expect(button.getAttribute("aria-busy")).toBe("true");
  const before = sent.length;
  await userEvent.click(button);
  expect(sent).toHaveLength(before);
}

/** Chooses an item of the account menu. */
export async function chooseInAccountMenu(name: string): Promise<void> {
  await userEvent.click(await screen.findByRole("button", { name: "Account of Ada" }));
  await userEvent.click(await screen.findByRole(/^(System|Light|Dark)$/.test(name) ? "menuitemradio" : "menuitem", { name }));
}

export interface SentRequest {
  route: string;
  url: URL;
  csrf: string | null;
  body: unknown;
}

/** The body as the page would read it: what is no JSON stays a text, which no operation answers with. */
function parse(text: string): unknown {
  if (text === "") return undefined;
  try {
    return JSON.parse(text) as unknown;
  } catch {
    return text;
  }
}

/** Replaces the network. Everything above it, including the API client, is the real code. */
export function serve(routes: Routes): SentRequest[] {
  const sent: SentRequest[] = [];
  vi.stubGlobal("fetch", async (request: Request) => {
    const url = new URL(request.url);
    const route = `${request.method} ${url.pathname}`;
    const text = await request.clone().text();
    sent.push({
      route,
      url,
      csrf: request.headers.get("X-CSRF-Token"),
      // Everything is JSON except an uploaded file.
      body: text === "" ? undefined : request.headers.get("Content-Type") === "application/json" ? (JSON.parse(text) as unknown) : text,
    });
    const answer = routes[route];
    if (answer === undefined) throw new Error(`unexpected request: ${route}`);
    const response = await answer(request);
    if (!foreign.has(response)) {
      const given = await response.clone().text();
      const broken = breaksContract(request.method, url.pathname, response.status, parse(given));
      if (broken !== undefined) brokenAnswers.push(broken);
    }
    return response;
  });
  return sent;
}

/** Everything that is left where something could find a secret later: the page, its address, storage and caches. */
export function leftBehind(client?: QueryClient): string {
  const stores = [localStorage, sessionStorage].flatMap((store) =>
    Array.from({ length: store.length }, (_, i) => store.getItem(store.key(i) ?? "")),
  );
  return JSON.stringify([
    document.documentElement.outerHTML,
    location.href,
    history.state,
    document.cookie,
    stores,
    client?.getQueryCache().getAll().map(({ queryKey, state }) => [queryKey, state]),
    client?.getMutationCache().getAll().map(({ state }) => state),
  ]);
}

/** The application, and what the browser would show in its address bar after the path. */
function WithAddress() {
  return (
    <>
      <Outlet />
      <output role="none" data-testid="address">
        {useLocation().search}
      </output>
    </>
  );
}

/** Runs the whole application at a path. Without other routes someone is signed in as an admin. */
export function renderApp(path: string, routes: Routes = {}) {
  const all: Routes = {
    "GET /api/v1/session": json(adminSession),
    "GET /api/v1/setup/status": json({ setupNeeded: false }),
    "GET /api/v1/meta": json(meta),
    "GET /readyz": json(ready),
    "GET /api/v1/members": json({ items: [] }),
    // The start page of an organisation without cases, and the bottom line of every page.
    "GET /api/v1/cases": json({ items: [] }),
    "GET /api/v1/cases/counts": json(noCases.body),
    "GET /api/v1/domains": json({ items: [] }),
    "GET /api/v1/vantages": json(vantages.body),
    "GET /api/v1/ledger/entries": (request) => json(listEntries(new URL(request.url).searchParams))(request),
    "GET /api/v1/ledger/keys": json({ items: ledgerKeys }),
    ...routes,
  };
  const sent = serve(all);
  const client = createQueryClient();
  const router = createMemoryRouter([{ element: <WithAddress />, children: appRoutes }], { initialEntries: [path] });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { routes: all, sent, client, router };
}
