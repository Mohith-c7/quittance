import { formatClock, formatDay } from "./clock";

interface TimeProps {
  value: string;
  /** Shows seconds, which only evidence does. */
  seconds?: boolean;
  /** Leaves out the time of day, where only the day counts. */
  dayOnly?: boolean;
}

/** A point in time from the server, in UTC. The tooltip has the full value. */
export function Time({ value, seconds = false, dayOnly = false }: TimeProps) {
  const date = new Date(value);
  const day = formatDay(date, new Date());
  return (
    <time dateTime={value} title={value} className="whitespace-nowrap">
      {Number.isNaN(date.getTime()) ? value : dayOnly ? day : `${day}, ${formatClock(date, seconds)}`}
    </time>
  );
}
