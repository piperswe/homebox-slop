import { expect, it } from "vitest";
import type { EnergyEventView, ReadingView } from "./api/types/data-contracts";
import { vehicleLog } from "./vehicle-log";

const day = "2026-12-26";
const reading = (id: string, order: number) =>
  ({ id, at: { date: day, order }, rawValue: "041820", unit: "mi" }) as ReadingView;
const fuel = {
  id: "stop",
  localDate: day,
  localTime: "09:00",
  quantity: "12.1",
  readingId: "r",
  expense: { amount: "42.35" },
} as EnergyEventView;
it("A04 US17 US18 merges only explicit links across pages and keeps same-day order and original precision", () => {
  const readings = [reading("r", 1), reading("other", 2)];
  const unrelated = { ...fuel, id: "independent", readingId: null };
  expect(vehicleLog([], [fuel])).toHaveLength(1);
  const rows = vehicleLog(readings, [fuel, unrelated, fuel]);
  expect(rows.map(row => row.id)).toEqual(["other", "r", "energy-independent"]);
  expect(rows[1]?.events).toEqual([fuel]);
  expect(rows[1]?.reading?.rawValue).toBe("041820");
  expect(rows[0]?.events).toEqual([]);
  expect(vehicleLog(readings, [])).toHaveLength(2);
});
it("US18 preserves both streams linked to the same observation", () => {
  const charging = { ...fuel, id: "charge" };
  expect(vehicleLog([reading("r", 1)], [fuel, charging]).map(row => row.events)).toEqual([[fuel, charging]]);
});
