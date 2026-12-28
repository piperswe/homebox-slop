// Filtering and totals for the Value page. No Vue or network code in here.
import { neutralizeCsvCell } from "../csv";
import type { ValueItem, ValueLocation, ValueReport, ValueTag } from "../api/types/data-contracts";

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
  value: number;
  count: number;
  direct: boolean; // the selected node's own items
  color?: string;
};

type SortableValue = Pick<ValueItem, "name" | "value" | "asOf">;

export type InventoryRow = SortableValue & {
  key: string;
  item: ValueItem;
  kind: "single" | "item-only" | "with-sub-items";
};

export type Index = {
  items: ValueItem[];
  locations: Map<string, ValueLocation>;
  tags: Map<string, ValueTag>;
  /** Root first. */
  locationChain: (id: string | null | undefined) => string[];
  locationPath: (id: string | null | undefined) => string;
  /** The tag first, then its ancestors. */
  tagChain: (id: string) => string[];
  vehicleTags: Set<string>;
};

const delimiter = " / ";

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

export function buildIndex(report: ValueReport): Index {
  const locations = new Map(report.locations.map(l => [l.id, l]));
  const tags = new Map(report.tags.map(t => [t.id, t]));
  const locationChain = (id: string | null | undefined) => chain(locations, id).reverse();
  const tagChain = (id: string) => chain(tags, id);

  return {
    items: report.items,
    locations,
    tags,
    locationChain,
    locationPath: id =>
      locationChain(id)
        .map(l => locations.get(l)!.name)
        .join(delimiter),
    tagChain,
    vehicleTags: new Set(report.tags.filter(t => tagChain(t.id).some(a => tags.get(a)!.isVehicle)).map(t => t.id)),
  };
}

const isVehicle = (index: Index, item: ValueItem) => item.tagIds.some(t => index.vehicleTags.has(t));

const hasValue = <T extends Pick<ValueItem, "value">>(item: T): item is T & { value: number } =>
  typeof item.value === "number";

function searchText(index: Index, item: ValueItem): string {
  const tagNames = item.tagIds.flatMap(t => index.tagChain(t).map(a => index.tags.get(a)!.name));
  return [item.name, index.locationPath(item.locationId), ...tagNames].join(" ").toLowerCase();
}

function compare(sort: Filters["sort"]): (a: SortableValue, b: SortableValue) => number {
  switch (sort) {
    case "name":
      return (a, b) => a.name.localeCompare(b.name);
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
        (filters.scope === "all" || (filters.scope === "vehicles") === isVehicle(index, item)) &&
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
        },
      ];
    })
    .sort(compare(sort));
}

export function summarize(index: Index, items: ValueItem[]) {
  const out = {
    total: 0,
    household: 0,
    vehicles: 0,
    count: items.length,
    valued: 0,
  };
  for (const item of items) {
    if (!hasValue(item)) continue;
    out.valued++;
    out.total += item.value;
    out[isVehicle(index, item) ? "vehicles" : "household"] += item.value;
  }
  return out;
}

function addTo(groups: Map<string, ValueGroup>, id: string, item: ValueItem, make: () => Partial<ValueGroup>) {
  const group = groups.get(id) ?? {
    id,
    label: "",
    value: 0,
    count: 0,
    direct: false,
    ...make(),
  };
  group.value += item.value ?? 0;
  group.count++;
  groups.set(id, group);
}

const byValue = (groups: Map<string, ValueGroup>) =>
  [...groups.values()].sort((a, b) => b.value - a.value || a.label.localeCompare(b.label));

export function groupByLocation(index: Index, items: ValueItem[], locationId: string): ValueGroup[] {
  const groups = new Map<string, ValueGroup>();
  for (const item of items) {
    const path = index.locationChain(item.locationId);
    let key: string;
    if (locationId) {
      const at = path.indexOf(locationId);
      if (at === -1) continue;
      key = path[at + 1] ?? locationId;
    } else {
      // Depth two: everything usually sits under one or two root places.
      key = path[Math.min(1, path.length - 1)] ?? "";
    }
    addTo(groups, key, item, () => ({
      label: locationId ? index.locations.get(key)!.name : index.locationPath(key),
      direct: key === locationId && !!locationId,
    }));
  }
  return byValue(groups);
}

export function groupByTag(index: Index, items: ValueItem[], tagId: string): ValueGroup[] {
  const groups = new Map<string, ValueGroup>();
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
    for (const key of keys) {
      addTo(groups, key, item, () => ({
        label: index.tags.get(key)?.name ?? "",
        color: index.tags.get(key)?.color,
        direct: key === tagId && !!tagId,
      }));
    }
  }
  return byValue(groups);
}

export const barWidth = (value: number, max: number) =>
  max > 0 && Number.isFinite(max) ? `${Math.max(0, (value / max) * 100)}%` : "0%";

export function toCsv(index: Index, items: ValueItem[], baseUrl: string): string {
  const base = baseUrl.replace(/\/+$/, "");
  const rows = [
    ["Name", "Location", "Tags", "Quantity", "Est. value", "As of", "Homebox link"],
    ...items.map(item => [
      neutralizeCsvCell(item.name),
      neutralizeCsvCell(index.locationPath(item.locationId)),
      neutralizeCsvCell(item.tagIds.map(t => index.tags.get(t)?.name ?? "").join("; ")),
      String(item.quantity),
      String(item.value ?? ""),
      neutralizeCsvCell(item.asOf),
      `${base}/item/${item.id}`,
    ]),
  ];
  return rows.map(row => row.map(cell => `"${cell.replaceAll('"', '""')}"`).join(",")).join("\r\n");
}

/** A tree flattened for a select: each node after its parent, siblings by name. */
export function treeOptions(map: Map<string, { id: string; name: string; parentId?: string | null }>) {
  const nodes = [...map.values()].sort((a, b) => a.name.localeCompare(b.name));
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
