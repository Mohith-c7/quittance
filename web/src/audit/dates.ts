/**
 * The start of a day in the user's time zone, as the API wants it. `day` comes from a date field or the
 * address bar; what is not a date is passed on, for the server to reject.
 */
export function startOfDay(day: string, addDays = 0): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  if (match === null) return day;
  const date = new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]) + addDays);
  return date.toISOString();
}
