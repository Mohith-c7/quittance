import type { ReactNode } from "react";

import { Slots } from "./Chain";
import { formatSpan, formatWait, useNow } from "./clock";
import { NotExposedIcon, PlannedIcon } from "./icons";
import { Note } from "./Notice";
import { RelaxedNetworkRules, SingleVantagePoint } from "./Outcome";
import { Time } from "./Time";

interface CleanRun {
  time: string;
  /** The ledger entry, usually a link to it. */
  entry: ReactNode;
}

interface ClosureProgressProps {
  /** How many clean runs the policy of this attempt asks for. */
  needed: number;
  /** The clean runs that are known here, the oldest first. */
  clean: readonly CleanRun[];
  /** How many there are, if that is more. */
  count?: number;
  /** When the first of them ended, if it is not known here. */
  since?: string | undefined;
  /** When the next run is planned, if it is. */
  next: string | undefined;
  /** The next run is under way. */
  running?: boolean;
  /** The shortest time between the first and the last clean run. 0 if the policy asks for none. */
  minimumMs: number;
  attempt: { start: string; end: string };
  /** After the count went back to 0: a sentence that names who still saw it. */
  reset?: ReactNode;
  single?: boolean;
  /** Some of the clean runs were made with relaxed network rules. */
  relaxed?: boolean;
}

/** More slots than this do not fit beside each other in the side column. */
const mostSlots = 5;

/** How close a case is to a verified closure. The text carries the values, the bars only repeat them. */
export function ClosureProgress(props: ClosureProgressProps) {
  const { needed, clean, count = clean.length, next, running = false, minimumMs, attempt, reset, single = false, relaxed = false } = props;
  const now = useNow().getTime();
  const at = (time: string) => new Date(time).getTime();
  const first = props.since ?? clean[0]?.time;
  const since = first === undefined ? 0 : Math.max(0, now - at(first));
  const left = at(attempt.end) - now;
  const planned = next !== undefined && count < needed;
  return (
    <div className="grid gap-3">
      {reset !== undefined && <Note tone="exposed">{reset}</Note>}
      {/* The slots show the same number. */}
      <p className={single || relaxed || count > needed || needed > mostSlots ? "flex flex-wrap items-center gap-x-2 gap-y-1" : "sr-only"}>
        {count > needed ? `${String(count)} clean runs, ${String(needed)} needed` : `${String(count)} of ${String(needed)} clean runs`}
        {single && <SingleVantagePoint />}
        {relaxed && <RelaxedNetworkRules />}
      </p>
      {needed <= mostSlots ? (
        <Slots
          slots={Array.from({ length: needed }, (_, i) => {
            const run = clean[clean.length - count + i];
            if (i < count) {
              return {
                ring: "clear",
                content: <NotExposedIcon className="size-4.5" />,
                children: run !== undefined && (
                  <>
                    <Time value={run.time} />
                    <div>{run.entry}</div>
                  </>
                ),
              };
            }
            if (running && i === count) {
              return { ring: "todo", content: <PlannedIcon className="size-4.5" />, children: "Under way" };
            }
            const isNext = planned && i === count;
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
      {next !== undefined && !planned && (
        <p className="text-small">
          Next run <Time value={next} />
        </p>
      )}
      {/* A policy can ask for no time between the runs. Then there is nothing to wait for. */}
      {minimumMs > 0 && (
        <Gauge
          label="Since the first clean run"
          value={first === undefined ? "None yet" : `${formatSpan(since)} of ${formatSpan(minimumMs)}`}
          share={since / minimumMs}
        />
      )}
      <Gauge
        label={
          <>
            Attempt {left > 0 ? "ends" : "ended"} <Time value={attempt.end} />
          </>
        }
        value={left > 0 ? `${formatWait(left)} left` : "No time left"}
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
