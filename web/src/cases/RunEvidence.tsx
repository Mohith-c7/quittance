import { useQuery } from "@tanstack/react-query";
import { Fragment, type CSSProperties, type ReactNode } from "react";

import {
  getRun,
  type Check,
  type ConcludedRun,
  type Observation,
  type Run,
  type RunResult,
  type VerificationProgress,
} from "../api/cases";
import { useOrganizationKey } from "../session/session";
import { isolated } from "../ui/bidi";
import { Card } from "../ui/Card";
import { Digest } from "../ui/Copy";
import { Fact, Facts } from "../ui/Facts";
import { AlertIcon } from "../ui/icons";
import { Note } from "../ui/Notice";
import { OutcomeMark, outcomes, reasonText, type Outcome } from "../ui/Outcome";
import { ErrorState, Skeleton, useDelay } from "../ui/States";
import { formatClock } from "../ui/clock";
import { Time } from "../ui/Time";
import { disagrees } from "../ui/WitnessTable";
import { VantageLink } from "../vantages/VantageLink";
import { EntryNumber } from "./chain";
import { ObservedFacts } from "./ObservedFacts";
import { evidenceAnchor } from "./RunLink";
import { RunVerdict } from "./RunVerdict";
import { countOf, parametersOf, purposeOf, quorumText, recipeOf, tallyOf, targetOf, undecided } from "./words";

export function useRun(runId: string | undefined, running: boolean) {
  return useQuery({
    queryKey: useOrganizationKey("run", runId),
    queryFn: ({ signal }) => getRun(runId ?? "", signal),
    enabled: runId !== undefined,
    // A concluded run does not change, and its signatures were checked for the answer.
    staleTime: running ? 0 : 5 * 60_000,
    refetchInterval: running ? 5000 : false,
  });
}

interface RunEvidenceProps {
  /** What the page of the case knows already, so that the frame does not wait for the server. */
  known: Run | undefined;
  /** The clean runs that the attempt of this run needs, if it is known. */
  needed: number | undefined;
  query: ReturnType<typeof useRun>;
  /** The check of the case, which its runs repeat. Shown until the answer has that of the run itself. */
  checkOfCase: Check | undefined;
  isHere: (entry: number) => boolean;
  /** Takes the place of the evidence, for a run that does not belong to what the page is about. */
  instead?: ReactNode;
}

/** Everything that a run rests on (DESIGN.md, 6.6), one step away from its verdict. */
export function RunEvidence({ known, needed, query, checkOfCase, isHere, instead }: RunEvidenceProps) {
  const run = query.data?.run ?? known;
  const check = query.data?.check ?? checkOfCase;
  if (instead !== undefined) {
    return <Frame title={frameName}>{instead}</Frame>;
  }
  if (run === undefined) {
    return (
      <Frame title={frameName}>
        {query.isError ? (
          <ErrorState title="The evidence of this run could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
        ) : (
          <Waiting />
        )}
      </Frame>
    );
  }
  return (
    <Card
      anchor={evidenceAnchor}
      label={frameName}
      flush
      title={
        <>
          Evidence of the run, <Time value={run.createdAt} />
        </>
      }
      actions={
        run.state === "concluded" &&
        run.entry !== undefined && (
          <span className="q-text-s q-subtle">
            Entry <EntryNumber entry={run.entry} here={isHere(run.entry)} inSentence />
          </span>
        )
      }
      foot={
        <span>
          {run.purpose === "ownership"
            ? "The values of TXT records are never stored, only whether one of them matched."
            : "The response body is never stored."}
          {(check?.recipe === "http.path_exposed" || check?.recipe === "dns.dangling_cname") && " Only its length and digest are kept."}
        </span>
      }
    >
      <div className="q-card__body">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          {run.state === "concluded" ? <RunVerdict run={run} /> : <span className="q-strong">Under way</span>}
          <span className="q-subtle">{purposeOf(run)}</span>
        </div>
        <Note tone={toneOf(run)}>{meaning(run, needed)}</Note>
        <RunFacts check={check} run={run} loading={query.isPending} />
      </div>
      <Observations run={run} check={check} loading={query.isPending} />
      {query.isError && (
        <div className="border-t border-border">
          <ErrorState title="What the vantage points recorded could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
        </div>
      )}
    </Card>
  );
}

const frameName = "Evidence of the run";

const tones = { exposed: "exposed", not_exposed: "clear", inconclusive: "unsure" } as const;

/** Whether a proof is published is no observation of an exposure, so it has no colour. */
function toneOf(run: Run) {
  if (run.state === "running" || (run.purpose === "ownership" && run.verdict !== "inconclusive")) return "neutral";
  return tones[run.verdict];
}

/** The card while there is no run to show in it. */
function Frame({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card title={title} anchor={evidenceAnchor}>
      {children}
    </Card>
  );
}

function Waiting() {
  const slow = useDelay();
  return (
    <div role="status" className="grid min-h-40 content-start gap-4">
      <span className="sr-only">Loading the evidence of the run…</span>
      {slow && [0, 1, 2].map((i) => <Skeleton key={i} index={i} />)}
    </div>
  );
}

const names = (results: readonly RunResult[]) =>
  new Intl.ListFormat("en-GB").format(results.map((result) => isolated(result.vantage.name)));

/** What the run means for the case, in one or two sentences. */
export function meaning(run: Run, needed: number | undefined): ReactNode {
  if (run.state === "running") {
    const missing = run.results.filter(({ state }) => state === "waiting").length;
    return missing === 0
      ? "Every vantage point has answered. The verdict follows."
      : `${countOf(missing, "vantage point has", "vantage points have")} not answered yet. The verdict follows when all have, or when time runs out.`;
  }
  const effect = effectOf(run, needed);
  const against = run.results.filter((result) => result.state === "observed" && disagrees(result.outcome, run.verdict));
  const unsure = run.results.filter((result) => result.state !== "observed" || result.outcome === "inconclusive");
  return (
    <>
      {run.applied ? effect : "The case had moved on before this run ended, so its verdict changed nothing."}
      {against.map((result) => (
        <span key={result.vantage.id}>
          {" "}
          <b>{isolated(result.vantage.name)} disagrees:</b>{" "}
          {result.state === "observed" &&
            (run.purpose === "ownership" ? "it saw something else." : because(result.outcome, result.outcomeReason))}
        </span>
      ))}
      {run.verdict === "not_exposed" && unsure.length > 0 && (
        <> {names(unsure)} could not tell, which is not counted as agreement.</>
      )}
    </>
  );
}

function because(outcome: Outcome, reason: string): string {
  if (reason === "access_denied") return "it was refused, which means not observable from there.";
  if (reason === "filtered") return "it got no answer although the path works, which means not observable from there.";
  return `${outcomes[outcome].label.toLowerCase()}, ${reasonText(reason).toLowerCase()}.`;
}

function effectOf(run: ConcludedRun, needed: number | undefined): string {
  const { purpose, verdict, policy, cleanStreak = 0 } = run;
  const tally = tallyOf(run);
  if (purpose === "ownership") return proofEffect(run, tally);
  const saw = `${countOf(tally.exposed, "vantage point")} saw the exposure, and ${String(policy.m)} must agree.`;
  if (verdict === "exposed") {
    const effect = {
      reproduce: "The claim is confirmed.",
      verify_fix: "The fix did not work, and the case went back to Confirmed.",
      regression: "The exposure is back, and the case was opened again.",
    }[purpose];
    return `${saw} ${effect}`;
  }
  if (verdict === "not_exposed") {
    return {
      reproduce: "A quorum looked and did not see it, so the claim is not reproduced.",
      verify_fix: `No vantage point saw the exposure. This is clean run ${String(cleanStreak)}${needed === undefined ? "" : ` of ${String(Math.max(needed, cleanStreak))}`}.`,
      regression: "No vantage point saw the exposure. The case stays closed.",
    }[purpose];
  }
  const why = `${undecided(run)}.`;
  switch (purpose) {
    case "verify_fix":
      if (tally.exposed > 0) return `${why} The run does not count towards closure, and one sighting is enough to put the clean runs back to 0.`;
      return `${why} The run does not count towards closure${cleanStreak === 0 ? "." : `, and it does not reset the ${cleanStreak === 1 ? "clean run" : `${String(cleanStreak)} clean runs`}.`}`;
    case "regression":
      return `${why} The case stays closed, and the next check is on time.`;
    default:
      return `${why} The claim stays New.`;
  }
}

/** What a run about the record of a domain means for its proof. */
function proofEffect(run: ConcludedRun, tally: ReturnType<typeof tallyOf>): string {
  const must = `and ${String(run.policy.m)} must agree`;
  if (run.verdict === "exposed") return `${countOf(tally.exposed, "vantage point")} saw the record, ${must}. The proof holds.`;
  if (run.verdict === "not_exposed") return `${countOf(tally.not_exposed, "vantage point")} found no record, ${must}. The record is missing.`;
  const why = run.reason === "split" ? `${countOf(tally.exposed, "vantage point")} saw the record, ${must}` : undecided(run);
  return `${why}. The run changed nothing about the proof.`;
}

/** Under what the run was made: recipe, target, parameters and policy. */
function RunFacts({ check, run, loading }: { check: Check | undefined; run: Run; loading: boolean }) {
  const value = (text: string | undefined, i: number) => text ?? (loading ? <Skeleton index={i} /> : "Not known");
  return (
    <Facts>
      <Fact label="Recipe">
        <span className="q-mono">{value(check && recipeOf(check), 2)}</span>
      </Fact>
      <Fact label="Target">
        <span className="q-mono">{value(check && placeOf(check), 0)}</span>
      </Fact>
      <Fact label="Parameters">
        <span className="q-mono">{value(check && parametersOf(check), 1)}</span>
      </Fact>
      <Fact label="Policy">{quorumText(run.policy)}</Fact>
    </Facts>
  );
}

/** Without the path of a page, which is one of the parameters. */
function placeOf(check: Check): string {
  if (check.recipe !== "http.path_exposed") return targetOf(check);
  return `${check.params.scheme}://${check.target}:${String(check.params.port)}`;
}

const cell = "align-top max-md:block max-md:h-auto max-md:border-0 max-md:px-4 max-md:py-0.5";

/** The place of a reason code on one line, from its number of characters. It gives way before the page gets too wide. */
const codeWidth = "md:w-[calc(var(--characters)*0.4703rem+2*var(--cell))]";

/** A code such as "authoritative_disagreement", which breaks only after a "_". */
function ReasonCode({ children: code }: { children: string }) {
  return (
    <span className="q-mono q-subtlest block max-md:wrap-anywhere">
      {code.split(/(?<=_)/).map((part, i) => (
        <Fragment key={i}>
          {i > 0 && <wbr />}
          {part}
        </Fragment>
      ))}
    </span>
  );
}

/**
 * What each vantage point signed. All columns but the third are as narrow as their text, and it takes the rest. Where that
 * is too little, the reason codes break.
 */
function Observations({ run, check, loading }: { run: Run; check: Check | undefined; loading: boolean }) {
  return (
    <div className="q-frame">
      <div className="q-tablewrap border-t border-border">
        <table role="table" aria-label="What each vantage point recorded" className="q-table max-md:block">
          <thead role="rowgroup" className="max-md:sr-only">
            <tr role="row">
              {["Vantage point", "Outcome", "What it recorded", "Observed", "Signed envelope"].map((name) => (
                <th key={name} role="columnheader" scope="col" className="md:@max-[54rem]/frame:whitespace-normal">
                  {name}
                </th>
              ))}
            </tr>
          </thead>
          <tbody role="rowgroup" className="max-md:block">
            {run.results.map((result) => {
              const { vantage } = result;
              const observation = result.state === "observed" ? result.observation : undefined;
              return (
                <tr key={vantage.id} role="row" className="border-border max-md:block max-md:py-2 max-md:not-first:border-t">
                  <th role="rowheader" scope="row" className={`${cell} wrap-anywhere md:w-px ${vantage.name.length > 20 ? "" : "md:@min-[44rem]/frame:whitespace-nowrap"}`}>
                    <span className="q-strong">
                      <VantageLink {...vantage} />
                    </span>
                    <span className="q-text-s q-subtlest block">{classes[vantage.class]}</span>
                  </th>
                  {result.state === "observed" ? (
                    <>
                      <td role="cell" className={`${cell} ${codeWidth}`} style={{ "--characters": result.outcomeReason.length } as CSSProperties}>
                        <span className="whitespace-nowrap"><OutcomeMark outcome={result.outcome} proof={run.purpose === "ownership"} /></span>
                        <ReasonCode>{result.outcomeReason}</ReasonCode>
                      </td>
                      <td role="cell" className={cell}>
                        <div className="min-w-0 md:min-w-[11ch] md:@min-[44rem]/frame:min-w-[13ch]">
                          {observation !== undefined ? (
                            <ObservedFacts reason={result.outcomeReason} observation={observation} check={check} />
                          ) : loading ? (
                            <Skeleton index={1} />
                          ) : (
                            reasonText(result.outcomeReason)
                          )}
                        </div>
                      </td>
                      <td role="cell" className={`${cell} md:w-px`}>
                        {observation !== undefined && <Signed by={observation} />}
                      </td>
                      <td role="cell" className={`${cell} min-[16rem]:whitespace-nowrap md:w-px`}>
                        {observation !== undefined && <Digest label={`envelope digest of ${vantage.name}`} value={observation.envelopeDigest} />}
                      </td>
                    </>
                  ) : (
                    <td role="cell" colSpan={4} className={`${cell} q-subtle`}>
                      {missing[result.state]}
                    </td>
                  )}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export const classes = { built_in: "built in", operator: "operator" };

const missing = {
  waiting: "At work. Nothing is recorded yet.",
  no_answer: "No result. The vantage point did not answer in time, which is not counted.",
  revoked: "Revoked before the verdict. Its result does not count.",
};

function Signed({ by: { finishedAt, signature } }: { by: Observation }) {
  return (
    <>
      <time dateTime={finishedAt} title={finishedAt} className="block">
        {formatClock(new Date(finishedAt), true)}
      </time>
      {signature === "valid" ? (
        <span className="q-status q-text-s q-tone-success">Signature valid</span>
      ) : (
        <span className="q-text-s q-strong flex items-center gap-1 whitespace-nowrap text-danger-text">
          <AlertIcon className="q-icon text-danger-bold" />
          Signature not valid
        </span>
      )}
    </>
  );
}

/** Whether the count of clean runs went back to 0 in this attempt, and who saw the exposure then. */
export function resetText(runs: readonly Run[], { attempt, cleanRuns }: VerificationProgress): string | undefined {
  if (cleanRuns > 0) return undefined;
  const last = runs.findLast(
    (run) =>
      run.state === "concluded" &&
      run.purpose === "verify_fix" &&
      run.attempt === attempt &&
      run.results.some((result) => result.state === "observed" && result.outcome === "exposed"),
  );
  if (last === undefined) return undefined;
  const who = last.results.filter((result) => result.state === "observed" && result.outcome === "exposed");
  return `The count is back at 0: ${names(who)} still saw it.`;
}
