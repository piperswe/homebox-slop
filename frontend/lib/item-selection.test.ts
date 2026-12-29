import { describe, expect, it } from "vitest";

import en from "../locales/en.json";
import type { EntitySummary } from "./api/types/data-contracts";
import {
  bulkActionTitleKey,
  countLocations,
  deleteWithCurrentLinks,
  getSelectedItems,
  matchesListing,
  needsArchiveChange,
  pruneSelection,
  runSequentially,
  spansPages,
} from "./item-selection";

const item = (id: string, archived = false, isLocation = false) =>
  ({ id, archived, entityType: { isLocation } }) as unknown as EntitySummary;

const table = (selected: EntitySummary[], allMatching?: EntitySummary[] | null, selectedIDs?: string[]) =>
  ({
    options: { meta: allMatching === undefined ? undefined : { allMatching: () => allMatching } },
    getSelectedRowModel: () => ({ rows: selected.map(original => ({ original })) }),
    getState: () => ({
      rowSelection: Object.fromEntries((selectedIDs ?? (allMatching ?? selected).map(i => i.id)).map(id => [id, true])),
    }),
  }) as unknown as Parameters<typeof getSelectedItems>[0];

describe("getSelectedItems", () => {
  it("returns the selected rows", () => {
    expect(getSelectedItems(table([item("a")])).map(i => i.id)).toEqual(["a"]);
    expect(getSelectedItems(table([item("a")], null)).map(i => i.id)).toEqual(["a"]);
  });

  it("returns every match when all matching items are selected", () => {
    expect(getSelectedItems(table([item("a")], [item("a"), item("b")])).map(i => i.id)).toEqual(["a", "b"]);
  });
  it("keeps every explicitly selected off-page match when one listed row is unchecked", () => {
    expect(getSelectedItems(table([item("b")], [item("a"), item("b"), item("c")], ["b", "c"])).map(i => i.id)).toEqual([
      "b",
      "c",
    ]);
  });
});

describe("spansPages", () => {
  const paged = (selected: string[], listed: string[], allMatching: EntitySummary[] | null = null) =>
    ({
      options: { meta: { allMatching: () => allMatching } },
      getRowModel: () => ({ rows: listed.map(id => ({ id })) }),
      getSelectedRowModel: () => ({ rows: selected.map(id => ({ id, original: item(id) })) }),
      getState: () => ({
        rowSelection: Object.fromEntries((allMatching?.map(i => i.id) ?? selected).map(id => [id, true])),
      }),
    }) as unknown as Parameters<typeof spansPages>[0];

  it("is false while everything selected is on the listed page", () => {
    expect(spansPages(paged(["a"], ["a", "b"]))).toBe(false);
  });

  it("is true for a selection reaching other pages, however they are paginated", () => {
    expect(spansPages(paged(["a", "c"], ["a", "b"]))).toBe(true);
    expect(spansPages(paged(["a"], ["a"], [item("a"), item("c")]))).toBe(true);
  });
});

describe("matchesListing", () => {
  it("accepts results that agree with the listed page and total", () => {
    expect(matchesListing([item("a"), item("b")], [item("a")], 2)).toBe(true);
  });

  it("rejects results that lost a listed entry or changed in number", () => {
    expect(matchesListing([item("b"), item("c")], [item("a")], 2)).toBe(false);
    expect(matchesListing([item("a"), item("a")], [item("a")], 2)).toBe(false);
    expect(matchesListing([item("a"), item("b"), item("c")], [item("a")], 2)).toBe(false);
  });
});

describe("pruneSelection", () => {
  it("drops ids that are no longer listed", () => {
    expect(pruneSelection({ a: true, b: true }, ["b", "c"])).toEqual({ b: true });
  });

  it("returns the same object when nothing is dropped", () => {
    const selection = { a: true };
    expect(pruneSelection(selection, ["a", "b"])).toBe(selection);
  });
});

describe("needsArchiveChange", () => {
  it("keeps only the items the action would change", () => {
    const items = [item("a"), item("b", true)];
    expect(needsArchiveChange(items, true).map(i => i.id)).toEqual(["a"]);
    expect(needsArchiveChange(items, false).map(i => i.id)).toEqual(["b"]);
  });
});

describe("countLocations", () => {
  it("counts the locations among the items", () => {
    expect(countLocations([item("a"), item("b", false, true)])).toBe(1);
  });
});

describe("runSequentially", () => {
  it("never overlaps two calls", async () => {
    let running = 0;
    let peak = 0;
    const result = await runSequentially([1, 2, 3], async () => {
      peak = Math.max(peak, ++running);
      await new Promise(resolve => setTimeout(resolve, 1));
      running--;
      return {};
    });
    expect(peak).toBe(1);
    expect(result).toEqual({ succeeded: 3, failed: 0 });
  });

  it("counts returned and thrown errors and keeps going", async () => {
    const seen: number[] = [];
    const result = await runSequentially([1, 2, 3, 4], async v => {
      seen.push(v);
      if (v === 2) return { error: true };
      if (v === 3) throw new Error("offline");
      return { error: false };
    });
    expect(seen).toEqual([1, 2, 3, 4]);
    expect(result).toEqual({ succeeded: 2, failed: 2 });
  });
});

describe("bulkActionTitleKey", () => {
  const text = (key: string) =>
    key.split(".").reduce<unknown>((node, part) => (node as Record<string, unknown>)?.[part], en);
  const location = item("l", false, true);

  it.each([
    ["one item", [item("a")], "Delete Item"],
    ["several items", [item("a"), item("b")], "Delete Selected Items"],
    ["one location", [location], "Delete location"],
    ["several locations", [location, location], "Delete selected entries"],
    ["a mixed selection", [item("a"), location], "Delete selected entries"],
  ])("names %s", (_name, items, title) => {
    expect(text(bulkActionTitleKey("delete", items))).toBe(title);
    for (const action of ["archive", "restore", "duplicate"] as const) {
      expect(text(bulkActionTitleKey(action, items))).toEqual(expect.any(String));
    }
  });
});

describe("bulk cable deletion", () => {
  const original = { connections: ["Cable to device"], confirmation: "original" };

  it("drops a stale token after deleting the other end of a connection", async () => {
    const sent: (string | undefined)[] = [];
    const result = await runSequentially([original, original], preview =>
      deleteWithCurrentLinks(
        preview,
        async () => ({ data: sent.length ? {} : { cables: original } }),
        async () => false,
        async token => {
          sent.push(token);
          return {};
        }
      )
    );
    expect(sent).toEqual(["original", undefined]);
    expect(result).toEqual({ succeeded: 2, failed: 0 });
  });

  it.each([true, false])("requires renewed consent for changed links (accepted %s)", async accepted => {
    const sent: (string | undefined)[] = [];
    const changed = { connections: ["New link"], confirmation: "fresh" };
    await deleteWithCurrentLinks(
      original,
      async () => ({ data: { cables: changed } }),
      async links => {
        expect(links).toEqual(changed.connections);
        return accepted;
      },
      async token => {
        sent.push(token);
        return {};
      }
    );
    expect(sent).toEqual(accepted ? ["fresh"] : []);
  });
});
