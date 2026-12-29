import type { EntitySummary, TagOut } from "./api/types/data-contracts";

export function entityParentPath(parent: EntitySummary): string {
  return `/${parent.entityType?.isLocation === false ? "item" : "location"}/${parent.id}`;
}

export function tagParentId(id: string | null | undefined): string | null {
  return id && id !== "00000000-0000-0000-0000-000000000000" ? id : null;
}

export function initialTagParent(tag: TagOut | null | undefined, tags: TagOut[]) {
  const parentId = tagParentId(tag?.parentId);
  const storedParent = tags.find(candidate => candidate.id === parentId);
  const loadedParent = tag?.parent?.id === parentId ? tag.parent : null;
  return {
    parentId,
    parentTag: storedParent ?? (loadedParent ? { ...loadedParent, children: [] } : null),
  };
}
