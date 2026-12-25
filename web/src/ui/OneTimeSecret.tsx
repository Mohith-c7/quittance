import { useId, useRef, useState, type ReactNode } from "react";

import { Button } from "./Button";
import { CopyButton } from "./Copy";
import { Dialog } from "./Dialog";
import { Actions, Checkbox } from "./Form";

/** A secret in full, with a control that copies it. */
export function SecretValue({ label, value, lines = false }: { label: string; value: string; /** Its lines stay as they are. */ lines?: boolean }) {
  const id = useId();
  const text = useRef<HTMLElement>(null);
  const select = () => {
    if (text.current !== null) window.getSelection()?.selectAllChildren(text.current);
  };
  return (
    <div>
      <p id={id} className="mb-1 font-medium">
        {label}
      </p>
      <div className="flex flex-wrap items-center gap-2.5 rounded-control border border-line-strong bg-sunken px-3 py-2">
        {/* Focusable, so that the keyboard can select it where the browser offers no clipboard. */}
        <code
          ref={text}
          role="textbox"
          aria-readonly="true"
          aria-labelledby={id}
          tabIndex={0}
          onFocus={select}
          className={`min-w-0 flex-1 basis-40 text-body ${lines ? "break-all whitespace-pre-line" : "wrap-anywhere"}`}
        >
          {value}
        </code>
        <CopyButton what={/^[A-Z]{2}/.test(label) ? label : label.charAt(0).toLowerCase() + label.slice(1)} value={value} onFailure={() => text.current?.focus()} />
      </div>
    </div>
  );
}

interface OneTimeSecretProps {
  title: string;
  /** Says that it cannot be shown again, and what to do if it is lost. */
  description: string;
  label: string;
  value: string;
  /** What the person confirms, such as "I have stored the key". */
  confirmation: string;
  /** More that is shown only now. */
  children?: ReactNode;
  /** A question to answer before the dialog closes. It takes the place of the button. */
  question?: ReactNode;
  onDone: () => void;
}

/**
 * Shows a secret for the only time. Escape and a click outside do nothing, and the button works only after the
 * person has confirmed. Whoever renders this must keep the value in the state of a component and nowhere else.
 */
export function OneTimeSecret(props: OneTimeSecretProps) {
  const { title, description, label, value, confirmation, children, question, onDone } = props;
  const [confirmed, setConfirmed] = useState(false);
  return (
    <Dialog persistent title={title} description={description} onClose={onDone}>
      <div className="grid gap-3">
        <SecretValue label={label} value={value} />
        {children}
        <Checkbox
          checked={confirmed}
          onChange={(event) => {
            setConfirmed(event.currentTarget.checked);
          }}
        >
          {confirmation}
        </Checkbox>
        {question ?? (
          <Actions>
            <Button unavailable={confirmed ? undefined : "Confirm that you stored it to close this."} onClick={onDone}>
              Done
            </Button>
          </Actions>
        )}
      </div>
    </Dialog>
  );
}
