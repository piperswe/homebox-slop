import { describe, expect, test, vi } from "vitest";
import {
  API_CACHE,
  CONFIG_CACHE,
  clearInventoryCaches,
  formatBytes,
  getCacheStats,
  IMAGE_CACHE,
  pruneCaches,
  refreshCachedData,
  RETENTION_KEY,
  storeRetention,
} from "./cache";

const url = (path: string) => new URL(path, "https://hb.example").href;

/** Just enough of CacheStorage, keyed by URL. */
function memoryStorage() {
  const caches = new Map<string, Map<string, Response>>();
  const key = (request: Request | string) => url(typeof request === "string" ? request : request.url);
  const storage = {
    has: async (name: string) => caches.has(name),
    delete: async (name: string) => caches.delete(name),
    open: async (name: string) => {
      const entries = caches.get(name) ?? new Map<string, Response>();
      caches.set(name, entries);
      return {
        keys: async () => [...entries.keys()].map(k => new Request(k)),
        match: async (r: Request | string) => entries.get(key(r))?.clone(),
        put: async (r: Request | string, response: Response) => void entries.set(key(r), response),
        delete: async (r: Request | string) => entries.delete(key(r)),
      };
    },
  } as unknown as CacheStorage;
  const put = async (name: string, path: string, daysOld = 0) =>
    (await storage.open(name)).put(
      url(path),
      new Response("{}", { headers: { Date: new Date(Date.now() - daysOld * 86_400_000).toUTCString() } })
    );
  return { storage, caches, put };
}

describe("cached data", () => {
  test("counts and clears inventory, keeping settings and the app shell", async () => {
    const { storage, caches, put } = memoryStorage();
    await put(API_CACHE, "/api/v1/tags");
    await put(IMAGE_CACHE, "/api/v1/entities/1/attachments/2");
    await put("workbox-precache", "/index.html");
    await storeRetention(30, storage);

    expect(await getCacheStats(storage)).toEqual({ api: 1, images: 1 });
    expect(await clearInventoryCaches(storage)).toBe(true);
    expect([...caches.keys()].sort()).toEqual([CONFIG_CACHE, "workbox-precache"]);
    expect(await (await (await storage.open(CONFIG_CACHE)).match(RETENTION_KEY))?.text()).toBe("30");
    expect(await getCacheStats(storage)).toEqual({ api: 0, images: 0 });
  });

  test("prunes what is older than the retention", async () => {
    const { storage, put } = memoryStorage();
    await put(API_CACHE, "/api/v1/old", 10);
    await put(API_CACHE, "/api/v1/new", 1);
    expect(await pruneCaches(7, storage)).toBe(1);
    expect(await getCacheStats(storage)).toEqual({ api: 1, images: 0 });
  });

  test("refreshes what is cached, under its own collection, and drops what is gone", async () => {
    const { storage, put } = memoryStorage();
    await put(API_CACHE, "/api/v1/entities/1?__tenant=c2&__owner=u1");
    await put(API_CACHE, "/api/v1/entities/2?__tenant=c2&__owner=u1");
    const fetcher = vi.fn<(input: string, init: RequestInit) => Promise<Response>>(async input => {
      if (input.endsWith("/entities/2")) return new Response("", { status: 404 });
      if (input.endsWith("/tags")) return new Response("{}", { headers: { "X-HB-Cache": "hit" } });
      return new Response("{}");
    });

    const result = await refreshCachedData({
      apiBase: url("/api/v1"),
      owner: "u1",
      tenant: "c1",
      fetcher: fetcher as unknown as typeof fetch,
      storage,
    });

    expect(result).toMatchObject({ removed: 1, failed: 1 });
    const call = fetcher.mock.calls.find(c => c[0] === url("/api/v1/entities/1"));
    expect(call?.[1].headers).toMatchObject({ "X-Tenant": "c2", "X-HB-Owner": "u1", "X-HB-Network-Only": "1" });
    expect(await getCacheStats(storage)).toEqual({ api: 1, images: 0 });
  });

  test("stops a running download when cleared, and leaves nothing behind", async () => {
    const { storage, put } = memoryStorage();
    await put(API_CACHE, "/api/v1/entities/1");
    let release = () => {};
    const held = new Promise<void>(resolve => (release = resolve));
    // Stands in for the worker, which stores what passes through it.
    const fetcher = vi.fn(async (target: string) => {
      await held;
      await put(API_CACHE, target);
      return new Response("{}");
    });

    const download = refreshCachedData({
      apiBase: url("/api/v1"),
      owner: "u1",
      tenant: null,
      fetcher: fetcher as unknown as typeof fetch,
      storage,
    });
    await vi.waitFor(() => expect(fetcher).toHaveBeenCalledTimes(4));
    const cleared = clearInventoryCaches(storage);
    release();
    await Promise.all([download, cleared]);

    expect(fetcher).toHaveBeenCalledTimes(4);
    expect(await getCacheStats(storage)).toEqual({ api: 0, images: 0 });
  });

  test("does nothing, without failing, where there is no CacheStorage", async () => {
    vi.stubGlobal("caches", undefined);
    expect(await getCacheStats()).toBeNull();
    expect(await clearInventoryCaches()).toBe(true);
    expect(await pruneCaches(1)).toBe(0);
    await expect(storeRetention(1)).resolves.toBeUndefined();
    const fetcher = vi.fn();
    await refreshCachedData({ apiBase: "/api/v1", owner: null, tenant: null, fetcher });
    expect(fetcher).not.toHaveBeenCalled();
    vi.unstubAllGlobals();
  });

  test("survives a cache that refuses to be cleared", async () => {
    const broken = { delete: async () => Promise.reject(new Error("SecurityError")) } as unknown as CacheStorage;
    expect(await clearInventoryCaches(broken)).toBe(false);
  });

  test("formats sizes", () => {
    expect(formatBytes(12)).toBe("12 B");
    expect(formatBytes(5 * 1024 * 1024)).toBe("5.0 MB");
  });
});
