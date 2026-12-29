import { describe, expect, test } from "vitest";
import {
  convertedPriceExponent,
  historicalBounds,
  minorUnits,
  searchServiceOperations,
  decimalAmount,
  formattedServiceAmount,
  newServiceLineDraft,
  serviceLinePayloads,
} from "./garage-service";
import { formatGarageInventoryAmount } from "./garage-ownership";
import { isGarageRequest } from "./offline/garage";

describe("Garage service values", () => {
  test("keeps unknown amounts distinct from zero and respects minor units", () => {
    expect(minorUnits("", 2)).toBeNull();
    expect(minorUnits("0", 2)).toBe(0);
    expect(minorUnits("295", 2)).toBe(29500);
    expect(minorUnits("-8.25", 2)).toBe(-825);
    expect(minorUnits("123", 0)).toBe(123);
    expect(minorUnits("1.023", 3)).toBe(1023);
    expect(() => minorUnits("123.4", 0)).toThrow();
    expect(decimalAmount(1023, 3)).toBe("1.023");
  });

  test.each([0, 4])("round-trips a saved conversion when the collection now uses %i decimal places", current => {
    const converted = { currency: "USD", currencyExponent: 2, amountMinor: 19025 };
    const existing = { currency: "CAD", converted };
    const exponent = convertedPriceExponent("cad", "usd", current, existing);
    const decimal = decimalAmount(converted.amountMinor, converted.currencyExponent);
    expect(exponent).toBe(2);
    expect(decimal).toBe("190.25");
    expect(minorUnits(decimal, exponent)).toBe(converted.amountMinor);
    expect(convertedPriceExponent("eur", "usd", current, existing)).toBe(current);
    expect(convertedPriceExponent("cad", "gbp", current, existing)).toBe(current);
    expect(convertedPriceExponent("cad", "usd", current, { currency: "CAD" })).toBe(current);
  });

  test("uses bounds without selecting a day for partial evidence", () => {
    expect(historicalBounds("unknown", "", "")).toEqual({});
    expect(historicalBounds("year", "2023", "")).toEqual({ dateFrom: "2023-01-01", dateTo: "2023-12-31" });
    expect(historicalBounds("month", "2024-02", "")).toEqual({ dateFrom: "2024-02-01", dateTo: "2024-02-29" });
    expect(historicalBounds("month", "0100-02", "")).toEqual({ dateFrom: "0100-02-01", dateTo: "0100-02-28" });
    expect(() => historicalBounds("month", "2024-13", "")).toThrow();
    expect(() => historicalBounds("year", "0099", "")).toThrow();
    expect(() => historicalBounds("day", "2023-02-29", "")).toThrow();
    expect(() => historicalBounds("range", "2024-02-02", "2024-02-02")).toThrow();
    expect(() => historicalBounds("range", "2024-02-02", "2024-02-01")).toThrow();
  });

  test("formats prices at stored precision and keeps a custom currency code visible", () => {
    expect(formattedServiceAmount(82510, 3, "usd", "en@pirate")).toBe("$82.510");
    expect(() => minorUnits("1", 9)).toThrow();
    expect(formattedServiceAmount(82510, 3, "usd", "en-US")).toBe("$82.510");
    expect(formattedServiceAmount(82510, 3, "slsh", "de-DE")).toBe("82,510 SLSH");
  });
});

test.each([
  "/api/v1/maintenance",
  "/api/v1/entities/item/maintenance",
  "/api/v1/entities/item/service-history",
  "/api/v1/entities/item/visits/record",
  "/api/v1/entities/item/historical-services/record",
  "/api/v1/entities/item/equipment-roles",
  "/api/v1/entities/item/service-operations/answers",
  "/api/v1/garage/service-invoices/record",
  "/api/v1/garage/ownership-costs/csv",
  "/api/v1/entities/item/ownership-costs",
  "/api/v1/entities/item/buyer-history/preview",
  "/api/v1/entities/item/attachments/receipt?garageEvidence=true",
])("keeps %s out of the offline cache", path => {
  expect(isGarageRequest({ url: new URL(path, "https://homebox.example") })).toBe(true);
});

test("finds accented and punctuated shop aliases and ranks exact names first", () => {
  const choices = [
    {
      key: "accessory_belt.inspect",
      label: "Inspect accessory belt",
      category: "powertrain",
      aliases: ["Poly-V belt"],
    },
    {
      key: "accessory_belt.replace",
      label: "Replace accessory belt",
      category: "powertrain",
      aliases: ["Poly-V belt", "Serpentine belt"],
    },
  ];
  expect(searchServiceOperations(choices, "PÓLY V").map(operation => operation.key)).toEqual([
    "accessory_belt.inspect",
    "accessory_belt.replace",
  ]);
  expect(searchServiceOperations(choices, "serpentine")[0]?.key).toBe("accessory_belt.replace");
  expect(searchServiceOperations(choices, "powertrain belt")).toHaveLength(2);
  expect(searchServiceOperations(choices, "brake")).toEqual([]);
});

test("formats legacy inventory prices with custom currency codes and usual ISO precision", () => {
  expect(formatGarageInventoryAmount(1234.5, "slsh", "de-DE")).toBe("1.234,50 SLSH");
  expect(formatGarageInventoryAmount(1234.5, "JPY", "en-US")).toBe("¥1,235");
  expect(formatGarageInventoryAmount(12.5, "USD", "en-US")).toBe("$12.50");
  expect(formatGarageInventoryAmount(0.25, "iqd", "en-US", 3)).toBe("IQD\u00a00.250");
  expect(formatGarageInventoryAmount(0.25, "slsh", "en-US", 3)).toBe("0.250 SLSH");
  // The mean of 10.30, 10, 10 and 10 is a little less than 10.075 in binary.
  expect(formatGarageInventoryAmount(40.3 / 4, "USD", "en-US", 2)).toBe("$10.08");
  expect(formatGarageInventoryAmount(1e22, "USD", "en-US", 2)).toBe("$10,000,000,000,000,000,000,000.00");
});

test("normalizes localized numeric service answers and prices without altering text or precision", () => {
  expect(minorUnits("12,5", 2, "de-DE")).toBe(1250);
  expect(minorUnits("٢٥٫٥", 2, "ar-EG")).toBe(2550);
  expect(minorUnits("12.50", 2, "de-DE")).toBe(1250);
  expect(() => minorUnits("12,5", 2, "en-US")).toThrow();
  expect(() => minorUnits("1.234,50", 2, "de-DE")).toThrow();
  const line = newServiceLineDraft();
  line.definition = {
    key: "fixture",
    label: "Fixture",
    revision: 1,
    component: "engine",
    effect: "inspect",
    action: "inspect",
    category: "maintenance",
    fields: [
      { id: "reading", label: "Measurement", type: "number" },
      { id: "description", label: "Description", type: "text" },
    ],
  };
  line.answers = { reading: { value: "12,500", unit: "mm" }, description: { value: "12,5 is the marking" } };
  line.amount = "50,25";
  line.stock = [{ itemId: "stock-item", quantity: "0,25", existingPurchase: false }];
  const payload = serviceLinePayloads([line], 2, "Missing", undefined, "de-DE")[0]!;
  expect(payload.answers.reading).toEqual({ value: "12.500", unit: "mm" });
  expect(payload.answers.description?.value).toBe("12,5 is the marking");
  expect(payload.amountMinor).toBe(5025);
  expect(payload.stock?.[0]?.quantity).toBe("0.25");
});
