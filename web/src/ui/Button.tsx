import { useId, type ComponentProps, type MouseEvent, type ReactNode } from "react";
import { Link } from "react-router";

const variants = {
  /** The one main act of a region. */
  primary: "q-btn--primary",
  secondary: "",
  quiet: "q-btn--subtle",
  /** A quiet button without words. */
  icon: "q-btn--subtle q-btn--icon",
};

const sizes = { small: "q-btn--sm", medium: "", large: "q-btn--lg" };

const styleOf = (variant: keyof typeof variants, size: keyof typeof sizes) =>
  ["q-btn", variants[variant], sizes[size]].filter((name) => name !== "").join(" ");

interface ButtonProps extends Omit<ComponentProps<"button">, "disabled"> {
  variant?: keyof typeof variants;
  size?: keyof typeof sizes;
  /** The action is in progress. The button keeps its width and its focus, and cannot be pressed again. */
  pending?: boolean;
  /** Replaces the label while the action is in progress. */
  pendingLabel?: string;
  /** Why the button cannot be pressed. It stays focusable, and the sentence is shown beside it. */
  unavailable?: string | undefined;
}

export function Button(props: ButtonProps) {
  const {
    variant = "secondary",
    size = "medium",
    pending = false,
    pendingLabel,
    unavailable,
    onClick,
    className,
    children,
    "aria-describedby": describedBy,
    "aria-disabled": disabled = false,
    ...others
  } = props;
  const reason = useId();
  const blocked = pending || unavailable !== undefined || disabled === true;
  // The attribute `disabled` would take the focus away from whoever has just pressed the button, and would
  // hide it from someone who wants to know why it does nothing.
  const press = (event: MouseEvent<HTMLButtonElement>) => {
    if (blocked) event.preventDefault();
    else onClick?.(event);
  };
  const description = [describedBy, unavailable !== undefined && reason].filter((id) => typeof id === "string");
  return (
    <>
      <button
        type="button"
        {...others}
        {...(variant === "primary" && { "data-primary": "" })}
        onClick={press}
        aria-disabled={blocked || undefined}
        aria-busy={pending || undefined}
        aria-describedby={description.length > 0 ? description.join(" ") : undefined}
        className={`${styleOf(variant, size)} ${className ?? ""}`}
      >
        {pendingLabel === undefined ? (
          children
        ) : (
          // Both labels lie in one cell, so the wider one gives the width at all times.
          <span className="grid justify-items-center *:col-start-1 *:row-start-1">
            <Label shown={!pending}>{children}</Label>
            <Label shown={pending}>{pendingLabel}</Label>
          </span>
        )}
      </button>
      {unavailable !== undefined && (
        <p id={reason} className="order-last basis-full q-text-s q-subtle">
          {unavailable}
        </p>
      )}
    </>
  );
}

const Label = ({ shown, children }: { shown: boolean; children: ReactNode }) => (
  <span aria-hidden={!shown} className={`inline-flex items-center gap-1.5 ${shown ? "" : "invisible"}`}>
    {children}
  </span>
);

interface IconButtonProps extends Omit<ButtonProps, "aria-label" | "title" | "variant"> {
  /** The name of the button, which is also its tooltip. */
  label: string;
  /** A key that does the same. Shown in the tooltip only. */
  shortcut?: string;
}

/** A quiet button that shows only an icon. */
export function IconButton({ label, shortcut, ...props }: IconButtonProps) {
  return (
    <Button
      {...props}
      variant="icon"
      aria-label={label}
      title={shortcut === undefined ? label : `${label} (${shortcut})`}
    />
  );
}

/** For what looks like a button and is none. */
export const buttonStyle = (variant: keyof typeof variants = "secondary") => styleOf(variant, "medium");

interface ButtonLinkProps extends ComponentProps<typeof Link> {
  variant?: keyof typeof variants;
  size?: keyof typeof sizes;
}

/** Goes somewhere, and looks like a button. */
export function ButtonLink({ variant = "secondary", size = "medium", className, ...props }: ButtonLinkProps) {
  return <Link {...props} className={`${styleOf(variant, size)} ${className ?? ""}`} />;
}

/** The key that presses a button, printed on it. Phones have no keys, so it is not shown there. */
export function Key({ children }: { children: string }) {
  return <kbd className="q-kbd max-md:hidden">{children}</kbd>;
}

/** Presses the main button of a form or a dialog, as Ctrl Enter does. */
export function pressMainButton(container: HTMLElement): void {
  container.querySelector<HTMLButtonElement>("button[data-primary]")?.click();
}
