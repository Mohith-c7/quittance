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
const beside = "(min-width: 87.5rem)";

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

  const close = () => {
    returnFocus(opener());
    onClose();
  };
  useEscape(close);

  return (
    <aside
      ref={panel}
      aria-label={label}
      tabIndex={-1}
      className={`overflow-y-auto border-line max-2xl:border-l bg-surface py-3.5 pr-4.5 pl-4.5 outline-none md:pr-gutter max-2xl:fixed max-2xl:top-bar max-2xl:right-0 max-2xl:bottom-0 max-2xl:z-18 max-2xl:w-105 max-2xl:max-w-full max-2xl:shadow-panel max-md:top-0 max-md:z-25 max-md:w-full 2xl:sticky 2xl:top-bar 2xl:max-h-[calc(100dvh-var(--spacing-bar))] 2xl:w-93 2xl:shrink-0 2xl:self-start ${slide ? "panel-motion" : ""}`}
    >
      <div className="mb-1 flex items-center gap-2">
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
      {children}
    </aside>
  );
}
