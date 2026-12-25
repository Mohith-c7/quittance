import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";

import { countCases, listCases, type Case, type CaseActionName, type CaseCounts, type CaseState, type NextActor } from "../api/cases";
import { ApiError } from "../api/client";
import { describeError } from "../api/errors";
import { useDomainDetail } from "../domains/data";
import { useEntryShown } from "../ledger/head";
import { usePreference } from "../preference";
import { usePermission } from "../session/session";
import { BulkBar } from "../ui/BulkBar";
import { Button, ButtonLink } from "../ui/Button";
import { CaseStateMark, caseStates } from "../ui/CaseState";
import { formatCount, useNow } from "../ui/clock";
import { FilterBar, type Facet } from "../ui/FilterBar";
import { AlertIcon, DownIcon, RowsIcon } from "../ui/icons";
import { useShortcut } from "../ui/keyboard";
import { useList } from "../ui/List";
import { Menu, MenuItem } from "../ui/Menu";
import { Note, Notice } from "../ui/Notice";
import { severities, SeverityMark, type Severity } from "../ui/Severity";
import { EmptyState, ErrorState, NoMatch, PartialNote, Refused } from "../ui/States";
import { ViewTabs } from "../ui/ViewTabs";
import { BulkForm, type BulkAct } from "./BulkForm";
import { CaseForm } from "./CaseForms";
import { CasePanel } from "./CasePanel";
import { CaseTable, inGroups, withoutRepeats, type TableListener } from "./CaseTable";
import { untilNextLookAtList, useCaseDetail, useCasesKey } from "./data";
import { densityPreference, filterOf, params as names, readAddress, toAddress, views, withChange, type ListState } from "./view";
import { FirstSteps } from "./FirstSteps";
import { groupNames } from "./words";

/** Two states do not occur before phase 5, but they are in the contract and in the filter as soon as a case has them. */
const laterStates: readonly CaseState[] = ["closed_attested", "risk_accepted"];

const viewLabels: Readonly<Record<string, string>> = Object.fromEntries(views.map(({ id, label }) => [id, label]));

/** All cases in one table: what needs somebody comes first, and says what it needs. */
export function CasesPage() {
  const [search, setSearch] = useSearchParams();
  const location = useLocation() as { state: unknown };
  const navigate = useNavigate();
  const address = readAddress(search, location.state);
  const filter = filterOf(address);
  const { view, states, severities: chosenSeverities, actor, text, sort, domainId, blocked } = address;
  const listState: ListState = { text };

  const list = useList(
    useCasesKey("list", filter, sort),
    (cursor, signal) => listCases(filter, sort, cursor, signal),
    { keepPrevious: true, readAgainAfter: (cases) => untilNextLookAtList(cases, Date.now()) },
  );
  const { query, showMore } = list;
  const grouped = sort === "next";
  const rows = useMemo(() => {
    const once = withoutRepeats(list.rows);
    return grouped ? inGroups(once) : once;
  }, [grouped, list.rows]);
  const numbers = useQuery({
    queryKey: useCasesKey("counts", filter),
    queryFn: ({ signal }) => countCases(filter, signal),
    placeholderData: keepPreviousData,
    // With the rows, so that the numbers above them belong to them.
    refetchInterval: ({ state }) => state.data !== undefined && untilNextLookAtList(list.rows, Date.now()),
  });
  const counts = numbers.data;
  useEntryShown(Math.max(0, ...rows.map(({ version }) => version)));

  const canReadDomains = usePermission("domain.read");
  const domain = useDomainDetail(canReadDomains ? domainId : undefined).data?.domain.name;
  const now = useNow();
  const [density, setDensity] = usePreference(densityPreference);
  const canWork = usePermission("case.work");
  const canAdd = usePermission("finding.create");

  useEffect(() => {
    document.title = `${viewLabels[view] === undefined || view === "open" ? "Cases" : `Cases: ${viewLabels[view]}`} · Quittance`;
  }, [view]);

  // Marks belong to the list in which they were made.
  const [marked, setMarked] = useState<ReadonlySet<string>>(new Set());
  const listName = JSON.stringify([filter, sort]);
  const [markedIn, setMarkedIn] = useState(listName);
  if (markedIn !== listName) {
    setMarkedIn(listName);
    setMarked(new Set());
  }

  // ---------- the address ----------

  const go = (next: URLSearchParams, { state = listState, replace = false }: { state?: ListState; replace?: boolean } = {}) => {
    setSearch(next, { state, replace });
  };
  const changeList = (name: string, values: readonly string[]) => {
    go(withChange(search, name, values));
  };
  const clear = () => {
    const next = new URLSearchParams(view === "open" ? [] : [[names.view, view]]);
    if (address.selected !== undefined) next.set(names.selected, address.selected);
    go(next, { state: {} });
  };

  // ---------- the selected case ----------

  const table = useRef<HTMLTableElement>(null);
  const titleOfRow = (id: string) => table.current?.querySelector<HTMLElement>(`[data-case="${CSS.escape(id)}"] a.title`) ?? null;
  const at = rows.findIndex(({ id }) => id === address.selected);
  // A link can name a case that the list does not show, or not any more.
  const elsewhere = useCaseDetail(at === -1 ? address.selected : undefined);
  const found: Case | undefined = rows[at] ?? elsewhere.data?.case;
  // A case that leaves the list while its panel is open is asked for by itself, and the panel stays meanwhile.
  const [lastFound, setLastFound] = useState(found);
  if (found !== undefined && found !== lastFound) setLastFound(found);
  const selected = found ?? (lastFound?.id === address.selected && !elsewhere.isError ? lastFound : undefined);
  const [slide, setSlide] = useState(false);
  const select = (id: string) => {
    // The first case is a step that Back undoes. Going on to others is not.
    const next = new URLSearchParams(search);
    next.set(names.selected, id);
    setSlide(address.selected === undefined);
    go(next, { replace: address.selected !== undefined });
  };
  const close = () => {
    const next = new URLSearchParams(search);
    next.delete(names.selected);
    go(next, { replace: true });
  };
  const step = (by: 1 | -1) => {
    const next = selected === undefined ? undefined : rows[at === -1 ? 0 : at + by];
    return next && (() => { select(next.id); });
  };
  const move = (by: 1 | -1) => {
    const focused = document.activeElement?.closest<HTMLElement>("[data-case]")?.dataset["case"];
    const from = address.selected !== undefined ? at : rows.findIndex(({ id }) => id === focused);
    const next = rows[from === -1 ? 0 : Math.min(rows.length - 1, Math.max(0, from + by))];
    if (next === undefined) return;
    select(next.id);
    const title = titleOfRow(next.id);
    title?.scrollIntoView({ block: "nearest" });
    // Where the panel lies over the list it keeps the focus.
    if (document.activeElement?.closest("aside") === null || address.selected === undefined) title?.focus();
  };
  useShortcut("j", "Next case", () => {
    move(1);
  });
  useShortcut("k", "Previous case", () => {
    move(-1);
  });

  // ---------- acts ----------

  const [form, setForm] = useState<{ action: CaseActionName; of: Case }>();
  const act = (id: string, action: CaseActionName) => {
    const of = rows.find((row) => row.id === id) ?? (selected?.id === id ? selected : undefined);
    if (of !== undefined) setForm({ action, of });
  };

  const [bulk, setBulk] = useState<{ action: BulkAct; of: readonly Case[] }>();
  const markedRows = rows.filter(({ id }) => marked.has(id));
  const mark = (id: string) => {
    const next = new Set(marked);
    if (!next.delete(id)) next.add(id);
    setMarked(next);
  };
  const markFocused = () => {
    const focused = document.activeElement?.closest<HTMLElement>("[data-case]")?.dataset["case"];
    const id = address.selected ?? focused;
    if (id !== undefined && rows.some((row) => row.id === id)) mark(id);
  };

  const listAddress = toAddress(withoutSelection(search));
  const back = { list: listAddress, text };

  const listener = useRef<TableListener>(null);
  useEffect(() => {
    listener.current = {
      onSort: (next) => {
        changeList(names.sort, [next]);
      },
      onSelect: select,
      onOpen: (id) => void navigate(`/cases/${id}`, { state: back }),
      onMark: mark,
      onMarkAll: () => {
        setMarked(markedRows.length === rows.length ? new Set() : new Set(rows.map(({ id }) => id)));
      },
      onAct: act,
      onGo: (to) => void navigate(to),
    };
  });

  // ---------- what the rows show ----------

  const refusal = query.error instanceof ApiError && query.error.code === "validation_failed" ? query.error : undefined;
  const filtered = states.length > 0 || chosenSeverities.length > 0 || actor !== undefined || domainId !== undefined || blocked || text !== "";
  // The rows of the last question stay until those of the next one are there, but not for long.
  const waiting = query.isPending || query.isPlaceholderData;
  const slow = useSlow(waiting);
  // Numbers that leave no room for the pages that follow are older than the rows, so they say nothing about the total.
  const outdated = counts !== undefined && query.hasNextPage && counts.matching <= rows.length;
  const total = counts === undefined || outdated || numbers.isPlaceholderData || numbers.isError ? undefined : Math.max(counts.matching, rows.length);
  const facets: Facet[] = [
    {
      id: names.state,
      label: "State",
      chosen: states,
      options: (Object.keys(caseStates) as CaseState[])
        .filter((state) => !laterStates.includes(state) || (counts?.states[state] ?? 0) > 0 || states.includes(state))
        .map((state) => ({ value: state, label: <CaseStateMark state={state} />, ...(counts && { count: counts.states[state] }) })),
    },
    {
      id: names.severity,
      label: "Severity",
      chosen: chosenSeverities,
      options: (Object.keys(severities) as Severity[]).map((severity) => ({
        value: severity,
        label: <SeverityMark severity={severity} />,
        ...(counts && { count: counts.severities[severity] }),
      })),
    },
  ];

  const instead =
    refusal !== undefined ? (
      <Refused title="The server does not know one of these filters" actions={<Button onClick={() => { go(new URLSearchParams(), { state: {} }); }}>Show the open cases</Button>}>
        {Object.values(refusal.fields).join(" ") || refusal.message}
      </Refused>
    ) : query.isError && query.data === undefined ? (
      <ErrorState
        title="The cases could not be loaded"
        error={query.error}
        retrying={query.isFetching}
        onRetry={() => void query.refetch()}
      />
    ) : !waiting && rows.length === 0 ? (
      <Nothing view={view} filtered={filtered} counts={counts} describe={describeFilters({ states, chosenSeverities, actor, text, domain: domainId === undefined ? undefined : (domain ?? "this domain"), blocked })} onClear={clear} canAdd={canAdd} />
    ) : undefined;

  return (
    <div className="-mx-gutter">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-gutter pb-2.5">
        <h1>Cases</h1>
        <ViewTabs
          label="Views"
          current={view}
          views={views.map(({ id, label }) => ({
            id,
            label,
            to: id === "open" ? "/cases" : `/cases?${names.view}=${id}`,
            ...(counts !== undefined && { count: counts.views[id] }),
          }))}
        />
        <div className="ml-auto flex items-center gap-2">
          <Button
            variant="quiet"
            className="max-md:hidden"
            aria-pressed={density === "compact"}
            onClick={() => {
              setDensity(density === "compact" ? "default" : "compact");
            }}
          >
            <RowsIcon />
            Compact
          </Button>
          {/* A new organisation finds its first steps in place of the rows, in the order in which they work. */}
          {canAdd && !(counts?.views.all === 0 && !filtered && canReadDomains) && (
            <>
              <ButtonLink to="/cases/new" className="max-md:hidden">
                Add a finding
              </ButtonLink>
              <ButtonLink to="/cases/import" className="max-md:hidden">
                Import findings
              </ButtonLink>
              <div className="md:hidden">
                <Menu trigger={<>Add <DownIcon /></>}>
                  <MenuItem text="Add a finding" onSelect={() => void navigate("/cases/new")} />
                  <MenuItem text="Import findings" onSelect={() => void navigate("/cases/import")} />
                </Menu>
              </div>
            </>
          )}
        </div>
      </div>
      <div className="px-gutter pb-2.5">
        <FilterBar
          label="Filter cases"
          hint="Filter by host or title"
          text={text}
          onText={(typed) => {
            go(withChange(search, names.selected, address.selected === undefined ? [] : [address.selected]), { state: { text: typed }, replace: true });
          }}
          facets={facets}
          onFacet={changeList}
          onClear={clear}
        >
          {grouped ? (
            "Sorted by who must act, then by due date"
          ) : (
            <button
              type="button"
              className="link"
              onClick={() => {
                changeList(names.sort, []);
              }}
            >
              Sort by who must act
            </button>
          )}
        </FilterBar>
      </div>
      {(domainId !== undefined || blocked) && (
        <div className="px-gutter pb-2.5">
          <Note>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span>
                Only cases{domainId !== undefined && <> under {domain === undefined ? "one domain" : <Link to={`/domains/${domainId}`} className="link">{domain}</Link>}</>}
                {blocked && " whose checks are stopped, because the proof of their domain does not hold"}.
              </span>
              <button
                type="button"
                className="link max-md:min-h-11"
                onClick={() => {
                  const next = withChange(withChange(search, names.domain, []), names.blocked, []);
                  go(next);
                }}
              >
                Show those of every domain
              </button>
            </div>
          </Note>
        </div>
      )}
      {numbers.isError && refusal === undefined && !query.isError && (
        <div className="px-gutter pb-2.5">
          <PartialNote
            action={
              <Button pending={numbers.isFetching} pendingLabel="Trying…" onClick={() => void numbers.refetch()}>
                Try again
              </Button>
            }
          >
            <b>The numbers of cases could not be loaded.</b> The rows below are complete, but the views and groups have no counts.
          </PartialNote>
        </div>
      )}
      {elsewhere.isError && at === -1 && (
        <div className="px-gutter pb-2.5">
          <Notice tone="error">
            <b>The case in this address could not be opened.</b> {describeError(elsewhere.error)}{" "}
            <button type="button" className="link" onClick={close}>
              Close
            </button>
          </Notice>
        </div>
      )}
      <div className="flex border-t border-line">
        <div className="min-w-0 flex-1">
          <CaseTable
            ref={table}
            listener={listener}
            rows={rows}
            groups={grouped ? (total === undefined ? "unknown" : counts?.nextActors) : undefined}
            onlyGroup={actor}
            sort={sort}
            selected={selected?.id}
            marked={canWork ? marked : undefined}
            now={now}
            compact={density === "compact"}
            address={listAddress}
            text={text}
            complete={!query.hasNextPage}
            busy={waiting}
            loading={slow}
            instead={instead}
          />
          {waiting && (
            <p role="status" className="sr-only">
              Loading cases…
            </p>
          )}
          {instead === undefined && !slow && rows.length > 0 && (
            <div className="grid gap-3 px-gutter pt-3">
              {query.isError && (
                <div role="alert" className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-control bg-ground px-3 py-2 text-small">
                  <AlertIcon />
                  <p className="min-w-0 flex-1 basis-60 wrap-anywhere">
                    <b>{query.isFetchNextPageError ? "More cases could not be loaded." : "The cases may be out of date."}</b>{" "}
                    {describeError(query.error)}
                  </p>
                  <Button
                    pending={query.isFetching}
                    pendingLabel="Trying…"
                    onClick={() => void (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch())}
                  >
                    Try again
                  </Button>
                </div>
              )}
              <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-small text-ink-2">
                {query.hasNextPage && !query.isFetchNextPageError && (
                  <Button pending={query.isFetchingNextPage} pendingLabel="Loading…" onClick={showMore}>
                    Show {total === undefined ? 100 : Math.min(100, total - rows.length)} more
                  </Button>
                )}
                <p role="status">
                  {waiting ? "" : shownText(rows.length, query.hasNextPage ? total : rows.length)}
                </p>
              </div>
            </div>
          )}
        </div>
        {selected !== undefined && (
          // The line beside the list is as long as the list, and the panel stays in view.
          <div className="2xl:shrink-0 2xl:border-l 2xl:border-line">
            <CasePanel
              of={selected}
              onAct={(action) => {
                act(selected.id, action);
              }}
              onPrevious={at > 0 ? step(-1) : undefined}
              onNext={step(1)}
              onClose={close}
              opener={() => titleOfRow(selected.id)}
              slide={slide}
              back={back}
            />
          </div>
        )}
      </div>
      {canWork && markedRows.length > 0 && (
        <div className="sticky bottom-3 z-10 mt-3 px-gutter">
          <BulkBar
            nouns={["case", "cases"]}
            count={markedRows.length}
            mix={mixOf(markedRows)}
            actions={(["claim_fix", "start_work"] as const).map((action) => ({
              label: action === "claim_fix" ? "Claim fix" : "Start work",
              preposition: action === "claim_fix" ? "for" : "on",
              applies: markedRows.filter((row) => can(row, action)).length,
              onSelect: () => {
                setBulk({ action, of: markedRows });
              },
            }))}
            onClear={() => {
              setMarked(new Set());
            }}
          />
        </div>
      )}
      {canWork && <MarkKey run={markFocused} />}
      {form !== undefined && (
        <CaseForm
          action={form.action}
          of={form.of}
          onClose={() => {
            setForm(undefined);
          }}
        />
      )}
      {bulk !== undefined && (
        <BulkForm
          action={bulk.action}
          of={bulk.of}
          onClose={(done) => {
            setBulk(undefined);
            if (done) setMarked(new Set());
          }}
        />
      )}
    </div>
  );
}

/** Whether something has been waited for so long that it is worth showing. */
function useSlow(waiting: boolean): boolean {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    if (!waiting) return;
    const timer = setTimeout(() => {
      setSlow(true);
    }, 300);
    return () => {
      clearTimeout(timer);
      setSlow(false);
    };
  }, [waiting]);
  return waiting && slow;
}

function withoutSelection(search: URLSearchParams): URLSearchParams {
  const next = new URLSearchParams(search);
  next.delete(names.selected);
  return next;
}

const can = ({ actions }: Case, action: CaseActionName) =>
  actions.some((entry) => entry.action === action && entry.allowed);

/** "2 Confirmed, 1 New" */
function mixOf(rows: readonly Case[]): string {
  return (Object.keys(caseStates) as CaseState[])
    .map((state) => ({ state, count: rows.filter((row) => row.state === state).length }))
    .filter(({ count }) => count > 0)
    .map(({ state, count }) => `${formatCount(count)} ${caseStates[state].label}`)
    .join(", ");
}

function shownText(shown: number, total: number | undefined): string {
  if (total === shown) return `${formatCount(shown)} ${shown === 1 ? "case" : "cases"}.`;
  return total === undefined ? `The first ${formatCount(shown)} cases.` : `The first ${formatCount(shown)} of ${formatCount(total)} cases.`;
}

/** Marks the row for a bulk action. */
function MarkKey({ run }: { run: () => void }) {
  useShortcut("x", "Select the case for a bulk action", run);
  return null;
}

interface Chosen {
  states: readonly string[];
  chosenSeverities: readonly string[];
  actor: string | undefined;
  text: string;
  domain: string | undefined;
  blocked: boolean;
}

/** The filters that are on, in words. */
function describeFilters({ states, chosenSeverities, actor, text, domain, blocked }: Chosen): string {
  return [
    text !== "" && `the text “${text}”`,
    states.length > 0 && `the state ${states.map((state) => caseStates[state as CaseState].label).join(" or ")}`,
    chosenSeverities.length > 0 &&
      `the severity ${chosenSeverities.map((severity) => severities[severity as Severity].label).join(" or ")}`,
    domain !== undefined && `a host name under ${domain}`,
    blocked && "stopped checks",
    actor !== undefined && `the group “${groupNames[actor as NextActor]}”`,
  ]
    .filter((part) => part !== false)
    .join(", ");
}

interface NothingProps {
  view: string;
  filtered: boolean;
  counts: CaseCounts | undefined;
  describe: string;
  onClear: () => void;
  canAdd: boolean;
}

/** Why there are no rows: the filters, the view, or because nobody has brought a finding yet. */
function Nothing({ view, filtered, counts, describe, onClear, canAdd }: NothingProps) {
  if (filtered) {
    const hidden = counts?.views[view as keyof CaseCounts["views"]];
    return (
      <NoMatch title="No case matches these filters" onClear={onClear}>
        Shown are only cases with {describe}.
        {hidden !== undefined && ` That hides ${hidden === 1 ? "the only case" : `all ${formatCount(hidden)} cases`} of this view.`}
      </NoMatch>
    );
  }
  if (counts !== undefined && counts.views.all > 0) {
    const texts: Readonly<Record<string, readonly [string, string]>> = {
      open: ["No case is open", "Every case is closed, or its claim was not reproduced."],
      yours: ["Nothing needs you", "No open case waits for something that you can do."],
      overdue: ["No case is overdue", "A confirmed case gets a due date by its severity."],
      on_watch: ["No closed case is on watch", "A case comes here when enough clean runs have closed it. It is then checked again and again."],
    };
    const [title, text] = texts[view] ?? ["There are no cases here", ""];
    return (
      <EmptyState title={title} actions={<ButtonLink to={`/cases?${names.view}=all`}>Show all cases</ButtonLink>}>
        {text}
      </EmptyState>
    );
  }
  return <FirstSteps canAdd={canAdd} />;
}
