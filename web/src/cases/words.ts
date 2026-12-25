import type {
  Actor,
  Case,
  Check,
  ClosingRule,
  ConcludedRun,
  EvidenceLimit,
  FindingSource,
  Mapping,
  NextActor,
  NextStep,
  Quorum,
  RejectionReason,
  Run,
  RunPurpose,
  TimelineEntry,
  UnverifiableCause,
} from "../api/cases";
import type { Role } from "../api/client";
import { roleLabels } from "../session/roles";
import { isolated } from "../ui/bidi";
import { countWord, formatClock, formatDay, formatHours, formatSpan, formatWait } from "../ui/clock";
import { shorten } from "../ui/Copy";
import { undecidedText } from "../ui/Outcome";

/* The API answers with codes, numbers and times (ADR 0012, decision 4). The words for cases are here. */

const ordinals = ["First", "Second", "Third", "Fourth", "Fifth", "Sixth", "Seventh", "Eighth", "Ninth", "Tenth"];

/** "Second fix", and "Fix 11" where words end. */
export function nth(n: number, noun: string): string {
  const word = ordinals[n - 1];
  return word === undefined ? `${noun.charAt(0).toUpperCase()}${noun.slice(1)} ${String(n)}` : `${word} ${noun}`;
}

/** "Two vantage points" at the beginning of a sentence. */
export function countOf(n: number, one: string, several = `${one}s`): string {
  return `${countWord(n)} ${n === 1 ? one : several}`;
}

const lower = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);

/** The words of a finding, for any place beside other words. Its source can leave the title empty. */
export function titleOf({ title }: { title: string }): string {
  const text = isolated(title);
  return text === "" ? "Finding without a title" : text;
}

export const sourceNames: Record<FindingSource, string> = { nuclei: "nuclei import", manual: "entered by hand" };

const actorKinds = { user: "Person", api_key: "API key", vantage: "Vantage point" };

/**
 * Who did something. An admin chooses the names, so a key says that it is one, and a person who is called like the system
 * or like a key says that too. An actor without a name is never taken for the system.
 */
export function actorName({ type, id, name = "" }: Actor): string {
  if (type === "system") return "Quittance";
  const known = isolated(name);
  if (known.trim() === "") return `${actorKinds[type]} ${shorten(id)}`;
  const mistakable = type === "api_key" || (type === "user" && /^\s*(quittance\s*$|api key\b)/i.test(known));
  return mistakable ? `${actorKinds[type]} ${known}` : known;
}

// ---------- what is checked ----------

const usualPorts = { https: 443, http: 80 };

/** The place that is checked, as a person would type it. */
export function targetOf(check: Check): string {
  switch (check.recipe) {
    case "http.path_exposed": {
      const { scheme, port, path } = check.params;
      return `${scheme}://${check.target}${port === usualPorts[scheme] ? "" : `:${String(port)}`}${path}`;
    }
    case "tcp.port_open":
    case "tls.certificate":
      return `${check.target}:${String(check.params.port)}`;
    case "dns.dangling_cname":
    case "ownership.dns_txt":
      return check.target;
  }
}

export function targetOfCase({ mapping, hostname }: Case): string {
  return mapping.verifiable ? targetOf(mapping.check) : hostname;
}

export const recipeOf = ({ recipe, version }: Check) => `${recipe} v${String(version)}`;

export const defectNames = {
  expired: "expired",
  name_mismatch: "issued for another name",
  not_yet_valid: "not valid yet",
  untrusted_chain: "not trusted",
};

/** The parameters under which the recipe ran, as the ledger has them. */
export function parametersOf(check: Check): string {
  switch (check.recipe) {
    case "http.path_exposed": {
      const { path, expectStatus, matcher } = check.params;
      const rule = matcher.id === "custom" ? `contains “${isolated(matcher.pattern)}”` : `rule ${matcher.id}`;
      return `${path}, expect ${expectStatus.join(" or ")}, ${rule}`;
    }
    case "tcp.port_open":
      return `port ${String(check.params.port)}${controls(check.params.controlPorts)}`;
    case "tls.certificate":
      return `port ${String(check.params.port)}, defects ${check.params.defects.join(", ")}`;
    case "dns.dangling_cname":
      return "none";
    case "ownership.dns_txt":
      return check.params.expected;
  }
}

const controls = (ports: readonly number[]) => (ports.length === 0 ? "" : `, control ports ${ports.join(" and ")}`);

/** What a run does and when it says Exposed, in a sentence or two. */
export function methodOf(check: Check): string {
  switch (check.recipe) {
    case "http.path_exposed": {
      const { matcher, expectStatus } = check.params;
      const content = matcher.id === "custom" ? `contains “${isolated(matcher.pattern)}”` : `matches the rule ${matcher.id}`;
      return `Each vantage point asks for ${targetOf(check)} without signing in. It is exposed if the answer has status ${expectStatus.join(" or ")} and ${content}.`;
    }
    case "tcp.port_open":
      return `Each vantage point tries to connect to port ${String(check.params.port)} and sends nothing. It is exposed if the port accepts the connection. What answers behind it is not checked.`;
    case "tls.certificate":
      return `Each vantage point reads the certificate on port ${String(check.params.port)}. It is exposed if the certificate is ${check.params.defects.map((defect) => defectNames[defect]).join(", or ")}.`;
    case "dns.dangling_cname":
      return "Each vantage point follows the alias of the host name. It is exposed if the alias leads to something that does not exist. Nobody tries whether a stranger could take it.";
    case "ownership.dns_txt":
      return "Each vantage point asks the name servers of the domain for the record.";
  }
}

export const causes: Record<UnverifiableCause, string> = {
  declared_unverifiable: "Whoever added the finding said that no recipe can check it.",
  no_mapping: "No recipe checks what this template reports.",
  no_port: "The finding names no port to check.",
  path_too_long: "The path of the finding is longer than a recipe accepts.",
  path_mismatch: "The path of the finding is not one that the recipe for this template checks.",
  path_parameters_required: "The finding depends on path parameters, which are not stored.",
  query_required: "The finding depends on the query of the address, which is not stored.",
  unknown_matcher: "No recipe knows what this template looks for.",
  refused_by_recipe: "The recipe refuses the parameters of the finding.",
  recipe_not_offered: "A recipe for this exists, but this version of Quittance does not run it yet.",
};

export function mappingText(mapping: Mapping): string {
  return mapping.verifiable ? `Mapped to ${recipeOf(mapping.check)}` : "No recipe can check it";
}

// ---------- policies ----------

export const quorumText = ({ m, n }: Quorum) => `${String(m)} of ${String(n)} must agree`;

const days = (seconds: number) =>
  seconds % 86_400 === 0
    ? `${String(seconds / 86_400)} ${seconds === 86_400 ? "day" : "days"}`
    : formatHours(seconds * 1000);

const cleanRuns = (n: number) => `${String(n)} clean ${n === 1 ? "run" : "runs"}`;

/** "2 of 3 agree, 3 clean runs, over at least 48 h, within 7 days". A signed closure does not repeat the last part. */
export function ruleText({ m, n, k, minIntervalSeconds, windowSeconds }: Omit<ClosingRule, "windowSeconds"> & Partial<ClosingRule>): string {
  const over = minIntervalSeconds === 0 ? "" : `, over at least ${formatSpan(minIntervalSeconds * 1000)}`;
  const within = windowSeconds === undefined ? "" : `, within ${days(windowSeconds)}`;
  return `${String(m)} of ${String(n)} agree, ${cleanRuns(k)}${over}${within}`;
}

// ---------- runs ----------

export const purposes: Record<RunPurpose, string> = {
  ownership: "Prove the domain",
  reproduce: "Reproduce the claim",
  verify_fix: "Verify the fix",
  regression: "Watch the closed case",
};

/** What the run is for, with the attempt where that says something. */
export function purposeOf({ purpose, attempt }: Run): string {
  if (attempt === undefined || (attempt === 1 && purpose !== "verify_fix")) return purposes[purpose];
  return `${purposes[purpose]}, ${lower(nth(attempt, "attempt"))}`;
}

/** The name above the columns of an attempt. */
export function attemptName({ purpose, attempt = 1 }: Pick<Run, "purpose" | "attempt">, now?: "current" | "closed"): string {
  if (purpose === "verify_fix") {
    const name = nth(attempt, "fix");
    return now === undefined ? name : `${name}, ${now === "current" ? "being verified" : "verified"}`;
  }
  if (purpose === "regression") return attempt === 1 ? "On watch" : `On watch, ${lower(nth(attempt, "time"))}`;
  return attempt === 1 ? "Reproduction" : nth(attempt, "reproduction");
}

export interface Tally {
  exposed: number;
  not_exposed: number;
  inconclusive: number;
  /** Vantage points that got a job, those without a result included. */
  total: number;
}

export function tallyOf({ results }: Pick<ConcludedRun, "results">): Tally {
  const tally: Tally = { exposed: 0, not_exposed: 0, inconclusive: 0, total: results.length };
  for (const result of results) if (result.state === "observed") tally[result.outcome]++;
  return tally;
}

/** How many vantage points saw what the verdict says; for one that could not tell, how many saw the exposure. */
export const agreeing = (verdict: ConcludedRun["verdict"], tally: Tally) =>
  tally[verdict === "inconclusive" ? "exposed" : verdict];

/** The last run in a row of the list, beside one icon for each vantage point. */
export function runSummary(run: ConcludedRun): string {
  const tally = tallyOf(run);
  const of = `of ${String(tally.total)}`;
  if (run.verdict === "exposed") return `${String(tally.exposed)} ${of} exposed`;
  if (run.verdict === "not_exposed") return `${String(tally.not_exposed)} ${of} not exposed`;
  if (run.reason === "insufficient_vantages") return "Too few vantage points";
  if (tally.exposed > 0) return `Split, ${String(tally.exposed)} ${of}`;
  if (tally.not_exposed > 0) return `${String(tally.not_exposed)} ${of} not exposed`;
  return "Could not tell";
}

/** Why a run could not tell, with the numbers that belong to the reason. */
export function undecided({ reason, policy, eligibleVantages, results }: ConcludedRun): string {
  const { exposed, not_exposed, total } = tallyOf({ results });
  const count = { split: exposed, insufficient_vantages: eligibleVantages }[reason as string] ?? exposed + not_exposed;
  return undecidedText(reason, { count, total, needed: policy.m });
}

// ---------- the next step ----------

export const groupNames: Record<NextActor, string> = {
  you: "Your move",
  check: "Waiting for a check",
  other: "Waiting for someone else",
  nobody: "No next step",
};

export const actionNames = {
  start_work: "Start work",
  withdraw_work: "Withdraw work",
  claim_fix: "Claim fix",
  check_again: "Check again",
};

export const claimLabel = ({ fixAttempts }: Pick<Case, "fixAttempts">) =>
  fixAttempts > 0 ? "Claim fix again" : "Claim fix";

/** "09:00" today, and the date with it on every other day. */
export function whenText(time: string, now: Date): string {
  const at = new Date(time);
  const day = formatDay(at, now);
  return day === formatDay(now, now) ? formatClock(at) : `${day}, ${formatClock(at)}`;
}

const roleOrder: readonly Role[] = ["viewer", "analyst", "approver", "admin"];

/** The least powerful of the roles, which stands for all of them. */
export function leastRole(roles: readonly Role[]): string {
  const role = roleOrder.find((candidate) => roles.includes(candidate)) ?? "admin";
  return `${/^a/.test(role) ? "an" : "a"} ${roleLabels[role].toLowerCase()}`;
}

/** Where a step is done that is no act on the case itself. */
export function placeOf({ nextStep, block, domainId }: Case): string | undefined {
  if (nextStep.actor !== "you") return undefined;
  if (nextStep.move === "add_vantage_point") return "/vantage-points";
  if (nextStep.move !== "prove_domain") return undefined;
  const id = domainId ?? block?.ownership.domainId;
  return id === undefined ? "/domains" : `/domains/${id}`;
}

/** What a row waits for, where it has no action to offer. */
export function waitText({ nextStep, block, lastRun, hostname }: Case, now: Date): string {
  switch (nextStep.actor) {
    case "you":
      return nextStep.move === "prove_domain" ? `Prove ${block?.ownership.domain ?? hostname}` : "Add a vantage point";
    case "check": {
      if (nextStep.running) return "Check under way";
      if (nextStep.at === undefined) return "Check planned";
      if (new Date(nextStep.at) <= now) return "Check due";
      const retry = nextStep.purpose === "reproduce" && lastRun !== undefined;
      return `${retry ? "Retry" : "Check"} ${atText(nextStep.at, now)}`;
    }
    case "other": {
      const does = {
        claim_fix: "fixes it",
        check_again: "checks again",
        prove_domain: "proves the domain",
        add_vantage_point: "adds a vantage point",
      }[nextStep.move];
      return `${otherName(nextStep)} ${does}`;
    }
    case "nobody":
      return nextStep.reason === "no_recipe" ? "No recipe checks it" : "Nothing to do";
  }
}

/** "at 09:00", or "on 27 Dec, 09:00". */
export function atText(time: string, now: Date): string {
  const text = whenText(time, now);
  return `${text.includes(",") ? "on" : "at"} ${text}`;
}

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

export function otherName(step: Extract<NextStep, { actor: "other" }>): string {
  if (step.who === "person") return actorName(step.person);
  return step.who === "operator" ? "An operator" : capital(leastRole(step.roles));
}

// ---------- what the evidence cannot show ----------

export const limits: Record<EvidenceLimit, string> = {
  single_vantage_point: "One vantage point decided alone. Nothing confirms or contradicts what it saw.",
  vantage_points_of_installation: "All vantage points belong to this installation. No outside party took part.",
  refused_may_be_public_elsewhere: "“Access denied” means refused from that vantage point. The path may still be public elsewhere.",
  filtered_may_be_open_elsewhere: "“No answer, path works” holds for that vantage point. The port may still be reachable from elsewhere.",
  port_only: "Only the port was checked. What the claim says about the service behind it is not confirmed.",
  takeover_not_tested: "Nobody tried whether a stranger could take over what the alias leads to.",
  alias_may_be_hidden: "“No alias” can also come from a DNS provider that answers with addresses in place of the alias.",
  no_check: "No recipe checks this claim, so nothing here confirms or refutes it.",
  relaxed_network_rules: "Observations were made with the network rules for development, not with those for production.",
  times_from_signer: "Times are stated by the machine that signed them.",
  people_attested_by_server: "People sign nothing themselves. The server states who acted.",
};

export const rejections: Record<RejectionReason, string> = {
  invalid_json: "Not valid JSON",
  not_a_match: "Not a match, so there is nothing to claim",
  missing_target: "No target",
  invalid_hostname: "Not a valid host name",
  ip_target_not_supported: "The target is an IP address, which cannot be proven to be yours",
  outside_organisation_domains: "The host name is under none of your domains",
  hostname_quota_exceeded: "The quota of host names is used up",
  line_too_long: "The line is longer than 64 KiB",
};

// ---------- the signed record ----------

export interface EntryText {
  /** What happened, in bold. */
  what: string;
  /** Goes on after it. */
  rest: string;
  detail: string;
}

const agreed = (agreeing: number, total: number) => `${String(agreeing)} of ${String(total)} agreed`;

/** "1 exposed, 2 could not tell" */
function outcomeCounts({ exposed, not_exposed, inconclusive }: Omit<Tally, "total">): string {
  return [
    exposed > 0 && `${String(exposed)} exposed`,
    not_exposed > 0 && `${String(not_exposed)} not exposed`,
    inconclusive > 0 && `${String(inconclusive)} could not tell`,
  ]
    .filter((part) => part !== false)
    .join(", ");
}

/** Why a state changed, or why checks stopped and went on. The ledger and the record of a case say the same. */
export const eventReasons: Record<NonNullable<TimelineEntry["reason"]>, string> = {
  new_finding: "Another finding reports the same",
  work_started: "Somebody started work",
  work_withdrawn: "The work was withdrawn",
  still_exposed: "A quorum still saw the exposure",
  verification_stalled: "Too few clean runs came together within the policy",
  no_ownership_proof: "The proof of the domain does not hold",
  ownership_proof_restored: "The proof of the domain holds again",
};

/**
 * The entry that says when the case is checked next. Every older one names a check that has been made since, and after the
 * case was opened again, or while its checks are stopped, none of them comes true. The entries are the newest first.
 */
export function entryWithNextCheck({ state, block }: Pick<Case, "state" | "block">, entries: readonly TimelineEntry[]): number | undefined {
  if (state !== "closed_verified" || block !== undefined) return undefined;
  return entries.find(({ nextRecheckAt }) => nextRecheckAt !== undefined)?.entry;
}

/**
 * One entry of the ledger in a sentence and a line of detail. The change of state is not in it. `withNextCheck` is the
 * entry whose next check is still to come.
 */
export function entryText(entry: TimelineEntry, mapping: Mapping, now: Date, withNextCheck: number | undefined): EntryText {
  const { event, run, reason, rule, source, severity, nextRecheckAt, from, to } = entry;
  const who = actorName(entry.actor);
  const outcomes = run?.outcomes ?? { exposed: 0, not_exposed: 0, inconclusive: 0 };
  const total = outcomes.exposed + outcomes.not_exposed + outcomes.inconclusive;
  const next = nextRecheckAt === undefined || entry.entry !== withNextCheck || new Date(nextRecheckAt) <= now ? "" : `Next check ${atText(nextRecheckAt, now)}.`;
  const received = source === "nuclei" ? "from a nuclei import" : "entered by hand";
  const reported = `${severity === undefined ? "" : `Reported severity ${severity}. `}Added by ${who}.`;
  const couldNotTell = (detail: string): EntryText => ({
    what: "Could not tell:",
    rest: total === 0 ? "no vantage point had a result" : outcomeCounts(outcomes),
    detail,
  });
  switch (event) {
    case "created":
      return { what: source === "nuclei" ? "Claim received" : "Claim", rest: received, detail: `${reported} ${mappingText(mapping)}.` };
    case "finding_added":
      return { what: "Another finding joined,", rest: received, detail: reported };
    case "reproduction_verdict":
      if (run?.verdict === "exposed") return { what: "Reproduced,", rest: agreed(outcomes.exposed, total), detail: "" };
      if (run?.verdict === "not_exposed") {
        return { what: "Not reproduced,", rest: agreed(outcomes.not_exposed, total), detail: "A quorum looked and did not see it." };
      }
      return couldNotTell(from === to ? "The case stayed New." : "");
    case "fix_claimed":
      return {
        what: `${who} claimed the fix.`,
        rest: "",
        detail: rule === undefined ? "" : `Policy fixed for this attempt: ${ruleText(rule)}`,
      };
    case "verification_run": {
      const streak = run?.cleanStreak ?? 0;
      if (run?.verdict === "exposed") {
        return { what: "Still exposed,", rest: agreed(outcomes.exposed, total), detail: "Clean runs are back to 0." };
      }
      if (run?.verdict === "not_exposed") {
        return { what: `${nth(streak, "clean run")},`, rest: agreed(outcomes.not_exposed, total), detail: "" };
      }
      return couldNotTell(
        outcomes.exposed > 0 ? "It was still seen, so clean runs are back to 0." : `Not counted. Clean runs stay at ${String(streak)}.`,
      );
    }
    case "closed_verified":
      return { what: "Closed as verified.", rest: "", detail: `${rule === undefined ? "" : `${capital(ruleText(rule))}. `}${next}`.trim() };
    case "recheck_clean":
      return { what: "Still not exposed,", rest: agreed(outcomes.not_exposed, total), detail: next };
    case "regression":
      return { what: "Exposed again,", rest: agreed(outcomes.exposed, total), detail: "The case is open again." };
    case "watch_suspended":
      return { what: "Checks stopped.", rest: "", detail: `${eventReasons.no_ownership_proof}.` };
    case "watch_resumed":
      return { what: "Checks go on.", rest: "", detail: `${eventReasons.ownership_proof_restored}.` };
    case "state_changed":
      switch (reason) {
        case "work_started":
          return { what: `${who} started work.`, rest: "", detail: "" };
        case "work_withdrawn":
          return { what: `${who} withdrew the work.`, rest: "", detail: "" };
        case "still_exposed":
          return { what: "The fix did not work.", rest: "", detail: `${eventReasons.still_exposed}.` };
        case "verification_stalled":
          return { what: "The attempt ran out of time.", rest: "", detail: `${eventReasons.verification_stalled}.` };
        case "new_finding":
          return { what: "A new finding asks for another check.", rest: "", detail: "" };
        default:
          return { what: "The state changed.", rest: "", detail: "" };
      }
  }
}

/** "in 1 h 20 m", "in under a minute", or nothing once the time has come. */
export function fromNow(time: string, now: Date): string {
  const left = new Date(time).getTime() - now.getTime();
  return left > 0 ? `in ${formatWait(left)}` : "";
}
