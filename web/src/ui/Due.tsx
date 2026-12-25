import { Fragment } from "react";

import { formatWait, useNow } from "./clock";

interface DueProps {
  /** Absent if no due date is set yet. */
  value: string | undefined;
  /** For a list, whose rows share one clock. */
  now?: Date;
}

/**
 * The time to a deadline or since it. Past due is inverted and not red: a deadline is not an observation. The
 * text is renewed once a minute, and that is not announced.
 */
export function Due({ value, now }: DueProps) {
  return now === undefined ? <DueWithClock value={value} /> : <DueAt value={value} now={now} />;
}

function DueWithClock({ value }: Pick<DueProps, "value">) {
  return <DueAt value={value} now={useNow()} />;
}

function DueAt({ value, now }: Required<DueProps>) {
  if (value === undefined) return <span className="text-ink-2">None yet</span>;
  const left = new Date(value).getTime() - now.getTime();
  return (
    <time dateTime={value} title={value}>
      {left > 0 ? (
        <>
          in <Duration ms={left} />
        </>
      ) : (
        // On two lines each has a ground of its own, as wide as its words, instead of one dark field.
        <span className="rounded-label bg-ink box-decoration-clone px-1.5 py-px font-medium text-inverse forced-colors:border">
          {formatWait(-left)} overdue
        </span>
      )}
    </time>
  );
}

/** "22 h 11 m", or "under a minute". If it needs two lines, it breaks between the hours and the minutes, and not before a unit. */
export function Duration({ ms }: { ms: number }) {
  return formatWait(ms)
    .split(/(?<=[a-z]) /)
    .map((part, i) => (
      <Fragment key={part}>
        {i > 0 && " "}
        <span className="inline-block">{part}</span>
      </Fragment>
    ));
}
