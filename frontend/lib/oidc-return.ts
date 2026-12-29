import type { Router } from "vue-router";

const lifetime = 10 * 60 * 1000;

function key(base: string) {
  return `homebox/oidc-return:${base}`;
}

function validatedTarget(router: Router, base: string, target: unknown): string | null {
  if (typeof target !== "string" || target.length > 4096 || !target.startsWith("/") || target.startsWith("//")) {
    return null;
  }
  const path = target.split(/[?#]/, 1)[0]!;
  // Use one interpretation of the path for the router and the browser.
  if (/%(?:2f|5c|25)/i.test(path) || [...target].some(char => char === "\\" || char.charCodeAt(0) < 32)) {
    return null;
  }
  const route = router.resolve(target);
  if (
    // The last one is the "page not found" page, which matches any address.
    !route.matched.length ||
    route.matched.some(record => record.meta.notFound) ||
    route.path === "/" ||
    ["/reset-password", "/no-collections"].includes(route.path) ||
    Object.keys(route.query).some(name =>
      ["token", "attachmentToken", "oauth_request", "oauth_error", "oidc_error", "oidc_return"].includes(name)
    )
  ) {
    return null;
  }
  const href = new URL(route.href, window.location.origin);
  const appPath = new URL(base, window.location.origin).pathname.replace(/\/?$/, "/");
  if (href.origin !== window.location.origin || !href.pathname.startsWith(appPath)) return null;
  return route.fullPath;
}

export function rememberOIDCReturn(router: Router, base: string, target: string | null) {
  try {
    const path = validatedTarget(router, base, target);
    if (path) sessionStorage.setItem(key(base), JSON.stringify({ path, expires: Date.now() + lifetime }));
    else sessionStorage.removeItem(key(base));
  } catch {
    clearOIDCReturn(base);
  }
}

export function clearOIDCReturn(base: string) {
  try {
    sessionStorage.removeItem(key(base));
  } catch {
    // OIDC sign-in still works when the browser does not provide tab storage.
  }
}

export function consumeOIDCReturn(router: Router, base: string): string | null {
  try {
    const stored = sessionStorage.getItem(key(base));
    sessionStorage.removeItem(key(base));
    if (!stored) return null;
    const { path, expires } = JSON.parse(stored) ?? {};
    if (typeof expires !== "number" || !Number.isFinite(expires) || expires <= Date.now()) return null;
    return validatedTarget(router, base, path);
  } catch {
    return null;
  }
}
