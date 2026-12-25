import {
  createContext,
  useContext,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type PointerEvent,
  type ReactNode,
} from "react";

import { Button, pressMainButton } from "./Button";
import { WarningIcon } from "./icons";
import { returnFocus, tabStops } from "./modal";

/** Closes the dialog, after a question if something would be lost, or not at all while it is persistent. */
const RequestClose = createContext<() => void>(() => undefined);

interface DialogProps {
  title: string;
  description?: ReactNode;
  onClose: () => void;
  /**
   * Nothing here closes it or offers to: what it shows, or the answer it waits for, would be lost. Only whoever renders
   * it can, by a button of its own.
   */
  persistent?: boolean;
  /**
   * Every way out, Escape and a click outside too, leads to `onClose` at once, unless the dialog is persistent: whoever
   * renders it asks a question of its own before it closes it.
   */
  asksItself?: boolean;
  /** Replaces the frame of a form: the command palette has its own. */
  bare?: boolean;
  children: ReactNode;
}

const typed = ["text", "email", "password", "search", "url", "tel", "number"];

/**
 * A modal dialog that is open as long as it is rendered. The browser keeps everything behind it inert, and gives
 * the focus back when it closes.
 */
export function Dialog({ title, description, onClose, persistent = false, asksItself = false, bare = false, children }: DialogProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const heading = useId();
  const text = useId();
  const dirty = useRef(false);
  const pressedOutside = useRef(false);
  const [asking, setAsking] = useState(false);
  // A form can be sent while the question is open. Its buttons would then close what must stay, and it must not come
  // back after the answer either.
  if (persistent && asking) setAsking(false);

  useLayoutEffect(() => {
    const element = dialog.current;
    if (element === null) return;
    const opener = document.activeElement;
    element.showModal();
    // The first field. Without fields the dialog itself, and not the button that acts: the key that opened the
    // dialog must not confirm it as well.
    const field = element.querySelector<HTMLElement>(
      "input:not([type=checkbox], [type=radio]), input[type=radio]:checked, select, textarea:not([readonly])",
    );
    (field ?? element).focus();
    return () => {
      element.close();
      returnFocus(opener);
    };
  }, []);

  // The question has gone, and the focus with it if it was there. Without it the dialog would not hear Escape and Tab.
  useLayoutEffect(() => {
    if (persistent && document.activeElement === document.body) dialog.current?.focus();
  }, [persistent]);

  const requestClose = () => {
    if (persistent) return;
    if (!asksItself && dirty.current) setAsking(true);
    else onClose();
  };

  // The key that opened the dialog can still be held down, and must not send the form that it finds here.
  const onKeyDownCapture = (event: KeyboardEvent<HTMLDialogElement>) => {
    if (event.key === "Enter" && event.repeat && !(event.target instanceof HTMLTextAreaElement)) event.preventDefault();
  };
  const onKeyDown = (event: KeyboardEvent<HTMLDialogElement>) => {
    if (event.key === "Escape") {
      // Decided here and not in the browser, which closes the dialog at the second press whatever we say. A menu
      // that is open inside has used the key already.
      if (event.defaultPrevented) return;
      event.preventDefault();
      if (asking) setAsking(false);
      else requestClose();
    } else if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
      if (event.defaultPrevented) return;
      event.preventDefault();
      pressMainButton(event.currentTarget);
    } else if (event.key === "Tab") {
      // The page behind is inert, but the browser would still move the focus to its own controls.
      const stops = tabStops(event.currentTarget);
      const first = stops[0];
      const last = stops.at(-1);
      const at = document.activeElement;
      if (event.shiftKey ? at === first || at === event.currentTarget : at === last) {
        event.preventDefault();
        (event.shiftKey ? last : first)?.focus();
      }
    }
  };

  return (
    <dialog
      ref={dialog}
      data-modal=""
      aria-labelledby={heading}
      aria-describedby={description === undefined ? undefined : text}
      tabIndex={-1}
      onKeyDownCapture={onKeyDownCapture}
      onKeyDown={onKeyDown}
      onInput={({ target }) => {
        if (target instanceof HTMLTextAreaElement || (target instanceof HTMLInputElement && typed.includes(target.type))) {
          dirty.current = !bare;
        }
      }}
      // The dialog has no padding, so only its backdrop is the dialog itself. Both the press and the release must
      // be there: text can be selected from a field to the outside.
      onPointerDown={(event: PointerEvent) => {
        pressedOutside.current = event.target === event.currentTarget;
      }}
      onClick={(event) => {
        if (event.target === event.currentTarget && pressedOutside.current) requestClose();
      }}
      onClose={(event) => {
        // The browser has closed it by itself, for example at the back gesture of a phone.
        if (event.target !== event.currentTarget || event.currentTarget.open) return;
        if (persistent || asksItself || dirty.current) {
          event.currentTarget.showModal();
          requestClose();
        } else {
          onClose();
        }
      }}
      className={`q-dialog m-auto w-[min(var(--container-dialog),100%-1.5rem)] max-w-none overflow-y-auto outline-none max-md:w-[calc(100%-1rem)] ${
        // Its height changes with what is typed, so its top has a fixed place.
        bare ? "mt-[12vh] max-h-[76dvh]" : "max-h-[calc(100dvh-2rem)]"
      }`}
    >
      <RequestClose value={requestClose}>
        {bare ? (
          <>
            <h2 id={heading} className="sr-only">
              {title}
            </h2>
            {children}
          </>
        ) : (
          <>
            <div className="q-dialog__head max-md:px-4">
              <h2 id={heading} className="q-h2 min-w-0 wrap-anywhere">
                {title}
              </h2>
            </div>
            <div className="q-dialog__body max-md:px-4">
              {description !== undefined && (
                <p id={text} className="q-subtle wrap-anywhere">
                  {description}
                </p>
              )}
              {children}
              {asking && (
                <ClosingQuestion
                  keep="Keep editing"
                  onKeep={() => {
                    setAsking(false);
                  }}
                  lose="Discard"
                  onLose={onClose}
                >
                  <b>Close without saving?</b> What you typed is lost.
                </ClosingQuestion>
              )}
            </div>
          </>
        )}
      </RequestClose>
    </dialog>
  );
}

interface ClosingQuestionProps {
  /** What is lost. */
  children: ReactNode;
  keep: string;
  onKeep: () => void;
  lose: string;
  onLose: () => void;
  /** Takes the focus to the button that loses nothing, because the one that had it is gone. */
  takesFocus?: boolean;
}

/** Asks before a dialog closes and something is lost. */
export function ClosingQuestion({ children, keep, onKeep, lose, onLose, takesFocus = false }: ClosingQuestionProps) {
  return (
    <div role="alert" className="q-message q-tone-warning">
      <WarningIcon />
      <div className="q-stack min-w-0 flex-1">
        <p className="wrap-anywhere">{children}</p>
        <div className="flex flex-wrap gap-2">
          <Button
            autoFocus={takesFocus}
            onClick={(event) => {
              // This button disappears. Without the focus the dialog would not hear Escape and Tab any more.
              event.currentTarget.closest("dialog")?.focus();
              onKeep();
            }}
          >
            {keep}
          </Button>
          {/* The longest label, which has to fit on a phone in every font. */}
          <Button className="max-md:text-balance max-md:whitespace-normal" onClick={onLose}>
            {lose}
          </Button>
        </div>
      </div>
    </div>
  );
}

/** The way out of a dialog. */
export function CancelButton({ unavailable, children = "Cancel" }: { unavailable?: string | undefined; children?: string }) {
  const requestClose = useContext(RequestClose);
  return (
    <Button variant="quiet" unavailable={unavailable} onClick={requestClose}>
      {children}
    </Button>
  );
}
