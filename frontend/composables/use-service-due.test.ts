import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createI18n } from "vue-i18n";
import en from "~/locales/en.json";
import type { GarageServicePlanProgress } from "~/lib/api/types/data-contracts";
import { useServiceDue } from "./use-service-due";

vi.mock("vue-i18n", async original => ({
  ...(await original<typeof import("vue-i18n")>()),
  useI18n: () => i18n.global,
}));
const i18n = createI18n({ legacy: false, locale: "en", messages: { en } });
beforeEach(() => vi.stubGlobal("fmtDateRange", (from: string, to: string) => (from === to ? from : `${from}–${to}`)));
afterEach(() => void vi.unstubAllGlobals());

const dueText = (status: object) =>
  useServiceDue().dueText({ reasons: [], ...status } as unknown as GarageServicePlanProgress);
const day = (date: string) => ({ earliest: date, latest: date });
const later = { due: day("2027-02-01"), state: "upcoming" };

describe("dueText", () => {
  it("names the limit that was passed, not a date that is months away", () => {
    const usage = { state: "overdue", threshold: "5000", unit: "mi" };
    expect(dueText({ state: "overdue", calendar: later, usage: { ...usage, remaining: "-500" } })).toBe("500 mi over");
    // After a gap in the readings the server knows only the least possible use.
    expect(dueText({ state: "overdue", calendar: later, usage: { ...usage, lowerBound: true, elapsed: "5500" } })).toBe(
      "Past the 5,000 mi limit"
    );
    expect(dueText({ state: "due", calendar: later, usage: { ...usage, state: "due", lowerBound: true } })).toBe(
      "Usage limit reached"
    );
    // Without words for the limit, the reason is said before a date that did not decide.
    expect(dueText({ state: "overdue", calendar: later, reasons: ["usage_threshold_exceeded"] })).toBe(
      en.garage.schedules.reason.usage_threshold_exceeded
    );
  });

  it("says what is missing before the date of the limit that is known", () => {
    const usage = { state: "review", threshold: "5000", unit: "mi" };
    const review = { state: "review", calendar: later, usage };
    expect(dueText({ ...review, reasons: ["missing_service_reading"] })).toBe(
      en.garage.schedules.reason.missing_service_reading
    );
    expect(dueText(review)).toBe("Due 2027-02-01");
  });

  it("says between which days a service of an unclear date is due", () => {
    const calendar = { due: { earliest: "2026-12-01", latest: "2026-12-31" }, state: "review" };
    const reasons = ["within_due_date_range"];
    expect(dueText({ state: "review", calendar, reasons })).toBe(
      `Due 2026-12-01–2026-12-31 · ${en.garage.schedules.reason.within_due_date_range}`
    );
  });

  it("names both limits while neither is reached", () => {
    const usage = { state: "upcoming", threshold: "5000", unit: "mi", remaining: "1200" };
    expect(dueText({ state: "upcoming", calendar: later, usage })).toBe("Due 2027-02-01 · 1,200 mi left");
    expect(dueText({ state: "upcoming", calendar: later, usage: { ...usage, remaining: undefined } })).toBe(
      "Due 2027-02-01"
    );
  });
});
