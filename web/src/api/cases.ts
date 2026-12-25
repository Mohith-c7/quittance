import {
  ApiError,
  at,
  client,
  csrf,
  everyPage,
  fetchWithin,
  hasStrings,
  isPageOf,
  isRecord,
  take,
  type Cursor,
  type Page,
} from "./client";
import type { components, operations } from "./schema.gen";
import { WrongFileError } from "./errors";

/* Cases, findings, runs and evidence packs: the operations of docs/api/openapi.yaml that the screens use. */

type Schemas = components["schemas"];
export type Case = Schemas["Case"];
export type CaseState = Schemas["CaseState"];
export type Severity = Schemas["Severity"];
export type CaseDetail = Schemas["CaseDetail"];
export type CaseCounts = Schemas["CaseCounts"];
export type CaseView = Schemas["CaseView"];
export type CaseSort = Schemas["CaseSort"];
export type CaseActionName = Schemas["CaseActionName"];
export type CaseOwnership = Schemas["CaseOwnership"];
export type NextActor = Schemas["NextActor"];
export type NextStep = Schemas["NextStep"];
export type Check = Schemas["RunCheck"];
export type Mapping = Schemas["Mapping"];
export type UnverifiableCause = Schemas["UnverifiableCause"];
export type ClosingRule = Schemas["ClosingRule"];
export type Quorum = Schemas["Quorum"];
export type VerificationProgress = Schemas["VerificationProgress"];
export type EvidenceLimit = Schemas["EvidenceLimit"];
export type Outcome = Schemas["Outcome"];
export type OutcomeReason = Schemas["OutcomeReason"];
export type Run = Schemas["Run"];
export type ConcludedRun = Schemas["ConcludedRun"];
export type RunGroup = Schemas["RunGroup"];
export type RunDetail = Schemas["RunDetail"];
export type RunResult = Schemas["RunResult"];
export type RunPurpose = Schemas["RunPurpose"];
export type Observation = Schemas["Observation"];
export type ObservationFacts = Schemas["ObservationFacts"];
export type CertificateDefect = Schemas["CertificateDefect"];
export type CaseEventType = Schemas["CaseEventType"];
export type TimelineEntry = Schemas["TimelineEntry"];
export type Actor = Schemas["Actor"];
export type Finding = Schemas["Finding"];
export type FindingSource = Schemas["FindingSource"];
export type CreateFindingRequest = Schemas["CreateFindingRequest"];
export type CreatedFinding = Schemas["CreatedFinding"];
export type FindingPreview = Schemas["FindingPreview"];
export type NamedMatcher = Schemas["NamedMatcher"];
export type RejectionReason = Schemas["RejectionReason"];
export type NucleiUpload = Schemas["NucleiUpload"];
export type Pack = Schemas["Pack"];

/** What narrows the list of cases. The values can come from the address bar; the server decides whether they exist. */
export interface CaseFilter {
  view?: string;
  state?: string[];
  severity?: string[];
  nextActor?: string;
  /** Only cases on host names of this domain. */
  domainId?: string;
  /** Only cases whose checks are stopped. */
  blocked?: true;
  q?: string;
}

// The generated type allows only the values that exist. A wrong one gets a refusal, which the page explains.
const asQuery = (filter: CaseFilter) => filter as NonNullable<operations["countCases"]["parameters"]["query"]>;

export async function listCases(
  filter: CaseFilter,
  sort: string,
  cursor: Cursor,
  signal: AbortSignal,
): Promise<Page<Case>> {
  const query = { ...asQuery(filter), sort: sort as CaseSort, ...at(cursor) };
  return take(await client.GET("/api/v1/cases", { params: { query }, signal }), isPageOf(isCase));
}

/** The first cases with a text in their title or host name. */
export async function findCases(q: string, limit: number, signal: AbortSignal): Promise<Case[]> {
  const query = { view: "all", q, limit } as const;
  return take(await client.GET("/api/v1/cases", { params: { query }, signal }), isPageOf(isCase)).items;
}

export async function countCases(filter: CaseFilter, signal: AbortSignal): Promise<CaseCounts> {
  return take(
    await client.GET("/api/v1/cases/counts", { params: { query: asQuery(filter) }, signal }),
    (body): body is CaseCounts =>
      isRecord(body) &&
      typeof body["matching"] === "number" &&
      ["views", "states", "severities", "nextActors"].every((name) => isRecord(body[name])),
  );
}

export async function getCase(caseId: string, signal: AbortSignal): Promise<CaseDetail> {
  return take(await client.GET("/api/v1/cases/{caseId}", { params: { path: { caseId } }, signal }), isCaseDetail);
}

export async function listCaseFindings(caseId: string, cursor: Cursor, signal: AbortSignal): Promise<Page<Finding>> {
  const params = { path: { caseId }, query: at(cursor) };
  return take(await client.GET("/api/v1/cases/{caseId}/findings", { params, signal }), isPageOf(isFinding));
}

/** Every run of a case, the oldest first. */
export async function listAllCaseRuns(caseId: string, signal: AbortSignal): Promise<Run[]> {
  const runs = await everyPage(async (cursor) => {
    const params = { path: { caseId }, query: { ...at(cursor), limit: 200 } };
    return take(await client.GET("/api/v1/cases/{caseId}/runs", { params, signal }), isPageOf(isRun));
  });
  return runs.reverse();
}

export async function listCaseTimeline(
  caseId: string,
  cursor: Cursor,
  signal: AbortSignal,
): Promise<Page<TimelineEntry>> {
  const params = { path: { caseId }, query: at(cursor) };
  return take(await client.GET("/api/v1/cases/{caseId}/timeline", { params, signal }), isPageOf(isTimelineEntry));
}

export async function getRun(runId: string, signal: AbortSignal): Promise<RunDetail> {
  return take(
    await client.GET("/api/v1/runs/{runId}", { params: { path: { runId } }, signal }),
    (body): body is RunDetail => isRecord(body) && isRun(body["run"]) && hasStrings(body["check"], "recipe", "target"),
  );
}

const actionPaths = {
  start_work: "/api/v1/cases/{caseId}/work",
  withdraw_work: "/api/v1/cases/{caseId}/work-withdrawals",
  claim_fix: "/api/v1/cases/{caseId}/fix-claims",
  check_again: "/api/v1/cases/{caseId}/reproductions",
} as const;

/** `version` is the one that the person has seen. If the case has changed since, nothing happens. */
export async function actOnCase(action: CaseActionName, { id, version }: Pick<Case, "id" | "version">): Promise<CaseDetail> {
  const options = { params: { path: { caseId: id }, header: csrf() }, body: { version } };
  return take(await client.POST(actionPaths[action], options), isCaseDetail);
}

export async function previewFinding(body: CreateFindingRequest, signal: AbortSignal): Promise<FindingPreview> {
  return take(
    await client.POST("/api/v1/findings/preview", { params: { header: csrf() }, body, signal }),
    (answer): answer is FindingPreview =>
      isRecord(answer) &&
      (answer["acceptable"] === true
        ? isRecord(answer["mapping"]) && hasStrings(answer["ownership"], "domain", "state")
        : hasStrings(answer, "reason")),
  );
}

export async function createFinding(body: CreateFindingRequest): Promise<CreatedFinding & { joined: boolean }> {
  const result = await client.POST("/api/v1/findings", { params: { header: csrf() }, body });
  const created = take(
    result,
    (answer): answer is CreatedFinding => isRecord(answer) && isFinding(answer["finding"]) && isCase(answer["case"]),
  );
  return { ...created, joined: result.response.status === 200 };
}

/** The bytes of the file as they are, because the server records their digest. */
export async function uploadNuclei(bytes: ArrayBuffer): Promise<NucleiUpload> {
  return take(
    await client.POST("/api/v1/findings/nuclei", {
      params: { header: csrf() },
      headers: { "Content-Type": "application/x-ndjson" },
      body: "",
      bodySerializer: () => bytes,
      // The server gives an upload 3 minutes with everything, and 10 seconds for the answer (internal/cases/http.go).
      fetch: fetchWithin(200_000),
    }),
    (body): body is NucleiUpload =>
      isRecord(body) &&
      ["accepted", "openedCases", "joined", "rejected"].every((name) => typeof body[name] === "number") &&
      Array.isArray(body["rejections"]),
  );
}

export async function listPacks(cursor: Cursor, signal: AbortSignal): Promise<Page<Pack>> {
  return take(await client.GET("/api/v1/packs", { params: { query: at(cursor) }, signal }), isPageOf(isPack));
}

// A request for a pack waits up to 2 minutes for its turn, then the server works for up to 2 (internal/packs/http.go), and
// the transfer of the file has 10 more.
const packTimeoutMs = 250_000;
const packDownloadTimeoutMs = 850_000;

export async function createPack(body: { from: string; to: string }): Promise<Pack> {
  return take(
    await client.POST("/api/v1/packs", { params: { header: csrf() }, body, fetch: fetchWithin(packTimeoutMs) }),
    isPack,
  );
}

/**
 * The file of a pack, if it is that. What a proxy or another service answers in its place must not go to an auditor as
 * evidence.
 */
export async function downloadPack({ id: packId, sizeBytes, sha256 }: Pick<Pack, "id" | "sizeBytes" | "sha256">): Promise<Blob> {
  const { data, error, response } = await client.GET("/api/v1/packs/{packId}/download", {
    params: { path: { packId } },
    parseAs: "blob",
    fetch: fetchWithin(packDownloadTimeoutMs),
  });
  if (data === undefined) throw new ApiError(response, error);
  const digest = await sha256Of(data);
  if (data.size !== sizeBytes || (digest !== undefined && digest !== sha256)) {
    throw new WrongFileError("What arrived is not this pack, because its size or its SHA-256 is another one. It was not saved. Something between this page and the server may have answered instead.");
  }
  return data;
}

/** Undefined where the browser offers no digests, which is on a page without HTTPS. */
async function sha256Of(content: Blob): Promise<string | undefined> {
  const { subtle } = crypto as Partial<Crypto>;
  if (subtle === undefined) return undefined;
  const digest = new Uint8Array(await subtle.digest("SHA-256", await content.arrayBuffer()));
  return Array.from(digest, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

const isCase = (value: unknown): value is Case =>
  hasStrings(value, "id", "title", "severity", "state", "hostname") &&
  typeof value["version"] === "number" &&
  Array.isArray(value["chain"]) &&
  Array.isArray(value["actions"]) &&
  isRecord(value["mapping"]) &&
  hasStrings(value["nextStep"], "actor");

const isRun = (value: unknown): value is Run =>
  hasStrings(value, "id", "purpose", "state", "createdAt") && Array.isArray(value["results"]);

const isFinding = (value: unknown): value is Finding => hasStrings(value, "id", "source", "title", "receivedAt");

const isTimelineEntry = (value: unknown): value is TimelineEntry =>
  hasStrings(value, "event", "at", "entryHash") && typeof value["entry"] === "number";

const isCaseDetail = (value: unknown): value is CaseDetail =>
  isRecord(value) &&
  isCase(value["case"]) &&
  hasStrings(value["ownership"], "domain", "state") &&
  isPageOf(isFinding)(value["findings"]) &&
  Array.isArray(value["runGroups"]) &&
  Array.isArray(value["limits"]) &&
  isPageOf(isTimelineEntry)(value["timeline"]);

const isPack = (value: unknown): value is Pack =>
  hasStrings(value, "id", "from", "to", "sha256", "ledgerKey", "createdAt") && typeof value["sizeBytes"] === "number";
