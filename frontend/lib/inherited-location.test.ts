import { describe, expect, it, vi } from "vitest";
import type { EntityOut } from "./api/types/data-contracts";
import { inheritedLocationForChild } from "./inherited-location";

const attic = { id: "attic", name: "Attic", entityType: { isLocation: true } } as unknown as EntityOut;
const basement = { id: "basement", name: "Basement", entityType: { isLocation: true } } as unknown as EntityOut;
const kit = { id: "kit", name: "Kit", parent: attic, location: attic } as unknown as EntityOut;
const accessory = {
  id: "accessory",
  name: "Accessory",
  parent: kit,
  location: basement,
  locationId: basement.id,
} as unknown as EntityOut;

describe("inheritedLocationForChild", () => {
  it("ignores the parent's personal override and resolves the containment ancestor", async () => {
    const load = vi.fn(async () => kit);
    expect(await inheritedLocationForChild(accessory, load)).toEqual(attic);
    expect(load).toHaveBeenCalledExactlyOnceWith("kit");
  });

  it("uses a direct location or the already resolved location of a non-overridden parent", async () => {
    const load = vi.fn(async () => kit);
    expect(await inheritedLocationForChild(attic, load)).toEqual(attic);
    expect(await inheritedLocationForChild(kit, load)).toEqual(attic);
    expect(load).not.toHaveBeenCalled();
  });

  it("does not loop on corrupted legacy containment", async () => {
    const a = { id: "a", locationId: basement.id, parent: { id: "b" } } as unknown as EntityOut;
    const b = { id: "b", locationId: basement.id, parent: { id: "a" } } as unknown as EntityOut;
    expect(await inheritedLocationForChild(a, async () => b)).toBeNull();
  });
});
