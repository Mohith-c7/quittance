import { useId, useState, type KeyboardEvent } from "react";

import { Dialog } from "../ui/Dialog";
import { SearchIcon } from "../ui/icons";

export interface Command {
  /** Labels can be equal: two organisations may have the same name. */
  id: string;
  /** Shown at the right, so that a page and an action cannot be confused. */
  kind: "Page" | "Action" | "Case";
  label: string;
  run: () => void;
}

interface CommandPaletteProps {
  /** Only what the person may do, in the order in which it is listed. */
  commands: readonly Command[];
  /** What the server found for the text. It comes after the rest. */
  found?: readonly Command[];
  /** Whether cases are searched too. */
  withCases?: boolean;
  onText?: (text: string) => void;
  onClose: () => void;
}

/** Goes to a page or starts an action by its name. An action that writes opens its form; it never writes here. */
export function CommandPalette({ commands, found: fromServer = [], withCases = false, onText, onClose }: CommandPaletteProps) {
  const field = withCases ? "Type a page, a case or an action" : "Type a page or an action";
  const id = useId();
  const [query, setQuery] = useState("");
  const [at, setAt] = useState(0);
  const words = query.toLowerCase().split(/\s+/).filter((word) => word !== "");
  const found = [
    ...commands.filter(({ label }) => words.every((word) => label.toLowerCase().includes(word))),
    ...(words.length > 0 ? fromServer : []),
  ];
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
    <Dialog bare title={withCases ? "Go to a page or a case, or start an action" : "Go to a page or start an action"} onClose={onClose}>
      <div className="q-dialog__body">
        <div className="q-searchfield w-full max-w-none flex-none">
          <SearchIcon />
          <input
            type="text"
            role="combobox"
            aria-label={field}
            placeholder={field}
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
              onText?.(event.currentTarget.value);
            }}
            onKeyDown={onKeyDown}
            className="h-full"
          />
        </div>
        <ul id={id} role="listbox" aria-label="Pages and actions" className={found.length > 0 ? "grid gap-1" : "-mt-4"}>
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
              className="q-menu__item py-1 max-md:min-h-11 forced-colors:aria-selected:outline"
            >
              <span className="min-w-0 wrap-anywhere">{command.label}</span>
              <span className="q-text-s q-subtle ml-auto">{command.kind}</span>
            </li>
          ))}
        </ul>
        <p role="status" className={found.length > 0 ? "sr-only" : "q-subtle"}>
          {found.length > 0
            ? `${String(found.length)} ${found.length === 1 ? "result" : "results"}`
            : withCases
              ? "Nothing matches. Try a host name or a page."
              : "Nothing matches. Try the name of a page."}
        </p>
      </div>
    </Dialog>
  );
}
