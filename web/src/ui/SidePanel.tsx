import { useEffect, useRef, type ReactNode } from "react";

import { IconButton } from "./Button";
import { CloseIcon, DownIcon, UpIcon } from "./icons";
import { useEscape } from "./keyboard";
import { returnFocus } from "./modal";

interface SidePanelProps {
  /** The name of the panel, such as "Selected case". */
  label: string;
  /** What one entry is called, in lower case, for the names of the buttons. */
  noun: string;
  /** At the top beside the buttons, for example the state and the severity. */
  head: ReactNode;
  children: ReactNode;
  /** Absent at the first and the last entry of the list. */
  onPrevious?: (() => void) | undefined;
  onNext?: (() => void) | undefined;
  onClose: () => void;
  /** The row that the panel belongs to now. It gets the focus when the panel closes. */
  opener: () => HTMLElement | null;
  /** Slides in. Only when a person has opened it, and not when the address did. */
  slide?: boolean;
}

/** Below this width the panel lies over the list instead of beside it. The same as the breakpoint 2xl. */
const beside = "(min-width: 90rem)";

const listBeside = (panel: HTMLElement | null) => panel?.previousElementSibling;

/**
 * More about the selected row. It is no dialog: the list stays usable beside it. Where it lies over the list, the
 * focus moves into it.
 */
export function SidePanel(props: SidePanelProps) {
  const { label, noun, head, children, onPrevious, onNext, onClose, opener, slide = false } = props;
  const panel = useRef<HTMLElement>(null);

  useEffect(() => {
    if (!window.matchMedia(beside).matches) panel.current?.focus();
  }, []);

  // On a phone the panel covers the whole screen, so nothing of the list under it can be pressed or get the focus.
  useEffect(() => {
    const list = listBeside(panel.current);
    const covered = window.matchMedia("(width < 48rem)");
    const follow = () => {
      // The window has become narrow while the focus was in the list, which is about to lose it.
      if (covered.matches && list?.contains(document.activeElement)) panel.current?.focus();
      list?.toggleAttribute("inert", covered.matches);
    };
    follow();
    covered.addEventListener("change", follow);
    return () => {
      covered.removeEventListener("change", follow);
      list?.removeAttribute("inert");
    };
  }, []);

  const close = () => {
    // Else it could not get the focus back.
    listBeside(panel.current)?.removeAttribute("inert");
    returnFocus(opener());
    onClose();
  };
  useEscape(close);

  return (
    <aside
      ref={panel}
      aria-label={label}
      tabIndex={-1}
      className={`q-drawer overflow-y-auto outline-none max-2xl:fixed max-2xl:top-topbar max-2xl:right-0 max-2xl:bottom-0 max-2xl:z-18 max-md:top-0 max-md:z-25 max-md:w-full 2xl:sticky 2xl:top-[calc(var(--spacing-topbar)+1rem)] 2xl:max-h-[calc(100dvh-var(--spacing-topbar)-2rem)] 2xl:w-drawer 2xl:shrink-0 2xl:self-start 2xl:rounded-lg 2xl:border 2xl:border-border 2xl:shadow-none ${slide ? "panel-motion" : ""}`}
    >
      <div className="q-drawer__head">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">{head}</div>
        <div className="flex shrink-0">
          {/* At an end of the list the button stays, or the focus on it would be lost. */}
          <IconButton label={`Previous ${noun}`} aria-disabled={onPrevious === undefined} onClick={onPrevious}>
            <UpIcon />
          </IconButton>
          <IconButton label={`Next ${noun}`} aria-disabled={onNext === undefined} onClick={onNext}>
            <DownIcon />
          </IconButton>
          <IconButton label="Close panel" shortcut="Esc" onClick={close}>
            <CloseIcon />
          </IconButton>
        </div>
      </div>
      <div className="q-drawer__body">{children}</div>
    </aside>
  );
}
