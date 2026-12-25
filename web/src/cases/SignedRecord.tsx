import { useInfiniteQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState, type ComponentType } from "react";
import { useLocation } from "react-router";

import { listCaseTimeline, type CaseDetail, type CaseEventType, type TimelineEntry } from "../api/cases";
import { describeError } from "../api/errors";
import { EntryLink } from "../ledger/EntryLink";
import { useOrganizationKey } from "../session/session";
import { Button } from "../ui/Button";
import { caseStates } from "../ui/CaseState";
import { formatClock, formatDay, useNow } from "../ui/clock";
import { Digest } from "../ui/Copy";
import { Section } from "../ui/Facts";
import { CouldNotTellIcon, ExposedIcon, NotExposedIcon, PlannedIcon } from "../ui/icons";
import { Notice } from "../ui/Notice";
import { VerdictMarks } from "../ui/Outcome";
import { entryAnchor } from "./chain";
import { RunLink } from "./RunLink";
import { entryText, entryWithNextCheck } from "./words";

/** They are about the claims and the checks as such, and neither a run nor a change of the state. */
const minor: readonly CaseEventType[] = ["finding_added", "watch_suspended", "watch_resumed"];

interface Knot {
  tone: "exposed" | "clear" | "unsure" | "proven" | "ink" | "minor";
  Icon?: ComponentType;
}

function knotOf({ event, run, to, from }: TimelineEntry): Knot {
  if (minor.includes(event)) return { tone: "minor" };
  if (run?.verdict === "inconclusive") return { tone: "unsure", Icon: CouldNotTellIcon };
  if (run?.verdict === "not_exposed" && (to === undefined || to === from)) return { tone: "clear", Icon: NotExposedIcon };
  if (to === undefined) return run === undefined ? { tone: "minor" } : { tone: "exposed", Icon: ExposedIcon };
  const { Icon } = caseStates[to];
  // The colour says what was seen, so the red of Confirmed is only for the run that saw it.
  if (to === "closed_verified") return { tone: "proven", Icon };
  return { tone: run?.verdict === "exposed" ? "exposed" : "ink", Icon };
}

/** The signed entries of a case, the newest first. */
export function SignedRecord({ detail }: { detail: CaseDetail }) {
  const { case: c, timeline } = detail;
  const now = useNow();
  const { hash } = useLocation();
  const [all, setAll] = useState(true);
  const [olderWanted, setOlderWanted] = useState(false);
  const older = useInfiniteQuery({
    queryKey: useOrganizationKey("case", c.id, "more", "timeline", timeline.nextCursor),
    queryFn: ({ pageParam, signal }) => listCaseTimeline(c.id, pageParam, signal),
    initialPageParam: timeline.nextCursor,
    getNextPageParam: (page) => page.nextCursor,
    enabled: olderWanted && timeline.nextCursor !== undefined,
  });
  const entries = [...timeline.items, ...(older.data?.pages.flatMap((page) => page.items) ?? [])];
  const shown = entries.filter(({ event }) => all || !minor.includes(event));
  const more = older.data === undefined ? timeline.nextCursor !== undefined : older.hasNextPage;

  // A link to an entry leads here from the chain. The browser does not follow it, because no page is loaded.
  const target = /^#entry-\d+$/.test(hash) ? hash.slice(1) : undefined;
  if (target !== undefined && !all && !shown.some(({ entry }) => entryAnchor(entry) === target)) setAll(true);
  const gone = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (target === undefined || gone.current === target) return;
    gone.current = target;
    const element = document.getElementById(target);
    element?.scrollIntoView({ block: "center" });
    element?.focus({ preventScroll: true });
  }, [target]);

  const { nextStep } = c;
  const planned = nextStep.actor === "check" ? nextStep : undefined;
  const withNextCheck = entryWithNextCheck(c, entries);
  const rows = [];
  let day = "";
  for (const [i, entry] of shown.entries()) {
    const at = new Date(entry.at);
    const today = formatDay(at, now);
    if (today !== day) {
      rows.push(
        <li key={today} className="day" data-planned={day === "" && planned !== undefined ? "" : undefined}>
          {today}
        </li>,
      );
      day = today;
    }
    rows.push(<Entry key={entry.entry} entry={entry} detail={detail} withNextCheck={withNextCheck} now={now} last={i === shown.length - 1 && !more} />);
  }

  return (
    <Section
      title="Signed record"
      note="Missing numbers belong to other cases or to the organisation. The chain covers all of them."
      actions={
        <div role="group" aria-label="Entries shown" className="inline-flex overflow-hidden rounded-control border border-line-strong max-[16rem]:flex-wrap">
          {[true, false].map((value) => (
            <button
              key={String(value)}
              type="button"
              aria-pressed={all === value}
              onClick={() => {
                setAll(value);
              }}
              className="min-h-7 bg-surface px-3 text-small text-ink-2 not-first:border-l not-first:border-line-strong hover:text-ink focus-visible:-outline-offset-2 aria-pressed:bg-ground aria-pressed:font-bold aria-pressed:text-ink max-md:min-h-11"
            >
              {value ? "All entries" : "Runs and state changes"}
            </button>
          ))}
        </div>
      }
    >
      <ol className="record">
        {planned !== undefined && (
          <li className="entry" data-planned="">
            <span className="number" />
            <span className="knot">
              <span data-tone="planned">
                <PlannedIcon />
              </span>
            </span>
            <div className="what">
              <b>{planned.running ? "A check is under way" : "Next check"}</b>
              <p className="text-small text-ink-2">Its result becomes the next entry.</p>
            </div>
            <div className="when">{planned.at !== undefined && <When at={planned.at} now={now} withDay />}</div>
          </li>
        )}
        {rows}
      </ol>
      {older.isError && (
        <div className="mt-2">
          <Notice tone="error">Older entries could not be loaded. {describeError(older.error)}</Notice>
        </div>
      )}
      {more && (
        <div className="mt-3 md:ml-23">
          <Button
            pending={older.isFetching}
            pendingLabel="Loading…"
            onClick={() => {
              if (!olderWanted) setOlderWanted(true);
              else if (older.data === undefined) void older.refetch();
              else void older.fetchNextPage();
            }}
          >
            Show older entries
          </Button>
        </div>
      )}
    </Section>
  );
}

function When({ at, now, withDay = false }: { at: string; now: Date; withDay?: boolean }) {
  const date = new Date(at);
  const day = formatDay(date, now);
  return (
    <time dateTime={at} title={at} className="whitespace-nowrap">
      {withDay && day !== formatDay(now, now) && `${day}, `}
      {formatClock(date)}
    </time>
  );
}

interface EntryProps {
  entry: TimelineEntry;
  detail: CaseDetail;
  withNextCheck: number | undefined;
  now: Date;
  last: boolean;
}

function Entry({ entry, detail, withNextCheck, now, last }: EntryProps) {
  const { tone, Icon } = knotOf(entry);
  const { what, rest, detail: more } = entryText(entry, detail.case.mapping, now, withNextCheck);
  const { from, to, run, rule } = entry;
  // The record of the ledger does not say how the observations were made. The run does, while it is on the page.
  const known = run && detail.runGroups.flatMap((group) => group.runs).find(({ id }) => id === run.id);
  const changed = to !== undefined && from !== undefined && from !== to;
  return (
    <li id={entryAnchor(entry.entry)} tabIndex={-1} className="entry" data-last={last ? "" : undefined}>
      <span className="number">
        <EntryLink entry={entry.entry} />
      </span>
      <span className="knot">
        <span data-tone={tone}>{Icon !== undefined && <Icon />}</span>
      </span>
      <div className="what">
        <b>{what}</b>
        {rest !== "" && ` ${rest}`}
        {changed && (
          <>
            {/[.:]$/.test(what) || rest === "" ? " " : ". "}
            {caseStates[from].label} to {caseStates[to].label}
          </>
        )}
        <VerdictMarks single={run?.policy.n === 1 || rule?.n === 1} relaxed={known?.state === "concluded" && known.netguard === "relaxed"} />
        {(more !== "" || run !== undefined) && (
          <p className="text-small text-ink-2 wrap-anywhere">
            {more} {run !== undefined && <RunLink runId={run.id} className="max-md:inline-flex max-md:min-h-11 max-md:items-center">See the run</RunLink>}
          </p>
        )}
      </div>
      <div className="when">
        <When at={entry.at} now={now} />
        <div>
          <Digest label={`digest of entry ${String(entry.entry)}`} value={entry.entryHash} />
        </div>
      </div>
    </li>
  );
}
