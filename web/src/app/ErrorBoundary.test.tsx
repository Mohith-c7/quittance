import { screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import { renderApp } from "../test/server";

vi.mock("../cases/CasesPage", () => ({
  CasesPage: () => {
    throw new Error("a fault in a page");
  },
}));

test("a page that fails is replaced by the application's own message, not by that of the router", async () => {
  const log = vi.spyOn(console, "error").mockImplementation(() => undefined);
  renderApp("/cases");
  await screen.findByRole("heading", { name: "Something went wrong" });
  expect(screen.getByRole("link", { name: "Go to the start page" })).toBeTruthy();
  expect(screen.queryByText(/a fault in a page/)).toBeNull();
  log.mockRestore();
});
