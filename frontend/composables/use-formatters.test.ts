import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  fmtActivityDate,
  fmtWrittenDate,
  isRecordedDate,
  fmtDate,
  fmtDateRange,
  fmtDayTime,
  fmtFileDate,
  fmtKnownDate,
  type DateTimeFormat,
} from "./use-formatters";

const preferences = { value: { dateFormat: "locale-default", overrideFormatLocale: "" as string | undefined } };
const zone = process.env.TZ;

beforeEach(() => {
  vi.stubGlobal("useViewPreferences", () => preferences);
  vi.stubGlobal("useNuxtApp", () => ({ $i18nGlobal: { locale: { value: "en" } } }));
  preferences.value = { dateFormat: "locale-default", overrideFormatLocale: undefined };
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
  process.env.TZ = zone;
});

describe.each(["America/Los_Angeles", "UTC", "Pacific/Kiritimati"])("dates in %s", TZ => {
  beforeEach(() => {
    process.env.TZ = TZ;
  });

  it("keeps the day of a calendar date", () => {
    expect(fmtDate("2024-12-01")).toBe("Dec 1, 2024");
    expect(fmtDate("2024-12")).toBe("Dec 2024");
    expect(fmtDate("2024")).toBe("2024");
    expect(fmtDateRange("2024-12-01", "2024-12-31")).toBe("Dec 1, 2024 – Dec 31, 2024");
    expect(fmtDateRange("2024-12-01", "2024-12-01")).toBe("Dec 1, 2024");
    expect(fmtDateRange("2024-12-01", null)).toBe("Dec 1, 2024");
    expect(fmtDayTime("2026-03-08", "02:30")).toBe("Mar 8, 2026, 2:30 AM");
    expect(fmtDayTime("2026-03-08", "")).toBe("Mar 8, 2026");
  });

  it("shows an instant in the zone it is asked for", () => {
    expect(fmtDate("2020-04-16T00:30:00Z", "human", "datetime", "America/Chicago")).toBe("Apr 15, 2020, 7:30 PM");
  });

  it("tells the days of Garage activity from its instants", () => {
    const show = (kind: string, precision?: string) =>
      fmtActivityDate({ kind, precision, at: "2020-04-16T00:00:00Z" }, "America/Chicago");
    expect(show("purchased", "day")).toBe("Apr 16, 2020");
    expect(fmtActivityDate({ kind: "purchased", at: "0985-06-01T00:00:00Z" }, "America/Chicago")).toBe("0985-06-01");
    expect(fmtActivityDate({ kind: "purchased", at: "0001-01-01T00:00:00Z" }, "America/Chicago")).toBe("");
    expect(show("maintenance", "day")).toBe("Apr 16, 2020");
    expect(show("sold", "day")).toBe("Apr 16, 2020");
    expect(show("disposition", "day")).toBe("Apr 16, 2020");
    // The rest hold the moment of a change.
    expect(show("sold", "month")).toBe("Apr 15, 2020");
    expect(show("disposition", "unknown")).toBe("Apr 15, 2020");
    expect(show("reading", "day")).toBe("Apr 15, 2020");
    expect(show("enabled", "instant")).toBe("Apr 15, 2020");
    expect(isRecordedDate({ kind: "sold", precision: "unknown" })).toBe(true);
    expect(isRecordedDate({ kind: "reading", precision: "instant" })).toBe(true);
    expect(isRecordedDate({ kind: "sold", precision: "day" })).toBe(false);
    expect(isRecordedDate({ kind: "enabled", precision: "instant" })).toBe(false);
  });
});

it("writes a reported date as precisely as it is known", () => {
  const dateFrom = "2024-12-01";
  expect(fmtKnownDate({ precision: "year", dateFrom, dateTo: "2024-12-31" })).toBe("2024");
  expect(fmtKnownDate({ precision: "month", dateFrom, dateTo: "2024-12-31" })).toBe("Dec 2024");
  expect(fmtKnownDate({ precision: "range", dateFrom, dateTo: "2024-12-31" })).toBe("Dec 1, 2024 – Dec 31, 2024");
  expect(fmtKnownDate({ precision: "day", dateFrom })).toBe("Dec 1, 2024");
  expect(fmtKnownDate({ precision: "unknown", dateFrom })).toBe("");
  expect(fmtKnownDate({ precision: "day" })).toBe("");
});

it("formats a date from a document only when it can mean one day", () => {
  expect(fmtWrittenDate("2026-04-03")).toBe("Apr 3, 2026");
  expect(fmtWrittenDate("2026-04")).toBe("Apr 2026");
  for (const text of ["03/04/2026", "3 April 2026", "2026-02-30", "4.3.26", ""])
    expect(fmtWrittenDate(text)).toBe(text);
});

it("formats the dates inside a file, and leaves text that is not a date alone", () => {
  process.env.TZ = "America/Chicago";
  expect(fmtFileDate("2025-01-02T03:04:05.000Z")).toBe("Jan 1, 2025, 9:04 PM");
  expect(fmtFileDate("2025-01-02T03:04:05+02:00")).toBe("Jan 1, 2025, 7:04 PM");
  // The time on the camera's clock, whatever zone the reader is in.
  expect(fmtFileDate("2025:01:02 03:04:05")).toBe("Jan 2, 2025, 3:04 AM");
  expect(fmtFileDate("2025:01:02 03:04:05 +02:00")).toBe("Jan 2, 2025, 3:04 AM +02:00");
  expect(fmtFileDate("2025-01-02T03:04:05")).toBe("Jan 2, 2025, 3:04 AM");
  expect(fmtFileDate("2025-01-02")).toBe("Jan 2, 2025");
  preferences.value.dateFormat = "YYYY-MM-DD";
  expect(fmtFileDate("2025-01-02T03:04:05Z")).toContain("2025-01-01");
  for (const text of [
    "2025-02-30T03:04:05Z",
    "2025:02:30 03:04:05",
    "0000:00:00 00:00:00",
    "2025-01-02T25:04",
    "2025:01:02 03:04:99",
    "Spring",
  ])
    expect(fmtFileDate(text)).toBe(text);
});

it("writes nothing for an absent date and the day itself for an ancient one", () => {
  for (const value of ["", null, undefined, "0001-01-01", "0001-01-01T00:00:00Z", "not a date", "2024-02-30"]) {
    expect(fmtDate(value)).toBe("");
  }
  expect(fmtDate("0985-06-01")).toBe("0985-06-01");
});

it("counts the days to a calendar date, whatever the hour is", () => {
  for (const hour of [0, 9, 23]) {
    vi.useFakeTimers({ now: new Date(2026, 11, 28, hour, 30) });
    const say = (day: string) => fmtDate(day, "relative");
    expect(say("2027-01-09")).toBe("in 12 days (Jan 9, 2027)");
    expect(say("2026-12-29")).toBe("tomorrow (Dec 29, 2026)");
    expect(say("2026-12-28")).toBe("today (Dec 28, 2026)");
    expect(say("2026-12-27")).toBe("yesterday (Dec 27, 2026)");
    expect(say("2026-12-18")).toBe("10 days ago (Dec 18, 2026)");
  }
  preferences.value = { dateFormat: "locale-default", overrideFormatLocale: "de" };
  expect(fmtDate("2026-12-28", "relative")).toBe("heute (28. Dez. 2026)");
});

it("knows no distance to a month or a year", () => {
  expect(fmtDate("2027-03", "relative")).toBe("Mar 2027");
  expect(fmtDate("2027", "relative")).toBe("2027");
});

it("uses one date in every style, in the chosen order and language", () => {
  vi.useFakeTimers({ now: new Date(2026, 11, 28, 12) });
  const day = new Date(2026, 11, 28, 11, 59);
  const all = () => (["human", "relative"] as DateTimeFormat[]).map(style => fmtDate(day, style));
  expect(all()).toEqual(["Dec 28, 2026", "1 minute ago (Dec 28, 2026)"]);
  preferences.value.dateFormat = "YYYY-MM-DD";
  expect(all()).toEqual(["2026-12-28", "1 minute ago (2026-12-28)"]);
  preferences.value = { dateFormat: "locale-default", overrideFormatLocale: "de" };
  expect(all()).toEqual(["28. Dez. 2026", "vor 1 Minute (28. Dez. 2026)"]);
});
