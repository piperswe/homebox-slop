import type { EntitySummary } from "./api/types/data-contracts";

export function timestampSortValue(value: unknown): number | undefined {
  if (typeof value !== "string" && !(value instanceof Date)) return undefined;
  const time = value instanceof Date ? value.getTime() : Date.parse(value);
  return Number.isFinite(time) ? time : undefined;
}

// Match the rendered Location column, including a direct parent location/item
// when there is no explicit own-location override.
export function tableExportValue(item: EntitySummary, column: string): unknown {
  return column === "location" ? (item.location ?? item.parent ?? null) : (item[column as keyof EntitySummary] ?? null);
}
