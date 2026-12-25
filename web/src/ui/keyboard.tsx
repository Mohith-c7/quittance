import {
  createContext,
  useContext,
  useEffect,
  useEffectEvent,
  useState,
  type ReactNode,
} from "react";

import { preference } from "../preference";
import { isModalOpen } from "./modal";

/** The switch "Single-key shortcuts" of the account page (WCAG 2.1.4). */
export const singleKeysPreference = preference<"on" | "off">("quittance-single-keys", ["on", "off"], "on");

export interface Shortcut {
  /** As `KeyboardEvent.key` has it, such as "/" or "j". */
  key: string;
  /** What it does, for the list of shortcuts. */
  label: string;
}

interface Registered extends Shortcut {
  run: () => void;
}

/** Everything that listens for a key at the moment, the newest last. */
class Keyboard {
  private readonly shortcuts: Registered[] = [];
  private readonly escapes: (() => void)[] = [];

  addShortcut(shortcut: Registered): () => void {
    return add(this.shortcuts, shortcut);
  }

  addEscape(close: () => void): () => void {
    return add(this.escapes, close);
  }

  /** The shortcuts that work on the page as it is now. */
  list(): Shortcut[] {
    return this.shortcuts.map(({ key, label }) => ({ key, label }));
  }

  readonly onKeyDown = (event: KeyboardEvent) => {
    // A dialog and an open menu handle their own keys.
    if (event.defaultPrevented || event.isComposing || isModalOpen()) return;
    if (event.key === "Escape") {
      // Browsers empty a search field at this key, and somebody only wants to leave it.
      event.preventDefault();
      const close = this.escapes.at(-1);
      if (close !== undefined) close();
      else if (isTyping(event.target)) (event.target as HTMLElement).blur();
      return;
    }
    if (event.ctrlKey || event.metaKey || event.altKey || isTyping(event.target)) return;
    if (singleKeysPreference.get() === "off") return;
    const shortcut = this.shortcuts.findLast(({ key }) => key === event.key);
    if (shortcut === undefined) return;
    // Otherwise the character ends up in the field that the shortcut goes to.
    event.preventDefault();
    shortcut.run();
  };
}

function add<T>(list: T[], item: T): () => void {
  list.push(item);
  return () => {
    list.splice(list.indexOf(item), 1);
  };
}

function isTyping(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target instanceof HTMLInputElement) return !["checkbox", "radio", "button", "submit"].includes(target.type);
  // jsdom has no isContentEditable.
  return target.matches("select, textarea, [contenteditable]:not([contenteditable=false]), [role=textbox]");
}

const CurrentKeyboard = createContext<Keyboard | null>(null);

export function KeyboardProvider({ children }: { children: ReactNode }) {
  const [keyboard] = useState(() => new Keyboard());
  useEffect(() => {
    document.addEventListener("keydown", keyboard.onKeyDown);
    return () => {
      document.removeEventListener("keydown", keyboard.onKeyDown);
    };
  }, [keyboard]);
  return <CurrentKeyboard value={keyboard}>{children}</CurrentKeyboard>;
}

export function useKeyboard(): Keyboard {
  const keyboard = useContext(CurrentKeyboard);
  if (keyboard === null) throw new Error("used outside of a KeyboardProvider");
  return keyboard;
}

/**
 * Runs something at a single key while the component is shown. It must never write: it moves the focus, or opens a
 * form. It is silent while someone types and while a dialog is open, and a person can switch all of them off.
 */
export function useShortcut(key: string, label: string, run: () => void): void {
  const keyboard = useKeyboard();
  const onKey = useEffectEvent(run);
  useEffect(
    () =>
      keyboard.addShortcut({
        key,
        label,
        run: () => {
          onKey();
        },
      }),
    [keyboard, key, label],
  );
}

/** Runs something at Escape while the component is shown. Of several, the newest one goes first. */
export function useEscape(run: () => void): void {
  const keyboard = useKeyboard();
  const onEscape = useEffectEvent(run);
  useEffect(
    () =>
      keyboard.addEscape(() => {
        onEscape();
      }),
    [keyboard],
  );
}
