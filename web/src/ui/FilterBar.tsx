import { useEffect, useEffectEvent, useRef, useState, type ReactNode } from "react";

import { Button } from "./Button";
import { formatCount } from "./clock";
import { DownIcon } from "./icons";
import { useShortcut } from "./keyboard";

export interface FacetOption {
  value: string;
  /** The word, or a mark with its word. */
  label: ReactNode;
  /** How many entries of the current view have this value. */
  count?: number;
}

export interface Facet {
  id: string;
  label: string;
  options: readonly FacetOption[];
  chosen: readonly string[];
}

interface FilterBarProps {
  /** What the text field finds, such as "Filter by host, title, owner or case ID". */
  hint: string;
  /** The name of the text field, such as "Filter cases". */
  label: string;
  text: string;
  onText: (text: string) => void;
  facets: readonly Facet[];
  onFacet: (id: string, chosen: string[]) => void;
  onClear: () => void;
  /** For example how the list is sorted. */
  children?: ReactNode;
}

const waitMs = 200;

/** One text field and one menu for each property. Everything applies at once, the text after a short pause. */
export function FilterBar(props: FilterBarProps) {
  const { hint, label, text, onText, facets, onFacet, onClear, children } = props;
  const input = useRef<HTMLInputElement>(null);
  const [draft, setDraft] = useState({ typed: text, applied: text });
  // The address has changed, for example by going back or by clearing the filters.
  if (draft.applied !== text) setDraft({ typed: text, applied: text });
  const apply = useEffectEvent(onText);
  useEffect(() => {
    if (draft.typed === text) return;
    const timer = setTimeout(() => {
      apply(draft.typed);
    }, waitMs);
    return () => {
      clearTimeout(timer);
    };
  }, [draft.typed, text]);
  useShortcut("/", "Filter this list", () => input.current?.focus());
  const active = text !== "" || draft.typed !== "" || facets.some(({ chosen }) => chosen.length > 0);
  return (
    <div role="search" aria-label={label} className="flex flex-wrap items-center gap-2">
      <input
        ref={input}
        type="search"
        aria-label={label}
        placeholder={hint}
        value={draft.typed}
        onChange={(event) => {
          setDraft({ ...draft, typed: event.currentTarget.value });
        }}
        className="min-h-control min-w-0 flex-1 basis-65 rounded-control border border-line-strong bg-surface px-2.5 placeholder:text-ink-3 placeholder:opacity-100 max-md:basis-full md:max-w-115"
      />
      {facets.map((facet) => (
        <FacetMenu
          key={facet.id}
          facet={facet}
          onChange={(chosen) => {
            onFacet(facet.id, chosen);
          }}
        />
      ))}
      {active && (
        <Button
          variant="quiet"
          onClick={() => {
            setDraft({ typed: "", applied: text });
            onClear();
            // The button is about to disappear.
            input.current?.focus();
          }}
        >
          Clear filters
        </Button>
      )}
      {children !== undefined && <p className="text-small text-ink-2 max-md:hidden">{children}</p>}
    </div>
  );
}

function FacetMenu({ facet, onChange }: { facet: Facet; onChange: (chosen: string[]) => void }) {
  const { label, options, chosen } = facet;
  const details = useRef<HTMLDetailsElement>(null);
  const summary = useRef<HTMLElement>(null);
  const list = useRef<HTMLFieldSetElement>(null);

  useEffect(() => {
    // Closed by a press anywhere else, as a menu is. Leaving with the keyboard closes it too, below.
    const onPointerDown = ({ target }: PointerEvent) => {
      if (details.current?.open === true && target instanceof Node && !details.current.contains(target)) {
        details.current.open = false;
      }
    };
    document.addEventListener("pointerdown", onPointerDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
    };
  }, []);

  return (
    <details
      ref={details}
      className="group relative max-md:flex-auto"
      onToggle={({ currentTarget }) => {
        if (list.current === null || !currentTarget.open) return;
        // Moves the list to the left if it would stick out of the window.
        const { clientWidth } = document.documentElement;
        const room = clientWidth - 8 - list.current.offsetWidth - currentTarget.getBoundingClientRect().left;
        list.current.style.left = `${String(Math.min(0, room))}px`;
      }}
      onKeyDown={(event) => {
        if (event.key !== "Escape" || !event.currentTarget.open) return;
        event.preventDefault();
        event.currentTarget.open = false;
        summary.current?.focus();
      }}
      onBlur={({ currentTarget, relatedTarget }) => {
        if (relatedTarget !== null && !currentTarget.contains(relatedTarget)) currentTarget.open = false;
      }}
    >
      <summary
        ref={summary}
        className="hover-motion flex min-h-control items-center justify-center gap-1.5 rounded-control border border-line-strong bg-surface px-3 font-medium group-open:bg-sunken hover:border-ink-2 hover:bg-sunken"
      >
        {label}
        {chosen.length > 0 && (
          <span className="rounded-label bg-accent-soft px-1.5 text-accent">
            {chosen.length}
            <span className="sr-only"> chosen</span>
          </span>
        )}
        <DownIcon />
      </summary>
      <fieldset ref={list} className="absolute top-full left-0 z-15 mt-1 w-66 max-w-[calc(100vw-2rem)] rounded-frame border border-line-strong bg-surface p-1.5 shadow-float">
        <legend className="sr-only">{label}</legend>
        {options.map(({ value, label: name, count }) => (
          <label
            key={value}
            className="flex min-h-7.5 items-center gap-2 rounded-control px-2 hover:bg-sunken max-md:min-h-11"
          >
            <input
              type="checkbox"
              className="size-4 shrink-0"
              checked={chosen.includes(value)}
              onChange={(event) => {
                onChange(
                  event.currentTarget.checked ? [...chosen, value] : chosen.filter((other) => other !== value),
                );
              }}
            />
            <span className="min-w-0 truncate">{name}</span>
            {count !== undefined && <span className="ml-auto text-ink-2">{formatCount(count)}</span>}
          </label>
        ))}
      </fieldset>
    </details>
  );
}
