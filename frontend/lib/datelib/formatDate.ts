import { format, type Locale } from "date-fns";
import { explicitDatePattern } from "./dateFormat";
import { parseDateOnly } from "./dateOnly";

export type DatePrecision = "day" | "month" | "year";

/**
 * A point on the calendar, without a time zone: what a wall calendar and a clock
 * show. Local getters of a Date are not enough, because the browser's own zone
 * can skip an hour that exists where the record was made.
 */
export type CalendarTime = { day: Date; hour: number; minute: number };

type Options = {
  withTime?: boolean;
  precision?: DatePrecision;
  /** The date order the user chose. Anything else follows the locale. */
  preference?: unknown;
  locale: Locale;
};

/** A calendar day, month or year as the API writes it: 2024-12-01, 2024-12 or 2024. */
export function parsePartialDate(value: string): { day: Date; precision: DatePrecision } | null {
  const match = /^(\d{4})(-\d{2})?(-\d{2})?$/.exec(value);
  if (!match) return null;
  const day = parseDateOnly(match[1]! + (match[2] ?? "-01") + (match[3] ?? "-01"));
  return day && { day, precision: match[3] ? "day" : match[2] ? "month" : "year" };
}

/** What the calendar and the clock show at an instant, in a zone or else in the browser's own. */
export function calendarTime(instant: Date, timeZone?: string): CalendarTime {
  if (timeZone) {
    try {
      const parts = Object.fromEntries(
        new Intl.DateTimeFormat("en-US", {
          timeZone,
          calendar: "gregory",
          numberingSystem: "latn",
          hourCycle: "h23",
          year: "numeric",
          month: "numeric",
          day: "numeric",
          hour: "numeric",
          minute: "numeric",
        })
          .formatToParts(instant)
          .map(part => [part.type, Number(part.value)])
      );
      return {
        day: new Date(parts.year!, parts.month! - 1, parts.day!),
        hour: parts.hour!,
        minute: parts.minute!,
      };
    } catch {
      // The browser does not know this zone. Its own is the best that is left.
    }
  }
  return {
    day: new Date(instant.getFullYear(), instant.getMonth(), instant.getDate()),
    hour: instant.getHours(),
    minute: instant.getMinutes(),
  };
}

/** The time of day alone. */
export function formatClock({ hour, minute }: CalendarTime, locale: Locale): string {
  // No zone changes its clocks on this day.
  return format(new Date(2000, 0, 15, hour, minute), "p", { locale });
}

/** The one way a date is written, optionally with its time, in the order the user chose. */
export function formatDateValue(value: CalendarTime, { withTime, precision, preference, locale }: Options): string {
  const explicit = explicitDatePattern(preference, precision);
  // At noon, because midnight does not exist on some days.
  const noon = new Date(value.day);
  noon.setHours(12);
  const day =
    explicit || !precision || precision === "day"
      ? format(noon, explicit ?? "PP", { locale })
      : // date-fns has no pattern for a month in the order of the locale.
        new Intl.DateTimeFormat(locale.code, {
          year: "numeric",
          month: precision === "month" ? "short" : undefined,
          calendar: "gregory",
        }).format(noon);
  if (!withTime) return day;
  const time = formatClock(value, locale);
  return explicit
    ? `${day} ${time}`
    : (locale.formatLong.dateTime({ width: "medium" }) as string).replace("{{date}}", day).replace("{{time}}", time);
}
