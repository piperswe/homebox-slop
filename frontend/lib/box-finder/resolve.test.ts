import { describe, expect, test, vi } from "vitest";
import type { ItemsQuery } from "../api/classes/items";
import type { EntityOut } from "../api/types/data-contracts";
import { originOptions, resolveTarget, type BoxFinderApi } from "./resolve";
import { matchesTarget } from "./target";

interface Fake {
  id: string;
  location?: boolean;
  /** Parent item or location. */
  parent?: string;
  /** Set when an item child is stored somewhere else. */
  ownLocation?: string;
  assetId?: string;
  code?: string;
  raw?: string;
  archived?: boolean;
}

/** Behaves like the backend: an empty filter is no filter. */
function fakeApi(entities: Fake[]): BoxFinderApi {
  const byId = new Map(entities.map(e => [e.id, e]));
  const effectiveLocation = (e: Fake): string | undefined => {
    if (e.ownLocation) return e.ownLocation;
    const parent = e.parent ? byId.get(e.parent) : undefined;
    if (!parent) return undefined;
    return parent.location ? parent.id : effectiveLocation(parent);
  };
  const summary = (e: Fake) => ({
    id: e.id,
    name: e.id,
    assetId: e.assetId ?? "000-000",
    entityType: { isLocation: !!e.location },
    parent: e.parent ? { id: e.parent } : null,
    location: e.ownLocation ? { id: e.ownLocation } : null,
    archived: !!e.archived,
  });
  const full = (e: Fake) =>
    ({
      ...summary(e),
      fields: [
        ...(e.code ? [{ name: "Box Code", type: "text", textValue: e.code }] : []),
        ...(e.raw ? [{ name: "Box Code Raw Value", type: "text", textValue: e.raw }] : []),
      ],
      children: entities.filter(c => c.location && c.parent === e.id).map(summary),
    }) as unknown as EntityOut;
  const ok = <T>(data: T) => Promise.resolve({ data, error: false });

  return {
    items: {
      get: id => (byId.has(id) ? ok(full(byId.get(id)!)) : Promise.resolve({ data: {} as EntityOut, error: true })),
      getAll: (q: ItemsQuery) => {
        const items = entities.filter(e => {
          if (!!e.location !== !!q.isLocation || e.archived) return false;
          if (q.parentIds?.length && !q.parentIds.includes(effectiveLocation(e) ?? "")) return false;
          if (q.parentItemIds?.length && !q.parentItemIds.includes(e.parent ?? "")) return false;
          if (q.fields?.length) throw new Error("Legacy custom-field lookup is not permitted");
          return true;
        });
        return ok({ items: items.map(summary) } as never);
      },
    },
    assets: {
      get: id =>
        ok({
          items: entities.filter(e => e.assetId?.replace(/\D/g, "").replace(/^0+/, "") === id) as never,
        }),
    },
  };
}

const ids = (list: { id: string }[]) => list.map(e => e.id).sort();

const inventory: Fake[] = [
  { id: "garage", location: true },
  {
    id: "shelf",
    location: true,
    parent: "garage",
    code: "BOX-3",
    assetId: "000-007",
  },
  { id: "drill", parent: "shelf", code: "Tools", raw: "VENDOR|tools|1" },
  { id: "camera", parent: "garage", code: "Tools" },
  { id: "lens", parent: "camera" },
  { id: "battery", parent: "camera", ownLocation: "shelf" },
  { id: "charger", parent: "drill", assetId: "000-012" },
  { id: "crate", parent: "garage", code: "100234" },
  { id: "unrelated", parent: "garage", assetId: "100-234" },
];

describe("resolveTarget", () => {
  test("a location: its labels and everything stored in it", async () => {
    const result = await resolveTarget(fakeApi(inventory), {
      type: "entity",
      id: "shelf",
    });
    expect(result.target).toEqual({
      entityIds: ["shelf"],
      assetIds: ["7"],
    });
    expect(ids(result.contents)).toEqual(["battery", "charger", "drill"]);
  });

  test("an item container leaves out children stored elsewhere", async () => {
    const result = await resolveTarget(fakeApi(inventory), {
      type: "entity",
      id: "camera",
    });
    expect(ids(result.contents)).toEqual(["lens"]);
    expect(result.target.entityIds).toEqual(["camera"]);
  });

  test("a loose item does not take on its box's code", async () => {
    const result = await resolveTarget(fakeApi(inventory), {
      type: "entity",
      id: "lens",
    });
    expect(result.target.entityIds).toEqual(["lens"]);
  });

  test("legacy fields cannot hijack a native asset", async () => {
    const result = await resolveTarget(fakeApi(inventory), {
      type: "asset",
      assetId: "100-234",
    });
    expect(result.target.entityIds).toEqual(["unrelated"]);
    expect(ids(result.contents)).toEqual(["unrelated"]);
  });

  test("native asset lookup returns the container and current contents, not legacy matches", async () => {
    const result = await resolveTarget(fakeApi(inventory), {
      type: "asset",
      assetId: "000-007",
    });
    expect(result.target).toEqual({ entityIds: ["shelf"], assetIds: ["7"] });
    expect(ids(result.contents)).toEqual(["battery", "charger", "drill"]);
    expect(matchesTarget("BOX-3", result.target)).toBe(false);
  });

  test("archived entries are left out of asset lookups and child locations", async () => {
    const api = fakeApi([
      { id: "old", location: true, assetId: "000-007", archived: true },
      { id: "shelf", location: true },
      { id: "drawer", location: true, parent: "shelf", archived: true },
    ]);
    const asset = await resolveTarget(api, {
      type: "asset",
      assetId: "000-007",
    });
    expect(asset).toMatchObject({ notFound: true, contents: [] });
    expect(asset.target.entityIds).toEqual([]);
    const shelf = await resolveTarget(api, { type: "entity", id: "shelf" });
    expect(shelf.contents).toEqual([]);
  });

  test("every entity sharing an asset number is asked for", async () => {
    const api = fakeApi(inventory);
    const get = vi.spyOn(api.assets, "get");
    await resolveTarget(api, { type: "asset", assetId: "000-012" });
    expect(get).toHaveBeenCalledWith("12", -1, -1);
  });

  test("an unknown asset is not found", async () => {
    const result = await resolveTarget(fakeApi(inventory), {
      type: "asset",
      assetId: "999-999",
    });
    expect(result.notFound).toBe(true);
  });

  test("an API error is thrown, not treated as empty", async () => {
    await expect(resolveTarget(fakeApi([]), { type: "entity", id: "gone" })).rejects.toThrow();
  });
});

describe("originOptions", () => {
  const item = {
    id: "i",
    name: "Drill",
    fields: [{ name: "Box Code", type: "text", textValue: "B1" }],
    parent: { id: "p", name: "Shelf" },
    location: { id: "p", name: "Shelf" },
  } as unknown as EntityOut;

  test("actual container, then itself", () => {
    expect(originOptions(item, false)).toEqual([
      { type: "entity", id: "p", name: "Shelf" },
      { type: "entity", id: "i", name: "Drill" },
    ]);
  });

  test("an item that holds things comes first", () => {
    expect(originOptions(item, true)[0]).toEqual({
      type: "entity",
      id: "i",
      name: "Drill",
    });
  });

  test("an item stored away from its parent item is sought at its own location", () => {
    const away = {
      ...item,
      fields: [],
      parent: { id: "kit" },
      location: { id: "attic", name: "Attic" },
      locationId: "attic",
    } as unknown as EntityOut;
    expect(originOptions(away, false)[0]).toEqual({
      type: "entity",
      id: "attic",
      name: "Attic",
    });
  });
});
