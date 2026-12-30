import { expect, test } from "vitest";
import type { ValueSnapshot } from "../api/types/data-contracts";
import { nearestPoint, niceTicks, valueChart } from "./chart";

const box = { width: 120, height: 120, top: 10, right: 10, bottom: 10, left: 10 };
const at = (date: string, total: number, basis: ValueSnapshot["basis"] = "value"): ValueSnapshot => ({
  date,
  total,
  basis,
  itemCount: 1,
});

test("ticks are round, cover the data and contain 0", () => {
  expect(niceTicks(1200, 4300)).toEqual([0, 2000, 4000, 6000]);
  expect(niceTicks(0.1, 0.25)).toEqual([0, 0.1, 0.2, 0.3]);
  expect(niceTicks(-300, 500)).toEqual([-500, 0, 500]);
  expect(niceTicks(-20, -10)).toEqual([-20, -10, 0]);
  expect(niceTicks(0, 0)).toEqual([0]);
});

test("time is to scale, and only two totals by today's rules are comparable", () => {
  const chart = valueChart(
    [
      at("2026-01-01", 0, "imported"),
      at("2026-01-11", 100, "imported"),
      at("2026-02-10", 50, "estimates"),
      at("2026-03-02", 50),
      at("2026-04-11", 200),
    ],
    box
  )!;
  expect(chart.points.map(p => Math.round(p.x))).toEqual([10, 20, 50, 70, 110]);
  expect(chart.points.map(p => p.y)).toEqual([110, 60, 85, 85, 10]);
  expect(chart.segments.map(s => s.comparable)).toEqual([false, false, false, true]);
  expect(chart.ticks.map(t => t.value)).toEqual([0, 100, 200]);
  expect(nearestPoint(chart.points, 0)).toBe(0);
  expect(nearestPoint(chart.points, 61)).toBe(3);
  expect(nearestPoint(chart.points, 500)).toBe(4);
});

test("a history of zeros runs along the bottom, and one day is no line", () => {
  expect(valueChart([at("2026-01-01", 0), at("2026-02-01", 0)], box)!.points.map(p => p.y)).toEqual([110, 110]);
  expect(valueChart([at("2026-01-01", 5)], box)).toBeNull();
  expect(valueChart([], box)).toBeNull();
  expect(valueChart([at("0001-01-01", 5), at("2026-01-01", 5)], box)).toBeNull();
});

test("a total that never changes, also below 0, stays inside", () => {
  const debts = valueChart([at("2026-01-01", -40), at("2026-02-01", -40)], box)!;
  expect(debts.ticks.map(t => t.value)).toEqual([-40, -20, 0]);
  expect(debts.points.map(p => p.y)).toEqual([110, 110]);
});

test("no line runs over a day whose total is not known", () => {
  const unknown = { ...at("2026-02-01", 0), total: null as unknown as number };
  const chart = valueChart([at("2026-01-01", 5), unknown, at("2026-03-01", 7), at("2026-04-01", 9)], box)!;
  expect(chart.points).toHaveLength(3);
  expect(chart.segments.map(({ from, to }) => [from.snapshot.date, to.snapshot.date])).toEqual([
    ["2026-03-01", "2026-04-01"],
  ]);
});
