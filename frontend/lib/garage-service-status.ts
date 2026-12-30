import {
  GarageScheduleState,
  type GarageServicePlanProgress,
  type GarageServiceUpcomingGroup,
  type SchedulePlanView,
} from "./api/types/data-contracts";

/** How many services that are due are listed before the full list is opened. */
export const shownServices = 5;

const urgency: Partial<Record<GarageScheduleState, number>> = {
  [GarageScheduleState.ScheduleOverdue]: 3,
  [GarageScheduleState.ScheduleDue]: 2,
  [GarageScheduleState.ScheduleDueSoon]: 1,
};

/** Names a row of the status list. It stays the same when an occurrence is skipped or done. */
export function serviceStatusKey({ occurrence }: Pick<GarageServicePlanProgress, "occurrence">): string {
  return `${occurrence.revisionId}/${occurrence.contextId}/${occurrence.session}`;
}

export type ServiceReview = { reasons: string[]; statuses: GarageServicePlanProgress[] };

export type ServiceStatusGroups = {
  /** Overdue, due and due soon, the most urgent first. */
  attention: GarageServicePlanProgress[];
  counts: { overdue: number; due: number; dueSoon: number };
  /** Services that HomeBox cannot place in time, together when they miss the same thing. */
  reviews: ServiceReview[];
  reviewCount: number;
  later: GarageServicePlanProgress[];
  /** Snoozed, skipped, paused, done or waiting: nothing to do for these. */
  inactive: GarageServicePlanProgress[];
};

/**
 * Sorts services by what they ask for. Whether one still asks for something is what the
 * server says in `upcoming`: it leaves out what is done or paused, and names the decisions.
 */
export function groupServiceStatuses(
  statuses: GarageServicePlanProgress[],
  upcoming: GarageServiceUpcomingGroup[]
): ServiceStatusGroups {
  const place = new Map(
    upcoming
      .flatMap(group => group.reasons)
      .filter(reason => !reason.decision)
      .map((reason, index) => [JSON.stringify(reason.occurrence), index])
  );
  const placeOf = (status: GarageServicePlanProgress) => place.get(JSON.stringify(status.occurrence));
  // Services of the same work share a group, so its place says little about each of them.
  const dueOf = (status: GarageServicePlanProgress) =>
    status.window?.latest || status.calendar?.due?.earliest || "9999-12-31";
  const active = statuses
    .filter(status => placeOf(status) !== undefined)
    .sort(
      (a, b) =>
        (urgency[b.state] ?? 0) - (urgency[a.state] ?? 0) ||
        dueOf(a).localeCompare(dueOf(b)) ||
        placeOf(a)! - placeOf(b)!
    );
  const count = (state: GarageScheduleState) => active.filter(status => status.state === state).length;

  const reviews = new Map<string, ServiceReview>();
  const needReview = active.filter(status => status.state === GarageScheduleState.ScheduleReview);
  for (const status of needReview) {
    const reasons = [...new Set(status.reasons ?? [])].sort();
    const key = reasons.join();
    const review = reviews.get(key) ?? { reasons, statuses: [] };
    review.statuses.push(status);
    reviews.set(key, review);
  }
  return {
    attention: active.filter(status => urgency[status.state]),
    counts: {
      overdue: count(GarageScheduleState.ScheduleOverdue),
      due: count(GarageScheduleState.ScheduleDue),
      dueSoon: count(GarageScheduleState.ScheduleDueSoon),
    },
    reviews: [...reviews.values()].sort((a, b) => b.statuses.length - a.statuses.length),
    reviewCount: needReview.length,
    later: active.filter(status => !urgency[status.state] && status.state !== GarageScheduleState.ScheduleReview),
    inactive: statuses.filter(status => placeOf(status) === undefined),
  };
}

/**
 * A label for each plan that no other plan of the vehicle has. Plans of the same name
 * also get the `facts` that differ between them, and a free number where none does.
 */
export function schedulePlanLabels(
  plans: SchedulePlanView[],
  facts: (plan: SchedulePlanView) => string[],
  name = (plan: SchedulePlanView) => plan.name
): Record<string, string> {
  const wanted = new Map<string, string>();
  for (const first of new Set(plans.map(name))) {
    const group = plans.filter(plan => name(plan) === first);
    const known = group.map(facts);
    const differs = (index: number) => new Set(known.map(values => values[index])).size > 1;
    const full = known.map(values => [first, ...values.filter((value, index) => value && differs(index))].join(" · "));
    group.forEach((plan, index) => wanted.set(plan.id, full[index]!));
  }
  const all = [...wanted.values()];
  const used = new Set(all);
  const labels: Record<string, string> = {};
  for (const [id, label] of wanted) {
    let unique = label;
    if (all.filter(other => other === label).length > 1)
      for (let number = 1; used.has(unique); number++) unique = `${label} (${number})`;
    used.add(unique);
    labels[id] = unique;
  }
  return labels;
}
