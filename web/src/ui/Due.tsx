import { formatDuration, useNow } from "./clock";

interface DueProps {
  /** Absent if no due date is set yet. */
  value: string | undefined;
}

/**
 * The time to a deadline or since it. Past due is inverted and not red: a deadline is not an observation. The
 * text is renewed once a minute, and that is not announced.
 */
export function Due({ value }: DueProps) {
  const now = useNow();
  if (value === undefined) return <span className="text-ink-2">None yet</span>;
  const left = new Date(value).getTime() - now.getTime();
  return (
    <time dateTime={value} title={value} className="whitespace-nowrap">
      {left > 0 ? (
        `in ${formatDuration(left)}`
      ) : (
        <span className="inline-block rounded-label bg-ink px-1.5 font-medium text-inverse forced-colors:border">
          {formatDuration(-left)} overdue
        </span>
      )}
    </time>
  );
}
