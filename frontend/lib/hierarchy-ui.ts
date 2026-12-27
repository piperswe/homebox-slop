import type { EntitySummary, TagOut } from "./api/types/data-contracts";

export function entityParentPath(parent: EntitySummary): string {
  return `/${parent.entityType?.isLocation === false ? "item" : "location"}/${parent.id}`;
}

export function initialTagParent(tag: TagOut | null | undefined, tags: TagOut[]) {
  const id = tag?.parentId;
  // The API represents a detached tag with either null or an empty UUID.
  const parentId = id && id !== "00000000-0000-0000-0000-000000000000" ? id : null;
  const storedParent = tags.find(candidate => candidate.id === parentId);
  const loadedParent = tag?.parent?.id === parentId ? tag.parent : null;
  return {
    parentId,
    parentTag: storedParent ?? (loadedParent ? { ...loadedParent, children: [] } : null),
  };
}
