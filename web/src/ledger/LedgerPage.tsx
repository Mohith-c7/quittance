import { useId, useRef, useState, type SubmitEvent } from "react";
import { Link, useSearchParams } from "react-router";

import { ApiError } from "../api/client";
import { listLedgerEntries, type LedgerEntry, type LedgerFilter } from "../api/ledger";
import { startOfDay } from "../audit/dates";
import { useOrganizationKey } from "../session/session";
import { Button } from "../ui/Button";
import { Digest } from "../ui/Copy";
import { Choice, Day } from "../ui/FilterFields";
import { FieldError } from "../ui/Form";
import { RecordIcon } from "../ui/icons";
import { useShortcut } from "../ui/keyboard";
import { List, pagesParam, useList } from "../ui/List";
import { PageHeader } from "../ui/PageHeader";
import { SidePanel } from "../ui/SidePanel";
import { EmptyState, NoMatch, Refused } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { useRowSelection } from "../ui/useRowSelection";
import { useActorNames } from "./actors";
import { entryParam } from "./EntryLink";
import { EntryPanel } from "./EntryPanel";
import { useLedgerHead } from "./head";
import { filterKinds, kindNames } from "./words";

const filterNames = ["kind", "from", "to"] as const;
type FilterName = (typeof filterNames)[number];
type Chosen = Readonly<Record<FilterName, string>>;

/** Every signed entry of the organisation, the newest first. */
export function LedgerPage() {
  const [search, setSearch] = useSearchParams();
  const chosen = Object.fromEntries(filterNames.map((name) => [name, search.get(name) ?? ""])) as Chosen;
  const filter: LedgerFilter = {
    ...(chosen.kind !== "" && { kind: chosen.kind }),
    ...(chosen.from !== "" && { from: startOfDay(chosen.from) }),
    // The API excludes the end, and a person expects the last day to be included.
    ...(chosen.to !== "" && { to: startOfDay(chosen.to, 1) }),
  };
  const filtered = Object.keys(filter).length > 0;
  const list = useList(useOrganizationKey("ledger", "list", filter), (cursor, signal) => listLedgerEntries(filter, cursor, signal));
  const { rows, query } = list;
  const refusal = query.error instanceof ApiError && query.error.code === "validation_failed" ? query.error : undefined;
  const head = useLedgerHead().data?.seq;
  const nameOf = useActorNames();

  const selection = useRowSelection({
    param: entryParam,
    keys: rows.map(({ seq }) => String(seq)),
    noun: "entry",
    // An entry that the list does not show still has neighbours. The list goes down from the newest.
    beside: (key, by) => {
      const next = Number(key) - by;
      return next >= 1 && (head === undefined || next <= head) ? String(next) : undefined;
    },
  });
  // The address can hold anything. What is no number leads nowhere.
  const seq = /^[1-9]\d{0,15}$/.test(selection.selected ?? "") ? Number(selection.selected) : undefined;

  const change = (name: FilterName, value: string) => {
    const next = new URLSearchParams(search);
    next.delete(pagesParam);
    if (value === "") next.delete(name);
    else next.set(name, value);
    setSearch(next);
  };
  const clear = () => {
    setSearch(seq === undefined ? {} : { [entryParam]: String(seq) });
  };

  const columns: Column<LedgerEntry>[] = [
    {
      header: "Entry",
      record: "labelled",
      cell: (entry) => <span className="data font-medium">#{entry.seq}</span>,
    },
    { header: "Time", record: "end", cell: (entry) => <Time value={entry.recordedAt} /> },
    { header: "Kind", record: "fact", from: "lg", cell: ({ kind }) => <span className="whitespace-nowrap">{kindNames[kind]}</span> },
    {
      header: "What was recorded",
      record: "title",
      wide: true,
      cell: (entry) => (
        <button
          type="button"
          data-row={entry.seq}
          aria-expanded={entry.seq === seq}
          onClick={() => {
            selection.select(String(entry.seq));
          }}
          className="min-h-6 text-left font-medium hover:underline max-md:-my-2 max-md:min-h-11"
        >
          {entry.summary}
        </button>
      ),
    },
    { header: "By", record: "labelled", inPanel: true, wide: true, cell: ({ actor }) => nameOf(actor) },
    {
      header: "Entry hash",
      record: "none",
      inPanel: true,
      from: "xl",
      cell: (entry) => <Digest label={`hash of entry ${String(entry.seq)}`} value={entry.entryHash} />,
    },
  ];

  return (
    <>
      <PageHeader
        title="Ledger"
        description={
          <>
            Every proof, claim, verdict and change of the policy as a signed entry. Each entry contains the hash of the one before it, so a
            change to one of them breaks the chain after it.{" "}
            <Link to="/evidence/keys#limits" className="link">
              What the ledger cannot show
            </Link>
          </>
        }
      />
      <Filters chosen={chosen} onChange={change} onClear={clear} head={head} onGo={(number) => { selection.select(String(number)); }} />
      <div className="flex">
        <div className={`min-w-0 flex-1 border-line ${seq === undefined ? "" : "2xl:border-r"}`}>
          <List
            nouns={["entry", "entries"]}
            list={list}
            columns={columns}
            rowKey={(entry) => String(entry.seq)}
            selection={{
              selected: seq === undefined ? null : String(seq),
              onSelect: (entry) => {
                selection.select(String(entry.seq));
              },
            }}
            refused={
              refusal && (
                <Refused title="These filters cannot be used" actions={<Button onClick={clear}>Clear filters</Button>}>
                  {Object.keys(refusal.fields)
                    .map((name) => problems[name] ?? refusal.fields[name])
                    .join(" ") || refusal.message}
                </Refused>
              )
            }
            empty={
              filtered ? (
                <NoMatch title="No entry matches these filters" onClear={clear}>
                  {describe(chosen)}
                </NoMatch>
              ) : (
                <EmptyState Icon={RecordIcon} title="No entries yet">
                  The first entry is the key that signs the ledger.
                </EmptyState>
              )
            }
          />
        </div>
        {seq !== undefined && (
          <SidePanel
            label="Selected entry"
            noun="entry"
            slide={selection.slide}
            head={<span className="data font-bold">#{seq}</span>}
            onPrevious={selection.step(-1)}
            onNext={selection.step(1)}
            onClose={selection.close}
            opener={selection.opener}
          >
            <EntryPanel key={seq} seq={seq} />
          </SidePanel>
        )}
      </div>
    </>
  );
}

const problems: Readonly<Record<string, string>> = {
  kind: "The address of this page names a kind of entry that does not exist.",
  from: "The first day is not a day that exists.",
  to: "The last day is not a day that exists.",
};

function describe({ kind, from, to }: Chosen): string {
  const names: Readonly<Record<string, string>> = kindNames;
  const parts = [
    kind !== "" && `of the kind ${names[kind] ?? kind}`,
    from !== "" && `from ${from}`,
    to !== "" && `to ${to}`,
  ].filter((part) => part !== false);
  return `Shown are only entries ${parts.join(" ")}.`;
}

interface FiltersProps {
  chosen: Chosen;
  onChange: (name: FilterName, value: string) => void;
  onClear: () => void;
  head: number | undefined;
  onGo: (seq: number) => void;
}

function Filters({ chosen, onChange, onClear, head, onGo }: FiltersProps) {
  const bar = useRef<HTMLDivElement>(null);
  const focusFirst = () => bar.current?.querySelector("select")?.focus();
  useShortcut("/", "Filter this list", focusFirst);
  return (
    <div className="mb-1 flex flex-wrap items-start gap-2 max-md:mb-3">
      <div ref={bar} role="search" aria-label="Filter the ledger" className="flex flex-wrap items-start gap-2 max-md:w-full">
        <Choice
          label="Kind"
          value={chosen.kind}
          onChange={(value) => {
            onChange("kind", value);
          }}
          options={[{ value: "", label: "Every kind" }, ...filterKinds.map((value) => ({ value, label: kindNames[value] }))]}
        />
        <div className="flex items-start gap-2 max-md:w-full">
          {(["from", "to"] as const).map((name) => (
            <Day
              key={name}
              label={name === "from" ? "From" : "To"}
              value={chosen[name]}
              onChange={(value) => {
                onChange(name, value);
              }}
            />
          ))}
        </div>
        {filterNames.some((name) => chosen[name] !== "") && (
          <Button
            variant="quiet"
            onClick={() => {
              onClear();
              // The button is about to disappear.
              focusFirst();
            }}
          >
            Clear filters
          </Button>
        )}
      </div>
      <GoTo head={head} onGo={onGo} />
    </div>
  );
}

/** Opens an entry by its number, wherever it is in the list. */
function GoTo({ head, onGo }: { head: number | undefined; onGo: (seq: number) => void }) {
  const id = useId();
  const [text, setText] = useState("");
  const [problem, setProblem] = useState<string>();
  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    const seq = Number(text.trim().replace(/^#/, "").replaceAll(",", ""));
    if (!Number.isSafeInteger(seq) || seq < 1) setProblem("Write the number of an entry, such as 12.");
    else if (head !== undefined && seq > head) setProblem(`The last entry is #${String(head)}.`);
    else {
      setProblem(undefined);
      setText("");
      onGo(seq);
    }
  };
  return (
    <form onSubmit={submit} noValidate className="ml-auto flex flex-wrap items-center gap-2 max-md:ml-0">
      <label htmlFor={id} className="text-ink-2">
        Go to entry
      </label>
      <input
        id={id}
        type="text"
        inputMode="numeric"
        autoComplete="off"
        value={text}
        onChange={(event) => {
          setText(event.currentTarget.value);
          setProblem(undefined);
        }}
        aria-invalid={problem !== undefined}
        aria-describedby={problem === undefined ? undefined : `${id}-error`}
        className="min-h-control w-24 rounded-control border border-line-strong bg-surface px-2 hover:border-ink-2 aria-invalid:border-exposed aria-invalid:ring aria-invalid:ring-exposed"
      />
      <Button type="submit">Go</Button>
      {problem !== undefined && (
        <div role="alert" className="basis-full">
          <FieldError field={id}>{problem}</FieldError>
        </div>
      )}
    </form>
  );
}
