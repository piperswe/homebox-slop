import { describe, expect, it } from "vitest";
import { exporterURLPattern, normalizeSampleRate, originPattern, sanitizeRequestURL } from "./privacy";

describe("telemetry privacy and configuration", () => {
  const origin = "https://hb.example.test";
  it("drops invitation tokens, URL credentials, queries and fragments", () => {
    expect(
      sanitizeRequestURL(
        "https://dummy-user:dummy-secret@hb.example.test/api/v1/groups/invitations/dummy-invite?q=secret#private",
        origin
      )
    ).toBe(origin + "/api/v1/groups/invitations/{id}");
    expect(sanitizeRequestURL("/app/api/v1/items?search=private-term", origin)).toBe("/app/api/v1/items");
    expect(sanitizeRequestURL("javascript:dummy-secret", origin)).toBe("[redacted URL]");
  });

  it("matches only the literal same origin", () => {
    const pattern = originPattern(origin);
    expect(pattern.test(origin + "/api/v1/items")).toBe(true);
    expect(pattern.test(origin + ".evil.test/api/v1/items")).toBe(false);
    expect(pattern.test("https://hb-example-test/api/v1/items")).toBe(false);
  });

  it("ignores exactly the proxy's exporter endpoint including its query", () => {
    const pattern = exporterURLPattern(origin + "/app/api/v1/telemetry");
    expect(pattern.test(origin + "/app/api/v1/telemetry")).toBe(true);
    expect(pattern.test(origin + "/app/api/v1/telemetry?batch=1")).toBe(true);
    expect(pattern.test(origin + "/app/api/v1/telemetry-other")).toBe(false);
  });

  it("honors zero and fractional sampling and fails closed for invalid values", () => {
    expect(normalizeSampleRate(0)).toBe(0);
    expect(normalizeSampleRate(0.25)).toBe(0.25);
    expect(normalizeSampleRate(1)).toBe(1);
    expect(normalizeSampleRate(2)).toBe(1);
    expect(normalizeSampleRate(-1)).toBe(0);
    expect(normalizeSampleRate(NaN)).toBe(0);
  });
});
