import { expect, it } from "vitest";
import { normalizeTableHeaders } from "./item-table-preferences";
import { tableExportValue, timestampSortValue } from "./item-table-values";
import type { EntitySummary } from "./api/types/data-contracts";

it("keeps valid saved order and visibility, ignoring obsolete, duplicate and non-hideable columns", () => {
  expect(
    normalizeTableHeaders(
      ["name", "quantity", "assetId"],
      [
        { value: "ghost", enabled: true },
        { value: "actions", enabled: false },
        { value: "quantity", enabled: false },
        { value: "quantity", enabled: true },
        { value: "name", enabled: "yes" },
        null,
      ],
      ["name"]
    )
  ).toEqual([
    { value: "quantity", enabled: false },
    { value: "name", enabled: true },
    { value: "assetId", enabled: false },
  ]);
});

it("shows the name when nothing else identifies a row", () => {
  const visible = (...enabled: string[]) =>
    normalizeTableHeaders(
      ["name", "quantity", "location"],
      ["name", "quantity", "location"].map(value => ({ value, enabled: enabled.includes(value) })),
      []
    )
      .filter(header => header.enabled)
      .map(header => header.value);
  expect(visible("location")).toEqual(["name", "location"]);
  expect(visible()).toEqual(["name"]);
  expect(visible("quantity", "location")).toEqual(["quantity", "location"]);
});

it("sorts timestamp instants regardless of offsets and leaves invalid dates undefined", () => {
  expect(timestampSortValue("2026-01-01T10:00:00+05:00")!).toBeLessThan(timestampSortValue("2026-01-01T07:00:00Z")!);
  expect(timestampSortValue("invalid")).toBeUndefined();
});

it("exports the parent fallback unless the item has its own location", () => {
  const parent = { id: "p", name: "Garage" };
  const own = { id: "o", name: "Office" };
  expect(tableExportValue({ parent } as unknown as EntitySummary, "location")).toEqual(parent);
  expect(tableExportValue({ parent, location: own } as unknown as EntitySummary, "location")).toEqual(own);
});
