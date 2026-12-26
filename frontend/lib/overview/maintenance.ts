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
