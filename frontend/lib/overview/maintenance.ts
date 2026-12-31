import { dateOrEmpty } from "./dates";

export type Urgency = "completed" | "overdue" | "upcoming" | "unscheduled";

type Dated = {
  completedDate?: Date | string | null;
  scheduledDate?: Date | string | null;
  effectiveStatus?: string;
  today?: string;
};

export function maintenanceUrgency(entry: Dated, today: string): Urgency {
  const cutoff = entry.today || today;
  const completed = dateOrEmpty(entry.completedDate);
  if (entry.today && entry.effectiveStatus ? entry.effectiveStatus === "completed" : completed && completed <= cutoff)
    return "completed";
  const scheduled = dateOrEmpty(entry.scheduledDate);
  if (!scheduled) return "unscheduled";
  return scheduled < cutoff ? "overdue" : "upcoming";
}

export function urgencyCounts(entries: Dated[], today: string): Record<Urgency, number> {
  const counts: Record<Urgency, number> = { completed: 0, overdue: 0, upcoming: 0, unscheduled: 0 };
  for (const entry of entries) counts[maintenanceUrgency(entry, today)]++;
  return counts;
}

/**
 * What becomes of the amount in the old cost field, from before estimates and actual costs were kept apart:
 * - counted: totals include it
 * - later: known to be spent, so it counts once the work is completed
 * - replaced: an actual cost has taken its place, also one of 0, or the service that is booked will have its own
 * - unsure: it may have been an estimate, so nothing counts it until someone enters an actual cost
 *
 * Null without such an amount, and for a recorded service, whose cost is not kept there.
 */
export type OldCost = "counted" | "later" | "replaced" | "unsure";

export const OLD_COST_LABELS: Record<OldCost, string> = {
  counted: "maintenance.modal.cost",
  later: "maintenance.modal.later_cost",
  replaced: "maintenance.modal.uncounted_cost",
  unsure: "maintenance.modal.uncounted_cost",
};

export function oldCost(entry: {
  cost: string;
  actualCost?: number | null;
  legacyCostEligible: boolean;
  countsAsSpend?: boolean;
  serviceVisitId?: string | null;
  appointmentId?: string | null;
}): OldCost | null {
  if (entry.serviceVisitId || !Number(entry.cost)) return null;
  if (entry.actualCost != null || entry.appointmentId) return "replaced";
  if (entry.countsAsSpend) return "counted";
  return entry.legacyCostEligible ? "later" : "unsure";
}
