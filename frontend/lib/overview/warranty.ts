import type { CoverageItem, GarageWarrantyOverview } from "../api/types/data-contracts";
import { dateOrEmpty, daysBetween } from "./dates";
import { compareNames } from "../list-controls";

/** From this many days before it on, the end of a warranty is worth a warning. */
export const WARRANTY_WARNING_DAYS = 30;

export const WARRANTY_KINDS = ["expiring", "active", "lifetime", "expired"] as const;
export type WarrantyKind = (typeof WARRANTY_KINDS)[number];

export type WarrantyStatus = { kind: WarrantyKind; days: number | null };
export type WarrantyRow = WarrantyStatus & { item: CoverageItem; expires: string };

/** A warranty is valid through its expiry date. Null means no warranty. */
export function warrantyStatus(item: CoverageItem, today: string, windowDays: number): WarrantyStatus | null {
  if (item.lifetimeWarranty) return { kind: "lifetime", days: null };
  const days = daysBetween(today, dateOrEmpty(item.warrantyExpires));
  if (days === null) return null;
  if (days < 0) return { kind: "expired", days };
  return { kind: days <= windowDays ? "expiring" : "active", days };
}

export function groupWarranties(
  items: CoverageItem[],
  today: string,
  windowDays: number
): Record<WarrantyKind, WarrantyRow[]> {
  const groups: Record<WarrantyKind, WarrantyRow[]> = { expiring: [], active: [], lifetime: [], expired: [] };
  for (const item of items) {
    const status = warrantyStatus(item, today, windowDays);
    if (status) groups[status.kind].push({ ...status, item, expires: dateOrEmpty(item.warrantyExpires) });
  }

  const byName = (a: WarrantyRow, b: WarrantyRow) => compareNames(a.item.name, b.item.name);
  const soonest = (a: WarrantyRow, b: WarrantyRow) => a.days! - b.days! || byName(a, b);
  groups.expiring.sort(soonest);
  groups.active.sort(soonest);
  groups.lifetime.sort(byName);
  groups.expired.sort((a, b) => b.days! - a.days! || byName(a, b));
  return groups;
}

export type OverviewWarrantyKind = WarrantyKind | "uncertain" | "future";
export type OverviewWarrantyRow = {
  id: string;
  name: string;
  detail?: string;
  href?: string;
  kind: OverviewWarrantyKind;
  days: number | null;
  expires: string;
  /** A term from the Garage, which can also end by mileage or hours, on a day that nobody knows. */
  term?: boolean;
};

/** Whether a warranty that is in force ends within the days that are worth a warning. */
export const endsSoon = ({ kind, days }: Pick<OverviewWarrantyRow, "kind" | "days">) =>
  (kind === "expiring" || kind === "active") && days !== null && days >= 0 && days <= WARRANTY_WARNING_DAYS;

export function groupOverviewWarranties(
  items: CoverageItem[],
  structured: GarageWarrantyOverview | null,
  today: string,
  windowDays: number
): Record<OverviewWarrantyKind, OverviewWarrantyRow[]> {
  const enrolled = new Set(structured?.warranties.filter(row => row.legacyLinked).map(row => row.itemId));
  const legacy = groupWarranties(
    items.filter(item => !enrolled.has(item.id)),
    today,
    windowDays
  );
  const groups: Record<OverviewWarrantyKind, OverviewWarrantyRow[]> = {
    expiring: [],
    active: [],
    lifetime: [],
    expired: [],
    uncertain: [],
    future: [],
  };
  for (const kind of WARRANTY_KINDS) {
    groups[kind] = legacy[kind].map(({ item, expires, days }) => ({
      id: item.id,
      name: item.name,
      href: `/item/${item.id}?tab=ownership&section=warranty`,
      kind,
      expires,
      days,
    }));
  }
  if (!structured) return groups;
  for (const row of structured.warranties) {
    const days = daysBetween(structured.today, row.expiresOn);
    let kind: OverviewWarrantyKind;
    switch (row.state) {
      case "active":
        kind = days !== null && days <= windowDays ? "expiring" : "active";
        break;
      case "expired":
      case "lifetime":
      case "future":
        kind = row.state;
        break;
      default:
        kind = "uncertain";
    }
    groups[kind].push({
      id: row.id,
      name: row.itemName,
      detail: row.name,
      href: `/item/${row.itemId}#garage-ownership`,
      kind,
      days,
      expires: row.expiresOn,
      term: true,
    });
  }
  const compareName = (a: OverviewWarrantyRow, b: OverviewWarrantyRow) => compareNames(a.name, b.name);
  const byExpiry = (a: OverviewWarrantyRow, b: OverviewWarrantyRow) =>
    (a.days ?? Infinity) - (b.days ?? Infinity) || compareName(a, b);
  for (const kind of ["expiring", "active"] as const) groups[kind].sort(byExpiry);
  groups.expired.sort((a, b) => (b.days ?? -Infinity) - (a.days ?? -Infinity) || compareName(a, b));
  for (const kind of ["lifetime", "uncertain", "future"] as const) groups[kind].sort(compareName);
  return groups;
}
