import fuzzysort from "fuzzysort";
import { watch, computed, toValue, type MaybeRefOrGetter, type Ref } from "vue";
import type { EntitySummary, TreeItem } from "~~/lib/api/types/data-contracts";
import { joinPath } from "~~/lib/path";

export interface FlatTreeItem {
  assetId: string;
  id: string;
  name: string;
  treeString: string;
}

function flatTree(tree: TreeItem[]): FlatTreeItem[] {
  const v = [] as FlatTreeItem[];

  // turns the nested items into a flat items array where
  // the display is a string of the tree hierarchy separated by breadcrumbs

  function flatten(items: TreeItem[], above: string[]) {
    if (!items) {
      return;
    }

    for (const item of items) {
      v.push({
        assetId: "",
        id: item.id,
        name: item.name,
        treeString: joinPath([...above, item.name]),
      });
      if (item.children) {
        flatten(item.children, [...above, item.name]);
      }
    }
  }

  flatten(tree, []);

  return v;
}

export function withAssetIds(
  locations: Omit<FlatTreeItem, "assetId">[],
  summaries: Pick<EntitySummary, "assetId" | "id">[]
): FlatTreeItem[] {
  const assetIdsByLocationId = new Map(summaries.map(summary => [summary.id, summary.assetId]));

  return locations.map(location => ({
    ...location,
    assetId: assetIdsByLocationId.get(location.id) ?? "",
  }));
}

export function filterLocations(search: string, locations: FlatTreeItem[]): FlatTreeItem[] {
  const term = search.trim();
  const isAssetIdSearch = term.startsWith("#");
  const query = (isAssetIdSearch ? term.slice(1) : term).trim();
  if (!query) return locations;
  if (isAssetIdSearch) {
    const assetId = normalizeLocationAssetId(query);
    return assetId === null ? [] : locations.filter(location => normalizeLocationAssetId(location.assetId) === assetId);
  }
  return fuzzysort.go(query, locations, { keys: ["name", "treeString"], all: true }).map(result => result.obj);
}

function normalizeLocationAssetId(value: string) {
  if (!/^[0-9]+(?:-[0-9]+)?$/.test(value)) return null;
  const digits = value.replace("-", "").replace(/^0+(?=[0-9])/, "");
  return digits.length > 19 || (digits.length === 19 && digits > "9223372036854775807") ? null : digits;
}

/** Resolve an eligible displayed location to its full summary, never a tree projection. */
export function resolveLocationSelection(
  id: string,
  eligible: FlatTreeItem[],
  summaries: ReadonlyMap<string, EntitySummary>
): EntitySummary | undefined {
  return eligible.some(location => location.id === id) ? summaries.get(id) : undefined;
}

function filterOutSubtree(tree: TreeItem[], excludeId: string): TreeItem[] {
  // Recursively filters out a subtree starting from excludeId
  const result: TreeItem[] = [];

  for (const item of tree) {
    if (item.id === excludeId) {
      continue;
    }

    const newItem = { ...item };
    if (item.children) {
      newItem.children = filterOutSubtree(item.children, excludeId);
    }

    result.push(newItem);
  }

  return result;
}

export function useFlatLocations(
  excludeSubtreeForLocation?: MaybeRefOrGetter<Pick<EntitySummary, "id"> | null | undefined>
): Ref<FlatTreeItem[]> {
  const locations = useLocationStore();

  watch(
    () => locations.generation,
    () => {
      if (locations.tree === null) void locations.loadTree();
      void locations.ensureLocationsFetched();
    },
    { immediate: true }
  );

  return computed(() => {
    if (locations.tree === null) {
      return [];
    }

    const excludedId = toValue(excludeSubtreeForLocation)?.id;
    const filteredTree = excludedId ? filterOutSubtree(locations.tree, excludedId) : locations.tree;

    return withAssetIds(flatTree(filteredTree), locations.locationsWithArchived);
  });
}
