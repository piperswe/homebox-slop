import type { EntitySummary } from "./api/types/data-contracts";
import { knownAmount } from "./money";

export function timestampSortValue(value: unknown): number | undefined {
  if (typeof value !== "string" && !(value instanceof Date)) return undefined;
  const time = value instanceof Date ? value.getTime() : Date.parse(value);
  return Number.isFinite(time) ? time : undefined;
}

// Match the rendered columns: Location falls back to a direct parent location/item
// when there is no explicit own-location override, and a price nobody recorded is
// empty rather than 0.
export function tableExportValue(item: EntitySummary, column: string): unknown {
  if (column === "purchasePrice") return knownAmount(item.purchasePrice, item.purchasePriceKnown);
  return column === "location" ? (item.location ?? item.parent ?? null) : (item[column as keyof EntitySummary] ?? null);
}
