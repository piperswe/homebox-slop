import { describe, expect, it } from "vitest";
import {
  newSavedSearchId,
  parseSavedSearchQuery,
  parseTreeState,
  readSearchRoute,
  searchRouteDefaults,
} from "./search-route";

describe("search URL restoration", () => {
  it("restores page and all filters from link state, without inheriting old filters", () => {
    const filtered = readSearchRoute({
      q: "Cable",
      page: "4",
      archived: "true",
      fieldSelector: "true",
      negateTags: "true",
      matchAllTags: "true",
      insured: "yes",
      onlyWithPhoto: "true",
      orderBy: "assetId",
      orderDirection: "desc",
      loc: "bin",
      tag: ["tag1", "tag2"],
      entityTypeIds: "type",
      fields: "Shelf=top",
    });
    expect(filtered).toEqual({
      ...searchRouteDefaults,
      q: "Cable",
      page: 4,
      archived: true,
      fieldSelector: true,
      negateTags: true,
      matchAllTags: true,
      insured: "yes",
      onlyWithPhoto: true,
      orderBy: "assetId",
      orderDirection: "desc",
      loc: ["bin"],
      tag: ["tag1", "tag2"],
      entityTypeIds: ["type"],
      fields: ["Shelf=top"],
    });
    // A header search sends only q and should restore defaults, not filtered.
    expect(readSearchRoute({ q: "Camera" })).toEqual({
      ...searchRouteDefaults,
      q: "Camera",
    });
    expect(readSearchRoute({})).toEqual(searchRouteDefaults);
  });

  it("sanitizes malformed page, sort, toggle and filter values", () => {
    expect(
      readSearchRoute({
        page: "NaN",
        orderBy: "bogus",
        insured: "unknown",
        loc: [null],
        tag: [{}],
      })
    ).toEqual(searchRouteDefaults);
    expect(readSearchRoute({ onlyWithPhoto: "true", onlyWithoutPhoto: "true" }).onlyWithoutPhoto).toBe(false);
  });
});

describe("saved search and tree state", () => {
  it("rejects malformed saved searches and recovers valid saved filter arrays", () => {
    for (const invalid of [undefined, "", "{", "null", "[]", '{"q":{}}'])
      expect(parseSavedSearchQuery(invalid)).toBeNull();
    expect(parseSavedSearchQuery('{"q":"camera","page":3,"tag":["a","b"],"archived":true}')).toEqual({
      q: "camera",
      page: "3",
      tag: ["a", "b"],
      archived: "true",
    });
  });

  it("creates unique saved-search identifiers without secure-context randomUUID", () => {
    expect(newSavedSearchId(() => "fixed")).toBe("fixed");
    expect(newSavedSearchId()).not.toBe(newSavedSearchId());
  });

  it("handles malformed and outdated tree links without throwing", () => {
    for (const invalid of [null, ["{}"], "{", "null", "[]"]) expect(parseTreeState(invalid)).toBeNull();
    expect(parseTreeState('{"abc12345":true,"def67890":false,"oldkey":"true","__proto__":true}')).toEqual({
      abc12345: true,
      def67890: false,
    });
  });
});

it("restores attachment filters from URLs and saved searches", () => {
  const query = { attachmentQuery: "adapter.zip", attachmentArchitecture: "arm64" };
  expect(readSearchRoute(query)).toMatchObject(query);
  expect(parseSavedSearchQuery(JSON.stringify(query))).toEqual(query);
});
