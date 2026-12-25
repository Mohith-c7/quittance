import { defineConfig, devices } from "@playwright/test";

// `pnpm measure:cases` builds the product first. It is no part of the gate: other work on the machine changes the numbers.
export default defineConfig({
  testDir: ".",
  testMatch: "*.measure.ts",
  outputDir: "../../test-results/speed",
  workers: 1,
  forbidOnly: true,
  timeout: 900_000,
  reporter: "list",
  use: { viewport: { width: 1440, height: 900 } },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } }],
});
