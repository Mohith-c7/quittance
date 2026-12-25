import type { ReactNode } from "react";

interface SectionProps {
  title: string;
  note?: ReactNode;
  /** At the right of the title. */
  actions?: ReactNode;
  children: ReactNode;
}

/** A titled part of a page. Space and a hairline set it apart, not a box. */
export function Section({ title, note, actions, children }: SectionProps) {
  return (
    <section aria-label={title} className="min-w-0">
      <div className="mb-2 flex flex-wrap items-baseline gap-x-3">
        <h2>{title}</h2>
        {note !== undefined && <p className="text-small text-ink-2">{note}</p>}
        {actions !== undefined && <div className="ml-auto">{actions}</div>}
      </div>
      {children}
    </section>
  );
}

/**
 * Labels and values in two columns. The first is as wide as its longest label, but leaves more than half to the values. In a
 * panel the limit is lower, because a digest there needs the room to stay on one line.
 */
export function Facts({ inPanel = false, children }: { inPanel?: boolean; children: ReactNode }) {
  return <dl className={`grid ${inPanel ? "grid-cols-[fit-content(min(7.5rem,45%))_minmax(0,1fr)]" : "grid-cols-[fit-content(min(13rem,45%))_minmax(0,1fr)]"} max-md:grid-cols-[fit-content(min(8.5rem,42%))_minmax(0,1fr)] max-[16rem]:grid-cols-1 gap-x-4 gap-y-1.5`}>{children}</dl>;
}

export function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="min-w-24 text-ink-2 wrap-anywhere">{label}</dt>
      <dd className="wrap-anywhere">{children}</dd>
    </>
  );
}
