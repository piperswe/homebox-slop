import { expect, it } from "vitest";
import { sharedConditions } from "./cable-conditions";

it("shares only identical nonblank conditions across multiple observations", () => {
  const common = " bench\nsecond line ";
  const shared = (...values: string[]) => sharedConditions(values.map(conditions => ({ conditions })));
  expect(shared(common, common, common)).toBe(common);
  expect(shared(common, common.trim())).toBe("");
  expect(shared(common, "other")).toBe("");
  expect(shared(common, "")).toBe("");
  expect(shared(" ", " ")).toBe("");
  expect(shared(common)).toBe("");
  expect(shared()).toBe("");
});
