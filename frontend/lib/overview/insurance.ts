import type { CoverageItem } from "../api/types/data-contracts";
import { knownAmount } from "../money";
import { knownSum } from "../value/sum";
import { compareNames } from "../list-controls";

export type InsuranceFilters = {
  tab: "all" | "insured" | "uninsured";
  q: string;
  sort: "desc" | "asc" | "name";
};

/** What an item is worth, or null when that is not known. */
export const coverageValue = (item: CoverageItem) => knownAmount(item.value, item.valueKnown);

export function insuranceSummary(items: CoverageItem[]) {
  const total = (list: CoverageItem[]) => knownSum(list.map(coverageValue));
  const insured = items.filter(item => item.insured);
  const uninsured = items.filter(item => !item.insured);
  return {
    // Added from the items, so that it equals the total on Home and Value.
    totalValue: total(items),
    insuredCount: insured.length,
    insuredValue: total(insured),
    uninsuredCount: uninsured.length,
    uninsuredValue: total(uninsured),
    // Floored, so that one uninsured item never reads as 100%.
    percentInsured: items.length > 0 ? Math.floor((insured.length * 100) / items.length) : 0,
  };
}

export function filterInsurance(
  items: CoverageItem[],
  { tab, q, sort }: InsuranceFilters,
  locationPath: (id: string | null | undefined) => string
): CoverageItem[] {
  const query = q.trim().toLocaleLowerCase();
  const byName = (a: CoverageItem, b: CoverageItem) => compareNames(a.name, b.name);
  return items
    .filter(item => tab === "all" || item.insured === (tab === "insured"))
    .filter(item => `${item.name} ${locationPath(item.locationId)}`.toLocaleLowerCase().includes(query))
    .sort((a, b) => {
      if (sort === "name") return byName(a, b);
      return (sort === "desc" ? b.value - a.value : a.value - b.value) || byName(a, b);
    });
}
