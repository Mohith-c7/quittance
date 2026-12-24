import {
  createContext,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
  type ComponentProps,
  type KeyboardEvent,
  type ReactNode,
} from "react";

import { Button } from "./Button";

/** Closes the menu, gives the focus back to its button, and then runs an action. */
const Choose = createContext<(action: () => void) => void>((action) => {
  action();
});

interface MenuProps {
  /** The content of the button that opens the menu. */
  trigger: ReactNode;
  button?: Omit<ComponentProps<typeof Button>, "children" | "ref" | "onClick">;
  align?: "start" | "end";
  children: ReactNode;
}

const gap = 4;

/** A menu on the browser's popover: it lies above everything and closes at a click outside. */
export function Menu({ trigger, button, align = "end", children }: MenuProps) {
  const id = useId();
  const opener = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  // What the browser shows now. The state follows with the next rendering.
  const shown = useRef(false);

  const items = () => [...(menu.current?.querySelectorAll<HTMLElement>("[role^=menuitem]") ?? [])];

  // Only the place of the button counts, so the menu has its place before it is shown.
  const place = () => {
    if (opener.current === null || menu.current === null) return;
    const at = opener.current.getBoundingClientRect();
    const { clientWidth, clientHeight } = document.documentElement;
    const { style } = menu.current;
    const above = clientHeight - at.bottom < 200 && at.top > clientHeight - at.bottom;
    const toStart = align === "start" ? clientWidth - at.left > 200 : at.right < 200;
    style.top = above ? "auto" : `${String(at.bottom + gap)}px`;
    style.bottom = above ? `${String(clientHeight - at.top + gap)}px` : "auto";
    style.left = toStart ? `${String(Math.max(at.left, 8))}px` : "auto";
    style.right = toStart ? "auto" : `${String(Math.max(clientWidth - at.right, 8))}px`;
    style.maxHeight = `${String((above ? at.top : clientHeight - at.bottom) - gap - 8)}px`;
  };

  useEffect(() => {
    if (!open) return;
    window.addEventListener("scroll", place, { capture: true, passive: true });
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("scroll", place, { capture: true });
      window.removeEventListener("resize", place);
    };
    // The place depends only on elements that stay the same while the menu is open.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  // The focus moves within the event that opens the menu, and does not wait for React or for the toggle event, which
  // the browser sends later: the next key can come before either, and would press the button once more.
  const show = (from: "chosen" | "last") => {
    if (menu.current === null) return;
    if (!shown.current) menu.current.showPopover();
    const all = items();
    const chosen = all.find((item) => item.ariaChecked === "true");
    (from === "last" ? all.at(-1) : (chosen ?? all[0]))?.focus();
  };

  const close = () => {
    menu.current?.hidePopover();
    opener.current?.focus();
  };

  const onMenuKey = (event: KeyboardEvent<HTMLDivElement>) => {
    const all = items();
    const at = all.indexOf(document.activeElement as HTMLElement);
    const go = (to: number) => {
      event.preventDefault();
      all[(to + all.length) % all.length]?.focus();
    };
    switch (event.key) {
      case "Enter":
        // The key that opened the menu is still down. It must not choose an item too.
        if (event.repeat) event.preventDefault();
        break;
      case "ArrowDown":
        go(at + 1);
        break;
      case "ArrowUp":
        go(at - 1);
        break;
      case "Home":
        go(0);
        break;
      case "End":
        go(-1);
        break;
      case "Escape":
        event.preventDefault();
        close();
        break;
      case "Tab":
        // The focus goes on from the button, as if the menu had not been there.
        close();
        break;
      default: {
        if (event.key.length !== 1 || event.key === " " || event.ctrlKey || event.metaKey || event.altKey) return;
        const letter = event.key.toLowerCase();
        const next = [...all.slice(at + 1), ...all.slice(0, at + 1)].find((item) =>
          item.dataset["text"]?.toLowerCase().startsWith(letter),
        );
        event.preventDefault();
        next?.focus();
      }
    }
  };

  return (
    <>
      <Button
        {...button}
        ref={opener}
        // Tells the browser that a press on the button is none outside the menu.
        popoverTarget={id}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={id}
        onClick={(event) => {
          // Else the browser would open or close it after this, without the focus.
          event.preventDefault();
          if (shown.current) close();
          else show("chosen");
        }}
        onKeyDown={(event) => {
          // The key that chose an item, and so brought the focus back here, is still down. It must not open the menu again.
          if (event.key === "Enter" && event.repeat) event.preventDefault();
          if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
          event.preventDefault();
          show(event.key === "ArrowUp" ? "last" : "chosen");
        }}
      >
        {trigger}
      </Button>
      <div
        ref={menu}
        id={id}
        popover="auto"
        role="menu"
        aria-label={button?.["aria-label"]}
        onBeforeToggle={(event) => {
          shown.current = event.newState === "open";
          if (shown.current) place();
        }}
        onToggle={(event) => {
          setOpen(event.newState === "open");
        }}
        onKeyDown={onMenuKey}
        className="fixed inset-auto m-0 max-w-[calc(100vw-1rem)] min-w-44 overflow-y-auto rounded-frame border border-line-strong bg-surface p-1.5 text-ink shadow-float"
      >
        <Choose
          value={(action) => {
            close();
            action();
          }}
        >
          {children}
        </Choose>
      </div>
    </>
  );
}

const itemStyle =
  "flex min-h-8 w-full items-center gap-2 rounded-control px-2 py-1 text-left hover:bg-sunken focus:bg-accent-soft max-md:min-h-11";

/** `text` is what typing the first letter finds. */
export function MenuItem({ text, onSelect }: { text: string; onSelect: () => void }) {
  const choose = useContext(Choose);
  return (
    <button
      type="button"
      role="menuitem"
      tabIndex={-1}
      data-text={text}
      className={itemStyle}
      onClick={() => {
        choose(onSelect);
      }}
    >
      {text}
    </button>
  );
}

interface MenuChoiceProps<T extends string> {
  /** A heading above the items. */
  label: string;
  value: T | undefined;
  options: readonly { value: T; label: string }[];
  onChange: (value: T) => void;
}

/** Items of which one is chosen. */
export function MenuChoice<T extends string>({ label, value, options, onChange }: MenuChoiceProps<T>) {
  const choose = useContext(Choose);
  const heading = useId();
  return (
    <div role="group" aria-labelledby={heading}>
      <p id={heading} className="px-2 pt-1 pb-0.5 text-small text-ink-2">
        {label}
      </p>
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          role="menuitemradio"
          aria-checked={option.value === value}
          tabIndex={-1}
          data-text={option.label}
          className={itemStyle}
          onClick={() => {
            choose(() => {
              if (option.value !== value) onChange(option.value);
            });
          }}
        >
          <span aria-hidden="true" className="w-4 shrink-0">
            {option.value === value && "✓"}
          </span>
          <span className="truncate">{option.label}</span>
        </button>
      ))}
    </div>
  );
}

export function MenuSeparator() {
  return <div role="separator" className="my-1.5 border-t border-line" />;
}
