import { at, client, csrf, everyPage, hasStrings, isPageOf, isRecord, take, takeNothing, type Cursor, type Page } from "./client";
import type { components } from "./draft.gen";

/* Domains, host names and vantage points: the operations of docs/api/draft-phases-3-4.yaml that the screens use. */

type Schemas = components["schemas"];
export type Domain = Schemas["Domain"];
export type DomainDetail = Schemas["DomainDetail"];
export type DomainCheck = Schemas["DomainCheck"];
export type DomainCheckResult = Schemas["DomainCheckResult"];
export type NameServerAnswer = Schemas["NameServerAnswer"];
export type ProofState = Schemas["ProofState"];
export type Hostname = Schemas["Hostname"];
export type Vantage = Schemas["Vantage"];
export type VantageList = Schemas["VantageList"];
export type VantageEnrolmentToken = Schemas["VantageEnrolmentToken"];

export interface DomainFilter {
  /** The value can come from the address bar; the server decides whether it exists. */
  proofState?: string;
  q?: string;
}

export async function listDomains({ proofState, q }: DomainFilter, cursor: Cursor, signal: AbortSignal): Promise<Page<Domain>> {
  const query = {
    ...at(cursor),
    ...(q !== undefined && { q }),
    ...(proofState !== undefined && { proofState: proofState as ProofState }),
  };
  return take(await client.GET("/api/v1/domains", { params: { query }, signal }), isPageOf(isDomain));
}

/** The domain with exactly this name, if the organisation still has it. */
export async function findDomain(name: string, signal: AbortSignal): Promise<Domain | null> {
  const found = await everyPage((cursor) => listDomains({ q: name }, cursor, signal));
  return found.find((domain) => domain.name === name) ?? null;
}

export async function getDomain(domainId: string, signal: AbortSignal): Promise<DomainDetail> {
  return take(await client.GET("/api/v1/domains/{domainId}", { params: { path: { domainId } }, signal }), isDomainDetail);
}

export async function addDomain(name: string): Promise<DomainDetail> {
  return take(await client.POST("/api/v1/domains", { params: { header: csrf() }, body: { name } }), isDomainDetail);
}

export async function removeDomain(domainId: string): Promise<void> {
  takeNothing(await client.DELETE("/api/v1/domains/{domainId}", { params: { path: { domainId }, header: csrf() } }));
}

export async function checkDomain(domainId: string): Promise<DomainDetail> {
  return take(
    await client.POST("/api/v1/domains/{domainId}/checks", { params: { path: { domainId }, header: csrf() } }),
    isDomainDetail,
  );
}

export async function listHostnames(domainId: string, cursor: Cursor, signal: AbortSignal): Promise<Page<Hostname>> {
  const params = { path: { domainId }, query: at(cursor) };
  return take(await client.GET("/api/v1/domains/{domainId}/hostnames", { params, signal }), isPageOf(isHostname));
}

export async function addHostname(domainId: string, name: string): Promise<Hostname> {
  const params = { path: { domainId }, header: csrf() };
  return take(await client.POST("/api/v1/domains/{domainId}/hostnames", { params, body: { name } }), isHostname);
}

export async function removeHostname(domainId: string, hostnameId: string): Promise<void> {
  const params = { path: { domainId, hostnameId }, header: csrf() };
  takeNothing(await client.DELETE("/api/v1/domains/{domainId}/hostnames/{hostnameId}", { params }));
}

export async function listVantages(cursor: Cursor, signal: AbortSignal): Promise<VantageList> {
  return take(await client.GET("/api/v1/vantages", { params: { query: at(cursor) }, signal }), isVantageList);
}

export const listAllVantages = (signal: AbortSignal): Promise<Vantage[]> =>
  everyPage<Vantage>((cursor) => listVantages(cursor, signal));

/** The only answer that ever contains the token. */
export async function createEnrolmentToken(name: string): Promise<VantageEnrolmentToken> {
  return take(
    await client.POST("/api/v1/vantage-enrolment-tokens", { params: { header: csrf() }, body: { name } }),
    (body): body is VantageEnrolmentToken => hasStrings(body, "name", "token", "expiresAt"),
  );
}

export async function revokeVantage(vantageId: string): Promise<void> {
  takeNothing(await client.DELETE("/api/v1/vantages/{vantageId}", { params: { path: { vantageId }, header: csrf() } }));
}

const isDomain = (value: unknown): value is Domain =>
  hasStrings(value, "id", "name", "addedAt") &&
  hasStrings(value["proof"], "state") &&
  typeof value["hostnames"] === "number" &&
  typeof value["blockedCases"] === "number";

const isDomainDetail = (value: unknown): value is DomainDetail =>
  isRecord(value) &&
  isDomain(value["domain"]) &&
  hasStrings(value["record"], "type", "name", "value") &&
  typeof value["issuedEntry"] === "number";

const isHostname = (value: unknown): value is Hostname =>
  hasStrings(value, "id", "name", "origin", "addedAt") && typeof value["openCases"] === "number";

const isVantage = (value: unknown): value is Vantage =>
  hasStrings(value, "id", "name", "class", "state", "enrolledAt", "keyFingerprint") &&
  isRecord(value["checks24h"]) &&
  hasStrings(value["clock"], "state");

const isVantageList = (value: unknown): value is VantageList =>
  isPageOf(isVantage)(value) && "quorum" in value && isRecord(value.quorum) && typeof value.quorum["available"] === "number";
