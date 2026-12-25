import { useQuery } from "@tanstack/react-query";
import { useRef } from "react";

import { listAllMembers } from "../api/client";
import { useOrganizationKey } from "../session/session";
import { Button } from "../ui/Button";
import { Choice, Day } from "../ui/FilterFields";
import { useShortcut } from "../ui/keyboard";
import { PartialNote } from "../ui/States";
import { actionLabels } from "./labels";

export const filterNames = ["action", "actorUserId", "from", "to"] as const;
export type FilterName = (typeof filterNames)[number];

/** What is chosen, as the address has it. Empty for everything. */
export type Chosen = Readonly<Record<FilterName, string>>;

interface AuditFiltersProps {
  chosen: Chosen;
  onChange: (name: FilterName, value: string) => void;
  onClear: () => void;
}

/** The filters of the audit log. Each applies at once. */
export function AuditFilters({ chosen, onChange, onClear }: AuditFiltersProps) {
  const people = useQuery({
    queryKey: useOrganizationKey("all-members"),
    queryFn: ({ signal }) => listAllMembers(signal),
  });
  const bar = useRef<HTMLDivElement>(null);
  const focusFirst = () => bar.current?.querySelector("select")?.focus();
  useShortcut("/", "Filter this list", focusFirst);
  const filtered = filterNames.some((name) => chosen[name] !== "");
  return (
    <div ref={bar} role="search" aria-label="Filter the audit log" className="mb-1 grid gap-2 max-md:mb-3">
      <div className="flex flex-wrap items-start gap-2">
        <Choice
          label="Event"
          value={chosen.action}
          onChange={(value) => {
            onChange("action", value);
          }}
          options={[
            { value: "", label: "All events" },
            ...Object.entries(actionLabels).map(([value, label]) => ({ value, label })),
          ]}
        />
        <Choice
          label="Person"
          value={chosen.actorUserId}
          other={people.isPending ? "Loading people…" : undefined}
          onChange={(value) => {
            onChange("actorUserId", value);
          }}
          options={[
            { value: "", label: "Caused by anyone" },
            ...(people.data ?? []).map((m) => ({ value: m.userId, label: `${m.displayName} (${m.email})` })),
          ]}
        />
        {/* Together, so that a line never begins with the end of the period. */}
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
        {filtered && (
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
      {people.isError && (
        <PartialNote
          action={
            <Button pending={people.isFetching} pendingLabel="Trying…" onClick={() => void people.refetch()}>
              Try again
            </Button>
          }
        >
          <b>The people could not be loaded.</b> The events below are complete, but you cannot filter them by person.
        </PartialNote>
      )}
    </div>
  );
}
