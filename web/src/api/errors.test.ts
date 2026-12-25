import { expect, test } from "vitest";

import { ApiError } from "./client";
import { describeError, duration, isOutcomeUnknown } from "./errors";

const answered = (status: number, code: string, detail: string, retryAfter?: number) =>
  new ApiError(new Response(null, { status, headers: retryAfter === undefined ? {} : { "Retry-After": String(retryAfter) } }), {
    type: "about:blank",
    title: "Refused",
    status,
    code,
    detail,
  });

// Status, code, detail and Retry-After as internal/ sends them.
test.each([
  [429, "rate_limited", "Too many attempts. Try again later.", 29, "Too many attempts. Try again in 29 seconds."],
  [
    429,
    "rate_limited",
    "The organisation would have more than 30000 findings within 24 hours, which is the limit. Nothing was stored.",
    20_000,
    "The organisation would have more than 30000 findings within 24 hours, which is the limit. Nothing was stored. Try again in 6 hours.",
  ],
  [
    429,
    "rate_limited",
    "The organisation has changed cases 10000 times within 24 hours, which is the limit. Nothing was changed.",
    600,
    "The organisation has changed cases 10000 times within 24 hours, which is the limit. Nothing was changed. Try again in 10 minutes.",
  ],
  [429, "rate_limited", "Other files are being read. Try again in a moment.", 5, "Other files are being read. Try again in 5 seconds."],
  [429, "check_spacing", "This host name was checked a short time ago.", 40, "This host name was checked a short time ago. Try again in 40 seconds."],
  [429, "run_quota_exceeded", "The organisation has started as many runs as its policy allows.", 120, "The quota of runs is used up. Try again in 2 minutes."],
  [
    429,
    "pack_quota_exceeded",
    "The organisation has stored packs of 1024 MiB within 24 hours, which is the limit.",
    7200,
    "The organisation has stored packs of 1024 MiB within 24 hours, which is the limit. Try again in 2 hours.",
  ],
  [503, "packs_busy", "The server is working on other packs. Try again later.", 30, "The server is working on other packs, and nothing has been done. Try again in 30 seconds."],
  [
    503,
    "busy",
    "Too much is being changed at the same time, and nothing has been done. Try again in a moment.",
    10,
    "Too much is being changed at the same time, and nothing has been done. Try again in 10 seconds.",
  ],
  [409, "case_changed", "The case has changed since the version that the request names. Read it again.", undefined, "The case has changed in the meantime. Open it to see its next step."],
  [409, "illegal_transition", "The state of the case does not allow this.", undefined, "The state of the case does not allow this. Open it to see its next step."],
  [409, "no_ownership_proof", "There is no valid proof of the domain, so no check can run.", undefined, "The proof of the domain does not hold. Prove the domain first."],
  [409, "check_running", "A check of this case is under way.", undefined, "A check is under way. Wait for its result."],
  [409, "automatic_retries_left", "The case will be checked again by itself.", undefined, "Quittance still checks this by itself. Wait for the result."],
  [
    409,
    "open_case_quota_exceeded",
    "The organisation would have more open cases than its policy allows.",
    undefined,
    "This would exceed the quota of open cases. Get some closed first, or ask an admin to raise the quota in the policy.",
  ],
  [
    409,
    "hostname_quota_exceeded",
    "The organisation has as many host names as its policy allows.",
    undefined,
    "The quota of host names is used up. Remove one that has no case, or ask an admin to raise the quota in the policy.",
  ],
  [
    409,
    "domain_quota_exceeded",
    "The organisation has 100 domains, and cannot have more.",
    undefined,
    "The organisation cannot have more domains. Remove one that is no longer needed, or ask an admin to.",
  ],
] as const)("%i %s says what to do next, and that nothing was done", (status, code, detail, retryAfter, text) => {
  const error = answered(status, code, detail, retryAfter);
  expect(describeError(error)).toBe(text);
  expect(isOutcomeUnknown(error)).toBe(false);
});

test("a fault keeps its status, and nobody knows what became of the request", () => {
  for (const status of [500, 502, 503]) {
    const error = answered(status, "internal_error", "");
    expect(describeError(error)).toContain(`The server answered with status ${String(status)}.`);
    expect(isOutcomeUnknown(error)).toBe(true);
  }
  expect(isOutcomeUnknown(new TypeError("Failed to fetch"))).toBe(true);
});

test.each([
  [1, "1 second"],
  [90, "90 seconds"],
  [91, "2 minutes"],
  [5400, "90 minutes"],
  [5401, "2 hours"],
  [86_400, "24 hours"],
])("%i seconds are %s", (seconds, text) => {
  expect(duration(seconds)).toBe(text);
});
