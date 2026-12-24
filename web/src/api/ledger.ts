import { ApiError, at, client, csrf, hasStrings, isPageOf, isPolicy, isRecord, take, type Cursor, type OrganizationPolicy, type Page } from "./client";
import { WrongFileError } from "./errors";
import type { components } from "./schema.gen";

/* The signed ledger, its keys and checkpoints, and changes of the policy. */

type Schemas = components["schemas"];
export type LedgerKind = Schemas["LedgerKind"];
export type LedgerActor = Schemas["LedgerActor"];
export type LedgerEntry = Schemas["LedgerEntry"];
/** The contract says of the statement only that it is an object, which the generator takes for one without members. */
export type LedgerEntryDetail = Omit<Schemas["LedgerEntryDetail"], "statement"> & { statement: Record<string, unknown> };
export type LedgerKey = Schemas["LedgerKey"];
export type LedgerCheckpoint = Schemas["LedgerCheckpoint"];
export type Policy = Schemas["Policy"];
export type PolicyQuotas = Schemas["PolicyQuotas"];
export type ChangePolicyRequest = Schemas["ChangePolicyRequest"];

export interface LedgerFilter {
  kind?: string;
  from?: string;
  to?: string;
}

export async function listLedgerEntries(
  { kind, ...period }: LedgerFilter,
  cursor: Cursor,
  signal: AbortSignal,
): Promise<Page<LedgerEntry>> {
  // The value can come from the address bar. The server decides whether it is a kind.
  const query = { ...at(cursor), ...period, ...(kind !== undefined && { kind: kind as LedgerKind }) };
  return take(await client.GET("/api/v1/ledger/entries", { params: { query }, signal }), isPageOf(isEntry));
}

/** The last entry of the ledger. */
export async function getLedgerHead(signal: AbortSignal): Promise<LedgerEntry | null> {
  const page = take(
    await client.GET("/api/v1/ledger/entries", { params: { query: { limit: 1 } }, signal }),
    isPageOf(isEntry),
  );
  return page.items[0] ?? null;
}

export async function getLedgerEntry(seq: number, signal: AbortSignal): Promise<LedgerEntryDetail> {
  return take(
    await client.GET("/api/v1/ledger/entries/{seq}", { params: { path: { seq } }, signal }),
    (body): body is LedgerEntryDetail =>
      isEntry(body) &&
      hasStrings(body, "prevEntryHash", "envelopeDigest", "envelope") &&
      "statement" in body &&
      isRecord(body.statement) &&
      "signingKey" in body &&
      isKey(body.signingKey),
  );
}

export async function listLedgerKeys(cursor: Cursor, signal: AbortSignal): Promise<Page<LedgerKey>> {
  return take(await client.GET("/api/v1/ledger/keys", { params: { query: at(cursor) }, signal }), isPageOf(isKey));
}

export async function rotateLedgerKey(currentFingerprint: string): Promise<LedgerKey> {
  return take(
    await client.POST("/api/v1/ledger/keys", { params: { header: csrf() }, body: { currentFingerprint } }),
    isKey,
  );
}

export async function issueCheckpoint(): Promise<LedgerCheckpoint> {
  return take(
    await client.POST("/api/v1/ledger/checkpoints", { params: { header: csrf() } }),
    (body): body is LedgerCheckpoint =>
      hasStrings(body, "id", "headHash", "issuedAt", "signingKey") && typeof body["seq"] === "number",
  );
}

/** The exact signed bytes, if the answer is a signed envelope and not something that a proxy sent in its place. */
export async function downloadCheckpoint(checkpointId: string): Promise<Blob> {
  const { data, error, response } = await client.GET("/api/v1/ledger/checkpoints/{checkpointId}", {
    params: { path: { checkpointId } },
    parseAs: "blob",
  });
  if (data === undefined) throw new ApiError(response, error);
  if (!isEnvelope(await data.text())) {
    throw new WrongFileError("What arrived is not a signed checkpoint. It was not saved. Something between this page and the server may have answered instead.");
  }
  return data;
}

function isEnvelope(text: string): boolean {
  try {
    const envelope: unknown = JSON.parse(text);
    return hasStrings(envelope, "payloadType", "payload") && Array.isArray(envelope["signatures"]) && envelope["signatures"].length > 0;
  } catch {
    return false;
  }
}

export async function changePolicy(body: ChangePolicyRequest): Promise<OrganizationPolicy> {
  return take(await client.PUT("/api/v1/policy", { params: { header: csrf() }, body }), isPolicy);
}

const isEntry = (value: unknown): value is LedgerEntry =>
  hasStrings(value, "kind", "event", "summary", "recordedAt", "entryHash") &&
  typeof value["seq"] === "number" &&
  hasStrings(value["actor"], "type", "id");

const isKey = (value: unknown): value is LedgerKey =>
  hasStrings(value, "fingerprint", "publicKey", "createdAt") && typeof value["activeFromSeq"] === "number";
