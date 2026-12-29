import { afterEach, describe, expect, it } from "vitest";
import { currencyDecimals, formatMinorMoney, formatMoney, knownAmount, minorToDecimal, NO_AMOUNT } from "./money";

afterEach(() => {
  for (const code of Object.keys(currencyDecimals)) Reflect.deleteProperty(currencyDecimals, code);
});

describe("formatMoney", () => {
  it.each([null, undefined, "", NaN, "n/a"])("writes a dash for %s, which is not an amount", value =>
    expect(formatMoney(value, "USD", "en-US")).toBe(NO_AMOUNT)
  );

  it("writes a known zero as an amount", () => {
    expect(formatMoney(0, "USD", "en-US")).toBe("$0.00");
    expect(formatMoney("0", "USD", "en-US")).toBe("$0.00");
  });

  it.each([
    [1234.5, "usd", "en-US", "$1,234.50"],
    [1234.5, "EUR", "de", "1.234,50\u00a0€"],
    [1234.5, "USD", "en@pirate", "$1,234.50"],
    // No decimals, whether or not the server has said so.
    [1234.5, "JPY", "en-US", "¥1,235"],
    ["1234", "JPY", "de", "1.234\u00a0¥"],
    [1.5, "KWD", "en-US", "KWD\u00a01.500"],
    // Not a code that Intl accepts as a currency.
    [1234.5, "slsh", "de-DE", "1.234,50 SLSH"],
    [12.5, "", "en-US", "12.50"],
    [-3, "USD", "en-US", "-$3.00"],
    [1e22, "USD", "en-US", "$10,000,000,000,000,000,000,000.00"],
  ])("writes %s %s in %s", (value, currency, locale, text) => expect(formatMoney(value, currency, locale)).toBe(text));

  it("follows the server's registry, and the decimals a record was stored with before that", () => {
    currencyDecimals.IQD = 0;
    currencyDecimals.BTC = 8;
    expect(formatMoney(0.25, "iqd", "en-US")).toBe("IQD\u00a00");
    expect(formatMoney(0.25, "iqd", "en-US", 3)).toBe("IQD\u00a00.250");
    expect(formatMoney(0.00000001, "BTC", "en-US")).toBe("BTC\u00a00.00000001");
    // The mean of 10.30, 10, 10 and 10 is a little less than 10.075 in binary.
    expect(formatMoney(40.3 / 4, "USD", "en-US", 2)).toBe("$10.08");
  });

  it("keeps every digit of an exact decimal", () => {
    expect(formatMoney("9007199254740993.001", "EUR", "en-US")).toBe("€9,007,199,254,740,993.001");
    expect(formatMoney("1234.56781234", "KWD", "de-DE")).toBe("1.234,56781234\u00a0KWD");
    expect(formatMoney("-0.50", "USD", "en-US")).toBe("-$0.50");
    expect(formatMoney("3.5", "USD", "en-US")).toBe("$3.50");
    expect(formatMoney("12.5", "EGP", "ar-EG")).toContain("١٢٫٥٠");
    expect(formatMoney("1." + "7".repeat(101), "EUR", "de-DE")).toBe("1," + "7".repeat(101) + "\u00a0€");
    // Go writes a very small number this way.
    expect(formatMoney("1e-7", "USD", "en-US")).toBe("$0.00");
  });
});

it("writes minor units without rounding them", () => {
  expect(minorToDecimal(51, 0)).toBe("51");
  expect(minorToDecimal(123, 2)).toBe("1.23");
  expect(minorToDecimal(-5, 3)).toBe("-0.005");
  expect(minorToDecimal(1, 18)).toBe("0.000000000000000001");
  expect(formatMinorMoney(82510, 3, "usd", "en-US")).toBe("$82.510");
  expect(formatMinorMoney(82510, 3, "slsh", "de-DE")).toBe("82,510 SLSH");
  expect(formatMinorMoney(1500, 0, "JPY", "en-US")).toBe("¥1,500");
  expect(formatMinorMoney(null, 2, "USD", "en-US")).toBe(NO_AMOUNT);
});

it("tells a price of 0 from one that was not recorded", () => {
  expect(knownAmount(0, true)).toBe(0);
  expect(knownAmount(0, false)).toBeNull();
  // A response cached from an older version does not say.
  expect(knownAmount(0, undefined)).toBeNull();
  expect(knownAmount(5, undefined)).toBe(5);
});
