import { ApiError } from "./client";

/** Explains a failed request to the user. */
export function describeError(error: Error): string {
  if (error instanceof ApiError) {
    if (error.status === 429 && error.retryAfterSeconds !== undefined) {
      return `Too many attempts. Try again in ${duration(error.retryAfterSeconds)}.`;
    }
    // The server explains a refusal in words meant for the user. Anything else is a fault, which needs details.
    if (error.code !== undefined && error.status < 500) return error.message;
    const id = error.requestId === undefined ? "" : ` Request id: ${error.requestId}`;
    const status = `The server answered with status ${String(error.status)}.`;
    // An internal error has no message of its own, and the log has the rest under this id.
    return error.code === "internal_error" ? `${status}${id}` : `${status} ${error.message}${id}`;
  }
  if (error.name === "TimeoutError") return "The server did not answer in time.";
  if (error instanceof SyntaxError) return "The answer did not come from a Quittance server.";
  return "The server could not be reached.";
}

function duration(seconds: number): string {
  if (seconds > 90) return `${String(Math.ceil(seconds / 60))} minutes`;
  return seconds === 1 ? "1 second" : `${String(seconds)} seconds`;
}

/** Whether the server may have done what it was asked to, although no answer says so. */
export function isOutcomeUnknown(error: Error): boolean {
  return !(error instanceof ApiError) || error.status >= 500;
}

export function hasCode(error: Error | null, code: string): boolean {
  return error instanceof ApiError && error.code === code;
}
