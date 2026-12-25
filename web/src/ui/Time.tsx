import { formatClock, formatDay } from "./clock";

interface TimeProps {
  value: string;
  /** Shows seconds, which only evidence does. */
  seconds?: boolean;
  /** Leaves out the time of day, where only the day counts. */
  dayOnly?: boolean;
}

/**
 * A point in time from the server, in UTC. The tooltip has the full value. It breaks after the day where there is no room
 * for it on one line; in a table that is the last resort, see Table.tsx. A day alone never breaks.
 */
export function Time({ value, seconds = false, dayOnly = false }: TimeProps) {
  const date = new Date(value);
  const day = formatDay(date, new Date());
  const text = Number.isNaN(date.getTime()) ? value : dayOnly ? day : `${day}, ${formatClock(date, seconds)}`;
  return (
    <time dateTime={value} title={value} className={dayOnly ? "whitespace-nowrap max-[16rem]:whitespace-normal" : undefined} data-length={dayOnly ? undefined : text.length}>
      {text}
    </time>
  );
}
