import fuzzysort from "fuzzysort";
import { useVModel } from "@vueuse/core";

export type SelectorObject = Record<string, unknown>;
export type SelectorItem = string | SelectorObject;

export function itemDisplay(item: SelectorItem | null | undefined, text: string): string {
  if (typeof item === "string") return item;
  return typeof item?.[text] === "string" ? (item[text] as string) : "";
}

export function itemKey(item: SelectorItem, value: string, text: string): string {
  if (typeof item === "string") return item;
  const configured = item[value];
  if (typeof configured === "string" && configured) return configured;
  // Existing entity callers often supply only item-text, but entity names
  // need not be unique. Preserve identity even without an explicit item-value.
  if (typeof item.id === "string" && item.id) return item.id;
  return itemDisplay(item, text);
}

export function selectedKey(
  selection: SelectorItem | null | undefined,
  items: SelectorItem[],
  value: string,
  text: string
): string {
  if (!selection) return "";
  return typeof items[0] === "string" ? itemDisplay(selection, text) : itemKey(selection, value, text);
}

export function filterSelectorItems(
  items: SelectorItem[],
  query: string,
  excluded: SelectorObject[] | undefined,
  value: string,
  text: string
): SelectorItem[] {
  const excludedKeys = new Set(excluded?.map(item => itemKey(item, value, text)));
  const seen = new Set<string>();
  const base = items.filter(item => {
    const key = itemKey(item, value, text);
    if (!key || excludedKeys.has(key) || seen.has(key)) return false;
    seen.add(key);
    return true;
  });
  const term = query.trim();
  if (!term) return base;
  if (typeof base[0] === "string") {
    return base.filter(item => itemDisplay(item, text).toLowerCase().includes(term.toLowerCase()));
  }
  return fuzzysort.go(term, base, { key: text, all: true }).map(match => match.obj);
}

/** Keep typing local even without a parent search listener; sync controlled updates too. */
export function useSelectorSearch(props: { search: string }, emit: (event: "update:search", value: string) => void) {
  return useVModel(props, "search", emit, { passive: true });
}
