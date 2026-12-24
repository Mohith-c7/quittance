import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

const server = "http://127.0.0.1:8080";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    // Inlined files become data: URLs, which the server's Content-Security-Policy blocks.
    assetsInlineLimit: 0,
  },
  // `pnpm dev` serves the page itself and passes API requests to a running Quittance server.
  server: {
    // "/api/" with its slash: /api-keys is a page of the application.
    proxy: { "/api/": server, "/healthz": server, "/readyz": server },
  },
  test: {
    unstubGlobals: true,
    projects: [
      {
        extends: true,
        test: {
          name: "app",
          environment: "jsdom",
          include: ["src/**/*.test.{ts,tsx}"],
          exclude: ["src/production.test.ts"],
          setupFiles: ["src/test/setup.ts"],
          // Only a limit: some tests fill in long forms key by key, on a machine that other work can keep busy. Longer
          // than a test waits for one thing (src/test/setup.ts), so that a failure names what was missing.
          testTimeout: 30_000,
          // Tests read style sheets as text; Vitest replaces all others by nothing.
          css: { include: [/\.css\?raw$/] },
        },
      },
      // Runs the build, which needs Node.js and not a page. It uses every processor, so it waits for the others.
      {
        test: {
          name: "build",
          environment: "node",
          include: ["src/production.test.ts"],
          sequence: { groupOrder: 1 },
        },
      },
    ],
  },
});
