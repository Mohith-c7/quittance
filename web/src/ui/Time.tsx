import { formatClock, formatDay } from "./clock";

interface TimeProps {
  value: string;
  /** Shows seconds, which only evidence does. */
  seconds?: boolean;
}

/**
 * A point in time from the server, in UTC. The tooltip has the full value. It breaks after the day where there is no room
 * for it on one line; in a table that is the last resort, see Table.tsx.
 */
export function Time({ value, seconds = false }: TimeProps) {
  const date = new Date(value);
  const day = formatDay(date, new Date());
  return (
    <time dateTime={value} title={value} data-long={day.length > 6 ? "" : undefined}>
      {Number.isNaN(date.getTime()) ? value : `${day}, ${formatClock(date, seconds)}`}
    </time>
  );
}
