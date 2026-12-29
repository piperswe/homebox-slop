import { de } from "date-fns/locale/de";
import { enUS } from "date-fns/locale/en-US";
import { ja } from "date-fns/locale/ja";
import { describe, expect, it } from "vitest";
import { DATE_FORMATS, explicitDatePattern } from "./dateFormat";
import { calendarTime, formatDateValue, parsePartialDate } from "./formatDate";

const at = { day: new Date(2026, 2, 7), hour: 14, minute: 5 };
const orders = [
  ["YYYY-MM-DD", "2026-03-07", "2026-03"],
  ["MM/DD/YYYY", "03/07/2026", "03/2026"],
  ["DD/MM/YYYY", "07/03/2026", "03/2026"],
  ["DD.MM.YYYY", "07.03.2026", "03.2026"],
  ["MMM D, YYYY", "Mar 7, 2026", "Mar 2026"],
] as const;

describe("formatDateValue", () => {
  it.each(orders)("uses the %s order at every precision", (preference, day, month) => {
    expect(formatDateValue(at, { preference, locale: enUS })).toBe(day);
    expect(formatDateValue(at, { preference, locale: enUS, precision: "month" })).toBe(month);
    expect(formatDateValue(at, { preference, locale: enUS, precision: "year" })).toBe("2026");
    expect(formatDateValue(at, { preference, locale: enUS, withTime: true })).toBe(day + " 2:05 PM");
  });

  it("follows the locale by default and for unknown values", () => {
    for (const preference of ["locale-default", undefined, "toString"]) {
      expect(formatDateValue(at, { preference, locale: enUS })).toBe("Mar 7, 2026");
      expect(formatDateValue(at, { preference, locale: enUS, withTime: true })).toBe("Mar 7, 2026, 2:05 PM");
      expect(formatDateValue(at, { preference, locale: de, withTime: true })).toBe("7. März 2026 14:05");
    }
    expect(formatDateValue(at, { locale: enUS, precision: "month" })).toBe("Mar 2026");
    expect(formatDateValue(at, { locale: ja, precision: "month" })).toBe("2026年3月");
  });

  it("has a pattern for every explicit choice", () => {
    for (const preference of DATE_FORMATS) {
      expect(explicitDatePattern(preference) === null).toBe(preference === "locale-default");
    }
  });
});

describe("calendarTime", () => {
  const show = (instant: string, zone?: string) =>
    formatDateValue(calendarTime(new Date(instant), zone), { withTime: true, preference: "YYYY-MM-DD", locale: enUS });

  it("shows an instant as the calendar and the clock of its zone", () => {
    expect(show("2020-04-16T00:30:00Z", "America/Chicago")).toBe("2020-04-15 7:30 PM");
    expect(show("2020-04-16T00:30:00Z", "UTC")).toBe("2020-04-16 12:30 AM");
    expect(show("2020-04-16T16:30:00Z", "Asia/Tokyo")).toBe("2020-04-17 1:30 AM");
  });

  it("keeps a local time that another zone skips", () => {
    // 02:30 on this day does not exist in New York or Los Angeles.
    expect(show("2026-03-08T02:30:00Z", "UTC")).toBe("2026-03-08 2:30 AM");
  });

  it("falls back to the browser's zone for one it does not know", () => {
    expect(calendarTime(new Date(2026, 2, 7, 14, 5), "Mars/Olympus")).toEqual(at);
  });
});

it("reads calendar dates as precisely as they are written", () => {
  expect(parsePartialDate("2024-12-01")).toEqual({ day: new Date(2024, 11, 1), precision: "day" });
  expect(parsePartialDate("2024-12")).toEqual({ day: new Date(2024, 11, 1), precision: "month" });
  expect(parsePartialDate("2024")).toEqual({ day: new Date(2024, 0, 1), precision: "year" });
  expect(parsePartialDate("2024-02-30")).toBeNull();
  expect(parsePartialDate("2024-12-01T00:00:00Z")).toBeNull();
});
