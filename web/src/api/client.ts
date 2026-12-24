import createClient from "openapi-fetch";

import type { components as draftComponents, paths as draftPaths } from "./draft.gen";
import type { components, paths } from "./schema.gen";

type Schemas = components["schemas"];
/** The contract of phases 3 and 4 (ADR 0012). Its operations move to the other document when the server has them. */
type Draft = draftComponents["schemas"];
export type Meta = Schemas["Meta"];
export type Readiness = Schemas["Readiness"];
export type SetupStatus = Schemas["SetupStatus"];
export type SetupRequest = Schemas["SetupRequest"];
export type Permission = Schemas["Permission"] | Draft["AddedPermission"];
export type Session = Omit<Schemas["Session"], "permissions"> & { permissions: Permission[] };
export type SignInRequest = Schemas["SignInRequest"];
export type ChangePasswordRequest = Schemas["ChangePasswordRequest"];
export type Role = Schemas["Role"];
export type Member = Schemas["Member"];
export type CreateMemberRequest = Schemas["CreateMemberRequest"];
export type UpdateMemberRequest = Schemas["UpdateMemberRequest"];
export type ApiKey = Schemas["ApiKey"];
export type CreateApiKeyRequest = Schemas["CreateApiKeyRequest"];
export type CreatedApiKey = Schemas["CreatedApiKey"];
export type Organization = Schemas["Organization"];
export type CreateOrganizationRequest = Schemas["CreateOrganizationRequest"];
export type AuditAction = Schemas["AuditAction"] | Draft["AddedAuditAction"];
type AuditTarget = NonNullable<Schemas["AuditEvent"]["target"]>;
/** The events of phases 3 and 4 also concern domains, vantage points and packs (ADR 0012, decision 3). */
export type AuditEvent = Omit<Schemas["AuditEvent"], "action" | "target"> & {
  action: AuditAction;
  target?: Omit<AuditTarget, "type"> & { type: AuditTarget["type"] | "domain" | "vantage" | "pack" };
};
export type OrganizationPolicy = Schemas["OrganizationPolicy"];
type Problem = Schemas["Problem"];

/** One page of a list. */
export interface Page<T> {
  items: T[];
  nextCursor?: string;
}

/** Which part of a list to get: undefined for the first page, else `nextCursor` of the page before. */
export type Cursor = string | undefined;

export interface AuditFilter {
  action?: string;
  actorUserId?: string;
  from?: string;
  to?: string;
}

/** Gives up after a time. Without that, a server that accepts connections but never answers looks like slow loading. */
export const fetchWithin = (timeoutMs: number) => (request: Request) =>
  fetch(request, { signal: AbortSignal.any([request.signal, AbortSignal.timeout(timeoutMs)]) });

export const client = createClient<paths & draftPaths>({
  baseUrl: window.location.origin,
  fetch: fetchWithin(10_000),
});

/** An answer from the server that is not what the operation promises on success. */
export class ApiError extends Error {
  readonly status: number;
  /** Stable identifier of the error, or undefined if the answer is not a problem document. */
  readonly code: string | undefined;
  readonly requestId: string | undefined;
  /** What is wrong with each member of the request. */
  readonly fields: Readonly<Record<string, string>>;
  readonly retryAfterSeconds: number | undefined;

  constructor(response: Response, body: unknown) {
    const problem = isProblem(body) ? body : undefined;
    super(problem?.detail ?? problem?.title ?? "The answer is not in the expected format.");
    this.name = "ApiError";
    this.status = response.status;
    this.code = problem?.code;
    this.requestId = problem?.requestId;
    this.fields = Object.fromEntries((problem?.errors ?? []).map((e) => [e.field, e.message]));
    const seconds = Number(response.headers.get("Retry-After") ?? NaN);
    this.retryAfterSeconds = Number.isFinite(seconds) ? seconds : undefined;
  }
}

// The secret that proves that a request comes from this page. It stays in this variable: it is never
// written to storage, where it would outlive the page.
let csrfToken = "";
export const csrf = () => ({ "X-CSRF-Token": csrfToken });

/** Forgets the secret of a session that has ended. */
export function forgetSession(): void {
  csrfToken = "";
}

export async function getMeta(): Promise<Meta> {
  const { data, error, response } = await client.GET("/api/v1/meta");
  const body: unknown = data ?? error;
  if (isMeta(body)) return body;
  throw new ApiError(response, body);
}

/** Resolves for a server that is not ready too: that is an answer to the question, not a failure. */
export async function getReadiness(): Promise<Readiness> {
  const { data, error, response } = await client.GET("/readyz");
  const body: unknown = data ?? error;
  if (isReadiness(body)) return body;
  throw new ApiError(response, body);
}

export async function getSetupStatus(signal: AbortSignal): Promise<SetupStatus> {
  return take(
    await client.GET("/api/v1/setup/status", { signal }),
    (body): body is SetupStatus => isRecord(body) && typeof body["setupNeeded"] === "boolean",
  );
}

export async function completeSetup(body: SetupRequest): Promise<Organization> {
  return take(await client.POST("/api/v1/setup", { body }), isOrganization);
}

/** Resolves to null if nobody is signed in: that is an answer to the question, not a failure. */
export async function getSession(signal: AbortSignal): Promise<Session | null> {
  const result = await client.GET("/api/v1/session", { signal });
  if (result.response.status === 401 && isProblem(result.error)) return null;
  return takeSession(result, signal);
}

export async function signIn(body: SignInRequest): Promise<Session> {
  return takeSession(await client.POST("/api/v1/session", { body }));
}

export async function signOut(): Promise<void> {
  takeNothing(await client.DELETE("/api/v1/session", { params: { header: csrf() } }));
}

export async function switchOrganization(organizationId: string): Promise<Session> {
  return takeSession(
    await client.PUT("/api/v1/session/organization", { params: { header: csrf() }, body: { organizationId } }),
  );
}

export async function changePassword(body: ChangePasswordRequest): Promise<Session> {
  return takeSession(await client.PUT("/api/v1/account/password", { params: { header: csrf() }, body }));
}

export async function listMembers(cursor: Cursor, signal: AbortSignal): Promise<Page<Member>> {
  return take(await client.GET("/api/v1/members", { params: { query: at(cursor) }, signal }), isPageOf(isMember));
}

/** Follows the pages to the end, for controls that offer every member. */
export const listAllMembers = (signal: AbortSignal): Promise<Member[]> =>
  everyPage((cursor) => listMembers(cursor, signal));

export async function createMember(body: CreateMemberRequest): Promise<Member> {
  return take(await client.POST("/api/v1/members", { params: { header: csrf() }, body }), isMember);
}

export async function updateMember(userId: string, body: UpdateMemberRequest): Promise<Member> {
  return take(
    await client.PATCH("/api/v1/members/{userId}", { params: { path: { userId }, header: csrf() }, body }),
    isMember,
  );
}

export async function listApiKeys(cursor: Cursor, signal: AbortSignal): Promise<Page<ApiKey>> {
  return take(await client.GET("/api/v1/api-keys", { params: { query: at(cursor) }, signal }), isPageOf(isApiKey));
}

export async function createApiKey(body: CreateApiKeyRequest): Promise<CreatedApiKey> {
  return take(
    await client.POST("/api/v1/api-keys", { params: { header: csrf() }, body }),
    (created): created is CreatedApiKey =>
      isRecord(created) && typeof created["secret"] === "string" && isApiKey(created["apiKey"]),
  );
}

export async function revokeApiKey(keyId: string): Promise<void> {
  takeNothing(
    await client.DELETE("/api/v1/api-keys/{keyId}", { params: { path: { keyId }, header: csrf() } }),
  );
}

export async function listAuditEvents(
  filter: AuditFilter,
  cursor: Cursor,
  signal: AbortSignal,
): Promise<Page<AuditEvent>> {
  const { action, ...others } = filter;
  return take(
    await client.GET("/api/v1/audit-events", {
      params: {
        query: {
          ...others,
          ...at(cursor),
          // The value can come from the address bar. The server decides whether it is an action.
          ...(action !== undefined && { action: action as Schemas["AuditAction"] }),
        },
      },
      signal,
    }),
    isPageOf(isAuditEvent),
  );
}

export async function listOrganizations(cursor: Cursor, signal: AbortSignal): Promise<Page<Organization>> {
  return take(
    await client.GET("/api/v1/organizations", { params: { query: at(cursor) }, signal }),
    isPageOf(isOrganization),
  );
}

export async function createOrganization(body: CreateOrganizationRequest): Promise<Organization> {
  return take(await client.POST("/api/v1/organizations", { params: { header: csrf() }, body }), isOrganization);
}

export async function getPolicy(signal: AbortSignal): Promise<OrganizationPolicy> {
  return take(await client.GET("/api/v1/policy", { signal }), isPolicy);
}

export const isPolicy = (body: unknown): body is OrganizationPolicy =>
  isRecord(body) &&
  typeof body["version"] === "number" &&
  isRecord(body["policy"]) &&
  typeof body["policy"]["closureK"] === "number" &&
  isRecord(body["policy"]["slaDays"]) &&
  isRecord(body["quotas"]) &&
  Array.isArray(body["runningWork"]);

/** How many entries of a list are loaded at once. */
export const pageSize = 100;
export const at = (cursor: Cursor) => ({ limit: pageSize, ...(cursor !== undefined && { cursor }) });

/** Follows the pages of a list to the end. */
export async function everyPage<T>(load: (cursor: Cursor) => Promise<Page<T>>): Promise<T[]> {
  const items: T[] = [];
  let cursor: Cursor;
  do {
    const page: Page<T> = await load(cursor);
    items.push(...page.items);
    cursor = page.nextCursor;
  } while (cursor !== undefined);
  return items;
}

interface Result {
  data?: unknown;
  error?: unknown;
  response: Response;
}

export function take<T>({ data, error, response }: Result, isExpected: (body: unknown) => body is T): T {
  if (response.ok && isExpected(data)) return data;
  throw new ApiError(response, data ?? error);
}

function takeSession(result: Result, signal?: AbortSignal): Session {
  const session = take(result, isSession);
  // An abandoned request must not replace the secret of a session that has started since.
  signal?.throwIfAborted();
  csrfToken = session.csrfToken;
  return session;
}

export function takeNothing({ error, response }: Result): void {
  if (!response.ok) throw new ApiError(response, error);
}

function isProblem(body: unknown): body is Problem {
  return typeof body === "object" && body !== null && "code" in body && "title" in body;
}

// The generated types describe what a Quittance server sends. A proxy or another service can answer with
// JSON of its own, which the views could not show, so success is checked before it is believed.

function isSession(body: unknown): body is Session {
  if (!isRecord(body)) return false;
  const { user, activeOrganization, organizations } = body;
  return (
    hasStrings(body, "csrfToken", "expiresAt") &&
    hasStrings(user, "id", "email", "displayName") &&
    typeof user["isOperator"] === "boolean" &&
    typeof user["mustChangePassword"] === "boolean" &&
    (activeOrganization === undefined || isMembership(activeOrganization)) &&
    Array.isArray(organizations) &&
    organizations.every(isMembership) &&
    Array.isArray(body["permissions"])
  );
}

const isMembership = (value: unknown) => hasStrings(value, "id", "slug", "name", "role");

const isOrganization = (value: unknown): value is Organization =>
  hasStrings(value, "id", "slug", "name", "createdAt");

const isMember = (value: unknown): value is Member =>
  hasStrings(value, "userId", "email", "displayName", "role", "createdAt") &&
  typeof value["activeApiKeys"] === "number";

const isApiKey = (value: unknown): value is ApiKey =>
  hasStrings(value, "id", "name", "prefix", "role", "createdAt") && hasStrings(value["createdBy"], "email");

const isAuditEvent = (value: unknown): value is AuditEvent =>
  hasStrings(value, "id", "occurredAt", "action") && isRecord(value["details"]);

export const isPageOf =
  <T>(isItem: (value: unknown) => value is T) =>
  (body: unknown): body is Page<T> =>
    isRecord(body) &&
    Array.isArray(body["items"]) &&
    body["items"].every(isItem) &&
    ["string", "undefined"].includes(typeof body["nextCursor"]);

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

export function hasStrings(value: unknown, ...names: string[]): value is Record<string, unknown> {
  return isRecord(value) && names.every((name) => typeof value[name] === "string");
}

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}
