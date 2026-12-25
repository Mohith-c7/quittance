import { defineConfig, devices } from "@playwright/test";

// `bash scripts/e2e.sh --lab` starts the server with its lab and sets the variables.
export default defineConfig({
  testDir: ".",
  testMatch: "*.journey.ts",
  outputDir: "../../test-results/lab",
  workers: 1,
  forbidOnly: true,
  // One long test, which waits for real checks.
  timeout: 900_000,
  expect: { timeout: 15_000 },
  reporter: "list",
  use: {
    baseURL: process.env["QUITTANCE_E2E_URL"] ?? "",
    trace: "retain-on-failure",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } }],
});
