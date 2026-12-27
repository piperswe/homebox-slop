import { expect, test } from "vitest";
import { GarageDimension, type CatalogIdentity, type MeterSummary } from "./api/types/data-contracts";
import { appendCatalogIdentities } from "./garage-catalog";
import { changeScheduleLimitMeter, scheduleLimitDraft } from "./garage-schedules";
import { changeServiceLineOperation, newServiceLineDraft } from "./garage-service";

test("operation changes discard stale stated amounts and answers but retain notes and prices", () => {
  const line = newServiceLineDraft();
  line.statedAmount = "12.50";
  line.answers.stated_amount = { value: "1250" };
  line.notes = "keep";
  line.amount = "20";
  changeServiceLineOperation(line, undefined);
  expect(line.statedAmount).toBeUndefined();
  expect(line.answers).toEqual({});
  expect(line.notes).toBe("keep");
  expect(line.amount).toBe("20");
});

test("changing a schedule meter drops its old baseline and incompatible usage interval", () => {
  const limit = scheduleLimitDraft("subsequent");
  Object.assign(limit, {
    meterId: "old",
    unit: "mi",
    amount: "100",
    months: 12,
    baselineReadingId: "old-reading",
    baselineLifetime: "1234",
  });
  changeScheduleLimitMeter(limit, {
    id: "same-unit",
    dimension: GarageDimension.Distance,
    displayUnit: "mi",
  } as MeterSummary);
  expect(limit).toMatchObject({ meterId: "same-unit", unit: "mi", amount: "100", months: 12, baselineLifetime: "" });
  expect(limit.baselineReadingId).toBeUndefined();
  changeScheduleLimitMeter(limit, {
    id: "different-unit",
    dimension: GarageDimension.Distance,
    displayUnit: "km",
  } as MeterSummary);
  expect(limit).toMatchObject({ meterId: "different-unit", unit: "km", amount: "", months: 12 });
});

test("catalog result pages append without duplicates and a first-page search replaces them", () => {
  const row = (make: string): CatalogIdentity => ({
    make,
    model: "Fixture",
    kind: "automobile",
    basis: "test",
    generation: "",
    market: "US",
    sourceUrl: "https://example.com",
    year: 2026,
  });
  const a = row("First");
  const b = row("Second");
  const previous = { identities: [a], nextOffset: 1 };
  const next = { identities: [a, b], nextOffset: 0 };
  expect(appendCatalogIdentities(previous, next, 1)).toEqual({ identities: [a, b], nextOffset: 0 });
  expect(appendCatalogIdentities(previous, { identities: [b], nextOffset: 0 }, 0)).toEqual({
    identities: [b],
    nextOffset: 0,
  });
});
