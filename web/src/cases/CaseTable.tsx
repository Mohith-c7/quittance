import { Component, Fragment, memo, useDeferredValue, type MouseEvent, type ReactNode, type Ref, type RefObject } from "react";
import { Link } from "react-router";

import type { Case, CaseCounts, NextActor } from "../api/cases";
import { caseStates, type CaseState } from "../ui/CaseState";
import { formatCount } from "../ui/clock";
import { Due } from "../ui/Due";
import { DownIcon, UpIcon } from "../ui/icons";
import { outcomes, RelaxedNetworkRules, SingleVantagePoint } from "../ui/Outcome";
import { SeverityMark } from "../ui/Severity";
import { Skeleton } from "../ui/States";
import { CaseChain } from "./chain";
import { params, toAddress, withChange } from "./view";
import { claimLabel, groupNames, otherName, placeOf, runSummary, titleOf, waitText } from "./words";

/** A row can hold more icons than this only in a screen that nobody has. */
const mostMarks = 5;

/** About as many rows as a high screen shows. */
const atOnce = 30;

/** The actions that a row offers, because a person has to act and this version has the form for it. */
export type RowAction = "claim_fix" | "check_again";

export function rowAction({ nextStep }: Case): RowAction | undefined {
  if (nextStep.actor !== "you") return undefined;
  return nextStep.move === "claim_fix" || nextStep.move === "check_again" ? nextStep.move : undefined;
}

/** The columns that can be sorted, with the direction that comes first: the most urgent on top. */
const sortable = {
  Severity: ["severity", "-severity"],
  Exposure: ["title", "title"],
  State: ["state", "state"],
  "Last run": ["last_run", "-last_run"],
  Due: ["due", "due"],
} as const;

/** Whether one vantage point decided, or observations were made with relaxed rules. A mark beside the title says so. */
const isSingle = ({ lastRun, verification }: Case) => lastRun?.policy.n === 1 || verification?.rule.n === 1;
const isRelaxed = ({ lastRun }: Case) => lastRun?.netguard === "relaxed";

/** The states with the longest labels. Only a list that has one of them gives them their room. */
const longStates: ReadonlySet<CaseState> = new Set(["closed_verified", "closed_attested", "not_reproduced", "risk_accepted"]);

const columns = [
  { name: "Severity", className: "severity" },
  { name: "Exposure", className: "exposure" },
  { name: "State", className: "state" },
  { name: "Proof so far", className: "proof" },
  { name: "Last run", className: "seen" },
  { name: "Due", className: "due" },
  { name: "Next", className: "next" },
];

/** What the table tells its page. */
export interface TableListener {
  onSort: (sort: string) => void;
  onSelect: (id: string) => void;
  /** Goes to the page of the case. */
  onOpen: (id: string) => void;
  onMark: (id: string) => void;
  onMarkAll: () => void;
  onAct: (id: string, action: RowAction) => void;
  /** Goes to the page where the next step is done. */
  onGo: (to: string) => void;
}

interface CaseTableProps {
  ref?: Ref<HTMLTableElement>;
  /**
   * Always the same object with the newest functions in it. The page changes with every key, and the table with all of its
   * rows would be drawn each time for the sake of new functions.
   */
  listener: RefObject<TableListener | null>;
  /** With `groups`, those of each group together: see `inGroups`. */
  rows: readonly Case[];
  /** Rows are in groups by who has to act, with these numbers in each. Absent for every other order. */
  groups?: CaseCounts["nextActors"] | "unknown" | undefined;
  /** The only group that is shown, if the list is limited to one. */
  onlyGroup: string | undefined;
  sort: string;
  selected: string | undefined;
  /** The marked rows. Absent for a person who can do nothing with them. */
  marked?: ReadonlySet<string> | undefined;
  now: Date;
  compact: boolean;
  /** The address of this list and the text of its filter, which a group of it keeps. */
  address: string;
  text: string;
  /** Whether nothing more follows the rows, so that the groups without rows can be named. */
  complete: boolean;
  busy: boolean;
  loading?: boolean;
  /** Takes the place of the rows. The head stays. */
  instead?: ReactNode;
}

const actors: readonly NextActor[] = ["you", "check", "other", "nobody"];

/**
 * The rows of one group together, otherwise in the order of the server. It sends them so, but after an act the changed case
 * stays where it was until the list has been read again.
 */
export const inGroups = (rows: readonly Case[]): readonly Case[] =>
  rows.toSorted((a, b) => actors.indexOf(a.nextStep.actor) - actors.indexOf(b.nextStep.actor));

/** Every case once. One that moves while the pages are read, one after another, can be on two of them. */
export function withoutRepeats(rows: readonly Case[]): readonly Case[] {
  const seen = new Set<string>();
  const once = rows.filter(({ id }) => !seen.has(id) && seen.add(id));
  return once.length === rows.length ? rows : once;
}

/** The rows without the new ones that are more than a screen shows. */
function withFewNew(rows: readonly Case[], there: ReadonlySet<string>): readonly Case[] {
  let left = atOnce;
  return rows.filter(({ id }) => there.has(id) || left-- > 0);
}

/**
 * The list is read again while somebody uses it, and rows come, go and change their group. The row in use stays where it is on
 * the screen, and the page scrolls under it: else a press would meet another case. In use is the row with the focus, or that
 * under the pointer, or that of the open panel. The answer to another question, such as another order, begins at its top
 * instead. A class, because only this method of one runs before the page changes.
 */
class RowInUseStays extends Component<{ question: string; waiting: boolean }> {
  override getSnapshotBeforeUpdate(before: Readonly<{ question: string; waiting: boolean }>): { row: Element; top: number } | null {
    // While the answer is awaited, the rows are still those of the question before.
    if (before.question !== this.props.question || before.waiting) return null;
    const row = ["[data-case]:focus-within", "[data-case]:hover", "[data-case][data-selected]"]
      .map((which) => document.querySelector(which))
      .find((found) => found !== null);
    if (row == null) return null;
    const { top, bottom } = row.getBoundingClientRect();
    return bottom > 0 && top < window.innerHeight ? { row, top } : null;
  }

  override componentDidUpdate(_props: unknown, _state: unknown, before: { row: Element; top: number } | null) {
    if (before === null || !before.row.isConnected) return;
    const moved = before.row.getBoundingClientRect().top - before.top;
    if (Math.abs(moved) >= 1) window.scrollBy(0, moved);
  }

  override render() {
    return null;
  }
}

/** One table for all views of the cases. */
export const CaseTable = memo(function CaseTable(props: CaseTableProps) {
  const { ref, listener, rows, groups, onlyGroup, sort, selected, marked } = props;
  const { now, compact, address, text, complete, busy, instead, loading = false } = props;

  const caseAt = (event: MouseEvent) =>
    event.target instanceof Element ? event.target.closest<HTMLElement>("[data-case]")?.dataset["case"] : undefined;
  // One listener for all rows: a row then needs nothing that changes with the page, and is drawn again only if its
  // own case has changed.
  const onClick = (event: MouseEvent) => {
    const id = caseAt(event);
    if (id === undefined || !(event.target instanceof Element)) return;
    const act = event.target.closest<HTMLElement>("button.act")?.dataset["action"] as RowAction | undefined;
    if (act !== undefined) {
      listener.current?.onAct(id, act);
    } else if (event.target.closest(".pick") !== null) {
      // The whole cell belongs to the box, so that a press beside it does nothing else.
      if (event.target.closest("input") !== null) listener.current?.onMark(id);
    } else if (event.target.closest("a.title") !== null) {
      // With a key held it is a link like any other. A press opens the panel, and Enter, which has no count, the page.
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      if (event.detail > 0) listener.current?.onSelect(id);
      else listener.current?.onOpen(id);
    } else if (event.target.closest("a.act") !== null) {
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      listener.current?.onGo(event.target.closest("a.act")?.getAttribute("href") ?? "");
    } else if (window.getSelection()?.isCollapsed !== false) {
      listener.current?.onSelect(id);
    }
  };
  const onSort = (next: string) => {
    listener.current?.onSort(next);
  };
  const groupAddress = (actor?: NextActor) => {
    const search = new URLSearchParams(address.split("?")[1]);
    return toAddress(withChange(search, params.actor, actor === undefined ? [] : [actor]));
  };

  const span = columns.length + (marked === undefined ? 0 : 1);
  const shown = new Map<string, number>();
  for (const { nextStep } of rows) shown.set(nextStep.actor, (shown.get(nextStep.actor) ?? 0) + 1);
  const all = rows.length > 0 && rows.every(({ id }) => marked?.has(id) === true);

  const groupRow = (actor: NextActor) => {
    const here = shown.get(actor) ?? 0;
    const total = groups === "unknown" || groups === undefined ? undefined : Math.max(groups[actor], here);
    return (
      <tr key={actor} role="row" className="group">
        <th role="rowheader" scope="rowgroup" colSpan={span}>
          <div>
            <b>{groupNames[actor]}</b>
            <span className="font-normal text-ink-2">
              {total === undefined ? "" : here === total ? formatCount(total) : `${formatCount(here)} of ${formatCount(total)}`}
            </span>
            {onlyGroup !== undefined ? (
              <Link to={groupAddress()} state={{ text }} className="link font-normal">
                Show every group
              </Link>
            ) : (
              total !== undefined && (
                <Link to={groupAddress(actor)} state={{ text }} className="link font-normal">
                  {here === total ? "Show only these" : `Show all ${formatCount(total)}`}
                  <span className="sr-only">: {groupNames[actor]}</span>
                </Link>
              )
            )}
          </div>
        </th>
      </tr>
    );
  };

  // Of new rows only as many as are in view are painted first, and the others right after. Rows that were there already stay,
  // wherever they are now: the focus can be in one of them.
  const settled = useDeferredValue(rows);
  const drawn = settled === rows ? rows : withFewNew(rows, new Set(settled.map(({ id }) => id)));

  const body: ReactNode[] = [];
  let last: NextActor | undefined;
  for (const row of drawn) {
    const { actor } = row.nextStep;
    if (groups !== undefined && actor !== last) {
      body.push(groupRow(actor));
      last = actor;
    }
    body.push(
      <CaseRow
        key={row.id}
        of={row}
        selected={row.id === selected}
        marked={marked === undefined ? undefined : marked.has(row.id)}
        now={now}
      />,
    );
  }
  // What the rows do not reach yet: without this, a long first group would hide that there are others.
  if (groups !== undefined && groups !== "unknown" && !complete && last !== undefined && drawn.length === rows.length) {
    for (const actor of actors) if (groups[actor] > 0 && !shown.has(actor)) body.push(groupRow(actor));
  }

  return (
    <table
      ref={ref}
      role="table"
      aria-label="Cases"
      aria-busy={busy || undefined}
      className="cases"
      data-marks={marked === undefined ? undefined : ""}
      data-compact={compact ? "" : undefined}
      data-panel={selected !== undefined ? "" : undefined}
      data-short-states={rows.some(({ state }) => longStates.has(state)) ? undefined : ""}
      data-single={rows.some((row) => isSingle(row) || isRelaxed(row)) ? "" : undefined}
      data-text={rows.some(({ lastRun }) => lastRun !== undefined && lastRun.results.length > mostMarks) ? "" : undefined}
    >
      <thead role="rowgroup">
        <tr role="row">
          {marked !== undefined && (
            <th role="columnheader" scope="col" className="pick">
              <input
                type="checkbox"
                aria-label="Select all cases shown"
                checked={all}
                ref={(box) => {
                  if (box !== null) box.indeterminate = !all && marked.size > 0;
                }}
                onChange={() => {
                  listener.current?.onMarkAll();
                }}
              />
            </th>
          )}
          {columns.map(({ name, className }) => (
            <ColumnHead key={name} name={name} className={className} sort={sort} onSort={onSort} />
          ))}
        </tr>
      </thead>
      <RowInUseStays question={address} waiting={busy} />
      <tbody role="rowgroup" onClick={onClick}>
        {instead !== undefined ? (
          <tr role="row" className="instead">
            <td role="cell" colSpan={span}>
              {instead}
            </td>
          </tr>
        ) : loading ? (
          Array.from({ length: 12 }, (_, row) => (
            <tr key={row} aria-hidden="true" className="case">
              {marked !== undefined && <td className="pick" />}
              {columns.map(({ name, className }, i) => (
                <td key={name} className={className}>
                  <Skeleton index={row + i} />
                </td>
              ))}
            </tr>
          ))
        ) : (
          body
        )}
      </tbody>
    </table>
  );
});

interface ColumnHeadProps {
  name: string;
  className: string;
  sort: string;
  onSort: (sort: string) => void;
}

function ColumnHead({ name, className, sort, onSort }: ColumnHeadProps) {
  if (!(name in sortable)) {
    return (
      <th role="columnheader" scope="col" className={className}>
        {name}
      </th>
    );
  }
  const [field, first] = sortable[name as keyof typeof sortable];
  const now = sort === field ? "ascending" : sort === `-${field}` ? "descending" : undefined;
  const other = first.startsWith("-") ? field : `-${field}`;
  return (
    <th role="columnheader" scope="col" className={className} aria-sort={now ?? "none"}>
      <button
        type="button"
        className="sort"
        onClick={() => {
          onSort(sort === first ? other : first);
        }}
      >
        {name}
        {now === "ascending" && <UpIcon className="size-3" />}
        {now === "descending" && <DownIcon className="size-3" />}
      </button>
    </th>
  );
}

interface CaseRowProps {
  of: Case;
  selected: boolean;
  marked: boolean | undefined;
  now: Date;
}

const CaseRow = memo(function CaseRow({ of: c, selected, marked, now }: CaseRowProps) {
  const { label, Icon, color } = caseStates[c.state];
  const action = rowAction(c);
  const title = titleOf(c);
  const { lastRun } = c;
  const wait = action === undefined ? waitText(c, now) : "";
  const name = c.nextStep.actor === "other" && c.nextStep.who === "person" ? otherName(c.nextStep) : undefined;
  const place = placeOf(c);
  return (
    <tr role="row" className="case" data-case={c.id} data-selected={selected ? "" : undefined}>
      {marked !== undefined && (
        <td role="cell" className="pick">
          <input type="checkbox" aria-label={`Select ${title}, ${c.hostname}`} checked={marked} onChange={ignore} />
        </td>
      )}
      <td role="cell" className="severity">
        <SeverityMark severity={c.severity} />
      </td>
      <td role="cell" className="exposure">
        <div>
          {/* Not a Link: each of them would be drawn again at every change of the address, so at every step with j. */}
          <a href={`/cases/${c.id}`} title={title} className="title">
            {title}
          </a>
          <span className="host" title={c.hostname}>
            <BreakAfterDots>{c.hostname}</BreakAfterDots>
          </span>
          {isSingle(c) && <SingleVantagePoint />}
          {isRelaxed(c) && <RelaxedNetworkRules />}
        </div>
      </td>
      <td role="cell" className="state">
        <span className="inline-flex items-center gap-1.5 font-medium">
          <Icon className={`size-4 ${color}`} />
          {label}
        </span>
      </td>
      <td role="cell" className="proof">
        <CaseChain of={c} />
      </td>
      <td role="cell" className="seen">
        {lastRun === undefined ? (
          <span className="text-small text-ink-2">{c.mapping.verifiable ? "Not run" : "No recipe"}</span>
        ) : (
          <div>
            {lastRun.results.length <= mostMarks && (
              <span className="marks" aria-hidden="true">
                {lastRun.results.map((result) => {
                  if (result.state !== "observed") return <span key={result.vantage.id} title={result.vantage.name} className="grid size-4 place-items-center text-ink-2">–</span>;
                  const { Icon: Mark, color: tone } = outcomes[result.outcome];
                  return (
                    <span key={result.vantage.id} title={result.vantage.name}>
                      <Mark className={`size-4 ${tone}`} />
                    </span>
                  );
                })}
              </span>
            )}
            <span className={lastRun.results.length <= mostMarks ? "seen-text" : "seen-alone"} title={runSummary(lastRun)}>
              <KeepTogether>{runSummary(lastRun)}</KeepTogether>
            </span>
          </div>
        )}
      </td>
      <td role="cell" className="due">
        <Due value={c.dueAt} now={now} />
      </td>
      <td role="cell" className="next">
        {place !== undefined ? (
          <a href={place} title={wait} className="act">
            <span className="step">
              <BreakAfterDots>{wait}</BreakAfterDots>
              <span className="sr-only">
                : {title}, {c.hostname}
              </span>
            </span>
          </a>
        ) : action === undefined ? (
          <span className="wait" title={wait}>
            {name !== undefined && <span className="who">{name}</span>}
            <KeepTogether>{wait.slice(name?.length ?? 0)}</KeepTogether>
          </span>
        ) : (
          <button type="button" className="act" data-action={action}>
            {action === "claim_fix" ? claimLabel(c) : "Check again"}
            <span className="sr-only">
              : {title}, {c.hostname}
            </span>
          </button>
        )}
      </td>
    </tr>
  );
});

/** "2 of 3", "not exposed" and "27 Dec" stay on one line. */
function KeepTogether({ children: text }: { children: string }) {
  return text.split(/(\d+ of \d+|not exposed|\d+ [A-Z][a-z]+)/).map((part, i) =>
    i % 2 === 0 ? (
      part
    ) : (
      <span key={i} className="whitespace-nowrap">
        {part}
      </span>
    ),
  );
}

/** A host name breaks after a dot where it needs two lines. */
function BreakAfterDots({ children: text }: { children: string }) {
  return text.split(/(?<=\.)/).map((label, i) => (
    <Fragment key={i}>
      {i > 0 && <wbr />}
      {label}
    </Fragment>
  ));
}

/** The table listens for all of its rows. */
const ignore = () => undefined;
