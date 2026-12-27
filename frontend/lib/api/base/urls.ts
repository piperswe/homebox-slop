const parts = {
  base: "/",
  host: "http://localhost.com",
  prefix: "/api/v1",
};

export function overrideParts(host: string, prefix: string, base: string = "/") {
  parts.base = base;
  parts.host = host;
  parts.prefix = prefix;
}

export type QueryValue = string | string[] | number | number[] | boolean | null | undefined;

/**
 * Required route path parameters have already been interpolated by callers.
 * Reject sentinel/empty path segments before any network request can be sent.
 */
function buildRoute(rest: string, params: Record<string, QueryValue>, prefix: string): string {
  const path = rest.split(/[?#]/, 1)[0] ?? "";
  if (!path.startsWith("/") || path.includes("//") || /(?:^|\/)(?:undefined|null)(?:\/|$)/.test(path)) {
    throw new TypeError(`API route contains a missing path parameter: ${path}`);
  }
  const base = parts.base.replace(/\/$/, "");
  const url = new URL(base + prefix + rest, parts.host);

  for (const [key, value] of Object.entries(params)) {
    if (Array.isArray(value)) {
      for (const item of value) {
        if (item !== null && item !== undefined) url.searchParams.append(key, String(item));
      }
    } else if (value !== null && value !== undefined) {
      url.searchParams.append(key, String(value));
    }
  }

  return url.toString().replace("http://localhost.com", "");
}

/**
 * Build an API URL from the configured host, base and API prefix. The default
 * host is removed from production paths, so requests remain same-origin.
 */
export function route(rest: string, params: Record<string, QueryValue> = {}): string {
  return buildRoute(rest, params, parts.prefix);
}

/**
 * baseRoute builds a URL relative to the app base path WITHOUT the /api/v1
 * prefix — used for endpoints mounted outside /api/v1 such as /mcp/oauth/*.
 */
export function baseRoute(rest: string, params: Record<string, QueryValue> = {}): string {
  return buildRoute(rest, params, "");
}
