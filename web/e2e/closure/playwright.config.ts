import { defineConfig, devices } from "@playwright/test";

// `pnpm test:closure` builds the product first. It is no part of scripts/check.sh: its answers are invented, and e2e/lab goes
// through the loop against the real server. This one stays for what the lab cannot show, because it has one vantage point, one
// name server and the real clock: vantage points that disagree, a name server that lags behind, clean runs over days.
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
