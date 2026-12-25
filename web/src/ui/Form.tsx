import {
  createContext,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
  type ComponentProps,
  type FocusEvent,
  type ReactNode,
  type SubmitEvent,
} from "react";

import { ApiError } from "../api/client";
import { describeError, isOutcomeUnknown } from "../api/errors";
import { pressMainButton } from "./Button";
import { AlertIcon } from "./icons";
import { Notice } from "./Notice";

type Messages = Readonly<Record<string, string>>;

const FormMessages = createContext<Messages>({});

/** What is wrong with the attempt as a whole. */
const FormProblems = createContext<readonly string[]>([]);

interface FormProps<Field extends string> {
  /** The names of the fields in the form. Errors about anything else are shown by `Actions`. */
  fields: readonly Field[];
  /** The failure of the last request. */
  error: Error | null;
  /**
   * What an error code of the server means here: which field it concerns, if it concerns one, and a message that
   * replaces the server's where that speaks of the API and not of this form.
   */
  errorFields?: Readonly<Record<string, { field?: Field; message?: string }>>;
  /**
   * For a form that records something, two sentences around an error that does not say whether it was recorded: that this is
   * not known, and where to look before it is sent again.
   */
  unknownOutcome?: readonly [what: string, next: string];
  /**
   * Checks what only the browser can know, such as a repeated password, and returns messages by field. All
   * other rules are the server's.
   */
  validate?: (values: Record<Field, string>) => Partial<Record<Field, string>>;
  onSubmit: (values: Record<Field, string>) => void;
  className?: string;
  label?: string;
  children: ReactNode;
}

/**
 * A form that shows each error, its own or the server's, at the field concerned. A field is checked when the
 * person leaves it, and all of them when the form is sent.
 */
export function Form<Field extends string>(props: FormProps<Field>) {
  const { fields, error, errorFields, unknownOutcome, validate, onSubmit, className, label, children } = props;
  const form = useRef<HTMLFormElement>(null);
  // What the browser has found, and which of the server's messages are about a value that has changed since.
  const [own, setOwn] = useState<Messages>({});
  const [changed, setChanged] = useState<readonly string[]>([]);
  // Counts the attempts that the browser has stopped.
  const [stopped, setStopped] = useState(0);
  const toButton = useRef(false);

  const general: string[] = [];
  let answered: Messages = {};
  if (error !== null) {
    const known = error instanceof ApiError ? errorFields?.[error.code ?? ""] : undefined;
    if (known !== undefined) {
      const message = known.message ?? error.message;
      if (known.field === undefined) general.push(message);
      else answered = { [known.field]: message };
    } else if (error instanceof ApiError && Object.keys(error.fields).length > 0) {
      answered = error.fields;
      for (const [name, message] of Object.entries(error.fields)) {
        if (!(fields as readonly string[]).includes(name)) general.push(`${name}: ${message}`);
      }
    } else if (unknownOutcome !== undefined && isOutcomeUnknown(error)) {
      general.push(unknownOutcome[0], describeError(error), unknownOutcome[1]);
    } else {
      general.push(describeError(error));
    }
  }
  const messages: Messages = {
    ...Object.fromEntries(Object.entries(answered).filter(([name]) => !changed.includes(name))),
    ...own,
  };

  // Take the user to the first problem after each failed attempt.
  useEffect(() => {
    if (stopped > 0 || error !== null) {
      const invalid = form.current?.querySelector<HTMLElement>("[aria-invalid=true]");
      // A group of choices has the focus on the one that is chosen.
      (invalid?.querySelector<HTMLElement>("input:checked") ?? invalid)?.focus();
    }
  }, [stopped, error]);

  const check = (element: HTMLFormElement) => {
    const data = new FormData(element);
    const values = Object.fromEntries(
      fields.map((name) => {
        const value = data.get(name);
        return [name, typeof value === "string" ? value : ""];
      }),
    ) as Record<Field, string>;
    const missing: Record<string, string> = {};
    for (const control of element.querySelectorAll<HTMLInputElement>("[required]")) {
      // Spaces say nothing, except in a password.
      const value = control.type === "password" ? control.value : control.value.trim();
      if (value === "") missing[control.name] = "Fill in this field.";
    }
    const problems: Messages = { ...validate?.(values), ...missing };
    return { values, problems };
  };

  const submit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault();
    const { values, problems } = check(event.currentTarget);
    setOwn(problems);
    if (Object.keys(problems).length > 0) {
      setStopped((n) => n + 1);
      return;
    }
    setChanged([]);
    onSubmit(values);
  };

  const leave = (event: FocusEvent<HTMLFormElement>) => {
    const name = (event.target as { name?: string }).name;
    // A message that appears here would move the button away from under the pointer. The button checks anyway, or
    // leaves the form.
    if (name === undefined || name === "" || toButton.current) return;
    const message = check(event.currentTarget).problems[name];
    setOwn((before) => {
      const others = Object.fromEntries(Object.entries(before).filter(([other]) => other !== name));
      return message === undefined ? others : { ...others, [name]: message };
    });
  };

  return (
    <form
      ref={form}
      noValidate
      onSubmit={submit}
      onBlur={leave}
      onChange={(event) => {
        const { name } = event.target as { name?: string };
        if (name !== undefined && error !== null) setChanged((names) => [...names, name]);
      }}
      onPointerDownCapture={({ target }) => {
        toButton.current = target instanceof Element && target.closest("button") !== null;
      }}
      onKeyDownCapture={() => {
        toButton.current = false;
      }}
      onKeyDown={(event) => {
        if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey) || event.defaultPrevented) return;
        event.preventDefault();
        event.stopPropagation();
        pressMainButton(event.currentTarget);
      }}
      className={className ?? "grid gap-4"}
      aria-label={label}
    >
      <FormProblems value={general}>
        <FormMessages value={messages}>{children}</FormMessages>
      </FormProblems>
    </form>
  );
}

/**
 * The buttons of a form or a dialog: the named one, then the way out. Every form has them, because what is wrong
 * with the attempt as a whole is shown above them.
 */
export function Actions({ children }: { children: ReactNode }) {
  const problems = useContext(FormProblems);
  return (
    <div className="grid gap-3 pt-1">
      {problems.length > 0 && <Notice tone="error">{problems.join(" ")}</Notice>}
      <div className="flex flex-wrap gap-2 max-md:[&>button]:flex-1">{children}</div>
    </div>
  );
}

export const controlStyle =
  "block min-h-9 w-full rounded-control border border-line-strong bg-surface px-2.5 py-1.5 text-ink placeholder:text-ink-3 placeholder:opacity-100 aria-invalid:border-exposed aria-invalid:ring aria-invalid:ring-exposed max-md:min-h-11";

interface FieldProps {
  name: string;
  label: string;
  hint?: ReactNode;
  /** Says so in the label. Fields that are needed are not marked. */
  optional?: boolean;
}

interface ControlProps {
  id: string;
  name: string;
  className: string;
  "aria-invalid": boolean;
  "aria-describedby": string | undefined;
}

/** The error of one field, and what describes its control. */
export function useFieldState(name: string, hasHint: boolean) {
  const id = useId();
  const message = useContext(FormMessages)[name];
  const described = [hasHint && `${id}-hint`, message !== undefined && `${id}-error`].filter((part) => part !== false);
  return {
    id,
    message,
    "aria-invalid": message !== undefined,
    "aria-describedby": described.length > 0 ? described.join(" ") : undefined,
  };
}

function Hint({ field, children }: { field: string; children: ReactNode }) {
  return (
    <p id={`${field}-hint`} className="mt-1 text-small text-ink-2">
      {children}
    </p>
  );
}

/** What is wrong with one field. The icon says so without the colour. */
export function FieldError({ field, children }: { field: string; children: ReactNode }) {
  return (
    <p className="mt-1 flex gap-1.5 text-small text-exposed">
      <AlertIcon className="mt-px size-4" />
      <span id={`${field}-error`} className="min-w-0 wrap-anywhere">
        {children}
      </span>
    </p>
  );
}

/** Label, hint and error around one control. */
function FormField(props: FieldProps & { children: (control: ControlProps) => ReactNode }) {
  const { name, label, hint, optional = false, children } = props;
  const { id, message, ...state } = useFieldState(name, hint !== undefined);
  return (
    <div className="min-w-0">
      <label htmlFor={id} className="mb-1 block font-medium">
        {label}
        {optional && <span className="font-normal text-ink-2"> (optional)</span>}
      </label>
      {children({ id, name, className: controlStyle, ...state })}
      {hint !== undefined && <Hint field={id}>{hint}</Hint>}
      {message !== undefined && <FieldError field={id}>{message}</FieldError>}
    </div>
  );
}

export function TextField({
  name,
  label,
  hint,
  optional = false,
  ...input
}: FieldProps & Omit<ComponentProps<"input">, "name">) {
  return (
    <FormField name={name} label={label} hint={hint} optional={optional}>
      {(control) => <input type="text" {...input} {...control} />}
    </FormField>
  );
}

interface DateFieldProps extends FieldProps {
  defaultValue?: string;
}

/** A date is typed, always in the same order whatever the language of the browser. */
export function DateField({ hint = "Year, month, day: YYYY-MM-DD", ...props }: DateFieldProps) {
  return <TextField {...props} hint={hint} inputMode="numeric" autoComplete="off" maxLength={10} />;
}

interface SelectFieldProps extends FieldProps, Omit<ComponentProps<"select">, "name" | "children"> {
  options: readonly { value: string; label: string }[];
}

export function SelectField({ name, label, hint, optional = false, options, ...select }: SelectFieldProps) {
  return (
    <FormField name={name} label={label} hint={hint} optional={optional}>
      {(control) => (
        <select {...select} {...control}>
          {options.map((option) => (
            <option key={option.value} value={option.value}>
              {option.label}
            </option>
          ))}
        </select>
      )}
    </FormField>
  );
}

interface ChoiceFieldProps extends FieldProps {
  options: readonly { value: string; label: string; description: string }[];
  defaultValue: string;
  onChange?: (value: string) => void;
}

/** One of a few options that need a sentence each, all of them visible beside the choice. */
export function ChoiceField({ name, label, hint, optional = false, options, defaultValue, onChange }: ChoiceFieldProps) {
  const { id, message, ...state } = useFieldState(name, hint !== undefined);
  return (
    <fieldset role="radiogroup" {...state} className="min-w-0">
      <legend className="font-medium">
        {label}
        {optional && <span className="font-normal text-ink-2"> (optional)</span>}
      </legend>
      {hint !== undefined && <Hint field={id}>{hint}</Hint>}
      <div className="mt-1 grid">
        {options.map((option) => (
          <label key={option.value} className="flex gap-2.5 border-line py-2 not-first:border-t max-md:min-h-11">
            <input
              type="radio"
              name={name}
              value={option.value}
              defaultChecked={option.value === defaultValue}
              onChange={() => onChange?.(option.value)}
              aria-labelledby={`${id}-${option.value}`}
              aria-describedby={`${id}-${option.value}-text`}
              className="mt-0.5 size-4 shrink-0"
            />
            <span className="min-w-0">
              <span id={`${id}-${option.value}`} className="block font-medium">
                {option.label}
              </span>
              <span id={`${id}-${option.value}-text`} className="block text-small text-ink-2">
                {option.description}
              </span>
            </span>
          </label>
        ))}
      </div>
      {message !== undefined && <FieldError field={id}>{message}</FieldError>}
    </fieldset>
  );
}

interface CheckboxProps extends Omit<ComponentProps<"input">, "type" | "children"> {
  children: ReactNode;
}

/** A checkbox whose whole label can be pressed. */
export function Checkbox({ children, className, ...input }: CheckboxProps) {
  return (
    <label className={`flex min-h-8 items-start gap-2 py-1.5 max-md:min-h-11 max-md:py-3 ${className ?? ""}`}>
      <input {...input} type="checkbox" className="mt-0.5 size-4 shrink-0" />
      <span className="min-w-0">{children}</span>
    </label>
  );
}
