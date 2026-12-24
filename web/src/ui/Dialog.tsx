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
import { returnFocus, tabStops } from "./modal";

/** Closes the dialog, after a question if something would be lost. */
const RequestClose = createContext<() => void>(() => undefined);

interface DialogProps {
  title: string;
  description?: ReactNode;
  onClose: () => void;
  /** Escape and a click outside do nothing, because the content cannot be shown again. The button asks first. */
  persistent?: boolean;
  /** Replaces the frame of a form: the command palette has its own. */
  bare?: boolean;
  children: ReactNode;
}

const typed = ["text", "email", "password", "search", "url", "tel", "number"];

/**
 * A modal dialog that is open as long as it is rendered. The browser keeps everything behind it inert, and gives
 * the focus back when it closes.
 */
export function Dialog({ title, description, onClose, persistent = false, bare = false, children }: DialogProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const heading = useId();
  const text = useId();
  const dirty = useRef(false);
  const pressedOutside = useRef(false);
  const [asking, setAsking] = useState(false);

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

  const requestClose = () => {
    if (persistent || dirty.current) setAsking(true);
    else onClose();
  };
  // By Escape, outside the dialog, or by the browser.
  const requestCloseByAccident = () => {
    if (!persistent) requestClose();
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
      else requestCloseByAccident();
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
        if (event.target === event.currentTarget && pressedOutside.current) requestCloseByAccident();
      }}
      onClose={(event) => {
        // The browser has closed it by itself, for example at the back gesture of a phone.
        if (event.target !== event.currentTarget || event.currentTarget.open) return;
        if (persistent || dirty.current) {
          event.currentTarget.showModal();
          requestCloseByAccident();
        } else {
          onClose();
        }
      }}
      className={`m-auto w-[min(var(--container-dialog),100%-1.5rem)] max-w-none overflow-y-auto rounded-dialog border border-line-strong bg-surface text-ink shadow-dialog outline-none max-md:w-[calc(100%-1rem)] ${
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
          <div className="p-5 max-md:p-4">
            <h2 id={heading} className="wrap-anywhere">
              {title}
            </h2>
            {description !== undefined && (
              <p id={text} className="mt-1 text-ink-2 wrap-anywhere">
                {description}
              </p>
            )}
            <div className="mt-4">{children}</div>
            {asking && (
              <div role="alert" className="mt-4 rounded-control bg-ground px-3 py-2">
                <p>
                  <b>{persistent ? "Close this?" : "Close without saving?"}</b>{" "}
                  {persistent ? "What is shown here cannot be shown again." : "What you typed is lost."}
                </p>
                <div className="mt-2 flex flex-wrap gap-2">
                  <Button
                    onClick={() => {
                      setAsking(false);
                    }}
                  >
                    {persistent ? "Keep it open" : "Keep editing"}
                  </Button>
                  <Button onClick={onClose}>{persistent ? "Close" : "Discard"}</Button>
                </div>
              </div>
            )}
          </div>
        )}
      </RequestClose>
    </dialog>
  );
}

/** The way out of a dialog. */
export function CancelButton({ unavailable, children = "Cancel" }: { unavailable?: string | undefined; children?: string }) {
  const requestClose = useContext(RequestClose);
  return (
    <Button unavailable={unavailable} onClick={requestClose}>
      {children}
    </Button>
  );
}
