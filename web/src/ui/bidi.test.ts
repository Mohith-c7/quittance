import { expect, test } from "vitest";

import { actorName, methodOf, parametersOf, titleOf } from "../cases/words";
import type { Check } from "../api/cases";
import { isolated, visible } from "./bidi";

/* Text from outside must not move the words of the application that stand beside it. */

const override = "\u202e";

test("the characters that turn the direction of what follows are taken out of a title, a name and a pattern", () => {
  expect(titleOf({ title: `Open port${override}` })).toBe("Open port");
  expect(titleOf({ title: `\u2066${override}\u2069` })).toBe("Finding without a title");
  expect(actorName({ type: "user", id: "1", name: `Bo${override}` })).toBe("Bo");
  const check: Check = {
    recipe: "http.path_exposed",
    version: 1,
    target: "shop.example.com",
    params: { scheme: "https", port: 443, path: "/x", expectStatus: [200], matcher: { id: "custom", kind: "contains", pattern: `key${override}` }, controlPorts: [80] },
  };
  expect(parametersOf(check)).toBe("/x, expect 200, contains “key”");
  expect(methodOf(check)).toContain("contains “key”.");
});

test("text that runs from right to left by itself is kept, and closed in", () => {
  expect(isolated("מסד נתונים")).toBe("\u2068מסד נתונים\u2069");
  expect(isolated("خادم 25")).toBe("\u2068خادم 25\u2069");
  // An embedding that is left open cannot close the isolate.
  expect(isolated(`\u2069${override}שרת`)).toBe("\u2068שרת\u2069");
});

test("all other text stays exactly as it is", () => {
  for (const text of ["Redis Service - Detect", "Ausgeführt “später”", "日本語 タイトル", "🙂 1 < 2", ""]) expect(isolated(text)).toBe(text);
});

test("evidence shows the characters by their number, and leaves none out", () => {
  expect(visible(`a${override}b\u2069`)).toBe("a\\u202eb\\u2069");
  expect(visible("שרת")).toBe("שרת");
});
