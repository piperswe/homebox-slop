import type { EntitySummary } from "./api/types/data-contracts";

export type HeaderPreference = { value: keyof EntitySummary; enabled: boolean };

// Preferences are synced JSON, so ignore obsolete, duplicate, malformed and
// non-hideable IDs instead of creating phantom settings or hiding controls.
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
  return result;
}
