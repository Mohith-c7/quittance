import type { LedgerActor, LedgerCheckpoint, LedgerEntry, LedgerEntryDetail, LedgerKey, Policy } from "../api/ledger";
import type { OrganizationPolicy } from "../api/client";

/*
 * Invented answers about the ledger and the policy, for the unit tests and the tests in a browser. docs/api/examples has
 * none, because it belongs to the draft of the other phases. The compiler compares them with the contract. Ids and numbers
 * are those of docs/api/examples, so that the links between the pages lead somewhere. The sentences are those of
 * internal/ledger/summary.go. Nothing here is a real signature.
 */

/** 64 characters that look like a hash and depend only on the text. */
export function pseudoHash(text: string): string {
  let out = "";
  let state = 2166136261;
  for (let round = 0; out.length < 64; round++) {
    for (const char of `${text}/${String(round)}`) state = Math.imul(state ^ char.charCodeAt(0), 16777619) >>> 0;
    out += state.toString(16).padStart(8, "0");
  }
  return out;
}

const organization = "a0000000-0000-7000-8000-000000000001";
const daniel = "019b43ac-0537-7cac-8984-36e72ab29f88";
const asha = "019b4fef-11d7-70a6-8e3e-84e379550736";
const core = "019b467d-732e-7c49-88fc-1d77e57442b0";
const frankfurt = "019b4a09-2af4-70df-8d0a-6a298b250c41";
const mumbai = "019b49dc-f9ee-78a1-8c49-2845df077b7b";
export const verifyingCase = "019b4257-8227-7994-8a71-630196e2b1b5";
const closedCase = "019b439f-5e1a-7736-8296-a41ddff78d99";

const system: LedgerActor = { type: "system", id: "system", authMethod: "none" };
const person = (id: string): LedgerActor => ({ type: "user", id, authMethod: "session" });

const publicKey = (text: string) => btoa(pseudoHash(text).slice(0, 32));
const oldKey: LedgerKey = {
  fingerprint: `ed25519:${pseudoHash("first key")}`,
  publicKey: publicKey("first key"),
  activeFromSeq: 1,
  retiredAtSeq: 1409,
  createdAt: "2025-11-03T08:12:00Z",
  retiredAt: "2026-12-01T09:20:00Z",
};
const currentKey: LedgerKey = {
  fingerprint: "ed25519:c6d537070049742fafe6b410c1bff679c479c71c47bde9e55c7821e93b20d5a1",
  publicKey: publicKey("second key"),
  activeFromSeq: 1410,
  createdAt: "2026-12-01T09:20:00Z",
};
export const ledgerKeys: readonly LedgerKey[] = [currentKey, oldKey];

/** What the server answers after an admin has replaced the key. */
export const nextKey: LedgerKey = {
  fingerprint: `ed25519:${pseudoHash("third key")}`,
  publicKey: publicKey("third key"),
  activeFromSeq: 2123,
  createdAt: "2026-12-24T07:40:00Z",
};

export const policyInForce: Policy = {
  quorumM: 2,
  quorumN: 3,
  closureK: 3,
  closureMinIntervalSeconds: 172_800,
  verificationWindowSeconds: 604_800,
  recheckIntervalSeconds: 86_400,
  proofValiditySeconds: 7_776_000,
  fourEyes: true,
  slaDays: { critical: 7, high: 14, medium: 30, low: 90 },
};

export const organizationPolicy: OrganizationPolicy = {
  version: 1500,
  changedAt: "2026-12-01T10:00:00Z",
  policy: policyInForce,
  quotas: { maxHostnames: 100, maxOpenCases: 1000, maxPendingRuns: 100, maxRunsPerHour: 100, minCheckSpacingSeconds: 60 },
  runningWork: [
    "Cases that are being verified keep the policy that was fixed when their fix was claimed.",
    "Runs that are under way are concluded under the policy with which they started.",
  ],
};

type Outcome = "exposed" | "not_exposed" | "inconclusive";

export const verdict = (runId: string, purpose: string, value: Outcome, reason: string, outcomes: readonly [Outcome, Outcome, Outcome]) => ({
  runId,
  purpose,
  policy: { m: 2, n: 3 },
  eligibleVantages: 3,
  observations: [core, frankfurt, mumbai].map((vantageId, i) => ({
    envelopeDigest: pseudoHash(`${runId} ${vantageId}`),
    vantageId,
    operatorClass: i === 0 ? "built_in" : "operator",
    outcome: outcomes[i],
  })),
  verdict: value,
  reason,
});

export interface Recorded {
  seq: number;
  at: string;
  kind: LedgerEntry["kind"];
  summary: string;
  actor?: LedgerActor;
  /** The name that the statement is about. Absent for one about the organisation. */
  about?: string;
  predicate: Record<string, unknown> & { event: string };
}

const git = { recipe: { id: "http.path_exposed", version: 1 }, params: { scheme: "https", port: 443, path: "/.git/config", expectStatus: [200], matcher: { id: "git-config" } } };
const ofCase = (caseId: string) => ({ caseId, fingerprint: pseudoHash(`fingerprint ${caseId}`) });

const recorded: readonly Recorded[] = [
  {
    seq: 2121,
    at: "2026-12-24T07:39:30Z",
    kind: "ownership-proof",
    summary: "Proof of example.com renewed",
    about: "example.com",
    predicate: {
      event: "renewed",
      domain: "example.com",
      method: "dns_txt",
      challengeDigest: pseudoHash("example.com"),
      verdict: verdict("019b4610-0be7-7938-8d82-d2cc18de7cb5", "ownership", "exposed", "quorum", ["exposed", "exposed", "exposed"]),
      validUntil: "2027-03-24T07:39:30Z",
    },
  },
  {
    seq: 2112,
    at: "2026-12-24T07:02:30Z",
    kind: "case-event",
    summary: "Case opened for api.example.org",
    actor: person(asha),
    about: "api.example.org",
    predicate: { event: "created", ...ofCase("019b49e3-0a01-75a1-816f-db7b943ac64d"), to: "new", source: "manual", severity: "medium", ...git },
  },
  {
    seq: 2111,
    at: "2026-12-24T07:00:12Z",
    kind: "ownership-proof",
    summary: "Proof of example.net failed",
    about: "example.net",
    predicate: {
      event: "failed",
      domain: "example.net",
      method: "dns_txt",
      challengeDigest: pseudoHash("example.net"),
      verdict: verdict("019b4ae2-61ca-7702-83a7-d07729d22abf", "ownership", "not_exposed", "quorum", ["not_exposed", "not_exposed", "not_exposed"]),
    },
  },
  {
    seq: 2104,
    at: "2026-12-24T06:52:00Z",
    kind: "ownership-proof",
    summary: "Challenge issued for example.org",
    actor: person(daniel),
    about: "example.org",
    predicate: { event: "issued", domain: "example.org", method: "dns_txt", challengeDigest: pseudoHash("example.org") },
  },
  {
    seq: 2101,
    at: "2026-12-23T21:00:12Z",
    kind: "case-event",
    summary: "Verification run for shop.example.com could not tell",
    about: "shop.example.com",
    predicate: {
      event: "verification_run",
      ...ofCase(verifyingCase),
      verdict: verdict("019b4bf9-8c40-7eb2-8f01-a5bdc4d41b9e", "verify_fix", "inconclusive", "insufficient_results", ["not_exposed", "inconclusive", "inconclusive"]),
      cleanStreak: 2,
    },
  },
  {
    seq: 1990,
    at: "2026-12-22T08:30:20Z",
    kind: "case-event",
    summary: "Fix claimed for shop.example.com",
    actor: person(asha),
    about: "shop.example.com",
    predicate: {
      event: "fix_claimed",
      ...ofCase(verifyingCase),
      from: "confirmed",
      to: "verifying",
      policySnapshot: { m: 2, n: 3, k: 3, minIntervalSeconds: 172_800, windowSeconds: 604_800 },
    },
  },
  {
    seq: 1846,
    at: "2026-12-18T09:31:12Z",
    kind: "case-event",
    summary: "Exposure on shop.example.com reproduced",
    about: "shop.example.com",
    predicate: {
      event: "reproduction_verdict",
      ...ofCase(verifyingCase),
      from: "new",
      to: "confirmed",
      verdict: verdict("019b4d8a-d2ca-71ae-8518-d890767f84ba", "reproduce", "exposed", "quorum", ["exposed", "exposed", "not_exposed"]),
    },
  },
  {
    seq: 1823,
    at: "2026-12-17T13:30:12Z",
    kind: "case-event",
    summary: "Case for ftp.example.com closed as verified",
    about: "ftp.example.com",
    predicate: {
      event: "closed_verified",
      ...ofCase(closedCase),
      from: "verifying",
      to: "closed_verified",
      closure: {
        policy: { m: 2, n: 3, k: 3, minIntervalSeconds: 172_800 },
        reproducedBy: { seq: 1722 },
        runs: [{ seq: 1761 }, { seq: 1784 }, { seq: 1822 }],
        firstCleanAt: "2026-12-15T13:30:07Z",
        lastCleanAt: "2026-12-17T13:30:07Z",
      },
      nextRecheckDueAt: "2026-12-18T13:30:12Z",
    },
  },
  {
    seq: 1500,
    at: "2026-12-01T10:00:00Z",
    kind: "policy-event",
    summary: "Policy set: quorum 2 of 3; 3 clean runs over at least 2 d; verification window 7 d; re-check every 1 d; ownership proofs valid for 90 d; four eyes on; days to close: critical 7, high 14, medium 30, low 90",
    actor: person(daniel),
    predicate: { event: "policy_set", policy: policyInForce },
  },
  {
    seq: 1409,
    at: "2026-12-01T09:20:00Z",
    kind: "key-event",
    summary: `Ledger key replaced; from the next entry on the key is ${currentKey.fingerprint}`,
    actor: person(daniel),
    predicate: { event: "ledger_key_rotated", key: { fingerprint: currentKey.fingerprint.slice(8), publicKey: currentKey.publicKey, role: "ledger" } },
  },
  {
    seq: 3,
    at: "2025-11-03T08:20:00Z",
    kind: "key-event",
    summary: `Vantage point enrolled with key ed25519:${pseudoHash("frankfurt")}`,
    predicate: {
      event: "vantage_enrolled",
      key: { fingerprint: pseudoHash("frankfurt"), publicKey: publicKey("frankfurt"), role: "vantage", vantageId: frankfurt, operatorClass: "operator" },
    },
  },
  {
    seq: 1,
    at: "2025-11-03T08:12:00Z",
    kind: "key-event",
    summary: `Ledger opened with key ${oldKey.fingerprint}`,
    predicate: { event: "genesis", key: { fingerprint: oldKey.fingerprint.slice(8), publicKey: oldKey.publicKey, role: "ledger" } },
  },
];

const hashOf = (seq: number) => (seq === 0 ? "0".repeat(64) : pseudoHash(`entry ${String(seq)}`));

/** An entry with its statement and envelope, signed by one key, or by the key that signed at that number here. */
export function detailOf(
  { seq, at, kind, summary, about, predicate, actor = system }: Recorded,
  signingKey: LedgerKey = seq >= currentKey.activeFromSeq ? currentKey : oldKey,
): LedgerEntryDetail {
  const statement = {
    _type: "https://in-toto.io/Statement/v1",
    subject: [{ name: about ?? `org:${organization}`, digest: { sha256: pseudoHash(about ?? organization) } }],
    predicateType: `https://github.com/Mohith-c7/quittance/attestation/${kind}/v0.1`,
    predicate: { ledger: { orgId: organization, seq, prevEntryHash: hashOf(seq - 1) }, recordedAt: at, actor, ...predicate },
  };
  const signature = (key: LedgerKey) => ({ keyid: key.fingerprint.slice(8), sig: btoa(pseudoHash(`${String(seq)} ${key.fingerprint}`)) });
  const envelope = JSON.stringify({
    payloadType: "application/vnd.in-toto+json",
    payload: btoa(JSON.stringify(statement)),
    signatures: predicate.event === "ledger_key_rotated" ? [signature(oldKey), signature(currentKey)] : [signature(signingKey)],
  });
  return {
    seq,
    kind,
    event: predicate.event,
    summary,
    recordedAt: at,
    actor,
    entryHash: hashOf(seq),
    prevEntryHash: hashOf(seq - 1),
    envelopeDigest: pseudoHash(envelope),
    envelope: btoa(envelope),
    statement,
    signingKey,
  };
}

const details = new Map(recorded.map((entry): [number, LedgerEntryDetail] => [entry.seq, detailOf(entry)]));

export const ledgerEntry = (seq: number): LedgerEntryDetail | undefined => details.get(seq);

/** As the list has it: without the statement, the envelope and the key. */
const listed = ({ seq, kind, event, summary, recordedAt, actor, entryHash }: LedgerEntry): LedgerEntry => ({
  seq,
  kind,
  event,
  summary,
  recordedAt,
  actor,
  entryHash,
});

export const ledgerEntries: readonly LedgerEntry[] = [...details.values()].map(listed);

/** The list with the filters and the pages of the contract. */
export function listEntries(query: URLSearchParams, entries: readonly LedgerEntry[] = ledgerEntries): { items: LedgerEntry[]; nextCursor?: string } {
  const [kind, from, to] = ["kind", "from", "to"].map((name) => query.get(name));
  const found = entries.filter(
    (entry) =>
      (kind === null || entry.kind === kind) &&
      (from == null || Date.parse(entry.recordedAt) >= Date.parse(from)) &&
      (to == null || Date.parse(entry.recordedAt) < Date.parse(to)),
  );
  const start = Number(query.get("cursor") ?? 0);
  const end = start + Number(query.get("limit") ?? 50);
  return { items: found.slice(start, end).map(listed), ...(end < found.length && { nextCursor: String(end) }) };
}

export const checkpoint: LedgerCheckpoint = {
  id: "019b4f00-0000-7000-8000-000000000001",
  seq: 2121,
  headHash: hashOf(2121),
  issuedAt: "2026-12-24T07:40:00Z",
  signingKey: currentKey.fingerprint,
};
