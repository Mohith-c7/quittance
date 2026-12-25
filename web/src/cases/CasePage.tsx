import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link, useLocation, useParams, useSearchParams } from "react-router";

import { listAllCaseRuns, type Case, type CaseActionName, type CaseDetail, type CaseOwnership, type Run, type RunGroup } from "../api/cases";
import { useEntryShown } from "../ledger/head";
import { useOrganizationKey, usePermission } from "../session/session";
import { isolated } from "../ui/bidi";
import { ButtonLink } from "../ui/Button";
import { CaseStateMark } from "../ui/CaseState";
import { ClosureProgress } from "../ui/ClosureProgress";
import { CopyButton, Digest } from "../ui/Copy";
import { Due } from "../ui/Due";
import { Fact, Facts, Section } from "../ui/Facts";
import { AlertIcon, KeyIcon } from "../ui/icons";
import { Note, Notice } from "../ui/Notice";
import { RelaxedNetworkRules, SingleVantagePoint } from "../ui/Outcome";
import { SeverityMark } from "../ui/Severity";
import { ErrorState, Loading } from "../ui/States";
import { Time } from "../ui/Time";
import { WitnessTable, type Witness, type WitnessResult, type WitnessRun } from "../ui/WitnessTable";
import { CaseForm } from "./CaseForms";
import { CaseChainBand, EntryNumber } from "./chain";
import { ClaimedBy } from "./ClaimedBy";
import { useCaseDetail } from "./data";
import { NextStep } from "./NextStep";
import { classes, resetText, RunEvidence, useRun } from "./RunEvidence";
import { evidenceAnchor, runParam } from "./RunLink";
import { SignedRecord } from "./SignedRecord";
import { backOf } from "./view";
import { attemptName, limits, targetOfCase, titleOf } from "./words";

/** The name in the address of the run that has not happened yet. */
const plannedRun = "next";

/** One case: how far its chain holds, who saw what, and what happens next. */
export function CasePage() {
  const { caseId } = useParams();
  const query = useCaseDetail(caseId);
  const detail = query.data;
  const title = detail === undefined ? "Case" : titleOf(detail.case);
  useEffect(() => {
    document.title = `${title} · Quittance`;
  }, [title]);
  if (detail === undefined) {
    return (
      <>
        <Crumb />
        <h1 className="mb-4">Case</h1>
        {query.isError ? (
          <ErrorState title="The case could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
        ) : (
          <Loading label="Loading the case…" rows={8} />
        )}
      </>
    );
  }
  // Another case is another page: nothing that was chosen for one of them holds for the next.
  return <CaseView key={detail.case.id} detail={detail} stale={query.isError} />;
}

function Crumb({ host }: { host?: string }) {
  const back = backOf((useLocation() as { state: unknown }).state);
  return (
    <nav aria-label="Breadcrumb" className="flex items-center gap-1.5 text-small text-ink-2">
      <Link to={back?.list ?? "/cases"} state={{ text: back?.text ?? "" }} className="link max-md:inline-flex max-md:min-h-11 max-md:items-center">
        Cases
      </Link>
      {host !== undefined && (
        <>
          <span aria-hidden="true">/</span>
          <span className="wrap-anywhere">{host}</span>
        </>
      )}
    </nav>
  );
}

function CaseView({ detail, stale }: { detail: CaseDetail; stale: boolean }) {
  const { case: c, ownership, timeline, closure } = detail;
  // The case as it was when the form was opened. The page reads it again meanwhile, and the version that is sent has to be the
  // one that the person has seen.
  const [acting, setActing] = useState<{ action: CaseActionName; of: Case }>();
  const [search, setSearch] = useSearchParams();
  const { state, hash } = useLocation() as { state: unknown; hash: string };
  useEntryShown(Math.max(c.version, ownership.entry ?? 0));

  // ---------- the runs ----------

  const shownRuns = detail.runGroups.flatMap((group) => group.runs);
  const wanted = search.get(runParam) ?? undefined;
  const isOld = wanted !== undefined && wanted !== plannedRun && !shownRuns.some(({ id }) => id === wanted);
  const [allWanted, setAllWanted] = useState(false);
  const all = useQuery({
    queryKey: useOrganizationKey("case", c.id, "more", "runs"),
    queryFn: ({ signal }) => listAllCaseRuns(c.id, signal),
    enabled: detail.earlierRuns > 0 && (allWanted || isOld),
  });
  const runs = [...(all.data ?? []).filter(({ id }) => !shownRuns.some((run) => run.id === id)), ...shownRuns];
  const newest = runs.findLast((run) => run.state === "concluded") ?? runs.at(-1);
  const chosen = wanted ?? newest?.id;
  const known = runs.find(({ id }) => id === chosen);
  const evidence = useRun(chosen === plannedRun ? undefined : chosen, known?.state === "running");
  // The address can name any run, and that of another case says nothing about this one.
  const isOther = evidence.data !== undefined && evidence.data.caseId !== c.id;
  const choose = (id: string) => {
    const next = new URLSearchParams(search);
    if (id === newest?.id) next.delete(runParam);
    else next.set(runParam, id);
    setSearch(next, { replace: true, state });
  };
  useEffect(() => {
    if (hash !== `#${evidenceAnchor}`) return;
    const frame = document.getElementById(evidenceAnchor);
    frame?.scrollIntoView({ block: "nearest" });
    frame?.focus({ preventScroll: true });
  }, [hash, chosen]);

  const { nextStep, verification } = c;
  const planned = nextStep.actor === "check" && !nextStep.running ? nextStep.at : undefined;
  const group = detail.runGroups.find(({ purpose, attempt }) => purpose === known?.purpose && attempt === known.attempt);
  const isHere = (entry: number) => timeline.items.some((item) => item.entry === entry);
  const forged = isOther
    ? []
    : (evidence.data?.run.results.filter((result) => result.state === "observed" && result.observation?.signature === "invalid") ?? []);
  // The state rests on the closure or on the attempt, and a later run under another policy changes nothing about them.
  const single = closure?.rule.n === 1 || verification?.rule.n === 1 || c.lastRun?.policy.n === 1;
  const relaxed = c.lastRun?.netguard === "relaxed" || detail.limits.includes("relaxed_network_rules");
  const act = (action: CaseActionName) => {
    setActing({ action, of: c });
  };

  return (
    <>
      <Crumb host={c.hostname} />
      <div className="mt-1 flex flex-wrap items-start gap-x-6 gap-y-3 pb-4">
        <div className="min-w-0 flex-1 basis-80">
          <h1 className="wrap-anywhere">{titleOf(c)}</h1>
          <div className="mt-1.5 flex flex-wrap items-center gap-x-4.5 gap-y-1.5">
            <CaseStateMark state={c.state} />
            {single && <SingleVantagePoint />}
            {relaxed && <RelaxedNetworkRules />}
            <SeverityMark severity={c.severity} />
            <span className="data min-w-0 wrap-anywhere">{targetOfCase(c)}</span>
            {c.dueAt !== undefined && (
              <span>
                <span className="text-ink-2">Due</span> <Time value={c.dueAt} dayOnly />, <Due value={c.dueAt} />
              </span>
            )}
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          <CopyButton what="to this view" label="Copy link" value={window.location.href} />
        </div>
      </div>
      <div className="grid gap-2 pb-4 empty:hidden">
        {c.block !== undefined && <Blocked detail={detail} />}
        {forged.length > 0 && (
          <div role="alert" className="flex items-start gap-2 rounded-control bg-exposed-soft px-3 py-2 text-small">
            <AlertIcon className="mt-px size-4 text-exposed" />
            <p className="min-w-0 wrap-anywhere">
              <b>The signature of {forged.map((result) => isolated(result.vantage.name)).join(" and ")} is not valid.</b> What the server has stored is
              not what the vantage point signed, so the run below proves nothing. Tell an operator of the installation.
            </p>
          </div>
        )}
        {stale && <Note>The case could not be read again just now. What you see may be out of date.</Note>}
      </div>
      <div className="case-page">
        <section className="next" aria-label="Next step" data-alone={verification === undefined ? "" : undefined}>
          <NextStep of={c} detail={detail} onAct={act} />
        </section>
        <div className="band">
          <CaseChainBand detail={detail} />
        </div>
        {verification !== undefined && (
          <section className="progress" aria-label="Progress to closure">
            <h2 className="mb-2">Progress to closure</h2>
            <Progress detail={detail} runs={runs} isHere={isHere} />
          </section>
        )}
        <div className="evidence grid content-start gap-7.5">
          <Section title="What each vantage point saw" note={runs.length > 0 ? "Choose a run to read its evidence." : undefined}>
            {runs.length === 0 && planned === undefined ? (
              <p className="border-t border-line pt-3 text-ink-2">
                {c.mapping.verifiable ? "Not run. No vantage point has looked yet." : "No recipe. No vantage point can check this claim."}
              </p>
            ) : (
              <>
                <WitnessTable
                  runs={columnsOf(runs, detail, planned)}
                  notLoaded={all.data === undefined ? detail.earlierRuns : 0}
                  onLoad={() => {
                    setAllWanted(true);
                    if (all.isError) void all.refetch();
                  }}
                  loading={all.isLoading}
                  witnesses={witnessesOf(runs)}
                  chosen={chosen}
                  onChoose={choose}
                />
                {all.isError && (
                  <ErrorState title="Earlier runs could not be loaded" error={all.error} retrying={all.isFetching} onRetry={() => void all.refetch()} />
                )}
                {chosen === plannedRun ? (
                  <section id={evidenceAnchor} tabIndex={-1} aria-label="Evidence of the run" className="receipt mt-3.5 px-4 py-3 outline-none">
                    <h3 className="mb-2">Planned check{planned !== undefined && <>, <Time value={planned} /></>}</h3>
                    <Note>Nothing has been observed yet. The run uses the same recipe, version and parameters as those before it.</Note>
                  </section>
                ) : (
                  chosen !== undefined && (
                    <RunEvidence
                      known={known}
                      needed={group?.claim?.rule.k ?? (known?.purpose === "verify_fix" ? verification?.rule.k : undefined)}
                      query={evidence}
                      checkOfCase={c.mapping.verifiable ? c.mapping.check : undefined}
                      isHere={isHere}
                      {...(isOther && {
                        instead: (
                          <Notice tone="error">
                            <b>The run in this address does not belong to this case.</b> Choose one of the runs above.
                          </Notice>
                        ),
                      })}
                    />
                  )
                )}
              </>
            )}
          </Section>
          <SignedRecord detail={detail} />
        </div>
        <div className="rest">
          <section aria-label="Facts">
            <Facts>
              <Fact label="Claimed by">
                <ClaimedBy detail={detail} />
              </Fact>
              <Fact label="Ownership">
                <DomainLink of={ownership} />,{" "}
                {ownership.checksAllowed && ownership.validUntil !== undefined ? (
                  <>
                    valid to <Time value={ownership.validUntil} dayOnly />
                  </>
                ) : (
                  proofText[ownership.state]
                )}
              </Fact>
              <Fact label="Case ID">
                <Digest label="case ID" value={c.id} />
              </Fact>
            </Facts>
          </section>
          <section>
            <h2 className="mb-1">What this evidence cannot show</h2>
            <ul className="text-small">
              {detail.limits.map((limit) => (
                <li key={limit} className="border-line py-2 not-first:border-t">
                  {limits[limit]}
                </li>
              ))}
            </ul>
          </section>
          <CheckElsewhere since={c.createdAt} />
        </div>
      </div>
      {acting !== undefined && (
        <CaseForm
          {...acting}
          onClose={() => {
            setActing(undefined);
          }}
        />
      )}
    </>
  );
}

const proofText = {
  not_proven: "not proven",
  proven: "proven",
  failing: "the record is missing",
  expired: "the proof has expired",
  removed: "the domain was removed",
};

/** The domain of a case, while the organisation has it. */
function DomainLink({ of: { domainId, domain } }: { of: CaseOwnership }) {
  if (!usePermission("domain.read") || domainId === undefined) return domain;
  return (
    <Link to={`/domains/${domainId}`} className="link max-md:-my-3 max-md:inline-flex max-md:min-h-11 max-md:min-w-11 max-md:items-center">
      {domain}
    </Link>
  );
}

/** Which proof is missing, since when, and what brings the checks back. */
function Blocked({ detail: { case: c } }: { detail: CaseDetail }) {
  const canRead = usePermission("domain.read");
  if (c.block === undefined) return null;
  const { since, ownership } = c.block;
  const why = {
    not_proven: `Nobody has proven yet that the organisation controls ${ownership.domain}.`,
    proven: `The proof of ${ownership.domain} is being renewed.`,
    failing: `The DNS record that proves control of ${ownership.domain} is missing.`,
    expired: `The proof that the organisation controls ${ownership.domain} has expired.`,
    removed: `The domain ${ownership.domain} was removed from the organisation.`,
  }[ownership.state];
  return (
    <div className="flex items-start gap-2 rounded-control bg-unsure-soft px-3 py-2 text-small">
      <KeyIcon className="mt-px size-4" />
      <p className="min-w-0 wrap-anywhere">
        <b>
          No check runs since <Time value={since} />.
        </b>{" "}
        {why} Without the proof no vantage point may look, and the case stays as it is.{" "}
        {canRead && (
          <Link to={ownership.domainId === undefined ? "/domains" : `/domains/${ownership.domainId}`} className="link">
            {ownership.domainId === undefined ? "Go to the domains" : `Go to the proof of ${ownership.domain}`}
          </Link>
        )}
      </p>
    </div>
  );
}

function Progress({ detail, runs, isHere }: { detail: CaseDetail; runs: readonly Run[]; isHere: (entry: number) => boolean }) {
  const { verification } = detail.case;
  if (verification === undefined) return null;
  const { rule, cleanRuns, attempt } = verification;
  const clean = runs
    .filter((run) => run.state === "concluded" && run.purpose === "verify_fix" && run.attempt === attempt && run.applied)
    .filter((run) => run.state === "concluded" && run.verdict === "not_exposed")
    .slice(cleanRuns === 0 ? Infinity : -cleanRuns);
  return (
    <ClosureProgress
      needed={rule.k}
      count={cleanRuns}
      clean={clean.map((run) => ({
        time: run.createdAt,
        entry: run.state === "concluded" && run.entry !== undefined && <EntryNumber entry={run.entry} here={isHere(run.entry)} />,
      }))}
      since={verification.firstCleanAt}
      next={verification.nextRunAt}
      running={detail.case.nextStep.actor === "check" && detail.case.nextStep.running}
      minimumMs={rule.minIntervalSeconds * 1000}
      attempt={{ start: verification.claimedAt, end: verification.endsAt }}
      reset={resetText(runs, verification)}
      single={rule.n === 1}
      relaxed={clean.some((run) => run.state === "concluded" && run.netguard === "relaxed")}
    />
  );
}

/** The command for somebody who does not trust this page, and a pack to run it on. */
function CheckElsewhere({ since }: { since: string }) {
  const canExport = usePermission("pack.export");
  return (
    <section>
      <h2>Check it without Quittance</h2>
      <p className="text-ink-2">An evidence pack verifies offline. The recipient needs the ledger key fingerprint from a channel that both sides trust.</p>
      <pre className="data mt-2.5 rounded-control border border-line bg-sunken px-3 py-2 whitespace-pre-wrap wrap-anywhere">
        quittance verify pack.json --trusted-key ledger-key.txt
      </pre>
      <div className="mt-3">
        {canExport ? (
          <ButtonLink to="/evidence/packs" state={{ openForm: true, from: since.slice(0, 10) }}>
            Export a pack from <Time value={since} dayOnly />
          </ButtonLink>
        ) : (
          <p className="text-small text-ink-2">An approver or an admin can export one.</p>
        )}
      </div>
    </section>
  );
}

// ---------- the witness table ----------

function columnsOf(runs: readonly Run[], { case: c, runGroups }: CaseDetail, planned: string | undefined): WitnessRun[] {
  const groupOf = (run: Pick<Run, "purpose" | "attempt">): RunGroup | undefined =>
    runGroups.find(({ purpose, attempt }) => purpose === run.purpose && attempt === run.attempt);
  const nameOf = (run: Pick<Run, "purpose" | "attempt">) => {
    const group = groupOf(run);
    if (group?.end?.event === "closed_verified") return attemptName(run, "closed");
    return attemptName(run, group !== undefined && group.end === undefined && c.state === "verifying" ? "current" : undefined);
  };
  const columns: WitnessRun[] = runs.map((run, i) => {
    const previous = runs[i - 1];
    const before = previous?.state === "concluded" && previous.attempt === run.attempt ? (previous.cleanStreak ?? 0) : 0;
    const streak = streakText(run, groupOf(run)?.claim?.rule.k, before);
    return {
      id: run.id,
      time: run.createdAt,
      attempt: nameOf(run),
      ...(run.state === "concluded" ? { verdict: run.verdict } : { running: true }),
      ...(run.policy.n === 1 && { single: true }),
      ...(run.state === "concluded" && run.netguard === "relaxed" && { relaxed: true }),
      ...(streak !== undefined && { cleanRuns: streak }),
    };
  });
  const { nextStep, verification } = c;
  if (planned !== undefined && nextStep.actor === "check") {
    // A new attempt is there as a group before its first run.
    const attempt = verification?.attempt ?? runGroups.findLast(({ purpose }) => purpose === nextStep.purpose)?.attempt ?? 1;
    columns.push({
      id: plannedRun,
      time: planned,
      attempt: nameOf({ purpose: nextStep.purpose, attempt }),
      ...(verification !== undefined && { cleanRuns: `${outOf(verification.cleanRuns + 1, verification.rule.k)} if clean` }),
    });
  }
  return columns;
}

const outOf = (count: number, needed: number | undefined) =>
  needed === undefined || count > needed ? `${String(count)} clean` : `${String(count)} of ${String(needed)}`;

function streakText(run: Run, needed: number | undefined, before: number): string | undefined {
  if (run.state !== "concluded" || run.cleanStreak === undefined) return undefined;
  if (run.verdict === "not_exposed") return outOf(run.cleanStreak, needed);
  if (run.cleanStreak === 0) return run.verdict === "exposed" || before > 0 ? "Back to 0" : "None yet";
  return `Still ${outOf(run.cleanStreak, needed)}`;
}

/** The vantage points of all runs, in the order of the newest run that has them. */
export function witnessesOf(runs: readonly Run[]): Witness[] {
  const found = new Map<string, Witness & { results: Record<string, WitnessResult> }>();
  const names = new Set<string>();
  for (const run of runs.toReversed()) {
    for (const result of run.results) {
      const { id, name } = result.vantage;
      // A name is free again only after the vantage point with it was revoked, so the older of two with one name is that.
      const revoked = !found.has(id) && names.has(name);
      const witness = found.get(id) ?? { id, name: isolated(name), operatorClass: `${classes[result.vantage.class]}${revoked ? ", revoked" : ""}`, results: {} };
      names.add(name);
      witness.results[run.id] =
        result.state === "observed" ? { outcome: result.outcome, reason: result.outcomeReason } : { missing: result.state };
      found.set(id, witness);
    }
  }
  return [...found.values()];
}
