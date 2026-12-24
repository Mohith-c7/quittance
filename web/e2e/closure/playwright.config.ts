import { defineConfig, devices } from "@playwright/test";

// `pnpm test:closure` builds the product first. It is no part of scripts/check.sh yet: its answers are invented, and the
// journey in e2e/journey.spec.ts takes over once a server has these operations.
export default defineConfig({
  testDir: ".",
  testMatch: "*.journey.ts",
  outputDir: "../../test-results/closure",
  workers: 1,
  forbidOnly: true,
  timeout: 300_000,
  expect: { timeout: 15_000 },
  reporter: "list",
  use: { trace: "retain-on-failure" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } }],
});
