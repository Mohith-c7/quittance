const day = 86_400_000;

/** Whether a text is a day such as 2026-12-24 that exists. */
export function isDay(text: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(text)) return false;
  const start = new Date(`${text}T00:00:00Z`);
  // A day that does not exist, such as 31 February, is either invalid or becomes another one.
  return !Number.isNaN(start.getTime()) && start.toISOString().startsWith(text);
}

/** The last day that the time format of the API (RFC 3339) can write. People type it to mean "no end". */
const lastDay = Date.UTC(9999, 11, 31);

/**
 * The start of a day in UTC, as the API wants it, and never one after the last day that it can write. `text` can come
 * from the address bar; what is not a day is passed on, for the server to reject.
 */
export function startOfDay(text: string, addDays = 0): string {
  if (!isDay(text)) return text;
  return new Date(Math.min(new Date(`${text}T00:00:00Z`).getTime() + addDays * day, lastDay)).toISOString();
}
