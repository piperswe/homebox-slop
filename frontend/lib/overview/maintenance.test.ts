import { expect, test } from "vitest";
import { oldCost, maintenanceUrgency, urgencyCounts } from "./maintenance";

const today = "2026-12-24";
const entry = (completedDate: string, scheduledDate: string) => ({ completedDate, scheduledDate });

test.each([
  [entry("", "2026-12-23"), "overdue"],
  [entry("", "2026-12-24"), "upcoming"],
  [entry("", "2027-01-01"), "upcoming"],
  [entry("2026-12-01", "2026-11-01"), "completed"],
  [entry("2027-01-01", ""), "unscheduled"],
  [entry("0001-01-01", "2026-12-23"), "overdue"],
  [entry("0999-06-01", ""), "completed"],
  [entry("0099-12-31", ""), "unscheduled"],
  [entry("", ""), "unscheduled"],
  [entry("", "0001-01-01"), "unscheduled"],
])("%o is %s", (value, expected) => {
  expect(maintenanceUrgency(value, today)).toBe(expected);
});

test("urgencyCounts tallies every class", () => {
  expect(urgencyCounts([entry("", "2026-01-01"), entry("", "2026-01-02"), entry(today, "")], today)).toEqual({
    completed: 1,
    overdue: 2,
    upcoming: 0,
    unscheduled: 0,
  });
});

test("uses server status and collection date instead of the browser day", () => {
  expect(
    maintenanceUrgency({ completedDate: "2026-12-25", effectiveStatus: "completed", today: "2026-12-25" }, today)
  ).toBe("completed");
  expect(
    maintenanceUrgency(
      { completedDate: today, scheduledDate: "2026-12-23", effectiveStatus: "scheduled", today: "2026-12-23" },
      today
    )
  ).toBe("upcoming");
});

test("uses the browser date east of UTC when the collection calendar is disabled", () => {
  const entry = { completedDate: "2026-12-26", scheduledDate: "2026-12-24", effectiveStatus: "scheduled", today: "" };
  expect(maintenanceUrgency(entry, "2026-12-26")).toBe("completed");
  expect(urgencyCounts([entry], "2026-12-26")).toEqual({ completed: 1, overdue: 0, upcoming: 0, unscheduled: 0 });
});

test("tells what becomes of an old amount", () => {
  const unsure = { cost: "60", legacyCostEligible: false, countsAsSpend: false };
  const known = { cost: "60", legacyCostEligible: true, countsAsSpend: true };
  expect(oldCost(unsure)).toBe("unsure");
  expect(oldCost(known)).toBe("counted");
  // Its completion date was cleared, so the server does not count it any more.
  expect(oldCost({ ...known, countsAsSpend: false })).toBe("later");
  expect(oldCost({ ...unsure, actualCost: 0, countsAsSpend: true })).toBe("replaced");
  expect(oldCost({ ...unsure, appointmentId: "a" })).toBe("replaced");
  expect(oldCost({ ...known, serviceVisitId: "v" })).toBeNull();
  expect(oldCost({ ...unsure, cost: "0" })).toBeNull();
});
