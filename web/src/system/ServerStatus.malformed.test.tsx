import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import { ServerStatus } from "./ServerStatus";

// A proxy or another service can answer with JSON of its own. That must be shown as an error in the panel
// concerned; it must not take down the whole page.
test.each<[string, number, unknown]>([
  ["200 with an empty object", 200, {}],
  ["503 with null checks", 503, { status: "down", checks: null }],
])("reports a readiness answer of the wrong shape: %s", async (_, status, body) => {
  vi.stubGlobal("fetch", (request: Request) =>
    Promise.resolve(
      new URL(request.url).pathname === "/readyz"
        ? Response.json(body, { status })
        : Response.json({ version: "v1.2.3", goVersion: "go1.27.5" }),
    ),
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ServerStatus />
    </QueryClientProvider>,
  );
  await screen.findByText("v1.2.3");
  expect(within(screen.getByRole("region", { name: "Readiness" })).getByRole("alert")).toBeTruthy();
});
