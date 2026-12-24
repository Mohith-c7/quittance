import { useState, type CSSProperties, type ReactNode } from "react";

import { Button } from "./Button";
import { formatClock, formatDay, useNow } from "./clock";
import { Duration } from "./Due";
import { PlannedIcon } from "./icons";
import { outcomes, reasonText, type Outcome } from "./Outcome";

export interface WitnessRun {
  id: string;
  time: string;
  /** Runs of the same attempt stand together under its name, such as "First fix". */
  attempt: string;
  /** Absent for a run that is planned. */
  verdict?: Outcome;
  /** The count of clean runs after this run, such as "Still 2 of 3". */
  cleanRuns?: string;
}

export interface Witness {
  name: string;
  /** Who runs the vantage point, such as "built in". */
  operatorClass: string;
  /** What it saw, by the id of the run. */
  results: Readonly<Record<string, { outcome: Outcome; reason: string }>>;
}

interface WitnessTableProps {
  /** Oldest first. */
  runs: readonly WitnessRun[];
  witnesses: readonly Witness[];
  chosen: string | undefined;
  onChoose: (runId: string) => void;
}

const shownRuns = 7;

/** A vantage point that decided the opposite of the verdict. One that could not tell contradicts nothing. */
function disagrees(outcome: Outcome, verdict: Outcome | undefined): boolean {
  return (
    (verdict === "exposed" && outcome === "not_exposed") || (verdict === "not_exposed" && outcome === "exposed")
  );
}

/** What each vantage point saw in the last runs, with the verdict of each run. */
export function WitnessTable({ runs, witnesses, chosen, onChoose }: WitnessTableProps) {
  const now = useNow();
  // Where the table ended before each step back; the newest runs come first.
  const [ends, setEnds] = useState<readonly number[]>([]);
  const end = Math.min(ends.at(-1) ?? runs.length, runs.length);
  const start = Math.max(0, end - shownRuns);
  const shown = runs.slice(start, end);

  const earlier = () => {
    // By attempt: the step ends with the attempt of the newest hidden run, unless that shows nothing new.
    const attempt = runs[start - 1]?.attempt;
    const endOfAttempt = runs.findLastIndex((run) => run.attempt === attempt) + 1;
    setEnds([...ends, endOfAttempt < end ? endOfAttempt : start]);
  };

  const attempts: { name: string; count: number }[] = [];
  for (const { attempt } of shown) {
    const last = attempts.at(-1);
    if (last?.name === attempt) last.count++;
    else attempts.push({ name: attempt, count: 1 });
  }

  return (
    <div>
      <table
        role="table"
        aria-label="What each vantage point saw"
        className="witness"
        style={{ "--runs": shown.length } as CSSProperties}
      >
        <colgroup>
          <col className="who" />
        </colgroup>
        <thead role="rowgroup">
          <tr role="row" className="attempts">
            <td role="cell" />
            {attempts.map(({ name, count }, i) => (
              <th key={i} role="columnheader" scope="colgroup" colSpan={count}>
                {name}
              </th>
            ))}
          </tr>
          <tr role="row" className="runs">
            <th role="columnheader" scope="col">
              <span className="sr-only">Vantage point</span>
            </th>
            {shown.map(({ id, time, verdict }) => {
              const date = new Date(time);
              const today = date.toISOString().slice(0, 10) === now.toISOString().slice(0, 10);
              return (
                <th key={id} role="columnheader" scope="col">
                  <button
                    type="button"
                    className="run"
                    title={time}
                    aria-pressed={id === chosen}
                    onClick={() => {
                      onChoose(id);
                    }}
                  >
                    {today ? "Today" : formatDay(date, now)} <span>{formatClock(date)}</span>
                    {verdict === undefined && <span className="sr-only">planned</span>}
                  </button>
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody role="rowgroup">
          {witnesses.map(({ name, operatorClass, results }) => (
            <tr key={name} role="row">
              <th role="rowheader" scope="row">
                {name} <span>{operatorClass}</span>
              </th>
              {shown.map(({ id, verdict }) => {
                const result = results[id];
                const differs = result !== undefined && disagrees(result.outcome, verdict);
                return (
                  <td
                    key={id}
                    role="cell"
                    data-chosen={id === chosen ? "" : undefined}
                    data-disagrees={differs ? "" : undefined}
                  >
                    {result !== undefined ? (
                      <Cell outcome={result.outcome}>
                        <span className="sr-only">{outcomes[result.outcome].label}: </span>
                        {reasonText(result.reason)}
                        {differs && (
                          <>
                            <br />
                            disagrees
                          </>
                        )}
                      </Cell>
                    ) : (
                      <Planned>{verdict === undefined ? "Planned" : "Not run"}</Planned>
                    )}
                  </td>
                );
              })}
            </tr>
          ))}
          <tr role="row" className="verdict">
            <th role="rowheader" scope="row">
              Verdict
            </th>
            {shown.map(({ id, verdict, time }) => (
              <td key={id} role="cell" data-outcome={verdict}>
                {verdict !== undefined ? (
                  <Cell outcome={verdict}>{outcomes[verdict].label}</Cell>
                ) : (
                  <Planned>{until(time, now)}</Planned>
                )}
              </td>
            ))}
          </tr>
          <tr role="row" className="streak">
            <th role="rowheader" scope="row">
              Clean runs
            </th>
            {shown.map(({ id, cleanRuns }) => (
              <td key={id} role="cell" data-chosen={id === chosen ? "" : undefined}>
                {cleanRuns}
              </td>
            ))}
          </tr>
        </tbody>
      </table>
      {(start > 0 || ends.length > 0) && (
        <div className="mt-2 flex flex-wrap gap-2">
          {start > 0 && <Button onClick={earlier}>Earlier runs ({start})</Button>}
          {ends.length > 0 && (
            <Button
              onClick={() => {
                setEnds(ends.slice(0, -1));
              }}
            >
              Later runs ({runs.length - end})
            </Button>
          )}
        </div>
      )}
    </div>
  );
}

function until(time: string, now: Date): ReactNode {
  const left = new Date(time).getTime() - now.getTime();
  if (left <= 0) return "Due now";
  return (
    <>
      In <Duration ms={left} />
    </>
  );
}

function Cell({ outcome, children }: { outcome: Outcome; children: ReactNode }) {
  const { Icon, color } = outcomes[outcome];
  return (
    <div className="cell">
      <Icon className={`size-4 ${color}`} />
      <span>{children}</span>
    </div>
  );
}

function Planned({ children }: { children: ReactNode }) {
  return (
    <div className="cell text-ink-2">
      <PlannedIcon />
      <span>{children}</span>
    </div>
  );
}
