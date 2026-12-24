import { formatClock, formatDay } from "./clock";

interface TimeProps {
  value: string;
  /** Shows seconds, which only evidence does. */
  seconds?: boolean;
}

/** A point in time from the server, in UTC. The tooltip has the full value. */
export function Time({ value, seconds = false }: TimeProps) {
  const date = new Date(value);
  return (
    <time dateTime={value} title={value} className="whitespace-nowrap">
      {Number.isNaN(date.getTime()) ? value : `${formatDay(date, new Date())}, ${formatClock(date, seconds)}`}
    </time>
  );
}
