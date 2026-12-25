import { useInfiniteQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useLocation } from "react-router";

import { listCaseTimeline, type CaseDetail, type CaseEventType, type TimelineEntry } from "../api/cases";
import { describeError } from "../api/errors";
import { EntryLink } from "../ledger/EntryLink";
import { useOrganizationKey } from "../session/session";
import { Button } from "../ui/Button";
import { caseStates } from "../ui/CaseState";
import { Card } from "../ui/Card";
import { useNow } from "../ui/clock";
import { Digest } from "../ui/Copy";
import { Notice } from "../ui/Notice";
import { VerdictMarks } from "../ui/Outcome";
import { Time } from "../ui/Time";
import { entryAnchor } from "./chain";
import { RunLink } from "./RunLink";
import { entryText, entryWithNextCheck } from "./words";

/** They are about the claims and the checks as such, and neither a run nor a change of the state. */
const minor: readonly CaseEventType[] = ["finding_added", "watch_suspended", "watch_resumed"];

/** The colour says what was seen, so the red of Confirmed is only for the run that saw it. */
function toneOf({ event, run, to, from }: TimelineEntry): string {
  if (minor.includes(event)) return "q-tone-neutral";
  if (run?.verdict === "inconclusive") return "q-tone-warning";
  if (to === "closed_verified") return "q-tone-success";
  if (run?.verdict === "not_exposed" && (to === undefined || to === from)) return "q-tone-info";
  return run?.verdict === "exposed" ? "q-tone-danger" : "q-tone-neutral";
}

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

  return (
    <Card
      title="Signed record"
      note="Missing numbers belong to other cases or to the organisation. The chain covers all of them."
      actions={
        <div role="group" aria-label="Entries shown" className="flex flex-wrap gap-1">
          {[true, false].map((value) => (
            <button
              key={String(value)}
              type="button"
              aria-pressed={all === value}
              onClick={() => {
                setAll(value);
              }}
              className={`q-btn q-btn--sm max-md:min-h-11 ${all === value ? "q-btn--selected" : "q-btn--subtle"}`}
            >
              {value ? "All entries" : "Runs and state changes"}
            </button>
          ))}
        </div>
      }
      {...(more && {
        foot: (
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
        ),
      })}
    >
      <ol className="q-timeline record">
        {planned !== undefined && (
          <li className="q-timeline__item">
            <b>{planned.running ? "A check is under way" : "Next check"}</b>
            <p className="q-text-s q-subtle">
              Its result becomes the next entry.
              {planned.at !== undefined && (
                <>
                  {" "}
                  <Time value={planned.at} />
                </>
              )}
            </p>
          </li>
        )}
        {shown.map((entry, i) => (
          <Entry key={entry.entry} entry={entry} detail={detail} withNextCheck={withNextCheck} now={now} last={i === shown.length - 1 && !more} />
        ))}
      </ol>
      {older.isError && <Notice tone="error">Older entries could not be loaded. {describeError(older.error)}</Notice>}
    </Card>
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
  const { what, rest, detail: more } = entryText(entry, detail.case.mapping, now, withNextCheck);
  const { from, to, run, rule } = entry;
  // The record of the ledger does not say how the observations were made. The run does, while it is on the page.
  const known = run && detail.runGroups.flatMap((group) => group.runs).find(({ id }) => id === run.id);
  const changed = to !== undefined && from !== undefined && from !== to;
  return (
    <li id={entryAnchor(entry.entry)} tabIndex={-1} className={`q-timeline__item ${toneOf(entry)}`} data-last={last ? "" : undefined}>
      <div className="wrap-anywhere">
        <span className="mr-2">
          <EntryLink entry={entry.entry} />
        </span>
        <b>{what}</b>
        {rest !== "" && ` ${rest}`}
        {changed && (
          <>
            {/[.:]$/.test(what) || rest === "" ? " " : ". "}
            {caseStates[from].label} to {caseStates[to].label}
          </>
        )}
        <VerdictMarks single={run?.policy.n === 1 || rule?.n === 1} relaxed={known?.state === "concluded" && known.netguard === "relaxed"} />
      </div>
      {(more !== "" || run !== undefined) && (
        <p className="q-text-s q-subtle wrap-anywhere">
          {more} {run !== undefined && <RunLink runId={run.id} className="inline-flex min-h-6 items-center max-md:min-h-11">See the run</RunLink>}
        </p>
      )}
      <p className="q-text-s q-subtlest flex flex-wrap items-center gap-x-2">
        <Time value={entry.at} />
        <Digest label={`digest of entry ${String(entry.entry)}`} value={entry.entryHash} />
      </p>
    </li>
  );
}
