import { readFileSync } from "node:fs";
import { describe, expect, test } from "vitest";
import { exactSum } from "./sum";

type Case = { name: string; values: number[]; sum: number; decimals: number; text: string };

// The backend checks its own sums against the same file.
const cases: Case[] = JSON.parse(
  readFileSync(new URL("../../../backend/internal/data/repo/testdata/exact_sums.json", import.meta.url), "utf8")
);

describe("exactSum", () => {
  test.each(cases)("$name", ({ values, sum, decimals, text }) => {
    for (const order of [values, [...values].reverse(), [...values.slice(1), ...values.slice(0, 1)]]) {
      expect(exactSum(order)).toBe(sum);
    }
    expect(exactSum(values).toFixed(decimals)).toBe(text);
  });

  test("skips amounts that are not known", () => {
    expect(exactSum([1, undefined, null, Number.NaN, 2])).toBe(3);
  });
});
