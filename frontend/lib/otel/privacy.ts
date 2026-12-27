// Only route-shaped data should leave the browser. In particular, invitation
// acceptance and public QR links can carry credentials in the path.
export function sanitizeRequestURL(raw: string, origin: string): string {
  try {
    const url = new URL(raw, origin);
    if (!["https:", "http:"].includes(url.protocol)) return "[redacted URL]";
    const path = url.pathname.replace(/(\/groups\/invitations\/)[^/]+/g, "$1{id}");
    return raw.startsWith("/") && !raw.startsWith("//") ? path : url.origin + path;
  } catch {
    return "[redacted URL]";
  }
}

export function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export function originPattern(origin: string): RegExp {
  return new RegExp(`^${escapeRegExp(origin)}(?:/|$)`);
}

export function exporterURLPattern(endpoint: string): RegExp {
  return new RegExp(`^${escapeRegExp(endpoint)}(?:[?#].*)?$`);
}

export function normalizeSampleRate(rate: number): number {
  return Number.isFinite(rate) ? Math.min(1, Math.max(0, rate)) : 0;
}
