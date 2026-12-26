import { describe, expect, it } from "vitest";
import { energyInstants, formatEnergyAmount, formatEnergyDecimal } from "./garage-energy";

describe("Garage energy formatting", () => {
  it("interprets calendar inputs in the collection's time zone", () => {
    expect(energyInstants("2024-02-29T23:30", "America/Chicago")).toEqual(["2024-03-01T05:30:00Z"]);
    expect(energyInstants("2024-03-10T02:30", "America/Chicago")).toEqual([]);
    expect(energyInstants("2024-11-03T01:30", "America/Chicago")).toEqual([
      "2024-11-03T06:30:00Z",
      "2024-11-03T07:30:00Z",
    ]);
    expect(energyInstants("2025-02-29T23:30", "UTC")).toEqual([]);
  });

  it("shows explicit zero and preserves recorded currency precision", () => {
    expect(formatEnergyAmount("0.00", "usd", "en-US")).toBe("0.00 USD");
    expect(formatEnergyAmount("1234.56781234", "kwd", "de-DE")).toBe("1.234,56781234 KWD");
    expect(formatEnergyAmount("9007199254740993.001", "eur", "en-US")).toBe("9,007,199,254,740,993.001 EUR");
    expect(formatEnergyDecimal("7.84048611", "de-DE")).toBe("7,84");
  });
});
