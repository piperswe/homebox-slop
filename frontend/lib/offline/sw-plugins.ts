/**
 * Workbox plugins for the generated service worker.
 *
 * workbox-build writes these into sw.js with Function.toString() and joins the
 * lines. Each one must therefore be an arrow function that refers to nothing
 * outside its own body and ends every statement with a semicolon. No helpers, no
 * constants, no line comments inside a function. The unit tests check this.
 */

/*
 * API cache keys. The URL alone says neither whose answer this is nor, as the
 * server picks the collection from a header, what it is about.
 */
export const apiCacheKey = async ({ request }: { request: Request }): Promise<string> => {
  const url = new URL(request.url);
  const tenant = request.headers.get("X-Tenant");
  const owner = request.headers.get("X-HB-Owner");
  if (tenant && !/\/api\/v1\/(users\/self|groups\/all|currencies)/.test(url.pathname)) {
    url.searchParams.set("__tenant", tenant);
  }
  if (owner) {
    url.searchParams.set("__owner", owner);
  }
  return url.href;
};

/*
 * Image cache keys. An image element sends no headers, so the sign-in token is
 * what tells sessions apart. Only a digest of it is kept.
 */
export const imageCacheKey = async ({ request }: { request: Request }): Promise<string> => {
  const url = new URL(request.url);
  const token = url.searchParams.get("access_token");
  if (token) {
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(token));
    url.searchParams.set(
      "access_token",
      Array.from(new Uint8Array(digest).slice(0, 8), byte => byte.toString(16).padStart(2, "0")).join("")
    );
  }
  return url.href;
};

export const jsonOnly = async ({ response }: { response: Response }): Promise<Response | null> => {
  const type = response.headers.get("Content-Type") || "";
  return response.status === 200 && type.startsWith("application/json") ? response : null;
};

/* Full-size photos would fill the phone; thumbnails are well under this. */
export const smallImagesOnly = async ({ response }: { response: Response }): Promise<Response | null> => {
  if (response.status !== 200 || !(response.headers.get("Content-Type") || "").startsWith("image/")) {
    return null;
  }
  const blob = await response.clone().blob();
  return blob.size <= 1048576 ? response : null;
};

/* A reverse proxy answering for a server that is down is not an answer. */
export const gatewayIsOffline = async ({ response }: { response: Response }): Promise<Response> => {
  if ([502, 504, 521, 522, 523, 524, 530].includes(response.status)) {
    throw new Error("gateway " + response.status);
  }
  return response;
};

/* The page already knows the server is out of reach: go straight to the cache. */
export const skipNetworkWhenOffline = async ({ request }: { request: Request }): Promise<Request> => {
  if (request.headers.get("X-HB-Offline")) {
    throw new Error("offline");
  }
  return request;
};

/* Applies the retention preference, and tells the page the answer is a cached one. */
export const fromCache = async ({
  cachedResponse,
  event,
}: {
  cachedResponse?: Response;
  event?: Event;
}): Promise<Response | null> => {
  if (!cachedResponse) {
    return null;
  }
  const original = event && (event as Event & { request?: Request }).request;
  if (original && original.headers.get("X-HB-Network-Only")) {
    return null;
  }
  /* Until it is known who is signed in, nothing kept may be shown. */
  if (original && original.destination !== "image" && !original.headers.get("X-HB-Owner")) {
    return null;
  }
  const config = await caches.open("hb-offline-config");
  const stored = await config.match("/__hb-offline/retention-days");
  const days = (stored && Number(await stored.text())) || 7;
  const date = Date.parse(cachedResponse.headers.get("Date") || "");
  if (date && Date.now() - date > days * 86400000) {
    return null;
  }
  const headers = new Headers(cachedResponse.headers);
  headers.set("X-HB-Cache", "hit");
  return new Response(cachedResponse.body, {
    status: cachedResponse.status,
    statusText: cachedResponse.statusText,
    headers,
  });
};

/*
 * Which GETs are cached. Everything else under /api goes to the network untouched.
 * The coverage report is left out so that its totals are never old ones.
 */
export const isApiRequest = ({ url, request }: { url: URL; request: Request }): boolean =>
  /\/api\/v1\//.test(url.pathname) &&
  request.destination !== "image" &&
  /* Diagnostics probes must see the network, never the cache. */
  !url.searchParams.has("_probe") &&
  !/\/api\/v1\/(status|ws\/|public\/|users\/login|users\/refresh|users\/self\/(api-keys|federated-credentials|passkeys|settings)|notifiers|coverage|group\/exports|entities\/export|reporting\/|entities\/[^/]+\/attachments\/)/.test(
    url.pathname
  );

export const isImageRequest = ({ url, request }: { url: URL; request: Request }): boolean =>
  request.destination === "image" && /\/api\/v1\/entities\/[^/]+\/attachments\/[^/]+$/.test(url.pathname);
