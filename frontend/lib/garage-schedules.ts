import type { RouteLocationNormalizedLoaded } from "vue-router";
import {
  GarageDimension,
  GarageServiceConditionComparison,
  GarageServicePlanBasis,
  type GarageServiceDateRange,
  type GarageServiceDayRange,
  type GarageServiceIntervalPhase,
  type ScheduleConditionUpdate,
  type ScheduleConditionView,
  type ScheduleContextUpdate,
  type ScheduleContextView,
  type ScheduleLimitSettings,
  type MeterSummary,
  type SchedulePlanUpdate,
  type SchedulePlanView,
  type ScheduleRuleUpdate,
  type ScheduleRuleView,
} from "./api/types/data-contracts";

export const wholeItemRole = "00000000-0000-0000-0000-000000000000";

export function schedulePlanDraft(plan?: SchedulePlanView): SchedulePlanUpdate {
  return {
    name: plan?.name ?? "",
    basis: plan?.basis ?? GarageServicePlanBasis.ServicePlanPreventive,
    enabled: plan?.enabled ?? true,
    severeDuty: plan?.severeDuty ?? false,
    from: plan?.from ?? "",
    through: plan?.through ?? "",
    expectedRevision: plan?.revision ?? 0,
    requestKey: crypto.randomUUID(),
  };
}

export function scheduleLimitDraft(variant: string, value?: ScheduleLimitSettings): ScheduleLimitSettings {
  return {
    months: 0,
    days: 0,
    leadDays: 0,
    amount: "",
    unit: "",
    leadUsage: "",
    dimension: GarageDimension.Distance,
    baselineLifetime: "",
    sourceMonths: 0,
    sourceDays: 0,
    sourceAmount: "",
    sourceUnit: "",
    ...value,
    variant,
  };
}

/** A baseline reading and lifetime belong to the previous meter, not its replacement. */
export function changeScheduleLimitMeter(limit: ScheduleLimitSettings, meter?: MeterSummary) {
  limit.baselineReadingId = undefined;
  limit.baselineLifetime = "";
  if (!meter || meter.dimension !== limit.dimension || meter.displayUnit !== limit.unit) {
    limit.amount = limit.leadUsage = limit.sourceAmount = limit.sourceUnit = "";
  }
  if (meter) {
    limit.meterId = meter.id;
    limit.dimension = meter.dimension;
    limit.unit = meter.displayUnit;
  } else {
    limit.meterId = undefined;
    limit.unit = "";
  }
}

export function scheduleRuleDraft(rule?: ScheduleRuleView): ScheduleRuleUpdate {
  return {
    name: rule?.name ?? "",
    mode: rule?.mode ?? "rolling",
    confirmed: rule?.confirmed ?? false,
    target: rule ? { ...rule.target } : { roleId: wholeItemRole, operation: "", effect: "" },
    operationRevision: rule?.operationRevision ?? 1,
    sourceName: rule?.sourceName ?? "",
    sourceReference: rule?.sourceReference ?? "",
    effectiveFrom: rule?.effectiveFrom ?? "",
    eligibleFrom: rule?.eligibleFrom ?? "",
    baseline: { earliest: rule?.baseline?.earliest ?? "", latest: rule?.baseline?.latest ?? "" },
    baselineOrder: rule?.baselineOrder ?? 0,
    baselinePhase: rule?.baselinePhase ?? ("" as GarageServiceIntervalPhase),
    fixedEarlyDays: rule?.fixedEarlyDays ?? 0,
    fixedEarlyUsage: rule?.fixedEarlyUsage ?? "",
    conditionSignal: rule?.conditionSignal ?? "",
    conditionComparison: rule?.conditionComparison || GarageServiceConditionComparison.ServiceConditionIndicator,
    conditionThreshold: rule?.conditionThreshold ?? "",
    conditionUnit: rule?.conditionUnit ?? "",
    taskDays: rule?.taskDays ?? 0,
    ridingOnly: rule?.ridingOnly ?? false,
    retired: rule?.retired ?? false,
    limits: rule?.limits?.length
      ? rule.limits.map(limit => scheduleLimitDraft(limit.variant, limit))
      : [scheduleLimitDraft("subsequent")],
    expectedRevision: rule?.revision ?? 0,
    requestKey: crypto.randomUUID(),
  };
}

function dateInput(day: Date | string | undefined): string {
  return day instanceof Date ? day.toISOString().slice(0, 10) : (day ?? "").slice(0, 10);
}

export function validScheduleInteger(value: number, minimum: number, maximum: number): boolean {
  return Number.isSafeInteger(value) && value >= minimum && value <= maximum;
}

export const initialScheduleLimit = (variant: string) => variant === "initial" || variant === "severe_initial";

export type ScheduleContextDraft = Omit<ScheduleContextUpdate, "date"> & { date: string };
export type ScheduleConditionDraft = Omit<ScheduleConditionUpdate, "date"> & { date: string };

export function scheduleContextDraft(
  today: string,
  timeZone: string,
  event?: ScheduleContextView
): ScheduleContextDraft {
  return {
    kind: event?.kind ?? "track",
    name: event?.name ?? "",
    finishDate: event?.finishDate ?? "",
    timeZone: event?.timeZone ?? timeZone,
    repeatMonths: event?.repeatMonths ?? 0,
    repeatDays: event?.repeatDays ?? 0,
    seriesId: event?.seriesId,
    seriesDate: event?.seriesDate ?? "",
    occurrence: event?.occurrence ?? 1,
    cancelled: event?.cancelled ?? false,
    sessionCount: event?.sessionCount ?? 0,
    sessionsOpened: event?.sessionsOpened ?? 0,
    sessionsClosed: event?.sessionsClosed ?? 0,
    distance: event?.distance ?? "",
    distanceUnit: event?.distanceUnit ?? "",
    duration: event?.duration ?? "",
    durationUnit: event?.durationUnit ?? "",
    date: dateInput(event?.date) || today,
    expectedRevision: event?.revision ?? 0,
    requestKey: crypto.randomUUID(),
  };
}

export function scheduleConditionDraft(today: string, report?: ScheduleConditionView): ScheduleConditionDraft {
  return {
    signal: report?.signal ?? "",
    value: report?.value ?? "",
    unit: report?.unit ?? "",
    method: report?.method ?? "",
    source: report?.source ?? "",
    order: report?.order ?? 0,
    indicatedDue: report?.indicatedDue ?? false,
    afterService: report?.afterService ?? false,
    verified: report?.verified ?? false,
    roleId: report?.roleId,
    visitId: report?.visitId,
    date: dateInput(report?.date) || today,
    expectedRevision: report?.revision ?? 0,
    requestKey: crypto.randomUUID(),
  };
}

export function serviceDateRange(range: GarageServiceDateRange | null | undefined): string {
  if (!range?.earliest) return "";
  return range.earliest === range.latest ? range.latest : `${range.earliest} – ${range.latest}`;
}

export function serviceDayRange(range: GarageServiceDayRange): string {
  return range.minimum === range.maximum ? `${range.minimum}` : `${range.minimum} – ${range.maximum}`;
}

export function maintenanceRecordLocation(
  itemId: string,
  kind: "appointment" | "visit",
  id: string,
  route: Pick<RouteLocationNormalizedLoaded, "path" | "query" | "hash">
) {
  const itemPath = `/item/${itemId}`;
  const path = route.path === itemPath && route.query.tab === "service" ? itemPath : itemPath + "/maintenance";
  if (route.path !== path) return { path, query: { [kind]: id } };
  const query = { ...route.query };
  delete query.appointment;
  delete query.visit;
  query[kind] = id;
  return { path, query, hash: route.hash };
}
