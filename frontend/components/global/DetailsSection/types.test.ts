import { expect, it } from "vitest";
import { filterZeroValues, type Details, type StringLike } from "./types";

it("keeps valid nonzero amounts without treating invalid strings as currency", () => {
  const amounts = ["0", "-0.00", "", "  ", "undefined", "NaN", "Infinity", "0.00", "0.25", "-2"];
  const details: Details = amounts.map(text => ({ type: "currency", name: "Price", text }));
  expect(filterZeroValues(details).map(detail => detail.text)).toEqual(["0.25", "-2"]);
});

it("elides zero, false, and nonfinite text values but keeps literal zero and true", () => {
  const values: StringLike[] = ["", 0, false, NaN, Infinity, "0", 2, true, "false"];
  const details: Details = values.map(text => ({ name: "Fixture", text }));
  expect(filterZeroValues(details).map(detail => detail.text)).toEqual(["0", 2, true, "false"]);
});

it("validates date details in standalone callers", () => {
  const details: Details = [
    { type: "date", name: "valid", date: true, text: "2025-12-31" },
    { type: "date", name: "empty", date: true, text: "" },
    { type: "date", name: "invalid", date: true, text: "2025-02-31" },
  ];
  expect(filterZeroValues(details).map(detail => detail.name)).toEqual(["valid"]);
});
