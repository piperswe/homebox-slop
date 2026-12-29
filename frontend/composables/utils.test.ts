import { describe, expect, test, afterEach, vi } from "vitest";
import { currencyDecimalsCache, fmtCurrency, fmtCurrencyAsync, maybeUrl, parseScanResult, validDate } from "./utils";

describe("maybeURL works as expected", () => {
  test("basic valid URL case", () => {
    const result = maybeUrl("https://example.com");
    expect(result.isUrl).toBe(true);
    expect(result.url).toBe("https://example.com");
    expect(result.text).toBe("https://example.com");
  });

  test("special URL syntax", () => {
    const result = maybeUrl("[My Text](http://example.com)");
    expect(result.isUrl).toBe(true);
    expect(result.url).toBe("http://example.com");
    expect(result.text).toBe("My Text");
  });

  test("not a url", () => {
    const result = maybeUrl("not a url");
    expect(result.isUrl).toBe(false);
    expect(result.url).toBe("");
    expect(result.text).toBe("");
  });

  test("malformed special syntax", () => {
    const result = maybeUrl("[My Text(http://example.com)");
    expect(result.isUrl).toBe(false);
    expect(result.url).toBe("");
    expect(result.text).toBe("");
  });

  test("javascript scheme in special syntax is rejected", () => {
    const result = maybeUrl("[Click Me](javascript:alert(1))");
    expect(result.isUrl).toBe(false);
    expect(result.url).toBe("");
    expect(result.text).toBe("");
  });

  test("data scheme in special syntax is rejected", () => {
    const result = maybeUrl("[Click Me](data:text/html,<script>alert(1)</script>)");
    expect(result.isUrl).toBe(false);
    expect(result.url).toBe("");
    expect(result.text).toBe("");
  });
});

describe("parseScanResult", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  test("parses full https URL", () => {
    const url = parseScanResult("https://example.com/a/1");
    expect(url?.origin).toBe("https://example.com");
    expect(url?.pathname).toBe("/a/1");
  });

  test("parses full http URL", () => {
    const url = parseScanResult("http://example.com/a/1");
    expect(url?.origin).toBe("http://example.com");
    expect(url?.pathname).toBe("/a/1");
  });

  test("normalizes uppercase protocol and host", () => {
    const url = parseScanResult("HTTPS://EXAMPLE.COM/A/1");
    expect(url?.origin).toBe("https://example.com");
    // Path case is preserved by the URL spec.
    expect(url?.pathname).toBe("/A/1");
  });

  test("accepts protocol-less host+path payload", () => {
    const url = parseScanResult("example.com/a/1");
    expect(url?.pathname).toBe("/a/1");
    expect(url?.host).toBe("example.com");
  });

  test("accepts uppercase protocol-less payload (C40 Data Matrix)", () => {
    const url = parseScanResult("EXAMPLE.COM/A/1");
    expect(url?.host).toBe("example.com");
    expect(url?.pathname).toBe("/A/1");
  });

  test("accepts protocol-less localhost with port", () => {
    // The URL parser otherwise interprets "localhost:3000/a/1" as scheme
    // "localhost:". Important for dev and self-hosted deployments without
    // a TLD in the URL.
    vi.stubGlobal("location", { protocol: "http:", origin: "http://localhost:3000" });
    const url = parseScanResult("localhost:3000/a/1");
    expect(url?.host).toBe("localhost:3000");
    expect(url?.pathname).toBe("/a/1");
  });

  test("accepts uppercase localhost payload", () => {
    vi.stubGlobal("location", { protocol: "http:", origin: "http://localhost:3000" });
    const url = parseScanResult("LOCALHOST:3000/A/1");
    expect(url?.host).toBe("localhost:3000");
    expect(url?.pathname).toBe("/A/1");
  });

  test("uses current page protocol for protocol-less payloads", () => {
    vi.stubGlobal("location", { protocol: "http:", origin: "http://example.com" });
    const url = parseScanResult("example.com/a/1");
    expect(url?.origin).toBe("http://example.com");
  });

  test("rejects bare numeric barcode (no slash)", () => {
    expect(parseScanResult("1234567890123")).toBeNull();
  });

  test("rejects arbitrary text without a slash", () => {
    expect(parseScanResult("hello world")).toBeNull();
  });

  test("rejects bare path so callers can handle it themselves", () => {
    // parseHomeboxUrl handles raw "/a/1" inputs directly; this helper only
    // produces URL objects.
    expect(parseScanResult("/a/1")).toBeNull();
  });

  test("rejects protocol-relative URL (cannot be parsed without base)", () => {
    expect(parseScanResult("//evil.example/a/1")).toBeNull();
  });

  test("rejects file:// URLs", () => {
    expect(parseScanResult("file:///etc/passwd")).toBeNull();
  });

  test("rejects mailto: URLs", () => {
    expect(parseScanResult("mailto:foo@example.com")).toBeNull();
  });

  test("rejects javascript: URLs", () => {
    expect(parseScanResult("javascript:alert(1)")).toBeNull();
  });

  test("rejects data: URLs", () => {
    expect(parseScanResult("data:text/plain;base64,SGVsbG8=")).toBeNull();
  });
});

describe("validDate", () => {
  test.each([new Date(NaN), null, undefined, "", "bad", "2025-02-29", "0001-01-01T00:00:00Z"])(
    "rejects missing or invalid date %s",
    value => expect(validDate(value)).toBe(false)
  );

  test.each([new Date(2024, 1, 29), "2024-02-29", "2026-12-26T19:15:00Z"])("accepts valid date %s", value =>
    expect(validDate(value)).toBe(true)
  );
});

describe("currency metadata precision", () => {
  afterEach(() => {
    for (const code of Object.keys(currencyDecimalsCache)) Reflect.deleteProperty(currencyDecimalsCache, code);
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
  });

  test("accepts Bitcoin and configured metadata precision from the server", async () => {
    vi.stubEnv("USE_REMOTE_DECIMALS", "true");
    vi.stubGlobal("useUserApi", () => ({
      group: {
        currencies: async () => ({
          data: [
            { code: "BTC", decimals: 8 },
            { code: "FIX", decimals: 18 },
            { code: "BAD", decimals: 19 },
            { code: "FRAC", decimals: 4.5 },
            { code: "JPY", decimals: 0 },
          ],
          error: false,
        }),
      },
    }));
    expect(await fmtCurrencyAsync(0.00000001, "BTC", "en-US")).toContain("0.00000001");
    expect(currencyDecimalsCache.BTC).toBe(8);
    expect(currencyDecimalsCache.FIX).toBe(18);
    expect(currencyDecimalsCache.BAD).toBeUndefined();
    expect(currencyDecimalsCache.FRAC).toBeUndefined();
    expect(fmtCurrency(1, "FIX", "en-US")).toContain("1.000000000000000000");
    expect(fmtCurrency(1, "JPY", "en-US")).toBe("¥1");
    expect(fmtCurrency("1234.5", "slsh", "en-US")).toBe("1,234.50 SLSH");
  });
});
