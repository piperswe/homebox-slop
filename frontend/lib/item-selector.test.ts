import { describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, reactive } from "vue";
import { filterSelectorItems, itemKey, selectedKey, useSelectorSearch } from "./item-selector";

const values = [
  { value: "a", text: "Apple" },
  { value: "b", text: "Banana" },
];
describe("item selector identity and filtering", () => {
  it("excludes the configured key, including objects without an id", () => {
    expect(filterSelectorItems(values, "", [{ value: "a", text: "Changed" }], "value", "text")).toEqual([values[1]]);
  });
  it.each(["", " ", "\t "])("treats blank searches as an unfiltered list %j", query => {
    expect(filterSelectorItems(values, query, undefined, "value", "text")).toEqual(values);
    expect(filterSelectorItems(["Books", "Tools"], query, undefined, "value", "text")).toEqual(["Books", "Tools"]);
  });
  it("filters both plain strings and object displays", () => {
    expect(filterSelectorItems(["Apple", "Banana"], "banana", undefined, "value", "text")).toEqual(["Banana"]);
    expect(filterSelectorItems(values, " Banana ", undefined, "value", "text")).toEqual([values[1]]);
  });
  it("matches a selected object model to a plain string option and a selected string key to an object option", () => {
    expect(selectedKey(values[0], ["Apple", "Banana"], "value", "text")).toBe("Apple");
    expect(selectedKey("b", values, "value", "text")).toBe("b");
  });
  it("preserves independent identity for equal-named entity options without explicit item-value", () => {
    const items = [
      { id: "1", name: "Same" },
      { id: "2", name: "Same" },
    ];
    expect(items.map(item => itemKey(item, "value", "name"))).toEqual(["1", "2"]);
    expect(filterSelectorItems(items, "", [items[0]!], "value", "name")).toEqual([items[1]]);
  });
});

it("keeps uncontrolled typing local and emits it; controlled updates still synchronize", async () => {
  const props = reactive({ search: "" });
  const emit = vi.fn();
  const scope = effectScope();
  try {
    const search = scope.run(() => useSelectorSearch(props, emit))!;
    search.value = "Banana";
    await nextTick();
    expect(search.value).toBe("Banana");
    expect(emit).toHaveBeenCalledWith("update:search", "Banana");
    expect(filterSelectorItems(values, search.value, undefined, "value", "text")).toEqual([values[1]]);
    props.search = "Apple";
    await nextTick();
    expect(search.value).toBe("Apple");
  } finally {
    scope.stop();
  }
});
