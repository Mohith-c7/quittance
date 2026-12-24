import { QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { vi } from "vitest";

import type { Member, Meta, Permission, Readiness, Session } from "../api/client";
import { createQueryClient } from "../app/queryClient";
import { routes as appRoutes } from "../app/routes";

export type Answer = (request: Request) => Response | Promise<Response>;

/** What the server answers, by method and path. A test may change it while the application runs. */
export type Routes = Record<string, Answer>;

export const json =
  (body: unknown, status = 200, contentType = "application/json"): Answer =>
  () =>
    new Response(JSON.stringify(body), { status, headers: { "Content-Type": contentType } });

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

export const orgA = { id: "a0000000-0000-7000-8000-000000000001", slug: "acme", name: "Acme", role: "admin" } as const;
export const orgB = { id: "b0000000-0000-7000-8000-000000000002", slug: "beta", name: "Beta", role: "viewer" } as const;

const adminPermissions: Permission[] = [
  "member.read",
  "member.manage",
  "member.add_existing",
  "api_key.read",
  "api_key.manage",
  "audit.read",
  "organization.list",
  "organization.create",
];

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
  permissions: adminPermissions,
  csrfToken: "csrf-of-ada",
  expiresAt: "2026-12-24T20:00:00Z",
};

export const viewerSession: Session = {
  ...adminSession,
  user: { ...adminSession.user, isOperator: false },
  activeOrganization: orgB,
  organizations: [orgB],
  permissions: [],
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

export interface SentRequest {
  route: string;
  url: URL;
  csrf: string | null;
  body: unknown;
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
      body: text === "" ? undefined : (JSON.parse(text) as unknown),
    });
    const answer = routes[route];
    if (answer === undefined) throw new Error(`unexpected request: ${route}`);
    return answer(request);
  });
  return sent;
}

/** Runs the whole application at a path. Without other routes someone is signed in as an admin. */
export function renderApp(path: string, routes: Routes = {}) {
  const all: Routes = {
    "GET /api/v1/session": json(adminSession),
    "GET /api/v1/setup/status": json({ setupNeeded: false }),
    "GET /api/v1/meta": json(meta),
    "GET /readyz": json(ready),
    ...routes,
  };
  const sent = serve(all);
  const client = createQueryClient();
  const router = createMemoryRouter(appRoutes, { initialEntries: [path] });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { routes: all, sent, client, router };
}
