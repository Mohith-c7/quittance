import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";

import { IconButton } from "./Button";
import { AlertIcon, CheckIcon, CloseIcon } from "./icons";

interface Message {
  /** Repeats what the server recorded, or says what was not recorded. */
  title: string;
  detail?: string | undefined;
  /** For example a link to the entry. */
  action?: ReactNode;
}

interface Shown extends Message {
  id: number;
  failed: boolean;
}

interface Messages {
  /** Leaves after a while, so it must be nothing that the person has to act on. */
  success: (message: Message) => void;
  /** Stays until it is dismissed. */
  failure: (message: Message) => void;
}

const CurrentMessages = createContext<Messages | null>(null);

const lifetimeMs = 6000;
const atMost = 3;

/** Shows messages about what has just happened, at the bottom right; on a phone at the bottom. */
export function MessagesProvider({ children }: { children: ReactNode }) {
  const [shown, setShown] = useState<readonly Shown[]>([]);
  const next = useRef(0);
  const dismiss = useCallback((id: number) => {
    setShown((messages) => messages.filter((message) => message.id !== id));
  }, []);
  const messages = useMemo<Messages>(() => {
    const add = (message: Message, failed: boolean) => {
      const id = next.current++;
      setShown((before) => [...before, { ...message, id, failed }].slice(-atMost));
    };
    return {
      success: (message) => {
        add(message, false);
      },
      failure: (message) => {
        add(message, true);
      },
    };
  }, []);
  const show = (failed: boolean) =>
    shown
      .filter((message) => message.failed === failed)
      .map((message) => <MessageBox key={message.id} message={message} onDismiss={dismiss} />);
  return (
    <CurrentMessages value={messages}>
      {children}
      <div className="pointer-events-none fixed right-0 bottom-0 z-30 grid w-full justify-items-end gap-2.5 p-4 md:w-105">
        {show(true)}
        {/* There before its content, because screen readers announce only what changes in it. */}
        <div role="status" className="grid w-full justify-items-end gap-2.5">
          {show(false)}
        </div>
      </div>
    </CurrentMessages>
  );
}

function MessageBox({ message, onDismiss }: { message: Shown; onDismiss: (id: number) => void }) {
  const { id, failed, title, detail, action } = message;
  const [held, setHeld] = useState({ pointer: false, focus: false });
  const stays = failed || held.pointer || held.focus;
  useEffect(() => {
    if (stays) return;
    const timer = setTimeout(() => {
      onDismiss(id);
    }, lifetimeMs);
    return () => {
      clearTimeout(timer);
    };
  }, [stays, id, onDismiss]);
  return (
    <div
      role={failed ? "alert" : undefined}
      onPointerEnter={() => {
        setHeld((h) => ({ ...h, pointer: true }));
      }}
      onPointerLeave={() => {
        setHeld((h) => ({ ...h, pointer: false }));
      }}
      onFocus={() => {
        setHeld((h) => ({ ...h, focus: true }));
      }}
      onBlur={() => {
        setHeld((h) => ({ ...h, focus: false }));
      }}
      className={`q-flag pointer-events-auto max-md:w-full ${failed ? "q-tone-danger" : "q-tone-success"}`}
    >
      {failed ? <AlertIcon /> : <CheckIcon />}
      <div className="q-message__body wrap-anywhere">
        <p className="q-message__title">{title}</p>
        {detail !== undefined && <p className="q-text-s q-subtle">{detail}</p>}
        {action}
      </div>
      <IconButton
        label="Dismiss"
        size="small"
        className="max-md:-my-3"
        onClick={() => {
          onDismiss(id);
        }}
      >
        <CloseIcon />
      </IconButton>
    </div>
  );
}

export function useMessages(): Messages {
  const messages = useContext(CurrentMessages);
  if (messages === null) throw new Error("used outside of a MessagesProvider");
  return messages;
}
