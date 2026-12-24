import {
  createContext,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
  type ComponentProps,
  type ReactNode,
  type SubmitEvent,
} from "react";

import { ApiError } from "../api/client";
import { describeError } from "../api/errors";
import { Notice } from "./Notice";

type Messages = Readonly<Record<string, string>>;

const FormMessages = createContext<Messages>({});

interface FormProps<Field extends string> {
  /** The names of the fields in the form. Errors about anything else are shown above it. */
  fields: readonly Field[];
  /** The failure of the last request. */
  error: Error | null;
  /**
   * Error codes of the server that concern one field. A message replaces the server's where that speaks of
   * the API and not of this form.
   */
  errorFields?: Readonly<Record<string, { field: Field; message?: string }>>;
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

/** A form that shows each error, its own or the server's, at the field concerned. */
export function Form<Field extends string>(props: FormProps<Field>) {
  const { fields, error, errorFields, validate, onSubmit, className, label, children } = props;
  const form = useRef<HTMLFormElement>(null);
  const [own, setOwn] = useState<Messages | null>(null);

  const general: string[] = [];
  let messages: Messages = own ?? {};
  if (own === null && error !== null) {
    const known = error instanceof ApiError ? errorFields?.[error.code ?? ""] : undefined;
    if (known !== undefined) {
      messages = { [known.field]: known.message ?? error.message };
    } else if (error instanceof ApiError && Object.keys(error.fields).length > 0) {
      messages = error.fields;
      for (const [name, message] of Object.entries(error.fields)) {
        if (!(fields as readonly string[]).includes(name)) general.push(`${name}: ${message}`);
      }
    } else {
      general.push(describeError(error));
    }
  }

  // Take the user to the first problem after each failed attempt.
  useEffect(() => {
    if (own !== null || error !== null) {
      form.current?.querySelector<HTMLElement>("[aria-invalid=true]")?.focus();
    }
  }, [own, error]);

  const submit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const values = Object.fromEntries(
      fields.map((name) => {
        const value = data.get(name);
        return [name, typeof value === "string" ? value : ""];
      }),
    ) as Record<Field, string>;
    const missing: Record<string, string> = {};
    for (const control of event.currentTarget.querySelectorAll<HTMLInputElement>("[required]")) {
      if (control.value === "") missing[control.name] = "Fill in this field.";
    }
    const problems: Messages = { ...validate?.(values), ...missing };
    if (Object.keys(problems).length > 0) {
      setOwn(problems);
      return;
    }
    setOwn(null);
    onSubmit(values);
  };

  return (
    <form ref={form} noValidate onSubmit={submit} className={className ?? "grid gap-4"} aria-label={label}>
      {general.length > 0 && <Notice tone="error">{general.join(" ")}</Notice>}
      <FormMessages value={messages}>{children}</FormMessages>
    </form>
  );
}

const controlStyle =
  "focus-ring block min-h-9 w-full rounded border border-slate-500 bg-white px-2.5 py-1.5 text-sm text-slate-900 aria-invalid:border-red-700 disabled:bg-slate-100";

interface FieldProps {
  name: string;
  label: string;
  hint?: ReactNode;
}

interface ControlProps {
  id: string;
  name: string;
  className: string;
  "aria-invalid": boolean;
  "aria-describedby": string | undefined;
}

/** Label, hint and error around one control. */
function FormField({ name, label, hint, children }: FieldProps & { children: (control: ControlProps) => ReactNode }) {
  const id = useId();
  const message = useContext(FormMessages)[name];
  const described = [hint !== undefined && `${id}-hint`, message !== undefined && `${id}-error`].filter(
    (part) => part !== false,
  );
  return (
    <div>
      <label htmlFor={id} className="mb-1 block text-sm font-medium text-slate-900">
        {label}
      </label>
      {children({
        id,
        name,
        className: controlStyle,
        "aria-invalid": message !== undefined,
        "aria-describedby": described.length > 0 ? described.join(" ") : undefined,
      })}
      {message !== undefined && (
        <p id={`${id}-error`} className="mt-1 text-sm text-red-700">
          {message}
        </p>
      )}
      {hint !== undefined && (
        <p id={`${id}-hint`} className="mt-1 text-xs text-slate-600">
          {hint}
        </p>
      )}
    </div>
  );
}

export function TextField({ name, label, hint, ...input }: FieldProps & Omit<ComponentProps<"input">, "name">) {
  return (
    <FormField name={name} label={label} hint={hint}>
      {(control) => <input type="text" {...input} {...control} />}
    </FormField>
  );
}

interface SelectFieldProps extends FieldProps, Omit<ComponentProps<"select">, "name" | "children"> {
  options: readonly { value: string; label: string }[];
}

export function SelectField({ name, label, hint, options, ...select }: SelectFieldProps) {
  return (
    <FormField name={name} label={label} hint={hint}>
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
