import { describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import type { EntitySummary, TreeItem } from "~~/lib/api/types/data-contracts";
import { filterLocations, resolveLocationSelection, useFlatLocations, withAssetIds } from "./use-location-helpers";

const locations = withAssetIds(
  [
    { id: "winter", name: "Winter clothes", treeString: "Bedroom > Winter clothes" },
    { id: "summer", name: "Summer clothes", treeString: "Bedroom > Summer clothes" },
    { id: "sid-in-name", name: "Shelf 000-078", treeString: "Garage > Shelf 000-078" },
  ],
  [
    { id: "winter", assetId: "000-078" },
    { id: "summer", assetId: "000-079" },
    { id: "sid-in-name", assetId: "000-080" },
  ]
);

describe("filterLocations", () => {
  it("filters locations by asset ID when the query starts with a hash", () => {
    expect(filterLocations("#000-078", locations).map(location => location.id)).toEqual(["winter"]);
  });

  it("keeps name and path search when the query has no hash", () => {
    expect(filterLocations("summer", locations).map(location => location.id)).toEqual(["summer"]);
  });

  it("keeps tree path search when the query has no hash", () => {
    expect(filterLocations("Garage", locations).map(location => location.id)).toEqual(["sid-in-name"]);
  });
});

it.each(["", " ", "\t ", "#", " # "])("shows all locations for blank or hash-only search %j", term => {
  expect(filterLocations(term, locations)).toEqual(locations);
});

it("reactively excludes the currently edited location and descendants", () => {
  const branch = (id: string, children: TreeItem[] = []): TreeItem => ({ id, name: id, children, type: "location" });
  const tree = [branch("A"), branch("B", [branch("B1")]), branch("C")];
  const selected = ref<Pick<EntitySummary, "id"> | null>(null);
  vi.stubGlobal("useLocationStore", () => ({
    tree,
    allLocations: [],
    locationsWithArchived: [],
    ensureLocationsFetched: async () => {},
  }));
  try {
    const result = useFlatLocations(selected);
    expect(result.value.map(location => location.id)).toEqual(["A", "B", "B1", "C"]);
    selected.value = { id: "B" };
    expect(result.value.map(location => location.id)).toEqual(["A", "C"]);
    selected.value = { id: "A" };
    expect(result.value.map(location => location.id)).toEqual(["B", "B1", "C"]);
  } finally {
    vi.unstubAllGlobals();
  }
});

it("emits the canonical complete summary only for eligible locations", () => {
  const canonical = {
    id: "winter",
    name: "Winter clothes",
    description: "Fixture",
    tags: [],
    quantity: 1,
    assetId: "000-078",
    archived: false,
    parent: { id: "parent" },
    entityType: { isLocation: true },
  } as unknown as EntitySummary;
  const summaries = new Map([[canonical.id, canonical]]);
  expect(resolveLocationSelection(canonical.id, locations, summaries)).toBe(canonical);
  expect(
    resolveLocationSelection(
      canonical.id,
      locations.filter(l => l.id !== canonical.id),
      summaries
    )
  ).toBeUndefined();
  expect(resolveLocationSelection("summer", locations, summaries)).toBeUndefined();
});
