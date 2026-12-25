import { Link, useLocation } from "react-router";

import type { Case, CaseDetail, ConcludedRun, TimelineEntry } from "../api/cases";
import { EntryLink } from "../ledger/EntryLink";
import { ChainBand, ChainRow, type Chain, type ChainLink, type LinkState } from "../ui/Chain";
import { formatSpan } from "../ui/clock";
import {
  ActionIcon,
  ClosedVerifiedIcon,
  ClosureIcon,
  CouldNotTellIcon,
  ExposedIcon,
  KeyIcon,
  NewIcon,
  NotExposedIcon,
  PlannedIcon,
  VerifyingIcon,
} from "../ui/icons";
import { VerdictMarks } from "../ui/Outcome";
import { Time } from "../ui/Time";
import { actorName, agreeing, nth, sourceNames, tallyOf } from "./words";

type ServerLink = Case["chain"][number];

function stateOf({ state }: ServerLink, { verification }: Case): LinkState {
  switch (state) {
    case "counting":
      return verification === undefined ? "in_progress" : { clean: verification.cleanRuns, needed: verification.rule.k };
    case "closed_verified":
      return "proven";
    case "undecided":
      return "unsure";
    case "not_reached":
      return "todo";
    default:
      return state;
  }
}

/** The chain of a case in a row of the list or in the panel. */
export function CaseChain({ of, large = false }: { of: Case; large?: boolean }) {
  // The contract promises all six, in this order.
  const chain = of.chain.map((link) => stateOf(link, of)) as unknown as Chain;
  return <ChainRow chain={chain} holding={of.chain.map(({ holds }) => holds)} large={large} />;
}

/** Where an entry of the record is on the page of its case. */
export const entryAnchor = (entry: number) => `entry-${String(entry)}`;

/** The number of a ledger entry. It leads to the entry on this page, or else to the ledger. */
export function EntryNumber({ entry, here, inSentence = false }: { entry: number; here: boolean; /** As for EntryLink. */ inSentence?: boolean }) {
  const { search } = useLocation();
  if (!here) return <EntryLink entry={entry} inSentence={inSentence} />;
  return (
    <Link
      to={{ search, hash: entryAnchor(entry) }}
      replace
      className={`q-link q-mono max-md:-my-3 max-md:inline-flex max-md:min-h-11 max-md:min-w-11 max-md:items-center ${inSentence ? "" : "q-link--alone"}`}
    >
      #{entry}
    </Link>
  );
}

/** "2 of 3 agreed", from the run, or from its entry if the run is not on the page. */
function agreedText(run: ConcludedRun | undefined, entry: TimelineEntry | undefined): string {
  const verdict = run?.verdict ?? entry?.run?.verdict;
  if (verdict === undefined) return "at quorum";
  const { exposed, not_exposed, inconclusive } = entry?.run?.outcomes ?? { exposed: 0, not_exposed: 0, inconclusive: 0 };
  const tally = run === undefined ? { exposed, not_exposed, inconclusive, total: exposed + not_exposed + inconclusive } : tallyOf(run);
  return `${String(agreeing(verdict, tally))} of ${String(tally.total)} agreed`;
}

/** What the link Reproduction shows in its ring: what was seen, or that nobody has looked yet. */
const reproductionIcon = {
  exposed: ExposedIcon,
  recorded: NotExposedIcon,
  undecided: CouldNotTellIcon,
} as const;

/** The chain at the head of the page of a case: how far it holds, and by what. */
export function CaseChainBand({ detail }: { detail: CaseDetail }) {
  const { case: c, ownership, runGroups, closure, timeline, limits } = detail;
  const runs = runGroups.flatMap((group) => group.runs).filter((run) => run.state === "concluded");
  const entries = new Map(timeline.items.map((entry) => [entry.entry, entry]));

  /** Whether one of the runs with these entries had relaxed network rules. For a run that is not here, the case says it. */
  const relaxedIn = (numbers: readonly number[]) =>
    numbers.some((entry) => {
      const run = runs.find((candidate) => candidate.entry === entry);
      return run === undefined ? limits.includes("relaxed_network_rules") : run.netguard === "relaxed";
    });
  const closureMarks = closure !== undefined && <VerdictMarks single={closure.rule.n === 1} relaxed={relaxedIn(closure.runEntries)} />;

  const linkOf = (name: ServerLink["link"]) => c.chain.find((candidate) => candidate.link === name);
  const link = (name: ServerLink["link"], title: string, Icon: ChainLink["Icon"], words: Words): ChainLink => {
    const found = linkOf(name);
    if (found === undefined) return { title, state: "todo", Icon, fact: "Not reached" };
    return {
      title,
      state: stateOf(found, c),
      holds: found.holds,
      Icon,
      ...(found.entry !== undefined && { entry: <EntryNumber entry={found.entry} here={entries.has(found.entry)} /> }),
      ...words(found),
    };
  };

  const reproduction = linkOf("reproduction")?.state ?? "not_reached";
  const ReproductionIcon = reproduction in reproductionIcon ? reproductionIcon[reproduction as keyof typeof reproductionIcon] : PlannedIcon;
  return (
    <ChainBand
      label="From claim to verified closure"
      links={[
        link("claim", "Claim", NewIcon, ({ at }) => ({
          fact: c.sources.map((source) => sourceNames[source]).join(", "),
          detail: at !== undefined && <Time value={at} />,
        })),
        link("ownership", "Ownership", KeyIcon, () =>
          ownership.checksAllowed
            ? {
                fact: `${ownership.domain} proven by DNS`,
                detail: ownership.validUntil !== undefined && (
                  <>
                    Valid to <Time value={ownership.validUntil} dayOnly />
                  </>
                ),
              }
            : { fact: `${ownership.domain} not proven`, detail: "No check runs without it" },
        ),
        link("reproduction", "Reproduction", ReproductionIcon, (found) => {
          const run = runs.find(({ entry }) => entry === found.entry);
          const agreed = agreedText(run, found.entry === undefined ? undefined : entries.get(found.entry));
          const policy = run?.policy ?? (found.entry === undefined ? undefined : entries.get(found.entry)?.run?.policy);
          const when = (
            <>
              {found.at !== undefined && <Time value={found.at} />}
              <VerdictMarks single={policy?.n === 1} relaxed={found.entry !== undefined && relaxedIn([found.entry])} />
            </>
          );
          switch (found.state) {
            case "exposed":
              return { fact: `Exposed, ${agreed}`, detail: when };
            case "recorded":
              return { fact: `Not exposed, ${agreed}`, detail: when };
            case "undecided":
              return { fact: "Could not tell", detail: when };
            case "in_progress":
              return c.nextStep.actor === "check" && !c.nextStep.running
                ? { fact: "Check planned", detail: c.nextStep.at !== undefined && <Time value={c.nextStep.at} /> }
                : { fact: "Check under way", detail: "The claim is being tested" };
            default:
              return c.mapping.verifiable
                ? { fact: "Not checked yet", detail: "A quorum has to see it" }
                : { fact: "No recipe", detail: "Nothing can check the claim" };
          }
        }),
        link("action", "Action", ActionIcon, (found) => {
          const by = found.entry === undefined ? undefined : entries.get(found.entry);
          const when = found.at !== undefined && <Time value={found.at} />;
          if (found.state === "in_progress") return { fact: workText(by), detail: when };
          if (found.state !== "recorded") return c.fixAttempts === 0 ? { fact: "None yet" } : { fact: "No new fix claimed", detail: lastAttempt(c) };
          const claim = runGroups.findLast((group) => group.claim !== undefined)?.claim;
          return {
            fact: claim === undefined ? "Fix claimed" : `Fix claimed by ${actorName(claim.actor)}`,
            detail: (
              <>
                {when}
                {c.fixAttempts > 1 && `, ${nth(c.fixAttempts, "attempt").toLowerCase()}`}
              </>
            ),
          };
        }),
        link("verification", "Verification", VerifyingIcon, (found) => {
          const { verification } = c;
          if (verification !== undefined) {
            const { cleanRuns, rule, nextRunAt, attempt } = verification;
            const ofAttempt = runs.filter((run) => run.purpose === "verify_fix" && run.attempt === attempt);
            const { nextStep } = c;
            return {
              fact: cleanRuns === 0 ? "No clean run yet" : `${String(cleanRuns)} of ${String(rule.k)} clean runs`,
              detail: (
                <>
                  {c.block !== undefined ? (
                    "Checks are stopped"
                  ) : nextStep.actor === "check" && nextStep.running ? (
                    "Check under way"
                  ) : nextRunAt === undefined ? (
                    "No check is planned"
                  ) : (
                    <>
                      Next check <Time value={nextRunAt} />
                    </>
                  )}
                  <VerdictMarks single={rule.n === 1} relaxed={ofAttempt.some(({ netguard }) => netguard === "relaxed")} />
                </>
              ),
            };
          }
          if (closure !== undefined && found.state === "recorded") {
            const span = new Date(closure.lastCleanAt).getTime() - new Date(closure.firstCleanAt).getTime();
            return {
              fact: `${String(closure.runEntries.length)} clean ${closure.runEntries.length === 1 ? "run" : "runs"}`,
              detail: (
                <>
                  {span >= 1000 && <>Over {formatSpan(span)}</>}
                  {closureMarks}
                </>
              ),
            };
          }
          return { fact: c.fixAttempts === 0 ? "Not started" : "Not started again", detail: "Begins when a fix is claimed" };
        }),
        link("closure", "Closure", c.state === "closed_verified" ? ClosedVerifiedIcon : ClosureIcon, (found) =>
          found.state === "closed_verified"
            ? {
                fact: "Closed, verified",
                detail: (
                  <>
                    {found.at !== undefined && <Time value={found.at} />}
                    {closureMarks}
                  </>
                ),
              }
            : { fact: "Not closed", detail: c.state === "unverifiable" ? undefined : "Stays on watch after closing" },
        ),
      ]}
    />
  );
}

type Words = (found: ServerLink) => Pick<ChainLink, "fact" | "detail">;

/** What became of the last claim, for a case that waits for another one. Nothing if something else has happened since. */
function lastAttempt({ stateChange: { event, reason } }: Case): string | undefined {
  switch (reason ?? event) {
    case "still_exposed":
      return "The last fix did not work";
    case "verification_stalled":
      return "The last attempt ran out of time";
    case "regression":
      return "The last fix did not last";
    default:
      return undefined;
  }
}

const workText = (entry: TimelineEntry | undefined) =>
  entry === undefined ? "Work has started" : `${actorName(entry.actor)} is working on it`;
