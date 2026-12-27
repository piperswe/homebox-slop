import type { EntityOut, EntitySummary } from "./api/types/data-contracts";

// A child's inherited location follows containment, not the parent's own
// storage override. Only an override on the child itself changes that rule.
// A parent without an override already contains the repository's resolved answer.
export async function inheritedLocationForChild(
  parent: EntityOut,
  load: (id: string) => Promise<EntityOut>
): Promise<EntitySummary | null> {
  const seen = new Set<string>();
  let current = parent;
  for (let depth = 0; depth < 64 && !seen.has(current.id); depth++) {
    seen.add(current.id);
    if (current.entityType?.isLocation) return current;
    if (current.parent?.entityType?.isLocation) return current.parent;
    if (!current.locationId) return current.location ?? null;
    if (!current.parent || seen.has(current.parent.id)) return null;
    current = await load(current.parent.id);
  }
  return null;
}
