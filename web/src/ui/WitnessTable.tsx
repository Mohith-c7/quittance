import { Fragment, useState, type CSSProperties, type ReactNode } from "react";

import { Button } from "./Button";
import { formatClock, formatCount, formatDay, useNow } from "./clock";
import { Duration } from "./Due";
import { PlannedIcon } from "./icons";
import { missingText, outcomes, reasonText, VerdictMarks, type Outcome } from "./Outcome";

export interface WitnessRun {
  id: string;
  time: string;
  /** Runs of the same attempt stand together under its name, such as "First fix". */
  attempt: string;
  /** Absent for a run that is planned or under way. */
  verdict?: Outcome;
  running?: boolean;
  /** The policy of the run had one vantage point. */
  single?: boolean;
  /** Its observations were made with relaxed network rules. */
  relaxed?: boolean;
  /** The count of clean runs after this run, such as "Still 2 of 3". */
  cleanRuns?: string;
}

export type WitnessResult = { outcome: Outcome; reason: string } | { missing: keyof typeof missingText };

export interface Witness {
  /** Not the name, which a new vantage point can have after another one was revoked. */
  id: string;
  name: string;
  /** Who runs the vantage point, such as "built in". */
  operatorClass: string;
  /** What it saw, by the id of the run. */
  results: Readonly<Record<string, WitnessResult>>;
}

interface WitnessTableProps {
  /** Oldest first. */
  runs: readonly WitnessRun[];
  /** Runs before those, which the server still has. */
  notLoaded?: number;
  /** Loads them. Called when a person goes back to them. */
  onLoad?: () => void;
  loading?: boolean;
  witnesses: readonly Witness[];
  chosen: string | undefined;
  onChoose: (runId: string) => void;
}

const shownRuns = 7;

/** A vantage point that decided the opposite of the verdict. One that could not tell contradicts nothing. */
export function disagrees(outcome: Outcome, verdict: Outcome | undefined): boolean {
  return (
    (verdict === "exposed" && outcome === "not_exposed") || (verdict === "not_exposed" && outcome === "exposed")
  );
}

/** What each vantage point saw in the last runs, with the verdict of each run. */
export function WitnessTable(props: WitnessTableProps) {
  const { runs, notLoaded = 0, onLoad, loading = false, witnesses, chosen, onChoose } = props;
  const now = useNow();
  // How many of the newest runs are left out, before each step back. A run that is added meanwhile changes nothing.
  const [skips, setSkips] = useState<readonly number[]>([]);
  // A run from the address can be older than those that are shown first.
  const at = runs.findIndex(({ id }) => id === chosen);
  const [found, setFound] = useState(false);
  if (!found && at >= 0) {
    setFound(true);
    if (at < runs.length - shownRuns) setSkips([runs.length - Math.min(runs.length, at + shownRuns)]);
  }
  const end = Math.max(Math.min(shownRuns, runs.length), runs.length - (skips.at(-1) ?? 0));
  const start = Math.max(0, end - shownRuns);
  const shown = runs.slice(start, end);

  const goBack = () => {
    // By attempt: the step ends with the attempt of the newest hidden run, unless that shows nothing new.
    const attempt = runs[start - 1]?.attempt;
    const endOfAttempt = runs.findLastIndex((run) => run.attempt === attempt) + 1;
    setSkips([...skips, runs.length - (endOfAttempt < end ? endOfAttempt : start)]);
  };
  // The runs before those that are here have to come from the server first.
  const [waiting, setWaiting] = useState(false);
  if (waiting && notLoaded === 0) {
    setWaiting(false);
    goBack();
  }
  const earlier = () => {
    if (notLoaded === 0) {
      goBack();
      return;
    }
    setWaiting(true);
    onLoad?.();
  };

  const attempts: { name: string; count: number }[] = [];
  for (const { attempt } of shown) {
    const last = attempts.at(-1);
    if (last?.name === attempt) last.count++;
    else attempts.push({ name: attempt, count: 1 });
  }

  return (
    <div className="q-frame">
      <div className="q-tablewrap">
        <table
          role="table"
          aria-label="What each vantage point saw"
          className="q-table q-witness witness"
          data-many={shown.length > 3 ? "" : undefined}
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
              {shown.map(({ id, time, verdict, running }) => {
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
                      {verdict === undefined && <span className="sr-only">{running === true ? "under way" : "planned"}</span>}
                    </button>
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody role="rowgroup">
            {witnesses.map(({ id: witness, name, operatorClass, results }) => (
              <tr key={witness} role="row">
                <th role="rowheader" scope="row">
                  <b>{name}</b> <span>{operatorClass}</span>
                </th>
                {shown.map(({ id, verdict, running }) => {
                  const result = results[id];
                  const seen = result !== undefined && "outcome" in result ? result : undefined;
                  const differs = seen !== undefined && disagrees(seen.outcome, verdict);
                  return (
                    <td
                      key={id}
                      role="cell"
                      data-chosen={id === chosen ? "" : undefined}
                      data-disagrees={differs ? "" : undefined}
                    >
                      {seen !== undefined ? (
                        <Cell outcome={seen.outcome}>
                          <span className="sr-only">{outcomes[seen.outcome].label}: </span>
                          <Hyphenated>{reasonText(seen.reason)}</Hyphenated>
                          {differs && <span className="q-lozenge q-lozenge--outline q-tone-neutral mt-0.5 flex w-fit">disagrees</span>}
                        </Cell>
                      ) : result !== undefined && "missing" in result && result.missing !== "waiting" ? (
                        <Nothing>{missingText[result.missing]}</Nothing>
                      ) : verdict === undefined ? (
                        <Planned>{running === true ? missingText.waiting : "Planned"}</Planned>
                      ) : (
                        <Nothing>Not run</Nothing>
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
              {shown.map(({ id, verdict, time, running, single = false, relaxed = false }) => (
                <td key={id} role="cell">
                  {verdict !== undefined ? (
                    <>
                      <VerdictCell outcome={verdict} />
                      {/* A phone has no room for it here. The evidence below has it. */}
                      <div className="@max-[36rem]/frame:sr-only">
                        <VerdictMarks single={single} relaxed={relaxed} />
                      </div>
                    </>
                  ) : (
                    <Planned>{running === true ? "Under way" : until(time, now)}</Planned>
                  )}
                </td>
              ))}
            </tr>
            {shown.some(({ cleanRuns }) => cleanRuns !== undefined) && (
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
            )}
          </tbody>
        </table>
      </div>
      {(start + notLoaded > 0 || end < runs.length) && (
        <div className="q-card__foot">
          {start + notLoaded > 0 && (
            <Button size="small" pending={loading} pendingLabel="Loading…" onClick={earlier}>
              Earlier runs ({formatCount(start + notLoaded)})
            </Button>
          )}
          {end < runs.length && (
            <Button
              size="small"
              onClick={() => {
                setSkips(skips.slice(0, -1));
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
  const { mark = "", tone } = outcomes[outcome];
  return (
    <div className="cell">
      <span aria-hidden="true" className={`q-outcome ${mark} ${tone}`} />
      <span className="words">{children}</span>
    </div>
  );
}

/** A label, and on a phone the mark alone, as in the rows above. */
function VerdictCell({ outcome }: { outcome: Outcome }) {
  const { label, mark = "", tone } = outcomes[outcome];
  return (
    <div className="cell">
      <span aria-hidden="true" className={`q-outcome only-phone ${mark} ${tone}`} />
      <span className="words">
        <span className={`q-lozenge q-lozenge--wrap ${tone}`}>{label}</span>
      </span>
    </div>
  );
}

/** The longest words of the reasons can break between these two parts, with a hyphen, where a column is narrower than they are. */
function Hyphenated({ children: text }: { children: string }) {
  return text.split(/(?<=\bunreach)(?=able\b)|(?<=\bcertifi)(?=cate\b)/i).map((part, i) => (
    <Fragment key={i}>
      {i > 0 && <span className="hyphen" />}
      {part}
    </Fragment>
  ));
}

/** A vantage point without an outcome. A phone shows only drawings, so the stroke stands for the words there. */
function Nothing({ children }: { children: string }) {
  return (
    <div className="cell text-text-subtlest">
      <svg viewBox="0 0 16 16" aria-hidden="true" className="q-icon only-phone">
        <path d="M5 8h6" />
      </svg>
      <span className="words">{children}</span>
    </div>
  );
}

function Planned({ children }: { children: ReactNode }) {
  return (
    <div className="cell text-text-subtle">
      <PlannedIcon />
      <span className="words">{children}</span>
    </div>
  );
}
