import { defineConfig, devices } from "@playwright/test";

// scripts/e2e.sh starts the server that the tests need, and sets the variables.
export default defineConfig({
  testDir: ".",
  outputDir: "../test-results",
  // The conditions share nothing. The journey is one test.
  fullyParallel: true,
  workers: 3,
  forbidOnly: true,
  // Generous, because the journey is one long test and may share the machine with other builds.
  timeout: 300_000,
  expect: { timeout: 15_000 },
  reporter: "list",
  use: {
    baseURL: process.env["QUITTANCE_E2E_URL"] ?? "",
    trace: "retain-on-failure",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
