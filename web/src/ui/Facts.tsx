import type { ReactNode } from "react";

/**
 * Labels and values in two columns. In a panel the first may take less, because a digest there needs the room to stay on
 * one line.
 */
export function Facts({ inPanel = false, children }: { inPanel?: boolean; children: ReactNode }) {
  return <dl className={`q-dl ${inPanel ? "grid-cols-[fit-content(min(7.5rem,45%))_minmax(0,1fr)]" : ""}`}>{children}</dl>;
}

export function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt>{label}</dt>
      <dd>{children}</dd>
    </>
  );
}
