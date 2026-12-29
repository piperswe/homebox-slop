import type { EntitySummary } from "./api/types/data-contracts";

export type HeaderPreference = { value: keyof EntitySummary; enabled: boolean };

/** The columns that do not link to the row's own page. */
export const UNLINKED_COLUMNS = ["select", "actions", "location"];

// Preferences are synced JSON, so ignore obsolete, duplicate, malformed and
// non-hideable IDs instead of creating phantom settings or hiding controls.
// The name is shown when no other column would lead to a row and say what it is.
export function normalizeTableHeaders(
  hideable: string[],
  saved: unknown,
  defaultVisible: string[]
): HeaderPreference[] {
  const remaining = new Set(hideable);
  const result: HeaderPreference[] = [];
  if (Array.isArray(saved)) {
    for (const entry of saved) {
      if (
        !entry ||
        typeof entry.value !== "string" ||
        typeof entry.enabled !== "boolean" ||
        !remaining.has(entry.value)
      )
        continue;
      remaining.delete(entry.value);
      result.push({ value: entry.value as keyof EntitySummary, enabled: entry.enabled });
    }
  }
  for (const value of remaining) {
    result.push({ value: value as keyof EntitySummary, enabled: defaultVisible.includes(value) });
  }
  const name = result.find(header => header.value === "name");
  if (name && !result.some(header => header.enabled && !UNLINKED_COLUMNS.includes(header.value))) name.enabled = true;
  return result;
}
