import { useQuery } from "@tanstack/react-query";
import { useId, useRef, useState } from "react";

import { listAllMembers } from "../api/client";
import { useOrganizationKey } from "../session/session";
import { Button } from "../ui/Button";
import { FieldError } from "../ui/Form";
import { useShortcut } from "../ui/keyboard";
import { PartialNote } from "../ui/States";
import { isDay } from "./dates";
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

const control =
  "min-h-control rounded-control border border-line-strong bg-surface hover:border-ink-2 aria-invalid:border-exposed aria-invalid:ring aria-invalid:ring-exposed";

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

interface ChoiceProps {
  label: string;
  value: string;
  /** What to show for a value that is not an option. Without it, the value itself. */
  other?: string | undefined;
  options: readonly { value: string; label: string }[];
  onChange: (value: string) => void;
}

function Choice({ label, value, other, options, onChange }: ChoiceProps) {
  // The address can hold a value that is not an option. Showing another one would hide what is applied.
  const known = options.some((option) => option.value === value);
  return (
    <select
      aria-label={label}
      value={value}
      onChange={(event) => {
        onChange(event.currentTarget.value);
      }}
      className={`${control} max-w-64 px-2 font-medium max-md:w-full max-md:max-w-none`}
    >
      {!known && <option value={value}>{other ?? value}</option>}
      {options.map((option) => (
        <option key={option.value} value={option.value}>
          {option.label}
        </option>
      ))}
    </select>
  );
}

interface DayProps {
  label: string;
  value: string;
  onChange: (value: string) => void;
}

/** A day that is typed. It applies as soon as it is one, and says what is wrong when the person leaves the field. */
function Day({ label, value, onChange }: DayProps) {
  const id = useId();
  const [draft, setDraft] = useState({ typed: value, applied: value, left: true });
  // The address has changed, for example by going back or by clearing the filters.
  if (draft.applied !== value) setDraft({ typed: value, applied: value, left: true });
  const wrong = draft.left && draft.typed !== "" && !isDay(draft.typed);
  return (
    <div className="max-md:min-w-0 max-md:flex-auto">
      <div className="flex items-center gap-2">
        <label htmlFor={id} className="text-ink-2">
          {label}
        </label>
        <input
          id={id}
          type="text"
          inputMode="numeric"
          autoComplete="off"
          maxLength={10}
          placeholder="YYYY-MM-DD"
          aria-invalid={wrong}
          aria-describedby={wrong ? `${id}-error` : undefined}
          value={draft.typed}
          onChange={(event) => {
            const typed = event.currentTarget.value;
            const applies = typed === "" || isDay(typed);
            setDraft({ typed, applied: value, left: false });
            if (applies && typed !== value) onChange(typed);
          }}
          onBlur={() => {
            setDraft((before) => ({ ...before, left: true }));
          }}
          onKeyDown={(event) => {
            if (event.key === "Enter") setDraft((before) => ({ ...before, left: true }));
          }}
          className={`${control} w-29 px-2 placeholder:text-ink-3 placeholder:opacity-100 max-md:w-0 max-md:min-w-0 max-md:flex-1 max-md:px-1.5`}
        />
      </div>
      {wrong && (
        <div className="max-w-41 max-md:w-0 max-md:max-w-none max-md:min-w-full">
          <FieldError field={id}>Write a day that exists, such as <span className="whitespace-nowrap">2026-12-24</span>.</FieldError>
        </div>
      )}
    </div>
  );
}
