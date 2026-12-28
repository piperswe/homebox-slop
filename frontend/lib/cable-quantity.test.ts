import { expect, it } from "vitest";
import { formatCableQuantity } from "./cable-quantity";

it.each([
  [240_000, "mW", "en", "240", "W"],
  [40_000_000_000, "bit/s", "en", "40", "Gbit/s"],
  [1_234_567_890, "bit/s", "en", "1.23456789", "Gbit/s"],
  [3_300, "mV", "en", "3.3", "V"],
  [3_300, "mV", "nb-NO", "3,3", "V"],
  [500, "mA", "en", "500", "mA"],
  [59_940, "mHz", "en", "59.94", "Hz"],
  [0, "mm", "en", "0", "mm"],
  [123, "custom", "en", "123", "custom"],
])("formats %s %s in %s as %s %s", (value, unit, locale, display, displayUnit) => {
  expect(formatCableQuantity(value, unit, locale)).toEqual({ values: [display], unit: displayUnit });
});

it("uses the same scale for both ends of a range", () => {
  expect(formatCableQuantity([500, 5_000], "mV", "en")).toEqual({ values: ["0.5", "5"], unit: "V" });
});
