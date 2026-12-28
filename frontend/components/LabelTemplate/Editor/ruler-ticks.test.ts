import { expect, it } from "vitest";
import { rulerTicks } from "./ruler-ticks";

it("places the last imperial tick at an exact fractional or whole inch", () => {
  const quarterInches = rulerTicks(0.75 * 25.4, 72, "imperial");
  expect(quarterInches).toHaveLength(4);
  expect(quarterInches.at(-1)?.position).toBe(72);
  const wholeInches = rulerTicks(3 * 25.4, 288, "imperial");
  expect(wholeInches).toHaveLength(13);
  expect(wholeInches.at(-1)).toMatchObject({ position: 288, label: "3" });
});

it("rejects invalid dimensions per axis and bounds the tick count", () => {
  for (const length of [0, -1, NaN, Infinity]) {
    expect(rulerTicks(length, 100, "metric")).toEqual([]);
    expect(rulerTicks(62, length, "metric")).toEqual([]);
    expect(rulerTicks(29, 110, "metric")).toHaveLength(6);
  }
  const oversized = rulerTicks(Number.MAX_VALUE, 100, "metric");
  expect(oversized).toHaveLength(2000);
  expect(oversized.every(tick => Number.isFinite(tick.position))).toBe(true);
});
