import { expect, it } from "vitest";
import { rulerTicks, rulerLabels } from "./ruler-ticks";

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

it("keeps legible labels at small zoom without stacking or clipping", () => {
  const short = rulerTicks(8, 7.5, "metric");
  expect(rulerLabels(short, 7.5, false)).toMatchObject([{ text: "0", position: 1 }]);
  const imperial = rulerTicks(0.75 * 25.4, 18, "imperial");
  expect(rulerLabels(imperial, 18, false)).toMatchObject([{ text: "0", position: 1 }]);
  const horizontal = rulerLabels(rulerTicks(30, 28.35, "metric"), 28.35, false);
  expect(horizontal.map(label => label.text)).toEqual(["0", "10"]);
  const vertical = rulerLabels(rulerTicks(20, 19, "metric"), 19, true);
  expect(vertical.map(label => label.text)).toEqual(["0"]);
});
