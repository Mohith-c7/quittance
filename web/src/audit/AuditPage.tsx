import { useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router";

import {
  ApiError,
  listAllMembers,
  listAuditEvents,
  type AuditEvent,
  type AuditFilter,
} from "../api/client";
import { useOrganizationKey } from "../session/session";
import { Button } from "../ui/Button";
import { Form, SelectField, TextField } from "../ui/Form";
import { List, useList } from "../ui/List";
import { PageHeader } from "../ui/PageHeader";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time, timeZone } from "../ui/Time";
import { startOfDay } from "./dates";
import { actionLabels } from "./labels";

const filterNames = ["action", "actorUserId", "from", "to"] as const;

const columns: Column<AuditEvent>[] = [
  { header: "Time", cell: (e) => <Time value={e.occurredAt} /> },
  { header: "Event", cell: (e) => <span className="font-medium">{actionLabels[e.action]}</span> },
  { header: "By", cell: (e) => e.actor?.email ?? <span className="text-slate-600">Not signed in</span> },
  { header: "Concerns", cell: (e) => target(e) },
  { header: "Details", cell: (e) => details(e) },
  { header: "Client address", cell: (e) => e.clientIp ?? "Unknown" },
];

export function AuditPage() {
  // The filter is in the address, so it survives a reload and can be shared.
  const [params, setParams] = useSearchParams();
  const chosen = Object.fromEntries(filterNames.map((name) => [name, params.get(name) ?? ""])) as Record<
    (typeof filterNames)[number],
    string
  >;
  const filter: AuditFilter = {
    ...(chosen.action !== "" && { action: chosen.action }),
    ...(chosen.actorUserId !== "" && { actorUserId: chosen.actorUserId }),
    ...(chosen.from !== "" && { from: startOfDay(chosen.from) }),
    // The API excludes the end; the user expects the last day to be included.
    ...(chosen.to !== "" && { to: startOfDay(chosen.to, 1) }),
  };
  const filtered = Object.keys(filter).length > 0;
  const query = useList(useOrganizationKey("audit", filter), (cursor, signal) =>
    listAuditEvents(filter, cursor, signal),
  );
  // A rejected filter is an error of the form and not of the list.
  const rejected = query.error instanceof ApiError && query.error.code === "validation_failed" ? query.error : null;

  return (
    <>
      <PageHeader
        title="Audit log"
        description={`Sign-ins and administration of this organisation, the newest first. Nobody can change or delete entries here. Times are in your time zone (${timeZone}).`}
      />
      <div className="grid gap-4">
        <Form
          // A new form for every address, so that it shows what is applied after going back too.
          key={params.toString()}
          label="Filter"
          fields={filterNames}
          error={rejected}
          className="grid items-start gap-3 rounded border border-slate-300 bg-white p-3 sm:grid-cols-2 lg:grid-cols-[1fr_1fr_10rem_10rem_auto]"
          onSubmit={(values) => {
            setParams(Object.entries(values).filter(([, value]) => value !== ""));
          }}
        >
          <SelectField
            name="action"
            label="Event"
            defaultValue={chosen.action}
            options={withChosen(chosen.action, [
              { value: "", label: "All events" },
              ...Object.entries(actionLabels).map(([value, label]) => ({ value, label })),
            ])}
          />
          <PersonField chosen={chosen.actorUserId} />
          <TextField name="from" label="From day" type="date" defaultValue={chosen.from} />
          <TextField name="to" label="To day" type="date" defaultValue={chosen.to} />
          <div className="flex gap-2 lg:mt-6">
            <Button type="submit">Apply</Button>
            {filtered && (
              <Button
                onClick={() => {
                  setParams({});
                }}
              >
                Clear
              </Button>
            )}
          </div>
        </Form>
        {rejected === null && (
          <List
            noun="audit events"
            query={query}
            columns={columns}
            rowKey={(e) => e.id}
            empty={<EmptyState title={filtered ? "No event matches the filter." : "There are no events yet."} />}
          />
        )}
      </div>
    </>
  );
}

function PersonField({ chosen }: { chosen: string }) {
  const members = useQuery({
    queryKey: useOrganizationKey("all-members"),
    queryFn: ({ signal }) => listAllMembers(signal),
  });
  return (
    <SelectField
      // The options arrive later than the choice from the address, which must then be selected.
      key={members.status}
      name="actorUserId"
      label="Caused by"
      defaultValue={chosen}
      options={withChosen(chosen, [
        { value: "", label: "Anyone" },
        ...(members.data ?? []).map((m) => ({ value: m.userId, label: `${m.displayName} (${m.email})` })),
      ])}
      hint={members.isError ? "The members could not be loaded." : undefined}
    />
  );
}

/** Adds the value from the address if it is not an option, so that the form does not hide what is applied. */
function withChosen(chosen: string, options: { value: string; label: string }[]) {
  return options.some(({ value }) => value === chosen) ? options : [...options, { value: chosen, label: chosen }];
}

function target({ target: concerned, details: { name } }: AuditEvent): string {
  if (concerned === undefined) return "–";
  if (concerned.type === "user") return concerned.email ?? concerned.id;
  return name ?? (concerned.type === "organization" ? "This organisation" : concerned.id);
}

/** The details as the server recorded them. The name of the target is shown as such. */
function details(event: AuditEvent): string {
  const entries = Object.entries(event.details).filter(([key]) => key !== "name");
  if (entries.length === 0) return "–";
  return entries.map(([key, value]) => `${key}: ${key === "reason" ? value.replaceAll("_", " ") : value}`).join(", ");
}
