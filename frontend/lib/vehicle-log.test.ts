import { expect, it } from "vitest";
import type { EnergyEventView, ReadingView } from "./api/types/data-contracts";
import { ownTime, vehicleLog } from "./vehicle-log";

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
it("A04 orders timed stops around ordered readings, retaining unclocked observations", () => {
  const early = reading("early", 1);
  early.at.time = "08:00";
  const late = { ...fuel, readingId: null, localTime: "18:00" };
  expect(vehicleLog([early], [late]).map(row => row.id)).toEqual(["energy-stop", "early"]);
  expect(vehicleLog([reading("later", 2), early], [late]).map(row => row.id)).toEqual([
    "later",
    "energy-stop",
    "early",
  ]);
});
it("A04 holds the overlapping day until both streams finish it", () => {
  const early = reading("early", 1);
  const newer = { ...fuel, readingId: null, localDate: "2026-12-27" };
  expect(vehicleLog([early], [newer, fuel], true, false).map(row => row.id)).toEqual(["energy-stop"]);
  expect(vehicleLog([early], [fuel], false, true)).toEqual([]);
  expect(vehicleLog([early], [fuel])).toHaveLength(2);
});
it("keeps the own time of a stop whose reading has another time or none", () => {
  const [untimed] = vehicleLog([reading("r", 1)], [fuel]);
  expect(ownTime(untimed!, fuel)).toBe(true);
  const at = (date: string, time: string) => ({ ...reading("r", 1), at: { date, time, order: 1 } }) as ReadingView;
  const [same] = vehicleLog([at(day, "09:00")], [fuel]);
  expect(ownTime(same!, fuel)).toBe(false);
  const [corrected] = vehicleLog([at("2026-12-27", "09:00")], [fuel]);
  expect(corrected!.day).toBe("2026-12-27");
  expect(ownTime(corrected!, fuel)).toBe(true);
});
