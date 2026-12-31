// Filtering and totals for the Value page. No Vue or network code in here.
import { neutralizeCsvCell } from "../csv";
import { joinPath } from "../path";
import { knownSum } from "./sum";
import type { ValueItem, ValueLocation, ValueReport, ValueTag } from "../api/types/data-contracts";
import { compareNames } from "../list-controls";

export type Filters = {
  q: string;
  scope: "all" | "household" | "vehicles";
  locationId: string;
  tagId: string;
  sort: "desc" | "asc" | "name" | "date";
};

export type ValueGroup = {
  id: string; // "" is "no location" or "untagged"
  label: string;
  /** null when none of its items has a known value. */
  value: number | null;
  count: number;
  direct: boolean; // only the items of the node itself, not those below it
  selectable: boolean;
  color?: string;
};

type SortableValue = Pick<ValueItem, "name" | "value" | "asOf">;

export type InventoryRow = SortableValue & {
  key: string;
  item: ValueItem;
  kind: "single" | "item-only" | "with-sub-items";
  /** The value is, or includes, a purchase price instead of an estimate. */
  fromPurchasePrice: boolean;
};

export type LocationIndex = {
  locations: Map<string, ValueLocation>;
  /** Root first. */
  locationChain: (id: string | null | undefined) => string[];
  locationPath: (id: string | null | undefined) => string;
  /** The names of that path, for text that is not for the screen. */
  locationNames: (id: string | null | undefined) => string[];
};

export type Index = LocationIndex & {
  items: ValueItem[];
  tags: Map<string, ValueTag>;
  /** The tag first, then its ancestors. */
  tagChain: (id: string) => string[];
  /** Locations that have others in them. */
  parentLocations: Set<string>;
};

// A node whose parent is missing is a root, and a cycle stops where it repeats.
function chain(map: Map<string, { parentId?: string | null }>, id: string | null | undefined): string[] {
  const seen = new Set<string>();
  for (let cur = id; cur && map.has(cur) && !seen.has(cur); cur = map.get(cur)!.parentId) {
    seen.add(cur);
  }
  return [...seen];
}

export function valueParent(map: Map<string, { parentId?: string | null }> | undefined, id: string): string {
  if (!map) return "";
  const ancestors = chain(map, id);
  const last = ancestors.at(-1);
  return last && !map.get(last)?.parentId ? (ancestors[1] ?? "") : "";
}

export function indexLocations(list: ValueLocation[]): LocationIndex {
  const locations = new Map(list.map(l => [l.id, l]));
  const locationChain = (id: string | null | undefined) => chain(locations, id).reverse();
  const locationNames = (id: string | null | undefined) => locationChain(id).map(l => locations.get(l)!.name);
  return { locations, locationChain, locationPath: id => joinPath(locationNames(id)), locationNames };
}

export function buildIndex(report: ValueReport): Index {
  const tags = new Map(report.tags.map(t => [t.id, t]));
  const tagChain = (id: string) => chain(tags, id);

  return {
    ...indexLocations(report.locations),
    items: report.items,
    tags,
    tagChain,
    parentLocations: new Set(report.locations.flatMap(l => (l.parentId ? [l.parentId] : []))),
  };
}

/**
 * Whether the report has what this page needs. One cached by an older version
 * holds only market estimates, which must not be shown as the total value.
 */
export const isCurrentReport = (report: ValueReport) =>
  report.items.every(item => item.valueSource !== undefined) &&
  report.history.every(point => point.basis !== undefined);

// The exported file keeps the separator it always had, because other programs read it.
const csvPath = (index: Index, id: string | null | undefined) => index.locationNames(id).join(" / ");

const hasValue = <T extends Pick<ValueItem, "value">>(item: T): item is T & { value: number } =>
  typeof item.value === "number";

function searchText(index: Index, item: ValueItem): string {
  const tagNames = item.tagIds.flatMap(t => index.tagChain(t).map(a => index.tags.get(a)!.name));
  return [item.name, index.locationPath(item.locationId), csvPath(index, item.locationId), ...tagNames]
    .join(" ")
    .toLowerCase();
}

function compare(sort: Filters["sort"]): (a: SortableValue, b: SortableValue) => number {
  switch (sort) {
    case "name":
      return (a, b) => compareNames(a.name, b.name);
    case "date":
      // ISO dates sort as text, and an empty one lands last.
      return (a, b) => b.asOf.localeCompare(a.asOf);
    default:
      return (a, b) => {
        if (!hasValue(a) || !hasValue(b)) {
          return Number(hasValue(b)) - Number(hasValue(a));
        }
        return sort === "asc" ? a.value - b.value : b.value - a.value;
      };
  }
}

export function filterItems(index: Index, filters: Filters): ValueItem[] {
  const q = filters.q.trim().toLowerCase();
  return index.items
    .filter(
      item =>
        (filters.scope === "all" || (filters.scope === "vehicles") === item.isVehicle) &&
        (!filters.locationId || index.locationChain(item.locationId).includes(filters.locationId)) &&
        (!filters.tagId || item.tagIds.some(t => index.tagChain(t).includes(filters.tagId))) &&
        (!q || searchText(index, item).includes(q))
    )
    .sort(compare(filters.sort));
}

// Expand only for display. Totals and CSV use the matching item records.
export function inventoryRows(items: ValueItem[], sort: Filters["sort"]): InventoryRow[] {
  return items
    .flatMap<InventoryRow>(item => {
      const rollup = item.withSubItems;
      const split = rollup != null && (item.value ?? null) !== (rollup.value ?? null);
      const own: InventoryRow = {
        key: `${item.id}:own`,
        item,
        name: item.name,
        value: item.value,
        asOf: item.asOf,
        kind: split ? "item-only" : "single",
        fromPurchasePrice: item.valueSource === "purchase_price",
      };
      if (!split) return [own];
      return [
        own,
        {
          ...own,
          key: `${item.id}:with-sub-items`,
          value: rollup.value,
          asOf: "",
          kind: "with-sub-items",
          fromPurchasePrice: rollup.includesPurchasePrices,
        },
      ];
    })
    .sort(compare(sort));
}

const total = (items: ValueItem[]) => knownSum(items.map(item => item.value));

export function summarize(items: ValueItem[]) {
  const fromPrice = items.filter(item => item.valueSource === "purchase_price");
  return {
    total: total(items),
    household: total(items.filter(item => !item.isVehicle)),
    vehicles: total(items.filter(item => item.isVehicle)),
    count: items.length,
    valued: items.filter(hasValue).length,
    /** The part of the total that is purchase prices, and for how many items. */
    purchasePrices: total(fromPrice),
    fromPurchasePrice: fromPrice.length,
  };
}

type GroupLook = Pick<ValueGroup, "label" | "direct" | "selectable" | "color">;

function toGroups(members: Map<string, ValueItem[]>, look: (id: string) => GroupLook): ValueGroup[] {
  return [...members]
    .map(([id, items]) => ({ id, ...look(id), value: total(items), count: items.length }))
    .sort((a, b) => (b.value ?? -1) - (a.value ?? -1) || compareNames(a.label, b.label));
}

function addTo(members: Map<string, ValueItem[]>, id: string, item: ValueItem) {
  const items = members.get(id);
  if (items) items.push(item);
  else members.set(id, [item]);
}

export function groupByLocation(index: Index, items: ValueItem[], locationId: string): ValueGroup[] {
  const members = new Map<string, ValueItem[]>();
  for (const item of items) {
    const path = index.locationChain(item.locationId);
    if (locationId) {
      const at = path.indexOf(locationId);
      if (at !== -1) addTo(members, path[at + 1] ?? locationId, item);
    } else {
      // Depth two: everything usually sits under one or two root places.
      addTo(members, path[Math.min(1, path.length - 1)] ?? "", item);
    }
  }
  return toGroups(members, id => {
    if (locationId) {
      return {
        label: index.locations.get(id)!.name,
        direct: id === locationId,
        selectable: id !== locationId,
      };
    }
    return {
      label: index.locationPath(id),
      // The places in a root have rows of their own, so its row is what is left.
      direct: index.locationChain(id).length === 1 && index.parentLocations.has(id),
      selectable: id !== "",
    };
  });
}

export function groupByTag(index: Index, items: ValueItem[], tagId: string): ValueGroup[] {
  const members = new Map<string, ValueItem[]>();
  for (const item of items) {
    const keys = new Set<string>();
    for (const tag of item.tagIds) {
      const path = index.tagChain(tag);
      if (!tagId) {
        keys.add(path.at(-1) ?? "");
        continue;
      }
      const at = path.indexOf(tagId);
      if (at !== -1) keys.add(at === 0 ? tagId : path[at - 1]!);
    }
    if (!tagId && keys.size === 0) keys.add("");
    // The direct subtotal excludes anything already counted under a child.
    if (tagId && keys.size > 1) keys.delete(tagId);
    for (const key of keys) addTo(members, key, item);
  }
  return toGroups(members, id => {
    const direct = !!tagId && id === tagId;
    return {
      label: index.tags.get(id)?.name ?? "",
      color: index.tags.get(id)?.color,
      direct,
      selectable: id !== "" && !direct,
    };
  });
}

export const barWidth = (value: number | null, max: number) =>
  value && max > 0 && Number.isFinite(max) ? `${Math.max(0, (value / max) * 100)}%` : "0%";

const csvSource: Record<ValueItem["valueSource"], string> = {
  estimate: "Market estimate",
  purchase_price: "Purchase price",
  "": "",
};

export function toCsv(index: Index, items: ValueItem[], baseUrl: string): string {
  const base = baseUrl.replace(/\/+$/, "");
  const rows = [
    ["Name", "Location", "Tags", "Quantity", "Value", "As of", "HomeBox link", "Value source"],
    ...items.map(item => [
      neutralizeCsvCell(item.name),
      neutralizeCsvCell(csvPath(index, item.locationId)),
      neutralizeCsvCell(item.tagIds.map(t => index.tags.get(t)?.name ?? "").join("; ")),
      String(item.quantity),
      String(item.value ?? ""),
      neutralizeCsvCell(item.asOf),
      `${base}/item/${item.id}`,
      csvSource[item.valueSource],
    ]),
  ];
  return rows.map(row => row.map(cell => `"${cell.replaceAll('"', '""')}"`).join(",")).join("\r\n");
}

/** A tree flattened for a select: each node after its parent, siblings by name. */
export function treeOptions(map: Map<string, { id: string; name: string; parentId?: string | null }>) {
  const nodes = [...map.values()].sort((a, b) => compareNames(a.name, b.name));
  const children = new Map<string, typeof nodes>();
  for (const node of nodes) {
    const parent = node.parentId && map.has(node.parentId) ? node.parentId : "";
    children.set(parent, [...(children.get(parent) ?? []), node]);
  }

  const out: { id: string; name: string; depth: number }[] = [];
  const seen = new Set<string>();
  const visit = (node: (typeof nodes)[number], depth: number) => {
    if (seen.has(node.id)) return;
    seen.add(node.id);
    out.push({ id: node.id, name: node.name, depth });
    for (const child of children.get(node.id) ?? []) visit(child, depth + 1);
  };
  for (const root of children.get("") ?? []) visit(root, 0);
  // Anything left is in a cycle and has no root; list it anyway.
  for (const node of nodes) visit(node, 0);
  return out;
}
