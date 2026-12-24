import { readdirSync, readFileSync } from "node:fs";

import { build, type Rolldown } from "vite";
import { expect, test } from "vitest";

/*
 * What `pnpm build` ships. The build of the product runs here without writing files, and the test looks at every
 * module that went into it: a gallery that nobody links to would still be sample data in the product.
 */

test("the product contains nothing but itself, and signing in does not load the whole of it", { timeout: 60_000 }, async () => {
  const result = await build({ logLevel: "silent", build: { write: false } });
  const { output } = (Array.isArray(result) ? result[0] : result) as Rolldown.RolldownOutput;
  const modules = output.flatMap((file) => (file.type === "chunk" ? Object.keys(file.modules) : []));
  const paths = modules.map((id) => id.replaceAll("\\", "/"));
  expect(paths.some((path) => path.endsWith("/src/app/Shell.tsx"))).toBe(true);
  expect(paths.filter((path) => /\/web\/(gallery|e2e)\/|\/src\/test\/|\/docs\/|\.test\.|radix-ui/.test(path))).toEqual([]);

  // What the browser loads for the page that signs somebody in, before anything asks for more.
  const chunks = output.filter((file) => file.type === "chunk");
  const first = (names: string[]): string[] =>
    names.flatMap((name) => [name, ...first(chunks.find((chunk) => chunk.fileName === name)?.imports ?? [])]);
  const start = first(chunks.filter((chunk) => chunk.isEntry).map((chunk) => chunk.fileName));
  const loaded = chunks
    .filter((chunk) => start.includes(chunk.fileName))
    .flatMap((chunk) => Object.keys(chunk.modules))
    .map((id) => id.replaceAll("\\", "/"));
  expect(loaded.some((path) => path.endsWith("/src/session/SignInPage.tsx"))).toBe(true);
  expect(loaded.filter((path) => /\/src\/(app\/(Shell|Pages)|cases|findings|packs|home|members|api-keys|audit|organizations|setup|system|account)/.test(path))).toEqual([]);

  // One page and no other entry, so no address leads to the gallery.
  expect(output.map((file) => file.fileName).filter((name) => name.endsWith(".html"))).toEqual(["index.html"]);
  const content = output.map((file) => (file.type === "chunk" ? file.code : String(file.source))).join("\n");
  expect(content).toContain("Quittance");
  for (const sample of ["quittance-gallery-sample", "Component gallery", "example.com", "Asha Rao", "vp-mumbai"]) {
    expect(content).not.toContain(sample);
  }

  // The answers that tests take from docs/api/examples. Every id and every text in them would show that one got in.
  const directory = new URL("../../docs/api/examples/", import.meta.url);
  const examples = readdirSync(directory).map((name) => readFileSync(new URL(name, directory), "utf8"));
  expect(examples.length).toBeGreaterThan(50);
  const ids = new Set(examples.flatMap((text) => text.match(/[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{64}/g) ?? []));
  expect(ids.size).toBeGreaterThan(100);
  expect([...ids].filter((id) => content.includes(id))).toEqual([]);
  for (const sample of ["Invented example", "Git Config File", "Redis Service", "Backup archive", "Daniel Okafor", "vp-frankfurt"]) {
    expect(examples.some((text) => text.includes(sample)), sample).toBe(true);
    expect(content).not.toContain(sample);
  }
});
