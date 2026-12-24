import type { DomainCheck, DomainCheckResult, NameServerAnswer, ProofState } from "../api/assets";
import type { Quorum } from "../api/cases";
import { countWord, formatCount } from "../ui/clock";
import { undecidedText } from "../ui/Outcome";

/* The words for domains and their proofs (DESIGN.md, 5.3 and 7.3). The API answers with codes and numbers. */

export const proofStates: Record<ProofState, string> = {
  not_proven: "Not proven",
  proven: "Proven",
  failing: "Failing",
  expired: "Expired",
};

/** What one name server said to one vantage point. */
export const serverAnswers: Record<NameServerAnswer["result"], string> = {
  match: "Record found",
  no_match: "Answered without it",
  alias: "An alias, which does not count",
  not_authoritative: "Does not know the domain",
  no_answer: "No answer",
};

/** Such as "Another value", where a record is there and does not match. */
export const answerText = ({ result, txtRecords }: NameServerAnswer) =>
  result === "no_match" && txtRecords > 0 ? "Another value" : serverAnswers[result];

export type ObservedDomainResult = Extract<DomainCheckResult, { state: "observed" }>;

const distinct = (names: readonly string[]) => [...new Set(names)];

/** The names of the name servers that a check has asked, in the order in which they were found. */
export const serversOf = (results: readonly DomainCheckResult[]) =>
  distinct(results.flatMap((result) => (result.state === "observed" ? result.nameServers.map(({ name }) => name) : [])));

/** Why a vantage point saw what it saw. The same code has other words for a proof than for an exposure. */
export function proofReason({ outcomeReason, nameServers }: Pick<ObservedDomainResult, "outcomeReason" | "nameServers">): string {
  const count = distinct(nameServers.map(({ name }) => name)).length;
  switch (outcomeReason) {
    case "value_published":
      return count === 1 ? "The only server has it" : count === 2 ? "Both servers agree" : "All servers agree";
    case "value_absent":
      return "No server has it";
    case "authoritative_disagreement":
      return "The name servers disagree";
    case "resolver_failure":
      return count === 0 ? "No name server found" : "No name server answered";
    default:
      return "The vantage point had an error";
  }
}

const mustAgree = ({ m, n }: Quorum) => (n === 1 ? "One vantage point decides alone." : `${countWord(m, "None")} must agree.`);

const saw = (results: readonly DomainCheckResult[], outcome: ObservedDomainResult["outcome"]) =>
  results.filter((result) => result.state === "observed" && result.outcome === outcome).length;

/** "1 of 3 saw the record. Two must agree." */
export function verdictText({ summary, results }: DomainCheck): string {
  const total = String(results.length);
  const count =
    summary.verdict === "not_exposed"
      ? `${String(saw(results, "not_exposed"))} of ${total} found no record.`
      : `${String(saw(results, "exposed"))} of ${total} saw the record.`;
  return `${count} ${mustAgree(summary.policy)}`;
}

export const checkTitles = {
  exposed: "Last check saw the record",
  not_exposed: "Last check did not find the record",
  inconclusive: "Last check could not tell",
};

export interface Advice {
  /** What is wrong, or that nothing is. */
  what: string;
  /** What to do about it. */
  todo: string;
  /** Whether the vantage points are at fault and not the DNS. */
  aboutVantages?: true;
}

const list = (names: readonly string[]) => new Intl.ListFormat("en-GB").format(names);
const does = (names: readonly string[], one: string, several: string) => (names.length === 1 ? one : several);

/**
 * Whether no vantage point has got as far as asking about the domain: none gave a result, or each had an error of its own.
 * Then nothing is known about the DNS, and an empty list of name servers does not mean that there are none.
 */
export const nobodyLooked = (results: readonly DomainCheckResult[]) =>
  results.every((result) => result.state !== "observed" || (result.outcomeReason === "vantage_error" && result.nameServers.length === 0));

/** One sentence on what the last check found, and one on what to do. */
export function adviceFor({ summary, results }: DomainCheck, recordName: string): Advice {
  const answers = results.flatMap((result) => (result.state === "observed" ? result.nameServers : []));
  const names = (is: (answer: NameServerAnswer) => boolean) => distinct(answers.filter(is).map(({ name }) => name));
  const having = names(({ result }) => result === "match");
  const without = names(({ result }) => result === "no_match" || result === "alias");

  if (summary.verdict === "exposed") {
    return without.length === 0
      ? { what: "The record is in place.", todo: "Keep it there. It is checked again every day." }
      : {
          what: `The record is in place, but not every vantage point gets it from ${list(without)}.`,
          todo: "Make sure that all name servers have the same records.",
        };
  }
  if (summary.reason === "insufficient_vantages") {
    return {
      what: `${undecidedText(summary.reason, { count: results.length, total: results.length, needed: summary.policy.m })}.`,
      todo: "This says nothing about your DNS, so there is nothing to change there.",
      aboutVantages: true,
    };
  }
  if (nobodyLooked(results)) {
    return {
      what: "No vantage point gave a result.",
      todo: "This says nothing about your DNS, so there is nothing to change there. Check again, and look at the vantage points if that does not help.",
      aboutVantages: true,
    };
  }
  if (names(({ result }) => result === "alias").length > 0 && having.length === 0) {
    return {
      what: `${recordName} is an alias, and an alias does not count.`,
      todo: "Remove the CNAME record with this name and create the TXT record in its place.",
    };
  }
  if (having.length > 0 && without.length > 0) {
    const lagging = without.filter((name) => !having.includes(name));
    // A server that gives both answers is several machines, and the change has not reached all of them.
    const late = lagging.length > 0 ? lagging : without;
    const right = having.filter((name) => !late.includes(name));
    return {
      what: `${list(late)} ${does(late, "does", "do")} not serve the record ${lagging.length > 0 ? "yet" : "everywhere yet"}.`,
      todo: `${right.length === 0 ? "The value is correct" : `The value on ${list(right)} is correct`}, so there is nothing to change. Wait until ${list(late)} ${does(late, "has", "have")} the same records, then check again.`,
    };
  }
  if (having.length > 0) {
    return {
      what: "The record is there, but too few vantage points got an answer.",
      todo: "There is nothing to change in the record. Make sure that your name servers answer from everywhere, then check again.",
    };
  }
  if (names(({ result, txtRecords }) => result === "no_match" && txtRecords > 0).length > 0) {
    return {
      what: "There is a TXT record with this name, but its value is another one.",
      todo: "Copy the value again and compare it letter by letter. Capitals matter.",
    };
  }
  const strangers = names(({ result }) => result === "not_authoritative");
  if (strangers.length > 0 && without.length === 0) {
    return {
      what: `${list(strangers)} ${does(strangers, "does", "do")} not know the domain, although the DNS names ${does(strangers, "it", "them")} as its name ${does(strangers, "server", "servers")}.`,
      todo: "Correct the name servers of the domain at your registrar or DNS provider, then check again.",
    };
  }
  if (without.length > 0) {
    return {
      what: "No name server has the record.",
      todo: "Create it as shown above. If you have done so, make sure that the change was published and not only saved, then check again.",
    };
  }
  return answers.length === 0
    ? {
        what: "No name server of the domain was found.",
        todo: "Make sure that the domain is registered and has name servers, then check again.",
      }
    : {
        what: "No name server of the domain answered.",
        todo: "Make sure that they answer questions from the internet, then check again. There is nothing to change in the record.",
      };
}

/** For whoever manages the DNS and has never heard of Quittance. */
export const instructions = (domain: string, record: { type: string; name: string; value: string }) =>
  `Please add this DNS record so that Quittance can check hosts under ${domain}. Type: ${record.type}. Name: ${record.name}. Value: ${record.value}. TTL: any. Please keep the record afterwards, because it is checked again every day. It is no secret and gives no access to anything.`;

export const casesText = (n: number) => `${formatCount(n)} ${n === 1 ? "case" : "cases"}`;

/** The cases of a domain whose checks are stopped. */
export const stoppedCases = (domainId: string) => `/cases?view=all&domain=${domainId}&blocked=true`;
