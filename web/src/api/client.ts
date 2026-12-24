import createClient from "openapi-fetch";

import type { components, paths } from "./schema.gen";

export type Meta = components["schemas"]["Meta"];
export type Readiness = components["schemas"]["Readiness"];
type Problem = components["schemas"]["Problem"];

const timeoutMs = 10_000;

const client = createClient<paths>({
  baseUrl: window.location.origin,
  // Without a timeout a server that accepts connections but never answers would look like slow loading.
  fetch: (request) =>
    fetch(request, { signal: AbortSignal.any([request.signal, AbortSignal.timeout(timeoutMs)]) }),
});

/** An answer from the server that is not what the operation promises on success. */
export class ApiError extends Error {
  readonly status: number;
  readonly requestId: string | undefined;

  constructor(status: number, body: unknown) {
    const problem = isProblem(body) ? body : undefined;
    super(problem?.detail ?? problem?.title ?? "The answer is not in the expected format.");
    this.name = "ApiError";
    this.status = status;
    this.requestId = problem?.requestId;
  }
}

export async function getMeta(): Promise<Meta> {
  const { data, error, response } = await client.GET("/api/v1/meta");
  const body: unknown = data ?? error;
  if (isMeta(body)) return body;
  throw new ApiError(response.status, body);
}

/** Resolves for a server that is not ready too: that is an answer to the question, not a failure. */
export async function getReadiness(): Promise<Readiness> {
  const { data, error, response } = await client.GET("/readyz");
  const body: unknown = data ?? error;
  if (isReadiness(body)) return body;
  throw new ApiError(response.status, body);
}

function isProblem(body: unknown): body is Problem {
  return typeof body === "object" && body !== null && "code" in body && "title" in body;
}

// The generated types describe what a Quittance server sends. A proxy or another service can answer with
// JSON of its own, which the views could not show, so success is checked before it is believed.

function isMeta(body: unknown): body is Meta {
  return (
    isRecord(body) &&
    typeof body["version"] === "string" &&
    typeof body["goVersion"] === "string" &&
    ["string", "undefined"].includes(typeof body["commit"]) &&
    ["string", "undefined"].includes(typeof body["commitTime"]) &&
    ["boolean", "undefined"].includes(typeof body["modified"])
  );
}

function isReadiness(body: unknown): body is Readiness {
  if (!isRecord(body) || (body["status"] !== "ready" && body["status"] !== "not_ready")) return false;
  const checks = body["checks"];
  return isRecord(checks) && [checks["database"], checks["migrations"], checks["role"]].every(isCheckResult);
}

function isCheckResult(value: unknown): boolean {
  return value === "ok" || value === "failed" || value === "not_checked";
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}
