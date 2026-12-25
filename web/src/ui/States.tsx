import { useEffect, useState, type ComponentType, type ReactNode } from "react";

import { describeError } from "../api/errors";
import { Button } from "./Button";
import { AlertIcon, LockIcon, SearchIcon, WarningIcon } from "./icons";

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
    <div role={alert ? "alert" : undefined} className="q-empty">
      {Icon !== undefined && (
        <span className="q-empty__icon">
          <Icon />
        </span>
      )}
      <p className="q-h4">{title}</p>
      {children !== undefined && <div className="q-subtle q-prose wrap-anywhere">{children}</div>}
      {actions !== undefined && <div className="q-row q-row--wrap mt-2 justify-center">{actions}</div>}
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
  return <span className={`q-skeleton ${widths[index % widths.length] ?? ""}`} />;
}

/** Still rows of the real height, after a moment. Screen readers hear the label. */
export function Loading({ label, rows = 4 }: { label: string; rows?: number }) {
  const visible = useDelay();
  return (
    <div role="status">
      <span className="sr-only">{label}</span>
      {visible &&
        Array.from({ length: rows }, (_, row) => (
          <div key={row} aria-hidden="true" className={`flex h-row items-center border-border ${row > 0 ? "border-t" : ""}`}>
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
    <div role="status" className="q-message q-tone-warning flex-wrap items-start">
      <WarningIcon />
      <div className="min-w-0 flex-1 basis-60">{children}</div>
      {action}
    </div>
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
