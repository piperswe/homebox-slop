import { expect, test } from "vitest";
import { dayChanged, msUntilTomorrow, msUntilTomorrowIn } from "./dates";

test("msUntilTomorrow counts to the next local midnight", () => {
  expect(msUntilTomorrow(new Date(2026, 11, 31, 23, 59, 59, 0))).toBe(1000);
  expect(msUntilTomorrow(new Date(2026, 11, 24, 0, 0, 0, 0))).toBe(86_400_000);
});

test("the next day of another time zone begins at its own midnight, also when the clocks change", () => {
  const hour = 3_600_000;
  const now = new Date("2026-06-15T12:00:00Z");
  expect(msUntilTomorrowIn("UTC", now)).toBe(12 * hour);
  expect(msUntilTomorrowIn("Asia/Kolkata", now)).toBe(6.5 * hour);
  expect(msUntilTomorrowIn("Pacific/Kiritimati", now)).toBe(22 * hour);
  // The days on which the clocks go forward and back in New York, from their midnight on.
  expect(msUntilTomorrowIn("America/New_York", new Date("2026-03-08T05:00:00Z"))).toBe(23 * hour);
  expect(msUntilTomorrowIn("America/New_York", new Date("2026-11-01T04:00:00Z"))).toBe(25 * hour);
  // An unknown zone has the days of the browser.
  expect(msUntilTomorrowIn("Mars/Olympus", now)).toBe(msUntilTomorrow(now));
});

test("a day that ends in the time zone is noticed", () => {
  const [before, after] = [new Date("2026-06-15T18:29:59Z"), new Date("2026-06-15T18:30:00Z")];
  expect(dayChanged("Asia/Kolkata", before, after)).toBe(true);
  expect(dayChanged("UTC", before, after)).toBe(false);
});
