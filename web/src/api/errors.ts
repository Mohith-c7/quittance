import { ApiError } from "./client";

/** Explains a failed request to the user. */
export function describeError(error: Error): string {
  if (error instanceof ApiError) {
    const id = error.requestId === undefined ? "" : ` Request id: ${error.requestId}`;
    return `The server answered with status ${String(error.status)}. ${error.message}${id}`;
  }
  if (error.name === "TimeoutError") return "The server did not answer in time.";
  if (error instanceof SyntaxError) return "The answer did not come from a Quittance server.";
  return "The server could not be reached.";
}
