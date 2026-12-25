import { defineConfig, devices } from "@playwright/test";

// `pnpm test:gallery` builds the gallery first. No server is needed: the tests answer the browser from the build.
export default defineConfig({
  testDir: ".",
  // Not inside the folder of the suites with a server, because they empty it when they start.
  outputDir: "../test-results-gallery",
  workers: 1,
  forbidOnly: true,
  timeout: 60_000,
  reporter: "list",
  use: { baseURL: "http://gallery.localhost", trace: "retain-on-failure" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
