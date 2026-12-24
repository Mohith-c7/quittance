import { useId, useState } from "react";

import { isDay } from "../audit/dates";
import { FieldError } from "./Form";

/* The fields above a list that narrow it. Each applies at once, and shows what the address has even if it means nothing. */

const control =
  "min-h-control rounded-control border border-line-strong bg-surface hover:border-ink-2 aria-invalid:border-exposed aria-invalid:ring aria-invalid:ring-exposed";

interface ChoiceProps {
  label: string;
  value: string;
  /** What to show for a value that is not an option. Without it, the value itself. */
  other?: string | undefined;
  options: readonly { value: string; label: string }[];
  onChange: (value: string) => void;
}

/** One of several values, which applies at once. */
export function Choice({ label, value, other, options, onChange }: ChoiceProps) {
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
export function Day({ label, value, onChange }: DayProps) {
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
