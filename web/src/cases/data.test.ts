import { expect, test } from "vitest";

import { untilNextLook } from "./data";

const now = Date.parse("2026-12-25T09:00:00Z");
const check = (at: string | undefined, running = false) =>
  ({ actor: "check", purpose: "reproduce", running, ...(at !== undefined && { at }) }) as const;

test("the page of a case reads it again when its check is due, and at least every minute", () => {
  // The server plans the first check a few seconds after a finding or a claim. The page must not sleep past it.
  expect(untilNextLook(check("2026-12-25T09:00:20Z"), now)).toBe(20_000);
  expect(untilNextLook(check("2026-12-25T09:00:01Z"), now)).toBe(5000);
  expect(untilNextLook(check("2026-12-25T08:59:00Z"), now)).toBe(5000);
  expect(untilNextLook(check(undefined, true), now)).toBe(5000);
  expect(untilNextLook(check("2026-12-26T09:00:00Z"), now)).toBe(60_000);
  expect(untilNextLook(check(undefined), now)).toBe(60_000);
  expect(untilNextLook({ actor: "nobody", reason: "not_reproduced" }, now)).toBe(60_000);
  expect(untilNextLook(undefined, now)).toBe(60_000);
});
