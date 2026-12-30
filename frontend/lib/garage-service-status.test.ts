import { describe, expect, it } from "vitest";
import type {
  GarageServicePlanProgress,
  GarageServiceUpcomingGroup,
  SchedulePlanView,
} from "./api/types/data-contracts";
import { groupServiceStatuses, schedulePlanLabels, serviceStatusKey } from "./garage-service-status";

let made = 0;
const status = (ruleName: string, state: string, more: object = {}) =>
  ({
    ruleName,
    state,
    reasons: [],
    planId: "plan",
    occurrence: { revisionId: `rule-${made++}`, contextId: "", session: 0, anchorId: "a", slot: 1, phase: "" },
    ...more,
  }) as unknown as GarageServicePlanProgress;
const upcoming = (...reasons: GarageServicePlanProgress[][]) =>
  reasons.map(group => ({ reasons: structuredClone(group) }) as GarageServiceUpcomingGroup);
const names = (rows: GarageServicePlanProgress[]) => rows.map(row => row.ruleName);

describe("groupServiceStatuses", () => {
  it("lists what is overdue, then due, then due soon, and else in the order of the server", () => {
    const [soon, late, later, now, fine] = [
      status("soon", "due_soon"),
      status("late", "overdue"),
      status("later", "overdue"),
      status("now", "due"),
      status("fine", "upcoming"),
    ];
    const groups = groupServiceStatuses([soon, late, later, now, fine], upcoming([later, soon], [late], [now], [fine]));
    expect(names(groups.attention)).toEqual(["later", "late", "now", "soon"]);
    expect(groups.counts).toEqual({ overdue: 2, due: 1, dueSoon: 1 });
    expect(names(groups.later)).toEqual(["fine"]);
    expect(groups.reviewCount).toBe(0);
  });

  it("lists the longest overdue first, also when services share a group", () => {
    const due = (date: string) => ({ calendar: { due: { earliest: date, latest: date } } });
    const rows = [
      status("December", "overdue", due("2026-12-20")),
      status("October", "overdue", due("2026-10-21")),
      status("by usage", "overdue"),
      status("November", "overdue", due("2026-11-01")),
    ];
    const [december, october, usage, november] = rows as [(typeof rows)[0], ...typeof rows];
    const groups = groupServiceStatuses(rows, upcoming([december, october!], [usage!, november!]));
    expect(names(groups.attention)).toEqual(["October", "November", "December", "by usage"]);
  });

  it("does not ask for what is snoozed, skipped, paused or done", () => {
    const snoozed = status("snoozed", "overdue", { decision: { kind: "snooze" } });
    const paused = status("paused", "overdue", { suppression: "plan_paused" });
    const done = status("done", "completed");
    // The server still lists a snoozed service, with its decision, and leaves the others out.
    const groups = groupServiceStatuses([snoozed, paused, done], upcoming([snoozed]));
    expect(groups.attention).toEqual([]);
    expect(groups.counts).toEqual({ overdue: 0, due: 0, dueSoon: 0 });
    expect(names(groups.inactive)).toEqual(["snoozed", "paused", "done"]);
  });

  it("puts services together that miss the same thing, whatever the order of the reasons", () => {
    const rows = [
      status("order", "review", { reasons: ["uncertain_service_chronology"] }),
      status("both", "review", { reasons: ["missing_service_date", "missing_meter_reading"] }),
      status("both too", "review", { reasons: ["missing_meter_reading", "missing_service_date"] }),
    ];
    const { reviews, reviewCount } = groupServiceStatuses(rows, upcoming(rows));
    expect(reviewCount).toBe(3);
    expect(reviews.map(review => [review.reasons, names(review.statuses)])).toEqual([
      [
        ["missing_meter_reading", "missing_service_date"],
        ["both", "both too"],
      ],
      [["uncertain_service_chronology"], ["order"]],
    ]);
  });

  it("counts every service once", () => {
    const rows = ["overdue", "due", "due_soon", "review", "upcoming", "waiting"].map(state => status(state, state));
    const groups = groupServiceStatuses(rows, upcoming(rows.slice(0, 5)));
    const { attention, reviews, later, inactive } = groups;
    expect([...attention, ...reviews.flatMap(review => review.statuses), ...later, ...inactive]).toHaveLength(6);
  });

  it("keeps the row of a rule when its occurrence moves on", () => {
    const first = status("oil", "overdue");
    const next = { ...first, occurrence: { ...first.occurrence, slot: 2, anchorId: "b" } };
    expect(serviceStatusKey(next)).toBe(serviceStatusKey(first));
  });
});

describe("schedulePlanLabels", () => {
  const plan = (id: string, name: string, basis: string, rules = 1) =>
    ({ id, name, basis, rules: Array(rules).fill({}) }) as unknown as SchedulePlanView;
  const facts = (row: SchedulePlanView) => [row.basis, `${row.rules.length} rules`];

  it("leaves a name that is the only one as it is", () => {
    expect(schedulePlanLabels([plan("a", "Yearly", "track"), plan("b", "Winter", "track")], facts)).toEqual({
      a: "Yearly",
      b: "Winter",
    });
  });

  it("adds only what differs between plans of the same name", () => {
    const plans = [plan("a", "Yearly", "track"), plan("b", "Yearly", "track", 3), plan("c", "Winter", "track", 9)];
    expect(schedulePlanLabels(plans, facts)).toEqual({ a: "Yearly · 1 rules", b: "Yearly · 3 rules", c: "Winter" });
  });

  it("numbers plans that have nothing to tell them apart", () => {
    const plans = [plan("a", "Yearly", "track"), plan("b", "Yearly", "track"), plan("c", "Yearly", "manual")];
    expect(Object.values(schedulePlanLabels(plans, facts))).toEqual([
      "Yearly · track (1)",
      "Yearly · track (2)",
      "Yearly · manual",
    ]);
  });

  it("gives no plan the name that another one has", () => {
    const plans = [plan("a", "Weekend", "track"), plan("b", "Weekend", "track"), plan("c", "Weekend (1)", "track")];
    expect(schedulePlanLabels(plans, facts)).toEqual({ a: "Weekend (2)", b: "Weekend (3)", c: "Weekend (1)" });
  });
});
