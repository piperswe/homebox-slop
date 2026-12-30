import { describe, expect, it, vi } from "vitest";

import { alphaKey, availableLetters, jumpIndex, pagePosition, serverJumpOffset } from "./alphabet";
import { cardSubtitle } from "./card-subtitle";
import { countNodes, countTreeItems, entriesByName, treeStateKey, onlyLocations, prepareTree } from "./list-controls";
import { showAlphabetRail } from "./list-settings";
import {
  filterChips,
  insuredParam,
  parseFieldParams,
  photoChoice,
  photoParams,
  assetLookup,
  restoredTypes,
  searchedAssetId,
  searchedTypeIds,
  withPaths,
  type SearchFilterState,
} from "./search-filters";
import { readSearchRoute } from "./search-route";
import { flatTags } from "./tag-path";

describe("alphabet", () => {
  it("files names by their first letter, ignoring case and accents", () => {
    expect(alphaKey(" éclair")).toBe("E");
    expect(alphaKey("10mm socket")).toBe("#");
    expect(alphaKey("Ящик")).toBe("#");
    expect([...availableLetters(["apple", "Avocado", "7up"])]).toEqual(["A", "#"]);
  });

  it("jumps to the letter, the next one, or the end", () => {
    const names = ["7up", "apple", "Cherry", "date", "Ящик"];
    expect(jumpIndex(names, "#")).toBe(0);
    expect(jumpIndex(names, "C")).toBe(2);
    expect(jumpIndex(names, "B")).toBe(2);
    expect(jumpIndex(names, "Z")).toBe(4);
    expect(jumpIndex([], "A")).toBe(-1);
    expect(jumpIndex([], "#")).toBe(-1);
    expect(jumpIndex(["apple", "banana"], "#")).toBe(0);
  });

  // 2 digit names, 3 a, 4 b, 1 z
  const ascending = ["1", "2", "a", "a", "a", "b", "b", "b", "b", "z"];
  const countBefore = async (value: string) => ascending.filter(n => n < value).length;

  it("finds a letter's offset in an ascending server list", async () => {
    expect(await serverJumpOffset("#", "asc", 10, countBefore)).toBe(0);
    expect(await serverJumpOffset("A", "asc", 10, countBefore)).toBe(2);
    expect(await serverJumpOffset("B", "asc", 10, countBefore)).toBe(5);
    expect(await serverJumpOffset("C", "asc", 10, countBefore)).toBe(9);
  });

  it("finds a letter's offset in a descending server list", async () => {
    // z b b b b a a a 2 1
    expect(await serverJumpOffset("B", "desc", 10, countBefore)).toBe(1);
    expect(await serverJumpOffset("A", "desc", 10, countBefore)).toBe(5);
    expect(await serverJumpOffset("#", "desc", 10, countBefore)).toBe(8);
  });

  it("starts a descending Z jump at the top without asking the server", async () => {
    const count = vi.fn(countBefore);
    expect(await serverJumpOffset("Z", "desc", 10, count)).toBe(0);
    expect(count).not.toHaveBeenCalled();
  });

  it("never pages past the end", async () => {
    expect(await serverJumpOffset("Z", "asc", 4, async () => 4)).toBe(3);
    expect(pagePosition(3, 2)).toEqual({ page: 2, index: 1 });
  });
});

describe("rail threshold", () => {
  it("appears from the threshold on, unless turned off", () => {
    expect(showAlphabetRail(24, 25)).toBe(false);
    expect(showAlphabetRail(25, 25)).toBe(true);
    expect(showAlphabetRail(500, 0)).toBe(false);
    expect(showAlphabetRail(25, "junk")).toBe(true);
  });
});

type Node = { id: string; name: string; type: string; children: Node[] };
const node = (name: string, type = "location", children: Node[] = []): Node => ({ id: name, name, type, children });

describe("location and tag lists", () => {
  const tree = [
    node("Shed", "location", [node("Shelf 10"), node("Shelf 2", "location", [node("Saw", "item")])]),
    node("Attic"),
    node("Garage", "location", [node("Hammer", "item"), node("Nails", "item")]),
  ];
  const counts = countTreeItems(tree);
  const options = {
    query: "",
    sort: "name" as const,
    hideEmpty: false,
    count: (n: Node) => counts.get(n.id) ?? 0,
    isEntry: (n: Node) => n.type === "location",
  };
  const names = (list: Node[]): string[] => list.map(n => n.name);

  it("counts items through the subtree", () => {
    expect(counts.get("Shed")).toBe(1);
    expect(counts.get("Garage")).toBe(2);
    expect(counts.get("Attic")).toBe(0);
    expect(countNodes(tree)).toBe(8);
    expect(countNodes(onlyLocations(tree))).toBe(5);
  });

  it("sorts every level by name, numbers in order", () => {
    const result = prepareTree(tree, options);
    expect(names(result)).toEqual(["Attic", "Garage", "Shed"]);
    expect(names(result[2]!.children)).toEqual(["Shelf 2", "Shelf 10"]);
  });

  it("sorts by item count", () => {
    expect(names(prepareTree(tree, { ...options, sort: "count" }))).toEqual(["Garage", "Shed", "Attic"]);
  });

  it("hides empty locations but never items", () => {
    const result = prepareTree(tree, { ...options, hideEmpty: true });
    expect(names(result)).toEqual(["Garage", "Shed"]);
    expect(names(result[0]!.children)).toEqual(["Hammer", "Nails"]);
    expect(names(result[1]!.children)).toEqual(["Shelf 2"]);
  });

  it("sorts by what a location holds but hides it only when the tree shows nothing in it", () => {
    // Two archived items in the attic and one owned item in the shed.
    const places = [
      node("Attic", "location", [node("Old lamp", "item"), node("Old chair", "item")]),
      node("Cellar"),
      node("Shed", "location", [node("Saw", "item")]),
    ];
    const listed = countTreeItems(places);
    const owned = new Map([["Shed", 1]]);
    for (const shown of [places, onlyLocations(places)]) {
      const result = prepareTree(shown, {
        ...options,
        sort: "count",
        hideEmpty: true,
        count: n => owned.get(n.id) ?? 0,
        isEmpty: n => !listed.get(n.id),
      });
      expect(names(result)).toEqual(["Shed", "Attic"]);
    }
  });

  it("searches, keeping and opening the way to a match", () => {
    const result = prepareTree(tree, { ...options, query: "saw" });
    expect(names(result)).toEqual(["Shed"]);
    expect(result[0]!.open).toBe(true);
    expect(result[0]!.children[0]!.open).toBe(true);
    expect(result[0]!.children[0]!.children[0]!.open).toBe(false);
  });

  it("keeps everything under a matching branch", () => {
    const result = prepareTree(tree, { ...options, query: "SHED" });
    expect(result[0]!.open).toBe(false);
    expect(names(result[0]!.children)).toEqual(["Shelf 2", "Shelf 10"]);
  });
});

const noFilters: SearchFilterState = {
  query: "",
  image: false,
  locations: [],
  tags: [],
  entityTypes: [],
  includeArchived: false,
  insured: "all",
  photo: "all",
  negateTags: false,
  matchAllTags: false,
  fields: [],
};

describe("filter chips", () => {
  it("is empty with nothing filtered", () => {
    expect(filterChips(noFilters)).toEqual([]);
  });

  it("lists one chip per active filter", () => {
    const chips = filterChips({
      ...noFilters,
      query: "drill",
      locations: [{ id: "1", name: "Shed" }],
      tags: [
        { id: "2", name: "Tools" },
        { id: "3", name: "Loaned" },
      ],
      entityTypes: [{ id: "4", name: "Item" }],
      includeArchived: true,
      insured: "no",
      photo: "without",
      matchAllTags: true,
      fields: [
        ["Color", "red"],
        ["Size", ""],
      ],
    });
    expect(chips.map(c => c.key)).toEqual([
      "query",
      "location:1",
      "tag:2",
      "tag:3",
      "entityType:4",
      "insured",
      "photo",
      "includeArchived",
      "matchAllTags",
      "field:0",
    ]);
  });

  it("shows the image instead of the text it overrides", () => {
    expect(filterChips({ ...noFilters, query: "drill", image: true }).map(c => c.key)).toEqual(["image"]);
  });

  it("reads the photo choice from the two flags of an address and writes them back", () => {
    const flags = (onlyWithPhoto: boolean, onlyWithoutPhoto: boolean) => ({ onlyWithPhoto, onlyWithoutPhoto });
    expect(photoChoice(flags(false, false))).toBe("all");
    expect(photoChoice(flags(true, false))).toBe("with");
    expect(photoChoice(flags(false, true))).toBe("without");
    // Old links can hold both.
    expect(photoChoice(flags(true, true))).toBe("with");
    expect(photoChoice(readSearchRoute({ onlyWithPhoto: "true", onlyWithoutPhoto: "true" }))).toBe("with");
    expect(photoParams("all")).toEqual(flags(false, false));
    expect(photoParams("with")).toEqual(flags(true, false));
    expect(photoParams("without")).toEqual(flags(false, true));
    // The offline copy of a search is found by its whole address, so the order counts.
    expect(Object.keys(photoParams("all"))).toEqual(["onlyWithoutPhoto", "onlyWithPhoto"]);
  });

  it("names a choice by its path where another option has the same name", () => {
    const options = [
      { id: "1", name: "Shelf", treeString: "Shed > Shelf" },
      { id: "2", name: "shelf", treeString: "Attic > shelf" },
      { id: "3", name: "Garage", treeString: "House > Garage" },
    ];
    const chosen = [
      { id: "1", name: "Shelf" },
      { id: "3", name: "Garage" },
      { id: "4", name: "Gone" },
    ];
    expect(withPaths(chosen, options).map(entry => entry.name)).toEqual(["Shed > Shelf", "Garage", "Gone"]);
  });

  it("maps the insured choice to the API parameter", () => {
    expect([insuredParam("all"), insuredParam("yes"), insuredParam("no")]).toEqual([undefined, true, false]);
  });

  it("reads one or many field parameters, keeping = in values", () => {
    expect(parseFieldParams("a=b=c")).toEqual([["a", "b=c"]]);
    expect(parseFieldParams(["a=1", "b=2"])).toEqual([
      ["a", "1"],
      ["b", "2"],
    ]);
    expect(parseFieldParams(undefined)).toEqual([]);
  });
});

describe("tag paths", () => {
  it("sorts by path in natural order and ends at a tag that contains itself", () => {
    const tags = [
      { id: "s10", name: "Set 10", parentId: "t" },
      { id: "s2", name: "Set 2", parentId: "t" },
      { id: "t", name: "Tools" },
      { id: "c", name: "Cables", parentId: null },
      { id: "x", name: "Loop A", parentId: "y" },
      { id: "y", name: "Loop B", parentId: "x" },
      { id: "o", name: "Orphan", parentId: "gone" },
    ];
    expect(flatTags(tags).map(tag => tag.treeString)).toEqual([
      "Cables",
      "Loop A > Loop B",
      "Loop B > Loop A",
      "Orphan",
      "Tools",
      "Tools > Set 2",
      "Tools > Set 10",
    ]);
  });
});

describe("searched entity types", () => {
  const item = { id: "item", name: "Item" };
  const place = { id: "place", name: "Location" };
  const ids = (search: Partial<Parameters<typeof searchedTypeIds>[0]>) =>
    searchedTypeIds({ chosen: [], all: [item, place], query: "", image: false, ...search });

  it("leaves locations out unless they are chosen", () => {
    expect(ids({})).toEqual([]);
    expect(ids({ query: "shelf" })).toEqual([]);
    expect(ids({ query: "shelf", chosen: [place] })).toEqual(["place"]);
    expect(ids({ chosen: [item, place] })).toEqual(["item", "place"]);
  });

  it("looks an asset ID up among every type", () => {
    for (const query of ["#7", "#000-007", "#9223372036854775807"]) expect(ids({ query })).toEqual(["item", "place"]);
    expect(ids({ query: "#7", chosen: [item] })).toEqual(["item"]);
    for (const query of ["#shelf", "#", "#1-2-3", "7", "#9223372036854775808"]) expect(ids({ query })).toEqual([]);
    expect(ids({ query: "#7", image: true })).toEqual([]);
  });

  it("reads the number in an asset ID", () => {
    expect([searchedAssetId("#000-042"), searchedAssetId("#0"), searchedAssetId("#x")]).toEqual(["42", "0", null]);
  });

  it("ignores the text next to an image", () => {
    expect(assetLookup({ query: "#7", image: false })).toBe("7");
    expect(assetLookup({ query: "#7", image: true })).toBeNull();
    expect(assetLookup({ query: "#shelf", image: false })).toBeNull();
  });

  it("keeps a deleted type in the filter, so the search does not widen", () => {
    const types = restoredTypes(["gone", "place"], [item, place], "Deleted type");
    expect(types).toEqual([{ id: "gone", name: "Deleted type" }, place]);
    expect(ids({ chosen: restoredTypes(["gone"], [item, place], "Deleted type") })).toEqual(["gone"]);
    expect(restoredTypes([], [item, place], "Deleted type")).toEqual([]);
  });
});

describe("restored entity types", () => {
  const id = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaa00";
  const type = { id, name: "Tool" };

  it("knows a type by every spelling the server accepts", () => {
    const compact = id.replaceAll("-", "");
    for (const spelling of [id, id.toUpperCase(), compact, compact.toUpperCase(), `{${id}}`, `urn:uuid:${id}`]) {
      expect(restoredTypes([spelling, id], [type], "Deleted type")).toEqual([type]);
    }
    const mixed = [`{urn:uuid:${id}}`, `urn:uuid:{${id}}`, `urn:uuid:${compact}`, `{${compact}}`, `{${id}`];
    for (const broken of [`x${id}y`, id.slice(0, -2) + "zz", "gone", ...mixed]) {
      expect(restoredTypes([broken], [type], "Deleted type")).toEqual([{ id: broken, name: "Deleted type" }]);
    }
  });
});

describe("card subtitle", () => {
  const item = { assetId: "000-042", boxCode: "B7" };

  it("shows the chosen value", () => {
    expect(cardSubtitle(item, "none", false)).toBeNull();
    expect(cardSubtitle(item, "assetId", false)).toBe("000-042");
    expect(cardSubtitle(item, "boxCode", false)).toBe("000-042");
  });

  it("holds or drops the row when blank", () => {
    for (const blank of [{ assetId: "", boxCode: "  " }, { assetId: "000-000" }]) {
      for (const mode of ["assetId", "boxCode"]) {
        expect(cardSubtitle(blank, mode, false)).toBe("—");
        expect(cardSubtitle(blank, mode, true)).toBeNull();
      }
    }
  });
});

describe("tree rail entries", () => {
  type Node = { id: string; name: string; children: Node[] };
  const node = (id: string, name: string, children: Node[] = []): Node => ({
    id,
    name,
    children,
  });

  it("files nested entries by name with the path that opens them", () => {
    const tree = [node("root", "Workshop", [node("b", "Banana"), node("z", "Zed")]), node("m", "Mango")];
    const entries = entriesByName(tree);

    expect(entries.map(e => e.name)).toEqual(["Banana", "Mango", "Workshop", "Zed"]);
    expect(entries[0]!.ancestors).toEqual(["root"]);
    expect(
      entries[
        jumpIndex(
          entries.map(e => e.name),
          "Z"
        )
      ]!.ancestors
    ).toEqual(["root"]);
    expect([...availableLetters(entries.map(e => e.name))]).toEqual(["B", "M", "W", "Z"]);
  });

  it("keys a node the way the tree remembers it", () => {
    expect(treeStateKey("1234-5678-9abc")).toBe("12345678");
  });
});
