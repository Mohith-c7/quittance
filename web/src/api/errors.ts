import { ApiError } from "./client";

/** A download that arrived, and is something else than what was asked for. */
export class WrongFileError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "WrongFileError";
  }
}

/**
 * Refusals that say what to do next, or in the words of the screens why not. For every other one the server has the words.
 * How long to wait is added to them.
 */
const refusals: Readonly<Record<string, string>> = {
  busy: "Too much is being changed at the same time, and nothing has been done.",
  packs_busy: "The server is working on other packs, and nothing has been done.",
  case_changed: "The case has changed in the meantime. Open it to see its next step.",
  illegal_transition: "The state of the case does not allow this. Open it to see its next step.",
  no_ownership_proof: "The proof of the domain does not hold. Prove the domain first.",
  automatic_retries_left: "Quittance still checks this by itself. Wait for the result.",
  check_running: "A check is under way. Wait for its result.",
  run_quota_exceeded: "The quota of runs is used up.",
  domain_quota_exceeded: "The organisation cannot have more domains. Remove one that is no longer needed, or ask an admin to.",
  open_case_quota_exceeded: "This would exceed the quota of open cases. Get some closed first, or ask an admin to raise the quota in the policy.",
  hostname_quota_exceeded: "The quota of host names is used up. Remove one that has no case, or ask an admin to raise the quota in the policy.",
};

/** Nothing is broken and nothing was done, although the status is one of a fault. */
const onlyBusy = ["busy", "packs_busy"];

/** Explains a failed request to the user. */
export function describeError(error: Error): string {
  if (error instanceof ApiError) {
    const { code, retryAfterSeconds } = error;
    if (code !== undefined && (error.status < 500 || onlyBusy.includes(code))) {
      // A daily limit has the same code as too many attempts, and a sentence of its own.
      const why = refusals[code] ?? error.message.replace(/ Try again (later|in a moment)\.$/, "");
      return retryAfterSeconds === undefined ? why : `${why} Try again in ${duration(retryAfterSeconds)}.`;
    }
    if (error.status === 429 && retryAfterSeconds !== undefined) return `Too many attempts. Try again in ${duration(retryAfterSeconds)}.`;
    const id = error.requestId === undefined ? "" : ` Request id: ${error.requestId}`;
    const status = `The server answered with status ${String(error.status)}.`;
    // An internal error has no message of its own, and the log has the rest under this id.
    return error.code === "internal_error" ? `${status}${id}` : `${status} ${error.message}${id}`;
  }
  if (error instanceof WrongFileError) return error.message;
  if (error.name === "TimeoutError") return "The server did not answer in time.";
  if (error instanceof SyntaxError) return "The answer did not come from a Quittance server.";
  return "The server could not be reached.";
}

export function duration(seconds: number): string {
  if (seconds > 90 * 60) return `${String(Math.ceil(seconds / 3600))} hours`;
  if (seconds > 90) return `${String(Math.ceil(seconds / 60))} minutes`;
  return seconds === 1 ? "1 second" : `${String(seconds)} seconds`;
}

/** Whether the server may have done what it was asked to, although no answer says so. */
export function isOutcomeUnknown(error: Error): boolean {
  return !(error instanceof ApiError) || (error.status >= 500 && !onlyBusy.includes(error.code ?? ""));
}

export function hasCode(error: Error | null, code: string): boolean {
  return error instanceof ApiError && error.code === code;
}
