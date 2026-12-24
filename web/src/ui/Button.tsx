import type { ComponentProps } from "react";

const variants = {
  primary: "border-accent-700 bg-accent-700 text-white hover:bg-accent-800",
  secondary: "border-slate-400 bg-white text-slate-900 hover:bg-slate-100",
  danger: "border-red-700 bg-red-700 text-white hover:bg-red-800",
};

interface ButtonProps extends ComponentProps<"button"> {
  variant?: keyof typeof variants;
  /** Disables the button and tells that its action is in progress. */
  pending?: boolean;
}

export function Button({ variant = "secondary", pending = false, disabled, className, ...props }: ButtonProps) {
  return (
    <button
      type="button"
      {...props}
      disabled={disabled === true || pending}
      aria-busy={pending || undefined}
      className={`focus-ring inline-flex min-h-9 items-center justify-center gap-2 rounded border px-3 py-1.5 text-sm font-medium whitespace-nowrap disabled:cursor-not-allowed disabled:opacity-60 ${variants[variant]} ${className ?? ""}`}
    />
  );
}
