const format = new Intl.DateTimeFormat("en-GB", { dateStyle: "medium", timeStyle: "medium" });

/** The user's time zone, in which Time shows everything. */
export const timeZone = format.resolvedOptions().timeZone;

/** A point in time from the server, in the user's time zone. */
export function Time({ value }: { value: string }) {
  const date = new Date(value);
  return (
    <time dateTime={value} title={value} className="tabular-nums">
      {Number.isNaN(date.getTime()) ? value : format.format(date)}
    </time>
  );
}
