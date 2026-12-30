import { parseDateOnly, toDateOnlyString } from "../datelib/dateOnly";

/**
 * dateOrEmpty returns YYYY-MM-DD, or "" when there is no date. Old records
 * write "no date" as a year-1 date, which toDateOnlyString passes through.
 * Dates start at the year 100, as in the backend.
 */
export function dateOrEmpty(value: Date | string | null | undefined): string {
  const date = toDateOnlyString(value);
  return date < "0100" ? "" : date;
}

/** Calendar days from one date to another; null if either is not a date. */
export function daysBetween(from: string, to: string): number | null {
  const a = parseDateOnly(from);
  const b = parseDateOnly(to);
  if (!a || !b) return null;
  // UTC has no DST, so every day is the same length.
  const utc = (d: Date) => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  return Math.round((utc(b) - utc(a)) / 86_400_000);
}

/** Milliseconds from now to the next day in a time zone, whose days can also have 23 or 25 hours. */
export function msUntilTomorrowIn(timeZone: string, now: Date): number {
  const format = new Intl.DateTimeFormat("en-CA", { timeZone, dateStyle: "short" });
  const day = (later: number) => format.format(now.getTime() + later);
  const today = day(0);
  let [same, next] = [0, 26 * 3_600_000];
  while (next - same > 1) {
    const middle = Math.floor((same + next) / 2);
    if (day(middle) === today) same = middle;
    else next = middle;
  }
  return next;
}

/** Milliseconds from now to the next local midnight. */
export function msUntilTomorrow(now: Date): number {
  return new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1).getTime() - now.getTime();
}
