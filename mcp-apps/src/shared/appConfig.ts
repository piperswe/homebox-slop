import type { AppConfig } from "./types";

export function defaultAppConfig(): AppConfig {
  return {
    readonly: true,
    webUrl: "",
    appBase: "/",
    tenantId: "",
    currency: "USD",
  };
}

// Tool results are untrusted at runtime, regardless of the TypeScript
// interface. Only an explicitly supplied boolean false enables writes.
export function normalizeAppConfig(value: unknown): AppConfig {
  const defaults = defaultAppConfig();
  if (typeof value !== "object" || value === null || Array.isArray(value)) return defaults;

  const result = value as Record<string, unknown>;
  const field = (key: keyof AppConfig): unknown => Object.hasOwn(result, key) ? result[key] : undefined;
  const stringField = (key: keyof AppConfig, fallback: string): string => {
    const entry = field(key);
    return typeof entry === "string" ? entry : fallback;
  };

  return {
    readonly: field("readonly") !== false,
    webUrl: stringField("webUrl", defaults.webUrl),
    appBase: stringField("appBase", defaults.appBase),
    tenantId: stringField("tenantId", defaults.tenantId),
    currency: stringField("currency", defaults.currency),
  };
}
