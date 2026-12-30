import { describe, expect, test } from "vitest";
import type { CoverageItem } from "../api/types/data-contracts";
import { filterInsurance, insuranceSummary } from "./insurance";

const item = (name: string, value: number, insured: boolean): CoverageItem => ({
  id: name,
  name,
  quantity: 1,
  value,
  valueKnown: value > 0,
  insured,
  lifetimeWarranty: false,
  warrantyExpires: "",
});

const items = [item("Camera", 500, true), item("Sofa", 800, false), item("Mug", 0, false)];

describe("insuranceSummary", () => {
  test("counts and totals each side; unpriced items count and add nothing", () => {
    expect(insuranceSummary(items)).toEqual({
      totalValue: 1300,
      insuredCount: 1,
      insuredValue: 500,
      uninsuredCount: 2,
      uninsuredValue: 800,
      percentInsured: 33,
    });
  });

  // Adding the insured and uninsured totals gives 157.39499999999998.
  test("adds the total from the items, not from the two sides", () => {
    const parts = [item("a", 45.03, true), item("b", 12.345, true), item("c", 100.02, false)];
    expect(insuranceSummary(parts).totalValue).toBe(157.395);
  });

  test("never rounds up to 100%", () => {
    const many = Array.from({ length: 200 }, (_, i) => item(String(i), 1, i > 0));
    expect(insuranceSummary(many).percentInsured).toBe(99);
  });

  test("is all zero with no items", () => {
    expect(insuranceSummary([])).toMatchObject({ percentInsured: 0, totalValue: 0 });
  });

  test("does not know the total of items that have no known value", () => {
    const [, , mug] = items;
    expect(insuranceSummary([mug!])).toMatchObject({ totalValue: null, insuredValue: 0, uninsuredValue: null });
    expect(insuranceSummary([{ ...mug!, valueKnown: true }]).totalValue).toBe(0);
  });
});

test("filterInsurance filters by tab and name, then sorts", () => {
  const names = (tab: "all" | "insured" | "uninsured", q: string, sort: "desc" | "asc" | "name") =>
    filterInsurance(items, { tab, q, sort }, id => (id === "attic" ? "House > Attic" : "")).map(i => i.name);
  expect(names("all", "", "desc")).toEqual(["Sofa", "Camera", "Mug"]);
  expect(names("uninsured", "", "asc")).toEqual(["Mug", "Sofa"]);
  expect(names("insured", "", "name")).toEqual(["Camera"]);
  expect(names("all", " SOF ", "name")).toEqual(["Sofa"]);
  expect(items.map(i => i.name)).toEqual(["Camera", "Sofa", "Mug"]);
  items[2]!.locationId = "attic";
  expect(names("all", "house > att", "name")).toEqual(["Mug"]);
});
