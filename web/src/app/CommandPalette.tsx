import { useId, useState, type KeyboardEvent } from "react";

import { Dialog } from "../ui/Dialog";

export interface Command {
  id: string;
  /** Shown at the right, so that a page and an action cannot be confused. */
  kind: "Page" | "Action";
  label: string;
  run: () => void;
}

interface CommandPaletteProps {
  /** Only what the person may do, in the order in which it is listed. */
  commands: readonly Command[];
  onClose: () => void;
}

/** Goes to a page or starts an action by its name. An action that writes opens its form; it never writes here. */
export function CommandPalette({ commands, onClose }: CommandPaletteProps) {
  const id = useId();
  const [query, setQuery] = useState("");
  const [at, setAt] = useState(0);
  const words = query.toLowerCase().split(/\s+/).filter((word) => word !== "");
  const found = commands.filter(({ label }) => words.every((word) => label.toLowerCase().includes(word)));
  const current = Math.min(at, found.length - 1);

  const run = (command: Command) => {
    onClose();
    command.run();
  };
  const onKeyDown = (event: KeyboardEvent) => {
    const steps: Partial<Record<string, number>> = { ArrowDown: current + 1, ArrowUp: current - 1 };
    const next = steps[event.key];
    if (next !== undefined && found.length > 0) {
      event.preventDefault();
      setAt((next + found.length) % found.length);
    } else if (event.key === "Enter" && !event.nativeEvent.isComposing) {
      // The key that opened the palette is still held down.
      if (event.defaultPrevented) return;
      event.preventDefault();
      const command = found[current];
      if (command !== undefined) run(command);
    }
  };

  return (
    <Dialog bare title="Go to a page or start an action" onClose={onClose}>
      <input
        type="text"
        role="combobox"
        aria-label="Type a page or an action"
        placeholder="Type a page or an action"
        aria-expanded="true"
        aria-controls={id}
        aria-autocomplete="list"
        aria-activedescendant={current >= 0 ? `${id}-${String(current)}` : undefined}
        autoComplete="off"
        spellCheck={false}
        value={query}
        onChange={(event) => {
          setQuery(event.currentTarget.value);
          setAt(0);
        }}
        onKeyDown={onKeyDown}
        className="h-12 w-full border-b border-line bg-transparent px-4 text-section -outline-offset-2 placeholder:text-ink-3 placeholder:opacity-100"
      />
      <ul id={id} role="listbox" aria-label="Pages and actions" className={found.length > 0 ? "p-1.5" : ""}>
        {found.map((command, i) => (
          // The keyboard works on the field, which names the current option.
          <li
            key={command.id}
            id={`${id}-${String(i)}`}
            role="option"
            aria-selected={i === current}
            ref={(element) => {
              if (i === current) element?.scrollIntoView({ block: "nearest" });
            }}
            onClick={() => {
              run(command);
            }}
            className="flex min-h-9 cursor-pointer items-center gap-2.5 rounded-control px-2.5 hover:bg-sunken aria-selected:bg-accent-soft max-md:min-h-11 forced-colors:aria-selected:outline"
          >
            <span className="min-w-0 wrap-anywhere">{command.label}</span>
            <span className="ml-auto text-small text-ink-2">{command.kind}</span>
          </li>
        ))}
      </ul>
      <p role="status" className={found.length > 0 ? "sr-only" : "px-4 py-3.5 text-ink-2"}>
        {found.length > 0
          ? `${String(found.length)} ${found.length === 1 ? "result" : "results"}`
          : "Nothing matches. Try the name of a page."}
      </p>
    </Dialog>
  );
}
