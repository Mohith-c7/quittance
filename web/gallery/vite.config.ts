import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

const at = (path: string) => fileURLToPath(new URL(path, import.meta.url));

/**
 * The component gallery, for tests and reviews. It is another application with its own entry: `pnpm build` does not
 * know this file, and src/production.test.ts fails if anything of the gallery gets into the product.
 */
export default defineConfig({
  root: at("."),
  publicDir: at("../public"),
  plugins: [react(), tailwindcss()],
  build: {
    outDir: at("../../.cache/gallery"),
    emptyOutDir: true,
    assetsInlineLimit: 0,
  },
});
