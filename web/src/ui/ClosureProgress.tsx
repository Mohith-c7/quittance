import type { ReactNode } from "react";

import { Slots } from "./Chain";
import { formatDuration, formatHours, useNow } from "./clock";
import { NotExposedIcon, PlannedIcon } from "./icons";
import { Note } from "./Notice";
import { SingleVantagePoint } from "./Outcome";
import { Time } from "./Time";

interface CleanRun {
  time: string;
  /** The ledger entry, usually a link to it. */
  entry: ReactNode;
}

interface ClosureProgressProps {
  /** How many clean runs the policy of this attempt asks for. */
  needed: number;
  clean: readonly CleanRun[];
  /** When the next run is planned, if it is. */
  next: string | undefined;
  /** The shortest time between the first and the last clean run. */
  minimumMs: number;
  attempt: { start: string; end: string };
  /** After the count went back to 0: a sentence that names who still saw it. */
  reset?: ReactNode;
  single?: boolean;
}

/** More slots than this do not fit beside each other in the side column. */
const mostSlots = 5;

/** How close a case is to a verified closure. The text carries the values, the bars only repeat them. */
export function ClosureProgress(props: ClosureProgressProps) {
  const { needed, clean, next, minimumMs, attempt, reset, single = false } = props;
  const now = useNow().getTime();
  const at = (time: string) => new Date(time).getTime();
  const first = clean[0];
  const since = first === undefined ? 0 : Math.max(0, now - at(first.time));
  const left = at(attempt.end) - now;
  const planned = next !== undefined && clean.length < needed;
  return (
    <div className="grid gap-3">
      {reset !== undefined && <Note tone="exposed">{reset}</Note>}
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1">
        {clean.length} of {needed} clean runs
        {single && <SingleVantagePoint />}
      </p>
      {needed <= mostSlots ? (
        <Slots
          slots={Array.from({ length: needed }, (_, i) => {
            const run = clean[i];
            if (run !== undefined) {
              return {
                ring: "clear",
                content: <NotExposedIcon className="size-4.5" />,
                children: (
                  <>
                    <Time value={run.time} />
                    <div>{run.entry}</div>
                  </>
                ),
              };
            }
            const isNext = planned && i === clean.length;
            return {
              ring: "todo",
              content: isNext && <PlannedIcon className="size-4.5" />,
              children: isNext ? (
                <>
                  <Time value={next} />
                  <div className="text-ink-2">planned</div>
                </>
              ) : (
                <span className="text-ink-2">Not run</span>
              ),
            };
          })}
        />
      ) : (
        <ol className="grid gap-1 text-small">
          {clean.map((run) => (
            <li key={run.time} className="flex gap-2">
              <NotExposedIcon className="mt-px size-4 text-clear" />
              <Time value={run.time} />
              {run.entry}
            </li>
          ))}
          {planned && (
            <li className="flex gap-2 text-ink-2">
              <PlannedIcon className="mt-px size-4" />
              <Time value={next} />
              planned
            </li>
          )}
        </ol>
      )}
      <Gauge
        label="Since the first clean run"
        value={first === undefined ? "None yet" : `${formatHours(since)} of ${formatHours(minimumMs)}`}
        share={minimumMs === 0 ? 1 : since / minimumMs}
      />
      <Gauge
        label={
          <>
            Attempt {left > 0 ? "ends" : "ended"} <Time value={attempt.end} />
          </>
        }
        value={left > 0 ? `${formatDuration(left)} left` : "No time left"}
        share={(now - at(attempt.start)) / (at(attempt.end) - at(attempt.start))}
      />
    </div>
  );
}

function Gauge({ label, value, share }: { label: ReactNode; value: string; share: number }) {
  return (
    <div>
      <p className="mb-1 flex flex-wrap justify-between gap-x-3 text-small">
        <span>{label}</span>
        <span className="whitespace-nowrap">{value}</span>
      </p>
      <svg viewBox="0 0 300 6" preserveAspectRatio="none" aria-hidden="true" className="h-1.5 w-full">
        <rect width="300" height="6" rx="3" className="fill-line forced-colors:fill-none forced-colors:stroke-current" />
        <rect width={300 * Math.min(1, Math.max(0, share))} height="6" rx="3" className="fill-ink-2" />
      </svg>
    </div>
  );
}
