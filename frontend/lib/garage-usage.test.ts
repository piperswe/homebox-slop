import { describe, expect, it } from "vitest";
import { inputUsageDecimal, nextUsagePoints, usageDate, usageDecimal, usageForecastDecimal } from "./garage-usage";
import { isGarageRequest } from "./offline/garage";

describe("usage display and entry", () => {
  it("formats exact decimal strings without converting to a JS number", () => {
    expect(usageDecimal("999999999999.123456789", "en-US")).toBe("999,999,999,999.123456789");
    expect(usageDecimal("00025", "en-US")).toBe("00025");
    expect(usageDecimal("16093.44", "de-DE")).toBe("16.093,44");
    expect(inputUsageDecimal(" 00025,010 ", "de-DE")).toBe("00025.010");
    expect(inputUsageDecimal("٢٥٫٥", "ar-EG")).toBe("25.5");
    expect(usageDate("2024-02-29", "en-US")).toBe("Feb 29, 2024");
  });

  it("rounds forecasts at the display unit's precision with localized separators", () => {
    expect(usageForecastDecimal("12345.8888888889", "mi", "en-US")).toBe("12,346");
    expect(usageForecastDecimal("6789.2222222222", "km", "de-DE")).toBe("6.789");
    expect(usageForecastDecimal("12345.6788888889", "gal_us", "ar-EG")).toBe("١٢٬٣٤٥٫٦٨");
    expect(usageForecastDecimal("999.995", "h", "en-US")).toBe("1,000");
    expect(usageForecastDecimal("9007199254740993.50", "cycles", "en-US")).toBe("9,007,199,254,740,994");
    expect(usageForecastDecimal("7.001", "L", "de-DE")).toBe("7");
    expect(usageForecastDecimal("7.498", "min", "en-US")).toBe("7");
    expect(usageDecimal("12345.8888888889", "en-US")).toBe("12,345.8888888889");
  });

  it("continues local same-day order and starts trip periods at the previous boundary", () => {
    expect(nextUsagePoints("2026-12-25", { date: "2026-12-25", order: 7 }, true)).toEqual({
      at: { date: "2026-12-25", order: 8 },
      tripStart: { date: "2026-12-25", order: 7 },
    });
    expect(nextUsagePoints("2026-12-26", { date: "2026-12-25", order: 7 }, false).at.order).toBe(1);
  });

  it("keeps all Garage usage paths out of shared offline caches", () => {
    for (const path of [
      "/api/v1/entities/example/meters",
      "/sub/api/v1/entities/example/meters/id/readings/id/corrections",
    ]) {
      expect(isGarageRequest({ url: new URL("https://homebox.example" + path) })).toBe(true);
    }
    expect(isGarageRequest({ url: new URL("https://homebox.example/api/v1/entities/example") })).toBe(false);
  });
});
