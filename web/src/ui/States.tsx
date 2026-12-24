import type { ReactNode } from "react";

import { describeError } from "../api/errors";
import { Button } from "./Button";

/** Grey bars in the place of rows that are on their way. */
export function Loading({ label, rows = 4 }: { label: string; rows?: number }) {
  return (
    <div role="status" className="grid gap-2 rounded border border-slate-300 bg-white p-3">
      <span className="sr-only">{label}</span>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="h-6 animate-pulse rounded-sm bg-slate-200 motion-reduce:animate-none" />
      ))}
    </div>
  );
}

export function EmptyState({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="rounded border border-dashed border-slate-400 bg-white px-4 py-8 text-center">
      <p className="text-sm font-medium text-slate-900">{title}</p>
      {children !== undefined && <div className="mt-1 text-sm text-slate-600">{children}</div>}
    </div>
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
    <div role="alert" className="rounded border border-red-300 bg-red-50 px-4 py-4 text-sm text-red-900">
      <p className="font-medium">{title}</p>
      <p className="mt-1 wrap-anywhere">{describeError(error)}</p>
      <Button className="mt-3" pending={retrying} onClick={onRetry}>
        Try again
      </Button>
    </div>
  );
}
