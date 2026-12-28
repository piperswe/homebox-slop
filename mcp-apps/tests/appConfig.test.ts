import assert from "node:assert/strict";
import test from "node:test";
import { defaultAppConfig, normalizeAppConfig } from "../src/shared/appConfig.ts";
import { requireResultData } from "../src/shared/result.ts";

test("partial app configuration retains safe defaults and valid metadata", () => {
  const content = { currency: "EUR" };
  const expected = { ...defaultAppConfig(), currency: "EUR" };
  assert.deepEqual(normalizeAppConfig(requireResultData({ structuredContent: content })), expected);
  assert.deepEqual(normalizeAppConfig(requireResultData({ content: [{ type: "text", text: JSON.stringify(content) }] })), expected);
});

test("missing, malformed or inherited readonly cannot grant editing", () => {
  for (const readonly of [undefined, null, 0, 1, "", "false", "true", {}, [], true]) {
    assert.equal(normalizeAppConfig({ readonly }).readonly, true);
  }
  for (const invalid of [null, undefined, false, "false", 0, [], Object.create({ readonly: false })]) {
    assert.deepEqual(normalizeAppConfig(invalid), defaultAppConfig());
  }
});

test("the explicit boolean false permits legitimate writes", () => {
  const config = {
    readonly: false,
    webUrl: "https://example.invalid",
    appBase: "/hb/",
    tenantId: "fixture",
    currency: "credits",
  };
  assert.deepEqual(normalizeAppConfig(config), config);
  assert.deepEqual(normalizeAppConfig({ ...config, readonly: true }), { ...config, readonly: true });
  assert.deepEqual(normalizeAppConfig({ readonly: false }), { ...defaultAppConfig(), readonly: false });
});

test("malformed metadata falls back by field instead of overriding defaults", () => {
  const config = normalizeAppConfig({
    readonly: "false",
    webUrl: 123,
    appBase: null,
    tenantId: [],
    currency: { code: "EUR" },
    unexpected: "ignored",
  });
  assert.deepEqual(config, defaultAppConfig());
});

test("safe configuration defaults are fresh after reset", () => {
  const writable = normalizeAppConfig({ readonly: false, currency: "JPY" });
  writable.webUrl = "https://example.invalid";
  assert.deepEqual(defaultAppConfig(), {
    readonly: true,
    webUrl: "",
    appBase: "/",
    tenantId: "",
    currency: "USD",
  });
});
