import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router";

import { listVantages, type Vantage, type VantageList } from "../api/assets";
import { countCases, listCases, type Case, type CaseCounts, type CaseState } from "../api/cases";
import { describeError } from "../api/errors";
import { ImportIcon } from "../app/navigationIcons";
import { rowAction } from "../cases/CaseTable";
import { untilNextLookAtList, useCasesKey } from "../cases/data";
import { FirstSteps } from "../cases/FirstSteps";
import { params, toAddress } from "../cases/view";
import { claimLabel, countOf, titleOf, waitText } from "../cases/words";
import { useEntryShown } from "../ledger/head";
import { useOrganizationKey, usePermission } from "../session/session";
import { isolated } from "../ui/bidi";
import { Button, ButtonLink } from "../ui/Button";
import { CaseStateMark } from "../ui/CaseState";
import { Card } from "../ui/Card";
import { formatCount, useNow } from "../ui/clock";
import { Due } from "../ui/Due";
import { Note } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { SeverityMark } from "../ui/Severity";
import { EmptyState, ErrorState, Loading, PartialNote, Skeleton } from "../ui/States";
import { Table, type Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { quorumEffect, vantageStates } from "../vantages/words";

/** The cases that need the person first. The others are one press away. */
const atMost = 5;

/** The cases with these filters, among all of them. The list then has as many as the number that leads there. */
const casesWith = (filter: Record<string, string>) => toAddress(new URLSearchParams(filter));
const inState = (state: CaseState) => casesWith({ [params.view]: "all", [params.state]: state });

/** How long the page waits before it reads all of it again: as long as the list of cases does. */
const untilDue = (rows: readonly Case[]) => untilNextLookAtList(rows, Date.now());

/** The start page of whoever may read cases: how many there are, how far they have come, and which need this person first. */
export function OverviewPage() {
  const canAdd = usePermission("finding.create");
  const canReadVantages = usePermission("vantage.read");
  const first = useQuery({
    queryKey: useCasesKey("needs-you-first"),
    queryFn: ({ signal }) => listCases({ view: "yours" }, "next", undefined, signal),
    refetchInterval: ({ state }) => state.data !== undefined && untilDue(state.data.items),
  });
  const rows = first.data?.items.slice(0, atMost) ?? [];
  // Not the counts that the menu asks for: those of the states are of the open cases only.
  const numbers = useQuery({
    queryKey: useCasesKey("counts", { view: "all" }),
    queryFn: ({ signal }) => countCases({ view: "all" }, signal),
    // Together with the rows, so that both tell of the same moment.
    refetchInterval: ({ state }) => state.data !== undefined && untilDue(rows),
  });
  const stopped = useQuery({
    queryKey: useCasesKey("counts", { view: "all", blocked: true }),
    queryFn: ({ signal }) => countCases({ view: "all", blocked: true }, signal),
    refetchInterval: ({ state }) => state.data !== undefined && untilDue(rows),
  });
  const counts = numbers.data;
  useEntryShown(Math.max(0, ...rows.map(({ version }) => version)));

  const again = () => {
    for (const query of [first, numbers, stopped]) if (query.isError) void query.refetch();
  };
  const retrying = first.isFetching || numbers.isFetching || stopped.isFetching;
  const nothing = counts === undefined && first.data === undefined;
  const late = [numbers, stopped, first].find((query) => query.isError && query.data !== undefined);

  const head = (
    <PageHeader
      title="Overview"
      description={
        counts !== undefined && counts.views.all > 0
          ? `${countOf(counts.views.yours, "case needs", "cases need")} you. ${countOf(counts.views.overdue, "case is", "cases are")} overdue.`
          : undefined
      }
      actions={
        canAdd &&
        counts?.views.all !== 0 && (
          <ButtonLink to="/cases/import">
            <ImportIcon />
            Import findings
          </ButtonLink>
        )
      }
    />
  );

  if (nothing) {
    return (
      <div className="q-page">
        {head}
        <div className="q-card">
          {numbers.isError && first.isError ? (
            <ErrorState title="The overview could not be loaded" error={numbers.error} retrying={retrying} onRetry={again} />
          ) : (
            <div className="px-4">
              <Loading label="Loading the overview…" rows={6} />
            </div>
          )}
        </div>
      </div>
    );
  }
  if (counts?.views.all === 0) {
    return (
      <div className="q-page">
        {head}
        <div className="q-card">
          <FirstSteps canAdd={canAdd} />
        </div>
      </div>
    );
  }
  return (
    <div className="q-page">
      {head}
      {numbers.isError && counts === undefined && (
        <PartialNote
          action={
            <Button pending={numbers.isFetching} pendingLabel="Trying…" onClick={() => void numbers.refetch()}>
              Try again
            </Button>
          }
        >
          <b>The numbers of cases could not be loaded.</b> The cases below are complete, but how many there are is not known.
        </PartialNote>
      )}
      {stopped.isError && stopped.data === undefined && counts !== undefined && (
        <PartialNote
          action={
            <Button pending={stopped.isFetching} pendingLabel="Trying…" onClick={() => void stopped.refetch()}>
              Try again
            </Button>
          }
        >
          <b>The number of cases with stopped checks could not be loaded.</b> The other numbers are complete.
        </PartialNote>
      )}
      {late?.error != null && (
        <Note>
          <b>The overview may be out of date.</b> {describeError(late.error)}
        </Note>
      )}
      {(counts !== undefined || !numbers.isError) && (
        <>
          <Summary counts={counts} />
          <Pipeline counts={counts} stopped={stopped.data?.matching} unknown={stopped.isError} />
        </>
      )}
      <div className="q-cols">
        <div className="q-cols__main">
          <Card
            title="Needs you first"
            flush
            actions={
              <ButtonLink variant="quiet" size="small" to={casesWith({ [params.view]: "yours" })}>
                Your move{counts !== undefined && <span className="q-badge">{formatCount(counts.views.yours)}</span>}
              </ButtonLink>
            }
          >
            {first.data !== undefined ? (
              <First rows={rows} />
            ) : first.isError ? (
              <ErrorState title="The cases that need you could not be loaded" error={first.error} retrying={first.isFetching} onRetry={() => void first.refetch()} />
            ) : (
              <div className="px-4">
                <Loading label="Loading the cases that need you…" rows={atMost} />
              </div>
            )}
          </Card>
        </div>
        {canReadVantages && (
          <div className="q-cols__side">
            <VantagePoints />
          </div>
        )}
      </div>
    </div>
  );
}

// ---------- the numbers ----------

/** A number, or a still bar until it is there. */
const numberOr = (n: number | undefined) =>
  n === undefined ? (
    <span className="block w-12 py-2">
      <Skeleton index={0} />
      <span className="sr-only">Loading…</span>
    </span>
  ) : (
    formatCount(n)
  );

function Summary({ counts }: { counts: CaseCounts | undefined }) {
  const tiles: { label: string; count: number | undefined; to: string; tone?: string; about: string }[] = [
    { label: "Your move", count: counts?.views.yours, to: casesWith({ [params.view]: "yours" }), about: "Open cases that wait for something you can do" },
    { label: "Overdue", count: counts?.views.overdue, to: casesWith({ [params.view]: "overdue" }), tone: "q-tone-danger", about: "Past the due date set by their severity" },
    { label: "Being verified", count: counts?.states.verifying, to: inState("verifying"), about: "A fix is claimed. Clean runs are being collected" },
    { label: "Closed, verified", count: counts?.states.closed_verified, to: inState("closed_verified"), tone: "q-tone-success", about: "Enough clean runs, over enough time. Still watched" },
  ];
  return (
    <section aria-label="Summary" className="q-tiles">
      {tiles.map(({ label, count, to, tone = "", about }) => (
        <Link key={label} to={to} className={`q-card q-stat ${count !== undefined && count > 0 ? tone : ""}`}>
          <span className="q-stat__label">{label}</span> <span className="q-stat__value">{numberOr(count)}</span>{" "}
          <span className="q-stat__meta">{about}</span>
        </Link>
      ))}
    </section>
  );
}

/** States that say nothing about how far a chain has come. */
const outside = ["not_reproduced", "unverifiable", "closed_attested", "risk_accepted"] as const;

interface PipelineProps {
  counts: CaseCounts | undefined;
  /** How many cases have stopped checks, because the proof of their domain does not hold. */
  stopped: number | undefined;
  /** The server has not said how many. */
  unknown: boolean;
}

function Pipeline({ counts, stopped, unknown }: PipelineProps) {
  const of = (state: CaseState) => counts?.states[state];
  const links = [
    { name: "Claim", count: of("new"), to: inState("new"), tone: "q-tone-brand", about: "New. Our checks have not settled it yet" },
    { name: "Ownership", count: stopped, to: casesWith({ [params.view]: "all", [params.blocked]: "true" }), tone: "q-tone-warning", about: "Stopped. The domain is not proven" },
    { name: "Reproduction", count: of("confirmed"), to: inState("confirmed"), tone: "q-tone-danger", about: "Confirmed from outside. No fix yet" },
    { name: "Action", count: of("remediating"), to: inState("remediating"), tone: "q-tone-high", about: "Remediating. Somebody is working on it" },
    { name: "Verification", count: of("verifying"), to: inState("verifying"), tone: "q-tone-info", about: "Fix claimed. Clean runs are being collected" },
    { name: "Closure", count: of("closed_verified"), to: inState("closed_verified"), tone: "q-tone-success", about: "Closed, verified. Still watched" },
  ];
  const all = counts?.views.all;
  const others = outside.map((state) => ({ state, count: of(state) ?? 0 })).filter(({ count }) => count > 0);
  return (
    <Card
      title="Closure pipeline"
      // Which states the stopped cases have is not in the numbers, so they cannot be taken out of the others.
      note="Each case is counted at the link that its state belongs to, and also under Ownership while its checks are stopped."
      flush
      actions={
        <ButtonLink variant="quiet" size="small" to={casesWith({ [params.view]: "all" })}>
          {all === undefined ? "View all cases" : all === 1 ? "View the only case" : `View all ${formatCount(all)} cases`}
        </ButtonLink>
      }
      {...(others.length > 0 && {
        foot: (
          <>
            <span>Outside the chain</span>
            <ul className="flex flex-wrap items-center gap-x-4 gap-y-2">
              {others.map(({ state, count }) => (
                <li key={state}>
                  <Link to={inState(state)} className="inline-flex items-center gap-1.5 text-text max-md:min-h-11">
                    <CaseStateMark state={state} /> {formatCount(count)}
                  </Link>
                </li>
              ))}
            </ul>
          </>
        ),
      })}
    >
      <ol className="q-pipeline">
        {links.map(({ name, count, to, tone, about }, i) => (
          <li key={name} className="grid">
            <Link to={to} className={`q-pipe ${tone}`}>
              <span className="q-overline">
                <span aria-hidden="true">{i + 1} · </span>
                {name}
              </span>{" "}
              {name === "Ownership" && unknown && count === undefined ? (
                <span className="q-subtle">Not known</span>
              ) : (
                <span className="q-pipe__value">{numberOr(count)}</span>
              )}{" "}
              <span className="q-text-s q-subtle q-grow">{about}</span>
              <span aria-hidden="true" className="q-meter">
                <span className="q-meter__fill" style={{ width: `${String(shareOf(count, all))}%` }} />
              </span>
            </Link>
          </li>
        ))}
      </ol>
    </Card>
  );
}

const shareOf = (count: number | undefined, all: number | undefined) =>
  count === undefined || all === undefined || all === 0 ? 0 : Math.min(100, Math.round((100 * count) / all));

// ---------- the cases that need the person first ----------

/** What the row waits for. The page of the case has the button. */
function nextText(c: Case, now: Date): string {
  const action = rowAction(c);
  if (action === undefined) return waitText(c, now);
  return action === "claim_fix" ? claimLabel(c) : "Check again";
}

function First({ rows }: { rows: readonly Case[] }) {
  const now = useNow();
  const columns: Column<Case>[] = [
    { header: "Severity", record: "fact", cell: (c) => <SeverityMark severity={c.severity} /> },
    {
      header: "Case",
      record: "title",
      wide: true,
      cell: (c) => (
        <div className="q-cell q-cell--stack">
          <Link to={`/cases/${c.id}`} className="q-link--strong">
            {titleOf(c)}
          </Link>
          <span className="q-mono q-subtlest">{c.hostname}</span>
        </div>
      ),
    },
    { header: "State", record: "fact", cell: (c) => <CaseStateMark state={c.state} /> },
    {
      header: "Due",
      record: "end",
      cell: (c) => (
        <div className="q-cell q-cell--stack">
          {c.dueAt !== undefined && (
            <span className="q-nowrap max-md:hidden">
              <Time value={c.dueAt} />
            </span>
          )}
          <span className="q-text-s q-subtle">
            <Due value={c.dueAt} now={now} />
          </span>
        </div>
      ),
    },
    {
      header: "Next step",
      record: "fact",
      // Words and not a link: the act is on the page of the case, where the title leads.
      cell: (c) => <span className="q-subtle">{nextText(c, now)}</span>,
    },
  ];
  return (
    <Table
      label="Cases that need you first"
      columns={columns}
      rows={rows}
      rowKey={({ id }) => id}
      instead={rows.length === 0 ? <EmptyState title="Nothing needs you">No open case waits for something that you can do.</EmptyState> : undefined}
    />
  );
}

// ---------- the vantage points ----------

function VantagePoints() {
  const query = useQuery({
    queryKey: useOrganizationKey("vantages-first"),
    queryFn: ({ signal }) => listVantages(undefined, signal),
    refetchInterval: ({ state }) => state.data !== undefined && 60_000,
  });
  return (
    <Card
      title="Vantage points"
      flush
      actions={
        <ButtonLink variant="quiet" size="small" to="/vantage-points">
          Show all
        </ButtonLink>
      }
      {...(query.data !== undefined && { foot: <QuorumText of={query.data.quorum} /> })}
    >
      {query.data !== undefined ? (
        <VantageStates of={query.data.items.filter(({ state }) => state !== "revoked")} />
      ) : query.isError ? (
        <ErrorState title="The vantage points could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
      ) : (
        <div className="px-4">
          <Loading label="Loading the vantage points…" rows={3} />
        </div>
      )}
    </Card>
  );
}

function QuorumText({ of }: { of: VantageList["quorum"] }): ReactNode {
  const { what, effect } = quorumEffect(of);
  return (
    <span>
      {what} {effect}
    </span>
  );
}

function VantageStates({ of }: { of: readonly Vantage[] }) {
  if (of.length === 0) return <EmptyState title="No vantage points">No run can start without one.</EmptyState>;
  return (
    <ul>
      {of.map(({ id, name, class: operated, state, lastReportAt }) => (
        <li key={id} className="q-list__item">
          <div className="q-stack q-grow gap-0.5">
            <span className="q-strong wrap-anywhere">{isolated(name)}</span>
            <span className="q-text-s q-subtlest">
              {operated === "built_in" ? "Built in" : "By an operator"}, {lastReportAt === undefined ? "no report yet" : <>last report <Time value={lastReportAt} /></>}
            </span>
          </div>
          <span className={`q-status ${state === "reporting" ? "q-tone-success" : "q-tone-warning"}`}>{vantageStates[state]}</span>
        </li>
      ))}
    </ul>
  );
}
