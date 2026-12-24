import { useEffect, useState, type ComponentType, type ReactNode } from "react";

import { describeError } from "../api/errors";
import { Button } from "./Button";
import { AlertIcon, LockIcon, SearchIcon } from "./icons";
import { Note } from "./Notice";

/*
 * The conditions of a view (DESIGN.md, 6.13). The heading, the filters and the head of a table stay in all of them;
 * only the rows are replaced.
 */

interface ConditionProps {
  Icon?: ComponentType<{ className?: string }>;
  title: string;
  children?: ReactNode;
  actions?: ReactNode;
  alert?: boolean;
}

function Condition({ Icon, title, children, actions, alert = false }: ConditionProps) {
  return (
    <div role={alert ? "alert" : undefined} className="px-6 py-8 text-center">
      {Icon !== undefined && <Icon className="mx-auto mb-2 size-6 text-ink-2" />}
      <p className="font-bold">{title}</p>
      {children !== undefined && <div className="mx-auto mt-1 max-w-[46ch] text-ink-2 wrap-anywhere">{children}</div>}
      {actions !== undefined && <div className="mt-4 flex flex-wrap justify-center gap-2">{actions}</div>}
    </div>
  );
}

/** Whether something has lasted so long that it is worth showing. */
export function useDelay(ms = 300): boolean {
  const [over, setOver] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => {
      setOver(true);
    }, ms);
    return () => {
      clearTimeout(timer);
    };
  }, [ms]);
  return over;
}

const widths = ["w-[88%]", "w-[64%]", "w-[40%]"];

/** A still grey bar in the place of a value that is on its way. */
export function Skeleton({ index }: { index: number }) {
  return (
    <span
      className={`block h-2.5 rounded-full bg-line forced-colors:border ${widths[index % widths.length] ?? ""}`}
    />
  );
}

/** Still rows of the real height, after a moment. Screen readers hear the label. */
export function Loading({ label, rows = 4 }: { label: string; rows?: number }) {
  const visible = useDelay();
  return (
    <div role="status">
      <span className="sr-only">{label}</span>
      {visible &&
        Array.from({ length: rows }, (_, row) => (
          <div key={row} aria-hidden="true" className={`flex h-row items-center border-line ${row > 0 ? "border-t" : ""}`}>
            <Skeleton index={row} />
          </div>
        ))}
    </div>
  );
}

interface EmptyStateProps {
  Icon?: ComponentType<{ className?: string }>;
  title: string;
  /** What will appear here. */
  children?: ReactNode;
  /** The button that starts it. */
  actions?: ReactNode;
}

/** Nothing is here yet. */
export function EmptyState(props: EmptyStateProps) {
  return <Condition {...props} />;
}

interface NoMatchProps {
  title: string;
  /** Which filters are on, and how many entries they hide if that is known. */
  children: ReactNode;
  onClear: () => void;
}

/** There is something, but the filters hide all of it. */
export function NoMatch({ title, children, onClear }: NoMatchProps) {
  return (
    <Condition Icon={SearchIcon} title={title} actions={<Button onClick={onClear}>Clear filters</Button>}>
      {children}
    </Condition>
  );
}

interface ErrorStateProps {
  title: string;
  error: Error;
  retrying: boolean;
  onRetry: () => void;
}

export function ErrorState({ title, error, retrying, onRetry }: ErrorStateProps) {
  return (
    <Condition
      alert
      Icon={AlertIcon}
      title={title}
      actions={
        <Button pending={retrying} pendingLabel="Trying…" onClick={onRetry}>
          Try again
        </Button>
      }
    >
      Nothing was changed. {describeError(error)}
    </Condition>
  );
}

/** One line above rows that still work: what is missing, and what that means for them. */
export function PartialNote({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <Note tone="unsure">
      <div role="status" className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-60">{children}</div>
        {action}
      </div>
    </Note>
  );
}

/** The server refuses the question itself, for example a filter from the address that means nothing. */
export function Refused(props: Omit<ConditionProps, "alert" | "Icon">) {
  return <Condition alert Icon={AlertIcon} {...props} />;
}

interface NoPermissionProps {
  title: string;
  /** Which role is needed and who can help. */
  children: ReactNode;
  actions?: ReactNode;
}

export function NoPermission(props: NoPermissionProps) {
  return <Condition Icon={LockIcon} {...props} />;
}
