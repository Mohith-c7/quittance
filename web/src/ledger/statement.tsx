import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router";

import { findDomain } from "../api/assets";
import type { Outcome } from "../api/cases";
import type { LedgerEntryDetail, Policy } from "../api/ledger";
import { hasStrings, isRecord } from "../api/client";
import { evidenceAnchor } from "../cases/RunLink";
import { countOf, eventReasons, purposes, quorumText, ruleText, sourceNames } from "../cases/words";
import { useDomainsKey } from "../domains/data";
import { rulesOf } from "../policy/words";
import { usePermission, useSession } from "../session/session";
import { visible } from "../ui/bidi";
import { caseStates } from "../ui/CaseState";
import { Digest, shorten } from "../ui/Copy";
import { Fact, Facts } from "../ui/Facts";
import { OutcomeMark, outcomes, SingleVantagePoint, undecidedText } from "../ui/Outcome";
import { severities } from "../ui/Severity";
import { Time } from "../ui/Time";
import { VantageLink } from "../vantages/VantageLink";
import { classNames } from "../vantages/words";
import { useVantageNames } from "./actors";
import { EntryLink } from "./EntryLink";

/*
 * The signed statement of an entry as labels and values. The contract gives it as JSON of any shape, so each value is looked
 * at before it is believed. What this version does not know, or what has another shape than it expects, is shown as it was
 * signed: nothing of a statement is left out. So whoever shows the members of a value names them to `Others`, which shows
 * the rest.
 */

type Members = Record<string, unknown>;

const text = (value: unknown) => (typeof value === "string" ? value : undefined);
const number = (value: unknown) => (typeof value === "number" ? value : undefined);
const known = <T,>(words: Readonly<Record<string, T>>, value: unknown): T | undefined =>
  typeof value === "string" && Object.hasOwn(words, value) ? words[value] : undefined;

const raw = (value: unknown) => <span className="q-mono wrap-anywhere">{visible(typeof value === "string" ? value : JSON.stringify(value))}</span>;

/** The members of a value that are not shown in words. */
function Others({ of, except }: { of: Members; except: readonly string[] }) {
  const others = Object.entries(of).filter(([name]) => !except.includes(name));
  return others.map(([name, value]) => (
    <span key={name} className="block text-body-s text-text-subtle">
      {visible(name)}: {raw(value)}
    </span>
  ));
}

const time = (value: unknown) => {
  const at = text(value);
  return at !== undefined && !Number.isNaN(Date.parse(at)) ? <Time value={at} seconds /> : undefined;
};
const digest = (label: string, prefix = "") => (value: unknown) => {
  const hash = text(value);
  return hash === undefined ? undefined : <Digest label={label} value={prefix + hash} />;
};
const stateOf = (value: unknown) => known<{ label: string }>(caseStates, value)?.label;
const seqOf = (value: unknown) => (isRecord(value) ? number(value["seq"]) : undefined);

interface Shown {
  label: string;
  /** Undefined for a value of another shape than this expects. */
  show: (value: unknown, all: Members) => ReactNode | undefined;
}

/** The members that evidence-spec.md, section 4, defines, with the words of the interface. */
const members: Readonly<Record<string, Shown>> = {
  caseId: { label: "Case", show: (value) => (text(value) === undefined ? undefined : <CaseLink id={value as string} />) },
  fingerprint: { label: "Case fingerprint", show: digest("fingerprint of the case") },
  from: { label: "Old state", show: stateOf },
  to: { label: "New state", show: stateOf },
  source: { label: "Source", show: (value) => known(sourceNames, value) },
  severity: { label: "Severity", show: (value) => known<{ label: string }>(severities, value)?.label },
  reason: { label: "Reason", show: (value) => known(eventReasons, value) },
  recipe: {
    label: "Recipe",
    show: (value) =>
      hasStrings(value, "id") && typeof value["version"] === "number" ? (
        <>
          <span className="q-mono">
            {visible(String(value["id"]))} v{value["version"]}
          </span>
          <Others of={value} except={["id", "version"]} />
        </>
      ) : undefined,
  },
  params: { label: "Parameters", show: raw },
  cleanStreak: { label: "Clean runs", show: (value) => number(value) },
  nextRecheckDueAt: { label: "Next check until", show: time },
  expiresAt: { label: "Ends", show: time },
  justification: { label: "Justification", show: (value) => (text(value) === undefined ? undefined : <bdi>{visible(value as string)}</bdi>) },
  policySnapshot: {
    label: "Closing rule",
    show: (value) => {
      if (!isRecord(value)) return undefined;
      const [m, n, k, minIntervalSeconds, windowSeconds] = ["m", "n", "k", "minIntervalSeconds", "windowSeconds"].map((name) => number(value[name]));
      if (m === undefined || n === undefined || k === undefined || minIntervalSeconds === undefined || windowSeconds === undefined) return undefined;
      return (
        <>
          {ruleText({ m, n, k, minIntervalSeconds, windowSeconds })}
          {n === 1 && <Alone />}
          <Others of={value} except={["m", "n", "k", "minIntervalSeconds", "windowSeconds"]} />
        </>
      );
    },
  },
  closure: { label: "Closure", show: (value) => closureOf(value) },
  verdict: { label: "Verdict", show: (value, all) => verdictOf(value, all) },
  domain: { label: "Domain", show: (value) => (text(value) === undefined ? undefined : <DomainLink name={value as string} />) },
  method: { label: "Method", show: (value) => (value === "dns_txt" ? "A TXT record in the DNS" : undefined) },
  challengeDigest: { label: "Record digest", show: digest("digest of the record value") },
  validUntil: { label: "Valid until", show: time },
  key: { label: "Key", show: (value) => keyOf(value) },
  policy: { label: "Policy", show: (value) => policyOf(value) },
};

const has = (value: unknown, expected: Members) =>
  isRecord(value) && Object.keys(value).length === Object.keys(expected).length && Object.entries(expected).every(([name, member]) => value[name] === member);

/** Whether the head of the panel, or the part about the chain, says exactly this already. */
function isTold(name: string, value: unknown, { seq, event, recordedAt, actor, prevEntryHash }: LedgerEntryDetail, orgId: string | undefined): boolean {
  switch (name) {
    case "event":
      return value === event;
    case "recordedAt":
      return typeof value === "string" && Date.parse(value) === Date.parse(recordedAt);
    case "actor":
      return has(value, { type: actor.type, id: actor.id, authMethod: actor.authMethod });
    case "ledger":
      return has(value, { orgId, seq, prevEntryHash });
    default:
      return false;
  }
}

export function StatementFacts({ entry }: { entry: LedgerEntryDetail }) {
  const { predicate, subject, ...rest } = entry.statement;
  const orgId = useSession().activeOrganization?.id;
  const subjects = Array.isArray(subject) ? (subject as unknown[]) : [];
  // More than one, or another shape, is nothing that this version knows.
  const about = subjects.length === 1 && isRecord(subjects[0]) ? text(subjects[0]["name"]) : undefined;
  return (
    <Facts inPanel>
      <Fact label="About">
        {about === undefined ? raw(subject) : about.startsWith("org:") ? "This organisation" : <span className="q-mono wrap-anywhere">{visible(about)}</span>}
      </Fact>
      {isRecord(predicate) ? (
        Object.entries(predicate)
          .filter(([name, value]) => !isTold(name, value, entry, orgId))
          .map(([name, value]) => {
            // A name can be anything, also one that every object has, such as "constructor".
            const shown = known(members, name);
            const content = shown?.show(value, predicate);
            return (
              <Fact key={name} label={shown?.label ?? visible(name)}>
                {content ?? raw(value)}
              </Fact>
            );
          })
      ) : (
        <Fact label="Content">{raw(predicate)}</Fact>
      )}
      {Object.entries(rest)
        .filter(([name]) => name !== "_type" && name !== "predicateType")
        .map(([name, value]) => (
          <Fact key={`statement ${name}`} label={visible(name)}>
            {raw(value)}
          </Fact>
        ))}
    </Facts>
  );
}

const Alone = () => (
  <span className="mt-1 block">
    <SingleVantagePoint />
  </span>
);

function CaseLink({ id }: { id: string }) {
  return usePermission("case.read") ? (
    <Link to={`/cases/${id}`} className={linkStyle}>
      Open the case
    </Link>
  ) : (
    <Digest label="case ID" value={id} />
  );
}

const linkStyle = "q-link max-md:-my-3 max-md:inline-flex max-md:min-h-11 max-md:items-center";

/** The ledger names a domain, and the page of a domain has an id. A domain that was removed has none. */
function useDomainId(name: string | undefined): string | undefined {
  const { data } = useQuery({
    queryKey: useDomainsKey("named", name),
    queryFn: ({ signal }) => findDomain(name ?? "", signal),
    enabled: usePermission("domain.read") && name !== undefined,
  });
  return data?.id;
}

function DomainLink({ name }: { name: string }) {
  const id = useDomainId(name);
  return id === undefined ? (
    name
  ) : (
    <Link to={`/domains/${id}`} className={linkStyle}>
      {name}
    </Link>
  );
}

/** Leads to the evidence of a run, on the page of its case or its domain. */
function RunLinkOf({ runId, caseId, domain }: { runId: string; caseId: string | undefined; domain: string | undefined }) {
  const canReadCase = usePermission("case.read");
  const domainId = useDomainId(domain);
  const page = caseId !== undefined ? (canReadCase ? `/cases/${caseId}` : undefined) : domainId === undefined ? undefined : `/domains/${domainId}`;
  return page === undefined ? (
    <>
      Run <Digest label="run ID" value={runId} />
    </>
  ) : (
    <Link to={`${page}?run=${runId}#${evidenceAnchor}`} className={linkStyle}>
      See the run
    </Link>
  );
}

const isOutcome = (value: unknown): value is Outcome => typeof value === "string" && Object.hasOwn(outcomes, value);

function verdictOf(value: unknown, all: Members): ReactNode | undefined {
  if (!hasStrings(value, "runId", "purpose") || !isOutcome(value["verdict"]) || !isRecord(value["policy"])) return undefined;
  const { runId, purpose, verdict, policy, observations, reason, eligibleVantages } = value;
  const [m, n] = [number((policy as Members)["m"]), number((policy as Members)["n"])];
  if (m === undefined || n === undefined || !Array.isArray(observations)) return undefined;
  const refs = observations as unknown[];
  const proof = purpose === "ownership";
  const count = (outcome: Outcome) => refs.filter((ref) => isRecord(ref) && ref["outcome"] === outcome).length;
  const agreeing = count(verdict === "inconclusive" ? "exposed" : verdict);
  const available = number(eligibleVantages);
  // A reason in words is only for the verdict that it belongs to. Every other one is among the rest, as it was signed.
  const why =
    verdict !== "inconclusive"
      ? reason === "quorum" && "Enough vantage points agree."
      : reason === "split"
        ? proof
          ? "The vantage points disagree."
          : `${undecidedText(reason, { count: agreeing, total: refs.length, needed: m })}.`
        : reason === "insufficient_results"
          ? `${undecidedText(reason, { count: count("exposed") + count("not_exposed"), total: refs.length, needed: m })}.`
          : reason === "insufficient_vantages" && available !== undefined && `${undecidedText(reason, { count: available, total: refs.length, needed: m })}.`;
  return (
    <div className="grid justify-items-start gap-1.5">
      <OutcomeMark outcome={verdict} proof={proof}>
        , {agreeing} of {refs.length}
        {verdict === "inconclusive" && " saw it"}
      </OutcomeMark>
      {n === 1 && <SingleVantagePoint />}
      <span className="text-body-s text-text-subtle">
        {known(purposes, purpose) ?? visible(String(purpose))}. {quorumText({ m, n })}.
        {why !== false && ` ${why}`}
        {available !== undefined && reason !== "insufficient_vantages" && ` ${countOf(available, "vantage point was", "vantage points were")} available.`}
        <Others of={policy} except={["m", "n"]} />
      </span>
      <ul className="grid gap-1 text-body-s">
        {refs.map((ref, i) => (
          <li key={i}>
            <ObservationRef value={ref} proof={proof} />
          </li>
        ))}
      </ul>
      <RunLinkOf runId={String(runId)} caseId={text(all["caseId"])} domain={proof ? text(all["domain"]) : undefined} />
      <div>
        <Others
          of={value}
          except={[
            ...["runId", "purpose", "verdict", "policy", "observations"],
            ...(why === false ? [] : ["reason"]),
            ...(available === undefined ? [] : ["eligibleVantages"]),
          ]}
        />
      </div>
    </div>
  );
}

function ObservationRef({ value, proof }: { value: unknown; proof: boolean }) {
  const names = useVantageNames();
  if (!hasStrings(value, "vantageId", "envelopeDigest") || !isOutcome(value["outcome"])) return raw(value);
  const id = String(value["vantageId"]);
  const name = names(id);
  const operatorClass = known(classNames, value["operatorClass"]);
  return (
    <OutcomeMark outcome={value["outcome"]} proof={proof}>
      , <VantageLink id={id} name={name ?? `vantage point ${shorten(id)}`} inSentence />{" "}
      <Digest label={`envelope digest of ${name ?? id}`} value={String(value["envelopeDigest"])} />
      {operatorClass !== undefined && ` ${operatorClass}`}
      <Others of={value} except={["vantageId", "envelopeDigest", "outcome", ...(operatorClass === undefined ? [] : ["operatorClass"])]} />
    </OutcomeMark>
  );
}

function closureOf(value: unknown): ReactNode | undefined {
  if (!hasStrings(value, "firstCleanAt", "lastCleanAt") || !Array.isArray(value["runs"]) || !isRecord(value["policy"])) return undefined;
  const runs = value["runs"] as unknown[];
  const entries = runs.map(seqOf);
  const reproducedBy = seqOf(value["reproducedBy"]);
  if (reproducedBy === undefined || entries.some((seq) => seq === undefined)) return undefined;
  const policy = value["policy"] as Members;
  const [m, n, k, minIntervalSeconds] = ["m", "n", "k", "minIntervalSeconds"].map((name) => number(policy[name]));
  const rule = m === undefined || n === undefined || k === undefined || minIntervalSeconds === undefined ? undefined : ruleText({ m, n, k, minIntervalSeconds });
  return (
    <div className="grid gap-1">
      <span>
        Reproduced by <EntryLink entry={reproducedBy} inSentence />
      </span>
      <span className="flex flex-wrap gap-x-2">
        Clean runs{" "}
        {entries.map((seq) => (
          <span key={seq}>
            <EntryLink entry={seq as number} inSentence />{" "}
          </span>
        ))}
      </span>
      <span className="text-body-s text-text-subtle">
        First <Time value={String(value["firstCleanAt"])} seconds />, last <Time value={String(value["lastCleanAt"])} seconds />
      </span>
      {rule !== undefined && <span className="text-body-s text-text-subtle">Under the rule: {rule}</span>}
      {n === 1 && <Alone />}
      <div>
        <Others of={policy} except={rule === undefined ? [] : ["m", "n", "k", "minIntervalSeconds"]} />
        {[value["reproducedBy"], ...runs].map((ref, i) => (
          <Others key={i} of={ref as Members} except={["seq"]} />
        ))}
        <Others of={value} except={["policy", "reproducedBy", "runs", "firstCleanAt", "lastCleanAt"]} />
      </div>
    </div>
  );
}

function keyOf(value: unknown): ReactNode | undefined {
  if (!hasStrings(value, "fingerprint", "role")) return undefined;
  const { fingerprint, role, vantageId, publicKey } = value;
  if (role !== "ledger" && role !== "vantage") return undefined;
  const operatorClass = known(classNames, value["operatorClass"]);
  return (
    <div className="grid justify-items-start gap-0.5">
      <Digest label="key fingerprint" value={`ed25519:${String(fingerprint)}`} />
      <span className="text-body-s text-text-subtle">
        {role === "ledger" ? "Signs this ledger" : "Signs the observations of a vantage point"}
        {operatorClass !== undefined && `. ${operatorClass}`}
      </span>
      {typeof vantageId === "string" && <VantageOf id={vantageId} />}
      {typeof publicKey === "string" && (
        <span className="text-body-s text-text-subtle">
          Public key <Digest label="public key" value={publicKey} />
        </span>
      )}
      <Others
        of={value}
        except={[
          ...["fingerprint", "role"],
          ...(operatorClass === undefined ? [] : ["operatorClass"]),
          ...(typeof vantageId === "string" ? ["vantageId"] : []),
          ...(typeof publicKey === "string" ? ["publicKey"] : []),
        ]}
      />
    </div>
  );
}

function VantageOf({ id }: { id: string }) {
  const name = useVantageNames()(id);
  return name === undefined ? (
    <Digest label="vantage point ID" value={id} />
  ) : (
    <span>
      <VantageLink id={id} name={name} inSentence />
    </span>
  );
}

const policyNumbers = [
  "quorumM",
  "quorumN",
  "closureK",
  "closureMinIntervalSeconds",
  "verificationWindowSeconds",
  "recheckIntervalSeconds",
  "proofValiditySeconds",
];

function policyOf(value: unknown): ReactNode | undefined {
  if (!isRecord(value) || policyNumbers.some((name) => typeof value[name] !== "number") || typeof value["fourEyes"] !== "boolean") return undefined;
  const days = value["slaDays"];
  const severitiesWithDays = ["critical", "high", "medium", "low"];
  if (!isRecord(days) || severitiesWithDays.some((name) => typeof days[name] !== "number")) return undefined;
  return (
    <>
      <ul className="grid gap-1">
        {rulesOf(value as unknown as Policy).flatMap(({ sentences }) => sentences.map((sentence) => <li key={sentence}>{sentence}</li>))}
      </ul>
      <Others of={days} except={severitiesWithDays} />
      <Others of={value} except={[...policyNumbers, "fourEyes", "slaDays"]} />
    </>
  );
}
