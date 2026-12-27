import {
  GarageServiceIntervalPhase,
  type CatalogLimit,
  type CatalogIdentityPage,
  type CatalogLimitOverride,
  type CatalogRule,
  type CatalogSelection,
  type CatalogValue,
  type ScheduleRuleView,
} from "./api/types/data-contracts";

export function normalizedCatalogLabel(value: string) {
  return value.trim().replace(/\s+/g, " ").toLowerCase();
}

export function catalogValues(values?: CatalogValue[]) {
  return values?.map(value => `${value.amount} ${value.unit}`).join(" / ") ?? "";
}

export function catalogLimitLabel(limit: CatalogLimit) {
  return [catalogValues(limit.calendar), catalogValues(limit.usage)].filter(Boolean).join(" · ");
}

export function catalogUsageValue(limit: CatalogLimit, preferredUnit: string) {
  return limit.usage?.find(value => value.unit === preferredUnit) ?? limit.usage?.[0];
}

export function catalogOverride(limit: CatalogLimit, preferredUnit: string): CatalogLimitOverride {
  const calendar = limit.calendar?.[0];
  const usage = catalogUsageValue(limit, preferredUnit);
  const count = Number(calendar?.amount || 0);
  return {
    months: calendar?.unit === "year" ? count * 12 : calendar?.unit === "month" ? count : 0,
    days: calendar?.unit === "week" ? count * 7 : calendar?.unit === "day" ? count : 0,
    amount: usage?.amount ?? "",
    unit: usage?.unit ?? "",
  };
}

export function catalogSelection(rule: CatalogRule, previous?: ScheduleRuleView): CatalogSelection {
  return {
    key: rule.key,
    ruleId: previous?.id,
    roleId: previous?.target.roleId === "00000000-0000-0000-0000-000000000000" ? undefined : previous?.target.roleId,
    expectedRevision: previous?.revision ?? 0,
    name: "",
    baseline: { earliest: "", latest: "" },
    baselinePhase: (rule.mode === "once" && !previous
      ? GarageServiceIntervalPhase.ServicePhaseInitial
      : "") as GarageServiceIntervalPhase,
    limits: (rule.limits ?? []).map(limit => ({
      variant: limit.variant,
      baselineLifetime: "",
    })),
    decisionChoice: "",
  };
}

export function appendCatalogIdentities(
  previous: CatalogIdentityPage | undefined,
  page: CatalogIdentityPage,
  offset: number
): CatalogIdentityPage {
  if (!offset || !previous) return page;
  const identities = [...previous.identities, ...page.identities];
  const seen = new Set<string>();
  return {
    ...page,
    identities: identities.filter(identity => {
      const key = JSON.stringify([
        identity.kind,
        identity.make,
        identity.model,
        identity.generation,
        identity.year,
        identity.market,
        identity.basis,
        identity.sourceUrl,
      ]);
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    }),
  };
}
