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
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/test/setup.ts"],
    unstubGlobals: true,
    // Longer than a test waits for one thing (src/test/setup.ts), so that a failure names what was missing.
    testTimeout: 30_000,
  },
});
