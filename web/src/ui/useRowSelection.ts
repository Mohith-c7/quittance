import { useState } from "react";
import { useLocation, useSearchParams } from "react-router";

import { useShortcut } from "./keyboard";

interface RowSelectionProps {
  /** The name in the address of the entry whose panel is open. */
  param: string;
  /** The keys of the rows, in their order. */
  keys: readonly string[];
  /** What one entry is called, in lower case. */
  noun: string;
  /** Where to go from an entry that is not among the rows. */
  beside?: (key: string, by: 1 | -1) => string | undefined;
}

export interface RowSelection {
  selected: string | null;
  select: (key: string) => void;
  close: () => void;
  /** Absent at an end of the list. */
  step: (by: 1 | -1) => (() => void) | undefined;
  opener: () => HTMLElement | null;
  /** The panel slides in for the person who opens it, and not when the address has the entry already. */
  slide: boolean;
}

/** The control in a row that opens its panel. It has the key of the row in `data-row`, and a page has one such list. */
const rowOf = (key: string) => document.querySelector<HTMLElement>(`[data-row="${CSS.escape(key)}"]`);

/** The row whose panel is open. It is in the address, and `j` and `k` go from one to the next. */
export function useRowSelection({ param, keys, noun, beside }: RowSelectionProps): RowSelection {
  const [search, setSearch] = useSearchParams();
  const { state } = useLocation() as { state: unknown };
  const [slide, setSlide] = useState(false);
  const selected = search.get(param);

  const go = (key: string | undefined, replace: boolean) => {
    const next = new URLSearchParams(search);
    if (key === undefined) next.delete(param);
    else next.set(param, key);
    setSearch(next, { replace, state });
  };
  const select = (key: string) => {
    setSlide(selected === null);
    // The first entry is a step that Back undoes. Going on to others is not.
    go(key, selected !== null);
  };
  const step = (by: 1 | -1) => {
    if (selected === null) return undefined;
    const at = keys.indexOf(selected);
    const next = at === -1 ? beside?.(selected, by) : keys[at + by];
    return next === undefined ? undefined : () => { select(next); };
  };
  /** The panel follows; without it the focus goes from row to row. */
  const move = (by: 1 | -1) => {
    if (selected !== null) {
      step(by)?.();
      return;
    }
    const at = keys.findIndex((key) => rowOf(key) === document.activeElement);
    const next = keys[at === -1 ? 0 : at + by];
    if (next !== undefined) rowOf(next)?.focus();
  };
  useShortcut("j", `Next ${noun}`, () => { move(1); });
  useShortcut("k", `Previous ${noun}`, () => { move(-1); });

  return {
    selected,
    select,
    close: () => { go(undefined, true); },
    step,
    opener: () => (selected === null ? null : rowOf(selected)),
    slide,
  };
}
