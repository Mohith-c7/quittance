import { useEffect, useState } from "react";

const minute = 60_000;
const hour = 60 * minute;
const day = 24 * hour;

// Not Intl: British English there writes "Sept", and the list of months is the whole of the format.
const months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const twoDigits = (n: number) => String(n).padStart(2, "0");

/** "24 Dec", in UTC; the year is added when it is not the current one. */
export function formatDay(date: Date, now: Date): string {
  const text = `${String(date.getUTCDate())} ${months[date.getUTCMonth()] ?? ""}`;
  return date.getUTCFullYear() === now.getUTCFullYear() ? text : `${text} ${String(date.getUTCFullYear())}`;
}

/** "05:31", in UTC. Seconds are for evidence only. */
export function formatClock(date: Date, seconds = false): string {
  const text = `${twoDigits(date.getUTCHours())}:${twoDigits(date.getUTCMinutes())}`;
  return seconds ? `${text}:${twoDigits(date.getUTCSeconds())}` : text;
}

/** "46 h 40 m", also for more than a day: for an interval that a policy sets in hours. */
export function formatHours(ms: number): string {
  const minutes = Math.floor(ms / minute);
  const parts = [
    ...(minutes >= 60 ? [`${String(Math.floor(minutes / 60))} h`] : []),
    ...(minutes % 60 > 0 || minutes < 60 ? [`${String(minutes % 60)} m`] : []),
  ];
  return parts.join(" ");
}

/** Below 24 hours, hours and minutes; from there on whole days, rounded down. */
export function formatDuration(ms: number): string {
  return ms < day ? formatHours(ms) : `${String(Math.floor(ms / day))} d`;
}

/** How long until something or since it. Less than a minute has words, because "in 0 m" says that it is now. */
export function formatWait(ms: number): string {
  return ms < minute ? "under a minute" : formatDuration(ms);
}

/** A span that a policy sets or that was measured: "48 h", and "30 s" where minutes would say nothing. */
export function formatSpan(ms: number): string {
  return ms < minute ? `${String(Math.floor(ms / 1000))} s` : formatHours(ms);
}

/** Exact, with a comma for thousands. */
export function formatCount(n: number): string {
  return n.toLocaleString("en-GB");
}

const words = ["One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten"];

/** A number at the beginning of a sentence: "Two", and "11" where words end. */
export const countWord = (n: number, none = "No"): string => (n === 0 ? none : (words[n - 1] ?? String(n)));

/** The current time, renewed once a minute. */
export function useNow(): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const timer = setInterval(() => {
      setNow(new Date());
    }, minute);
    return () => {
      clearInterval(timer);
    };
  }, []);
  return now;
}
