import type { Domain, DomainCheck, DomainDetail, Hostname, Vantage, VantageList } from "../../src/api/assets";
import type { Actor, Case, CaseDetail, ConcludedRun, CreateFindingRequest, Finding, Observation, Outcome, OutcomeReason, RunDetail, RunGroup, TimelineEntry } from "../../src/api/cases";
import type { LedgerEntry, LedgerEntryDetail, LedgerKey } from "../../src/api/ledger";
import { detailOf, listEntries, organizationPolicy, policyInForce, pseudoHash, verdict, type Recorded } from "../../src/test/ledger-answers";
import { CaseAnswers, example } from "../case-answers";
import { admin, ok, problem, type Reply } from "../serve";

/*
 * An invented server with a memory: one organisation from its first day to its first verified closure. It does what the
 * contract says for exactly this way and answers everything else with an error, so that the journey notices a request that
 * it did not expect. What the vantage points see is decided by the journey, and time passes when the journey says so.
 */

const id = (n: number) => `019d0000-0000-7000-8000-${String(n).padStart(12, "0")}`;
const hour = 3_600_000;
const iso = (time: number) => new Date(time).toISOString().replace(".000", "");

const domainId = id(1);
const caseId = id(2);
const person: Actor = { type: "user", id: admin.user.id, name: admin.user.displayName };
const system: Actor = { type: "system", id: "system" };

const key: LedgerKey = {
  fingerprint: `ed25519:${pseudoHash("the only key")}`,
  publicKey: btoa(pseudoHash("the only key").slice(0, 32)),
  activeFromSeq: 1,
  createdAt: "2026-12-14T08:00:00Z",
};

const rule = {
  m: policyInForce.quorumM,
  n: policyInForce.quorumN,
  k: policyInForce.closureK,
  minIntervalSeconds: policyInForce.closureMinIntervalSeconds,
  windowSeconds: policyInForce.verificationWindowSeconds,
};
const quorum = { m: rule.m, n: rule.n };

const vantages: Vantage[] = example<VantageList>("vantages-list")
  .items.slice(0, 3)
  .map((v) => ({ ...v, state: "reporting", enrolledAt: "2026-12-14T08:05:00Z", checks24h: { total: 0, undecided: 0 }, addressFamilies: ["ipv4", "ipv6"] }));
const seenBy = vantages.map((v) => ({ id: v.id, name: v.name, class: v.class }));

type Seen = readonly [Outcome, OutcomeReason];

export class World {
  now = Date.parse("2026-12-15T08:00:00Z");
  /** Whether the name servers have the record, and whether the web server still shows the file. */
  recordOn: readonly string[] = [];
  exposed = true;
  readonly requests: string[] = [];

  private signedIn = false;
  private readonly entries: LedgerEntryDetail[] = [];
  private domain: DomainDetail | undefined;
  private checking = false;
  private finding: { request: CreateFindingRequest; record: Finding } | undefined;
  private readonly runs: ConcludedRun[] = [];
  private readonly evidence = new Map<string, RunDetail>();
  private readonly timeline: TimelineEntry[] = [];
  private claimedAt: number | undefined;
  private closedAt: number | undefined;

  constructor() {
    const opened = Date.parse(key.createdAt);
    this.record("key-event", "Ledger opened with its first key", system, undefined, { event: "genesis", key: { fingerprint: key.fingerprint.slice(8), publicKey: key.publicKey, role: "ledger" } }, opened);
    this.record("policy-event", "Policy set", system, undefined, { event: "policy_set", policy: policyInForce }, opened + 1000);
    for (const v of vantages) {
      const keyOf = { fingerprint: v.keyFingerprint.slice(8), publicKey: btoa(pseudoHash(v.name).slice(0, 32)), role: "vantage", vantageId: v.id, operatorClass: v.class };
      this.record("key-event", "Vantage point enrolled", system, undefined, { event: "vantage_enrolled", key: keyOf }, Date.parse(v.enrolledAt));
    }
  }

  private record(kind: LedgerEntry["kind"], summary: string, actor: Actor, about: string | undefined, predicate: Recorded["predicate"], at = this.now): number {
    const seq = this.entries.length + 1;
    const by = { type: actor.type, id: actor.id, authMethod: actor.type === "user" ? "session" : "none" } as const;
    this.entries.push(detailOf({ seq, at: iso(at), kind, summary, actor: by, predicate, ...(about !== undefined && { about }) }, key));
    return seq;
  }

  // ---------- the domain ----------

  private addDomain(name: string): DomainDetail {
    const value = `quittance-challenge=${pseudoHash(name).slice(0, 43)}`;
    const issuedEntry = this.record("ownership-proof", `Challenge issued for ${name}`, person, name, { event: "issued", domain: name, method: "dns_txt", challengeDigest: pseudoHash(value) });
    const domain: Domain = { id: domainId, name, proof: { state: "not_proven", checksAllowed: false }, hostnames: 0, blockedCases: 0, addedAt: iso(this.now) };
    this.domain = {
      domain,
      record: { type: "TXT", name: `_quittance-challenge.${name}`, value },
      issuedEntry,
      addedBy: person,
      nextCheckAt: iso(this.now + 900_000),
    };
    return this.domain;
  }

  /** The next question about the domain gets the result, as when the vantage points were quick. */
  private concludeCheck(): void {
    if (this.domain === undefined || !this.checking) return;
    this.checking = false;
    const { name } = this.domain.domain;
    const servers = [`ns1.${name}`, `ns2.${name}`];
    const having = servers.filter((server) => this.recordOn.includes(server)).length;
    const [outcome, reason]: Seen =
      having === servers.length ? ["exposed", "value_published"] : having === 0 ? ["not_exposed", "value_absent"] : ["inconclusive", "authoritative_disagreement"];
    const runId = id(100 + this.entries.length);
    const nameServers = servers.map((server, i) => {
      const found = this.recordOn.includes(server);
      return { name: server, address: `198.51.100.${String(i + 1)}`, result: found ? ("match" as const) : ("no_match" as const), txtRecords: found ? 1 : 0 };
    });
    const summary = { runId, checkedAt: iso(this.now), policy: quorum, verdict: outcome, reason: outcome === "inconclusive" ? ("insufficient_results" as const) : ("quorum" as const) };
    const check: DomainCheck = {
      summary,
      results: seenBy.map((vantage) => ({ vantage, state: "observed", outcome, outcomeReason: reason, nameServers })),
    };
    if (outcome === "exposed") {
      const validUntil = iso(this.now + policyInForce.proofValiditySeconds * 1000);
      const entry = this.record("ownership-proof", `Control of ${name} proven`, system, name, {
        event: "verified",
        domain: name,
        method: "dns_txt",
        challengeDigest: pseudoHash(this.domain.record.value),
        verdict: verdict(runId, "ownership", "exposed", "quorum", ["exposed", "exposed", "exposed"]),
        validUntil,
      });
      check.entry = entry;
      this.domain.domain.proof = { state: "proven", checksAllowed: true, validUntil, entry };
    }
    this.domain = { ...this.domain, domain: { ...this.domain.domain, lastCheck: summary }, lastCheck: check, nextCheckAt: iso(this.now + 24 * hour) };
  }

  private domainAnswer(): DomainDetail | undefined {
    return this.domain && (this.checking ? { ...this.domain, runningCheck: { runId: id(99), startedAt: iso(this.now) } } : this.domain);
  }

  // ---------- the case ----------

  private get host(): string {
    return new URL(this.finding?.request.target ?? "https://nothing.invalid").hostname;
  }

  private get check(): Extract<RunDetail["check"], { recipe: "http.path_exposed" }> {
    return {
      recipe: "http.path_exposed",
      version: 1,
      target: this.host,
      params: { scheme: "https", port: 443, path: "/.git/config", expectStatus: [200], matcher: { id: "git-config", kind: "regex", pattern: "\\[(core|credentials)\\]" }, controlPorts: [80] },
    };
  }

  private get state(): Case["state"] {
    if (this.closedAt !== undefined) return "closed_verified";
    if (this.claimedAt !== undefined) return "verifying";
    return this.runs.length > 0 ? "confirmed" : "new";
  }

  private get cleanRuns(): ConcludedRun[] {
    return this.runs.filter((run) => run.purpose === "verify_fix");
  }

  /** When the next run is planned: right after the finding, soon after the claim, and then once a day. */
  get nextRunAt(): number {
    const last = this.cleanRuns.at(-1);
    if (last !== undefined) return Date.parse(last.createdAt) + 24 * hour;
    return (this.claimedAt ?? Date.parse(this.finding?.record.receivedAt ?? iso(this.now))) + 60_000;
  }

  /** Goes on to the next planned run, which the vantage points make at once. */
  letNextRunHappen(): void {
    if (this.finding === undefined || this.domain?.domain.proof.checksAllowed !== true) throw new Error("no run is planned");
    const createdAt = this.nextRunAt;
    const purpose = this.claimedAt === undefined ? "reproduce" : "verify_fix";
    this.now = createdAt + 12_000;
    const runId = id(200 + this.entries.length);
    const found: Outcome = this.exposed ? "exposed" : "not_exposed";
    const seen: readonly Seen[] = this.exposed
      ? [["exposed", "content_matched"], ["exposed", "content_matched"], ["not_exposed", "access_denied"]]
      : [["not_exposed", "not_found"], ["not_exposed", "not_found"], ["not_exposed", "access_denied"]];
    const entry = this.entries.length + 1;
    const streak = this.cleanRuns.length + 1;
    const run: ConcludedRun = {
      id: runId,
      purpose,
      attempt: 1,
      state: "concluded",
      createdAt: iso(createdAt),
      concludedAt: iso(this.now),
      policy: quorum,
      eligibleVantages: 3,
      verdict: found,
      reason: "quorum",
      applied: true,
      entry,
      ...(purpose === "verify_fix" && { cleanStreak: streak }),
      netguard: "enforced",
      results: seen.map(([outcome, outcomeReason], i) => ({ vantage: seenBy[i] as (typeof seenBy)[number], state: "observed", outcome, outcomeReason })),
    };
    const block = verdict(runId, purpose, found, "quorum", seen.map(([outcome]) => outcome) as [Outcome, Outcome, Outcome]);
    const about = { caseId, fingerprint: pseudoHash(this.host) };
    const told = {
      id: runId,
      policy: quorum,
      verdict: found,
      reason: "quorum" as const,
      outcomes: { exposed: seen.filter(([o]) => o === "exposed").length, not_exposed: seen.filter(([o]) => o === "not_exposed").length, inconclusive: 0 },
      ...(purpose === "verify_fix" && { cleanStreak: streak }),
    };
    if (purpose === "reproduce") {
      this.record("case-event", `Exposure on ${this.host} reproduced`, system, this.host, { event: "reproduction_verdict", ...about, from: "new", to: "confirmed", verdict: block });
      this.tell({ event: "reproduction_verdict", from: "new", to: "confirmed", run: told }, system);
    } else {
      this.record("case-event", `Clean verification run for ${this.host}`, system, this.host, { event: "verification_run", ...about, verdict: block, cleanStreak: streak });
      this.tell({ event: "verification_run", run: told }, system);
    }
    this.runs.push(run);
    this.evidence.set(runId, { caseId, check: this.check, run: { ...run, results: run.results.map((result, i) => (result.state === "observed" ? { ...result, observation: this.observation(runId, createdAt, i, result.outcomeReason) } : result)) } });
    if (purpose === "verify_fix" && this.mayClose()) this.close();
  }

  private observation(runId: string, createdAt: number, i: number, reason: OutcomeReason): Observation {
    const status = { content_matched: 200, not_found: 404, access_denied: 403 }[reason as "not_found"];
    const body = { length: 312, sha256: pseudoHash("body"), truncated: false, matched: true, matcherId: "git-config" };
    const [address, outcome] = ["203.0.113.20", status === 200 ? "exposed" : "not_exposed"] as const;
    return {
      id: `${runId.slice(0, -2)}9${String(i)}`,
      startedAt: iso(createdAt + 3000 + i * 1000),
      finishedAt: iso(createdAt + 5000 + i * 1000),
      control: { resolver: "192.0.2.53:53", resolved: true },
      facts: { addresses: [address], perAddress: [{ address, outcome, reason, http: { status, ...(status === 200 && { body }) } }] },
      netguard: "enforced",
      agentVersion: "v0.4.0",
      envelopeDigest: pseudoHash(`${runId} ${seenBy[i]?.id ?? ""}`),
      signature: "valid",
      keyFingerprint: vantages[i]?.keyFingerprint ?? "",
    };
  }

  private get firstCleanAt(): number {
    return Date.parse(this.cleanRuns[0]?.concludedAt ?? iso(this.now));
  }

  private mayClose(more = 0): boolean {
    const last = more === 0 ? this.now : this.nextRunAt + 12_000;
    return this.cleanRuns.length + more >= rule.k && last - this.firstCleanAt >= rule.minIntervalSeconds * 1000;
  }

  private close(): void {
    this.closedAt = this.now;
    const nextRecheckAt = iso(this.now + policyInForce.recheckIntervalSeconds * 1000);
    const runs = this.cleanRuns.map(({ entry }) => ({ seq: entry }));
    this.record("case-event", `Case for ${this.host} closed as verified`, system, this.host, {
      event: "closed_verified",
      caseId,
      fingerprint: pseudoHash(this.host),
      from: "verifying",
      to: "closed_verified",
      closure: { policy: { ...quorum, k: rule.k, minIntervalSeconds: rule.minIntervalSeconds }, reproducedBy: { seq: this.runs[0]?.entry }, runs, firstCleanAt: iso(this.firstCleanAt), lastCleanAt: iso(this.now) },
      nextRecheckDueAt: nextRecheckAt,
    });
    this.tell({ event: "closed_verified", from: "verifying", to: "closed_verified", rule, nextRecheckAt }, system);
  }

  /** The entry that was recorded last, as the page of the case tells it. */
  private tell(entry: Omit<TimelineEntry, "entry" | "at" | "actor" | "entryHash">, actor: Actor): void {
    const last = this.entries.at(-1);
    if (last === undefined) throw new Error("nothing was recorded");
    this.timeline.unshift({ ...entry, entry: last.seq, at: last.recordedAt, actor, entryHash: last.entryHash });
  }

  private addFinding(request: CreateFindingRequest): Reply {
    const { title, severity } = request;
    const host = new URL(request.target).hostname;
    const about = { caseId, fingerprint: pseudoHash(host) };
    const record: Finding = { id: id(3), source: "manual", title, severity, receivedAt: iso(this.now), receivedBy: person, entry: this.entries.length + 1 };
    this.finding = { request, record };
    const { recipe, version, params } = this.check;
    this.record("case-event", `Case opened for ${host}`, person, host, { event: "created", ...about, to: "new", source: "manual", severity, recipe: { id: recipe, version }, params });
    this.tell({ event: "created", to: "new", source: "manual", severity }, person);
    if (this.domain !== undefined) this.domain.domain.hostnames = 1;
    return ok({ finding: record, case: this.case }, 201);
  }

  private claim(): Reply {
    if (this.state !== "confirmed") return problem(409, "illegal_transition", "The case is not confirmed.");
    this.claimedAt = this.now;
    this.record("case-event", `Fix claimed for ${this.host}`, person, this.host, { event: "fix_claimed", caseId, fingerprint: pseudoHash(this.host), from: "confirmed", to: "verifying", policySnapshot: rule });
    this.tell({ event: "fix_claimed", from: "confirmed", to: "verifying", rule }, person);
    return ok(this.detail);
  }

  private entryOf(event: TimelineEntry["event"]): TimelineEntry | undefined {
    return this.timeline.find((entry) => entry.event === event);
  }

  private get case(): Case {
    const { state, finding, domain } = this;
    if (finding === undefined || domain === undefined) throw new Error("there is no case");
    const { title, severity } = finding.request;
    const changed = this.timeline.find((entry) => entry.to !== undefined);
    const last = this.runs.at(-1);
    const link = (name: Case["chain"][number]["link"], how: Case["chain"][number]["state"], entry?: { entry: number; at: string }): Case["chain"][number] => ({
      link: name,
      state: how,
      holds: ["recorded", "exposed", "closed_verified"].includes(how),
      ...(entry !== undefined && { entry: entry.entry, at: entry.at }),
    });
    const { proof } = domain.domain;
    const claimed = this.entryOf("fix_claimed");
    const planned = iso(this.closedAt === undefined ? this.nextRunAt : this.closedAt + policyInForce.recheckIntervalSeconds * 1000);
    const purpose = { new: "reproduce", verifying: "verify_fix", closed_verified: "regression" }[state as "new"];
    return {
      id: caseId,
      version: this.timeline[0]?.entry ?? 1,
      title,
      severity,
      state,
      stateChange: { entry: changed?.entry ?? 1, at: changed?.at ?? iso(this.now), event: changed?.event ?? "created", ...(changed?.run !== undefined && { runId: changed.run.id }) },
      hostname: this.host,
      domainId,
      sources: ["manual"],
      findings: 1,
      mapping: { verifiable: true, mappingVersion: 1, check: this.check },
      ...(state === "new" && { reproduceStatus: "retrying" }),
      ...((state === "confirmed" || state === "verifying") && { dueAt: iso(Date.parse(this.runs[0]?.concludedAt ?? "") + policyInForce.slaDays.high * 24 * hour) }),
      overdue: false,
      createdAt: finding.record.receivedAt,
      chain: [
        link("claim", "recorded", this.entryOf("created")),
        link("ownership", "recorded", { entry: proof.entry ?? 1, at: domain.domain.lastCheck?.checkedAt ?? "" }),
        link("reproduction", this.runs.length > 0 ? "exposed" : "not_reached", this.entryOf("reproduction_verdict")),
        link("action", claimed === undefined ? "not_reached" : "recorded", claimed),
        link("verification", state === "closed_verified" ? "recorded" : state === "verifying" ? "counting" : "not_reached", this.entryOf("verification_run")),
        link("closure", state === "closed_verified" ? "closed_verified" : "not_reached", this.entryOf("closed_verified")),
      ],
      ...(last !== undefined && { lastRun: last }),
      ...(state === "verifying" &&
        claimed !== undefined && {
          verification: {
            attempt: 1,
            claimEntry: claimed.entry,
            claimedAt: claimed.at,
            rule,
            cleanRuns: this.cleanRuns.length,
            ...(this.cleanRuns.length > 0 && { firstCleanAt: iso(this.firstCleanAt) }),
            nextRunAt: planned,
            closesIfNextIsClean: this.mayClose(1),
            endsAt: iso(Date.parse(claimed.at) + rule.windowSeconds * 1000),
          },
        }),
      fixAttempts: claimed === undefined ? 0 : 1,
      nextStep: state === "confirmed" ? { actor: "you", move: "claim_fix" } : { actor: "check", purpose: purpose as "reproduce", running: false, at: planned },
      actions: (["start_work", "withdraw_work", "claim_fix", "check_again"] as const).map((action) =>
        state === "confirmed" && (action === "start_work" || action === "claim_fix") ? { action, allowed: true } : { action, allowed: false, reason: "illegal_transition" },
      ),
    };
  }

  private get detail(): CaseDetail {
    const { state, finding, domain, runs } = this;
    if (finding === undefined || domain === undefined) throw new Error("there is no case");
    const { proof, name } = domain.domain;
    const claimed = this.entryOf("fix_claimed");
    const reproduced = this.entryOf("reproduction_verdict");
    const closed = this.entryOf("closed_verified");
    const change = (entry: TimelineEntry) => ({ entry: entry.entry, at: entry.at, event: entry.event, ...(entry.run !== undefined && { runId: entry.run.id }) });
    const groups: RunGroup[] = [];
    if (reproduced !== undefined) groups.push({ purpose: "reproduce", attempt: 1, end: change(reproduced), runs: runs.filter((run) => run.purpose === "reproduce") });
    if (claimed !== undefined) {
      groups.push({
        purpose: "verify_fix",
        attempt: 1,
        claim: { entry: claimed.entry, at: claimed.at, actor: person, rule, endsAt: iso(Date.parse(claimed.at) + rule.windowSeconds * 1000) },
        ...(closed !== undefined && { end: change(closed) }),
        runs: this.cleanRuns,
      });
    }
    return {
      case: this.case,
      fingerprint: pseudoHash(this.host),
      ownership: { domainId, domain: name, state: proof.state, checksAllowed: proof.checksAllowed, ...(proof.validUntil !== undefined && { validUntil: proof.validUntil }), ...(proof.entry !== undefined && { entry: proof.entry }) },
      findings: { items: [finding.record] },
      runGroups: groups,
      earlierRuns: 0,
      ...(state === "closed_verified" &&
        closed !== undefined && {
          closure: {
            entry: closed.entry,
            at: closed.at,
            rule,
            reproducedByEntry: reproduced?.entry ?? 1,
            runEntries: this.cleanRuns.map(({ entry }) => entry ?? 1),
            firstCleanAt: iso(this.firstCleanAt),
            lastCleanAt: closed.at,
          },
        }),
      limits: ["vantage_points_of_installation", ...(runs.length > 0 ? (["refused_may_be_public_elsewhere"] as const) : []), "times_from_signer", "people_attested_by_server"],
      timeline: { items: this.timeline },
    };
  }

  // ---------- the operations ----------

  answer(method: string, path: string, query: URLSearchParams, body: unknown): Reply {
    this.requests.push(`${method} ${path}`);
    const route = `${method} ${path}`;
    if (route === "POST /session") {
      this.signedIn = true;
      return ok(admin);
    }
    if (!this.signedIn) {
      if (route === "GET /setup/status") return ok({ setupNeeded: false });
      return problem(401, "unauthenticated", "Valid credentials are required.");
    }
    const { domain } = this;
    const list = new CaseAnswers(this.finding === undefined ? [] : [this.case]);
    const entry = /^\/ledger\/entries\/(\d+)$/.exec(path)?.[1];
    const run = /^\/runs\/(.+)$/.exec(path)?.[1];
    if (entry !== undefined || run !== undefined) {
      const found = entry === undefined ? this.evidence.get(run ?? "") : this.entries[Number(entry) - 1];
      return found === undefined ? problem(404, "not_found", "There is no such thing.") : ok(found);
    }
    switch (route) {
      case "GET /session":
        return ok(admin);
      case "GET /policy":
        return ok({ ...organizationPolicy, version: 2, changedAt: key.createdAt });
      case "GET /members":
        return ok({ items: [] });
      case "GET /api-keys":
        return ok({ items: [] });
      case "GET /vantages":
        return ok({ items: vantages.map((v) => ({ ...v, lastReportAt: iso(this.now - 8000) })), quorum: { ...quorum, available: 3 } });
      case "GET /cases":
        return ok(list.list(query));
      case "GET /cases/counts":
        return ok(list.counts(query));
      case "GET /ledger/entries":
        return ok(listEntries(query, this.entries.toReversed()));
      case "GET /ledger/keys":
        return ok({ items: [key] });
      case "GET /domains":
        return ok({ items: domain === undefined ? [] : [domain.domain] });
      case "POST /domains":
        return ok(this.addDomain((body as { name: string }).name), 201);
      case `GET /domains/${domainId}`: {
        const answer = structuredClone(this.domainAnswer());
        // The first question after the start sees the check under way, and the next one its result.
        this.concludeCheck();
        return answer === undefined ? problem(404, "not_found", "There is no such domain.") : ok(answer);
      }
      case `POST /domains/${domainId}/checks`:
        this.checking = true;
        return ok(this.domainAnswer(), 202);
      case `GET /domains/${domainId}/hostnames`: {
        const items: Hostname[] =
          this.finding === undefined
            ? []
            : [{ id: id(4), name: this.host, origin: "finding", addedBy: person, addedAt: this.finding.record.receivedAt, openCases: this.closedAt === undefined ? 1 : 0, ...(this.runs.length > 0 && { lastCheckedAt: this.runs.at(-1)?.concludedAt ?? "" }) }];
        return ok({ items });
      }
      case "POST /findings/preview": {
        const { proof, name } = domain?.domain ?? { proof: { state: "not_proven", checksAllowed: false }, name: "" };
        const { hostname } = new URL((body as CreateFindingRequest).target);
        if (!hostname.endsWith(name)) return ok({ acceptable: false, reason: "outside_organisation_domains" });
        return ok({ acceptable: true, hostname, newHostname: true, ownership: { domainId, domain: name, state: proof.state, checksAllowed: proof.checksAllowed }, mapping: { verifiable: true, mappingVersion: 1, check: { ...this.check, target: hostname } } });
      }
      case "POST /findings":
        return this.addFinding(body as CreateFindingRequest);
      case `GET /cases/${caseId}`:
        return this.finding === undefined ? problem(404, "not_found", "There is no such case.") : ok(this.detail);
      case `POST /cases/${caseId}/fix-claims`:
        return this.claim();
      default:
        return problem(404, "not_found", `The journey did not expect ${route}.`);
    }
  }
}
