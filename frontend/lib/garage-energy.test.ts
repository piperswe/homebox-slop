import { describe, expect, it } from "vitest";
import { energyInstants, formatEnergyDecimal } from "./garage-energy";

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

  it("writes amounts of fuel in the user's language", () => {
    expect(formatEnergyDecimal("7.84048611", "de-DE")).toBe("7,84");
  });
});
