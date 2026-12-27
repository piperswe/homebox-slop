import { describe, expect, it } from "vitest";
import type { EntitySummary, TagOut } from "./api/types/data-contracts";
import { entityParentPath, initialTagParent } from "./hierarchy-ui";

describe("hierarchy UI", () => {
  it("uses an item route for item parents and a location route for location parents", () => {
    expect(entityParentPath({ id: "item", entityType: { isLocation: false } } as EntitySummary)).toBe("/item/item");
    expect(entityParentPath({ id: "room", entityType: { isLocation: true } } as EntitySummary)).toBe("/location/room");
  });

  it("retains the tag's parent ID when the tag store has not loaded", () => {
    const tag = { id: "child", parentId: "parent" } as TagOut;
    expect(initialTagParent(tag, [])).toEqual({ parentId: "parent", parentTag: null });
    const parent = { id: "parent", name: "Parent" } as TagOut;
    expect(initialTagParent(tag, [parent])).toEqual({ parentId: "parent", parentTag: parent });
    expect(initialTagParent({ ...tag, parent }, []).parentTag?.id).toBe("parent");
  });

  it("retains no parent for a root tag, including the API's empty UUID", () => {
    for (const parentId of [null, "00000000-0000-0000-0000-000000000000"]) {
      expect(initialTagParent({ id: "root", parentId } as TagOut, [])).toEqual({
        parentId: null,
        parentTag: null,
      });
    }
  });
});
