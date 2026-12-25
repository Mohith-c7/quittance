import { Fragment, useEffect, useEffectEvent, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { ApiError, listAuditEvents, type AuditEvent, type AuditFilter } from "../api/client";
import { useOrganizationKey } from "../session/session";
import { Button } from "../ui/Button";
import { Digest } from "../ui/Copy";
import { Email } from "../ui/Email";
import { Fact, Facts } from "../ui/Facts";
import { RecordIcon } from "../ui/icons";
import { useShortcut } from "../ui/keyboard";
import { List, pagesParam, useList } from "../ui/List";
import { PageHeader } from "../ui/PageHeader";
import { returnFocus } from "../ui/modal";
import { SidePanel } from "../ui/SidePanel";
import { EmptyState, NoMatch, PartialNote, Refused } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { AuditFilters, filterNames, type Chosen, type FilterName } from "./AuditFilters";
import { startOfDay } from "./dates";
import { actionLabels, causedBy, details, summary, target } from "./labels";

/** The name in the address of the event whose panel is open. */
const selectedParam = "event";

function person(event: AuditEvent) {
  const by = causedBy(event);
  return by === undefined ? <span className="q-subtlest">Not signed in</span> : <Email>{by}</Email>;
}

const concerned = (event: AuditEvent) => <Email>{target(event)}</Email>;

/** Where the request came from. An IPv6 address breaks only after a colon. */
function address({ clientIp }: AuditEvent) {
  if (clientIp === undefined) return <span className="q-subtlest">none</span>;
  return (
    <span className="q-mono">
      {clientIp.split(/(?<=:)/).map((part, i) => (
        <Fragment key={i}>
          {part}
          <wbr />
        </Fragment>
      ))}
    </span>
  );
}

export function AuditPage() {
  // The filters, the pages and the selected event are in the address, so they survive a reload and can be shared.
  const [params, setParams] = useSearchParams();
  const chosen = Object.fromEntries(filterNames.map((name) => [name, params.get(name) ?? ""])) as Chosen;
  const filter: AuditFilter = {
    ...(chosen.action !== "" && { action: chosen.action }),
    ...(chosen.actorUserId !== "" && { actorUserId: chosen.actorUserId }),
    ...(chosen.from !== "" && { from: startOfDay(chosen.from) }),
    // The API excludes the end; the user expects the last day to be included.
    ...(chosen.to !== "" && { to: startOfDay(chosen.to, 1) }),
  };
  const filtered = Object.keys(filter).length > 0;
  const id = params.get(selectedParam);
  const list = useList(
    useOrganizationKey("audit", filter),
    (cursor, signal) => listAuditEvents(filter, cursor, signal),
    { sought: id === null ? undefined : (event) => event.id === id },
  );
  const { rows, query } = list;
  const refusal =
    query.error instanceof ApiError && query.error.code === "validation_failed" ? query.error : undefined;

  const at = refusal === undefined ? rows.findIndex((event) => event.id === id) : -1;
  const selected = rows[at];
  const notFound = id !== null && selected === undefined && query.data !== undefined && refusal === undefined && !list.seeking;
  // The panel slides in for the person who opens it, but not when the address already has the event.
  const [slide, setSlide] = useState(false);
  const table = useRef<HTMLDivElement>(null);
  const opener = (event: AuditEvent) => table.current?.querySelector<HTMLElement>(`[data-event="${event.id}"]`) ?? null;

  // Which event has been in front of the person: one they have pressed, or one that has been scrolled to.
  const seen = useRef<string | null>(null);
  // The address can name an event far down the list. Its row comes into sight once; after that the person scrolls.
  const reveal = useEffectEvent(() => {
    if (selected === undefined || selected.id === seen.current) return;
    seen.current = selected.id;
    opener(selected)?.closest("tr")?.scrollIntoView({ block: "center" });
  });
  const selectedId = selected?.id;
  // An address without an event ends that, however it came about, so that Back brings the row into sight again.
  useEffect(() => {
    if (id === null) seen.current = null;
  }, [id]);
  useEffect(() => {
    if (selectedId !== undefined) reveal();
  }, [selectedId]);

  // Choosing a filter is a step that Back undoes. The panel is none: opening, moving and closing it replace the entry
  // of the history, or Back would go through every event that somebody has looked at.
  const change = (edit: (next: URLSearchParams) => void, replace = false) => {
    setParams(
      (before) => {
        edit(before);
        return before;
      },
      { replace },
    );
  };
  // Another filter is another list, which begins at its first page.
  const restart = (next: URLSearchParams) => {
    next.delete(pagesParam);
    next.delete(selectedParam);
  };
  const clear = () => {
    setParams({});
  };
  const select = (event: AuditEvent) => {
    setSlide(true);
    seen.current = event.id;
    change((next) => {
      next.set(selectedParam, event.id);
    }, true);
  };
  const close = () => {
    change((next) => {
      next.delete(selectedParam);
    }, true);
  };
  const step = (by: 1 | -1) => {
    const next = selected === undefined ? undefined : rows[at + by];
    if (next === undefined) return undefined;
    return () => {
      const button = opener(next);
      // The focus goes along if it is in the list, or Enter would lead back to the event it was left on.
      if (document.activeElement?.matches("[data-event]") === true) button?.focus({ preventScroll: true });
      button?.closest("tr")?.scrollIntoView({ block: "nearest" });
      select(next);
    };
  };
  /** The panel follows; without it the focus goes from row to row. */
  const move = (by: 1 | -1) => {
    if (selected !== undefined) {
      step(by)?.();
      return;
    }
    const now = rows.findIndex((event) => opener(event) === document.activeElement);
    const next = rows[now === -1 ? 0 : now + by];
    if (next !== undefined) opener(next)?.focus();
  };
  useShortcut("j", "Next event", () => {
    move(1);
  });
  useShortcut("k", "Previous event", () => {
    move(-1);
  });

  const columns: Column<AuditEvent>[] = [
    { header: "Time", record: "end", cell: (e) => <Time value={e.occurredAt} /> },
    { header: "Person", wide: "email", record: "line", cell: person },
    {
      header: "Event",
      wide: true,
      record: "title",
      cell: (e) => (
        <div className="q-cell q-cell--stack">
          <button
            type="button"
            data-event={e.id}
            aria-expanded={e.id === selected?.id}
            onClick={() => {
              select(e);
            }}
            className="q-link q-link--strong min-h-6 max-md:-my-2 max-md:min-h-11"
          >
            {actionLabels[e.action]}
          </button>
          {summary(e) !== "" && <span className="q-text-s q-subtlest">{summary(e)}</span>}
        </div>
      ),
    },
    { header: "Target", wide: "email", inPanel: true, record: "labelled", cell: concerned },
    { header: "Address", wide: "address", inPanel: true, from: "xl", record: "none", cell: address },
  ];

  return (
    <div className="q-page">
      <PageHeader
        title="Audit log"
        description="Every sign-in, every change to people, API keys, organisations and the policy, and every new key and checkpoint of the ledger, the newest first. Nobody can change or delete an entry here."
      />
      <AuditFilters
        chosen={chosen}
        onChange={(name: FilterName, value) => {
          change((next) => {
            restart(next);
            if (value === "") next.delete(name);
            else next.set(name, value);
          });
        }}
        onClear={clear}
      />
      {notFound && (
        <PartialNote
          action={
            <div className="flex flex-wrap gap-2">
              {query.hasNextPage && (
                <Button pending={query.isFetching} pendingLabel="Looking…" onClick={list.showMore}>
                  Look further back
                </Button>
              )}
              <Button
                onClick={() => {
                  close();
                  // The button is about to disappear.
                  returnFocus(null);
                }}
              >
                Remove it from the address
              </Button>
            </div>
          }
        >
          <b>The event in this address is not among the events shown.</b>{" "}
          {query.hasNextPage
            ? "It may be older than these."
            : filtered
              ? "The filters may hide it."
              : "This organisation has no such event."}
        </PartialNote>
      )}
      <div ref={table} className="flex items-start gap-6">
        <div className="q-card flex-1">
          <List
            nouns={["event", "events"]}
            list={list}
            columns={columns}
            rowKey={(e) => e.id}
            selection={{ selected: selected?.id ?? null, onSelect: select }}
            refused={
              refusal && (
                <Refused title="These filters cannot be used" actions={<Button onClick={clear}>Clear filters</Button>}>
                  {Object.entries(refusal.fields)
                    .map(([name, message]) => problems[name] ?? message)
                    .join(" ")}
                </Refused>
              )
            }
            empty={
              filtered ? (
                <NoMatch title="No event matches these filters" onClear={clear}>
                  {describe(chosen)}
                </NoMatch>
              ) : (
                <EmptyState Icon={RecordIcon} title="No events yet">
                  Every sign-in, every change to people, API keys, organisations and the policy, and every new key and
                  checkpoint of the ledger will be listed here.
                </EmptyState>
              )
            }
          />
        </div>
        {selected !== undefined && (
          <SidePanel
            label="Selected event"
            noun="event"
            slide={slide}
            head={<Time value={selected.occurredAt} />}
            onPrevious={step(-1)}
            onNext={step(1)}
            onClose={close}
            opener={() => opener(selected)}
          >
            <EventDetails event={selected} />
          </SidePanel>
        )}
      </div>
      <p className="q-text-s q-subtle max-w-prose">
        Runs, verdicts and case changes are evidence, so they are on the{" "}
        <Link to="/evidence/ledger">
          ledger
        </Link>{" "}
        and not here. A filter by person finds people only, because an event of an API key names no person.
      </p>
    </div>
  );
}

function EventDetails({ event }: { event: AuditEvent }) {
  return (
    <>
      <h2 className="q-h3 mb-3">{actionLabels[event.action]}</h2>
      <Facts>
        <Fact label="Person">{person(event)}</Fact>
        <Fact label="Target">{concerned(event)}</Fact>
        {details(event).map(({ label, value, kind }) => (
          <Fact key={label} label={label}>
            {kind === "digest" ? (
              <Digest label={label.charAt(0).toLowerCase() + label.slice(1)} value={value} />
            ) : kind === "time" ? (
              <Time value={value} />
            ) : (
              <span className={kind === "data" ? "q-mono" : ""}>{value}</span>
            )}
          </Fact>
        ))}
        <Fact label="Address">{address(event)}</Fact>
        {event.target !== undefined && (
          <Fact label="Target ID">
            <Digest label="target ID" value={event.target.id} />
          </Fact>
        )}
        {event.requestId !== undefined && (
          <Fact label="Request ID">
            <Digest label="request ID" value={event.requestId} />
            <span className="q-text-s q-subtle block">The server log has the same ID.</span>
          </Fact>
        )}
      </Facts>
    </>
  );
}

/** What the server refuses, in words about this page and not about its API. */
const problems: Readonly<Record<string, string>> = {
  action: "The address of this page names an event that does not exist.",
  actorUserId: "The address of this page names a person that does not exist.",
  from: "The first day is not a day that exists.",
  to: "The last day is not a day that exists.",
};

/** Which filters are on, in a sentence. */
function describe({ action, actorUserId, from, to }: Chosen): string {
  const labels: Readonly<Record<string, string>> = actionLabels;
  const parts = [
    action !== "" && `the event is ${labels[action] ?? action}`,
    actorUserId !== "" && "one person is chosen",
    from !== "" && `the first day is ${from}`,
    to !== "" && `the last day is ${to}`,
  ].filter((part) => part !== false);
  const sentence = `${parts.slice(0, -1).join(", ")}${parts.length > 1 ? " and " : ""}${parts.at(-1) ?? ""}.`;
  return sentence.charAt(0).toUpperCase() + sentence.slice(1);
}
