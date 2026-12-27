import type { EntitySummary, TagOut } from "./api/types/data-contracts";

export function entityParentPath(parent: EntitySummary): string {
  return `/${parent.entityType?.isLocation === false ? "item" : "location"}/${parent.id}`;
}

export function initialTagParent(tag: TagOut | null | undefined, tags: TagOut[]) {
  const parentId = tag?.parentId ?? null;
  const storedParent = tags.find(candidate => candidate.id === parentId);
  const loadedParent = tag?.parent;
  return {
    parentId,
    parentTag: storedParent ?? (loadedParent ? { ...loadedParent, children: [] } : null),
  };
}
