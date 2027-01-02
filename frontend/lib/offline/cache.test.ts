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
  saveRetention,
  storeRetention,
} from "./cache";
import {
  trackDownload,
  finishDownload,
  discardRefusedWrite,
  invalidateRefused,
  jsonOnly,
  noteStart,
  smallImagesOnly,
} from "./sw-plugins";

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

  test("persists the last retention choice after an earlier worker write finishes", async () => {
    const { storage, put } = memoryStorage();
    await put(API_CACHE, "/api/v1/older", 10);
    const config = await storage.open(CONFIG_CACHE);
    const release = Promise.withResolvers<void>();
    const entered = Promise.withResolvers<void>();
    const open = storage.open.bind(storage);
    const writes: string[] = [];
    vi.spyOn(storage, "open").mockImplementation(async name => {
      if (name !== CONFIG_CACHE) return open(name);
      return {
        ...config,
        put: async (key: Request | string, response: Response) => {
          const selected = await response.clone().text();
          writes.push(selected);
          if (selected === "1") {
            entered.resolve();
            await release.promise;
          }
          await config.put(key, response);
        },
      } as Cache;
    });
    const old = saveRetention(1, storage);
    let latest: Promise<void> | undefined;
    try {
      await entered.promise;
      latest = saveRetention(30, storage);
      await new Promise<void>(resolve => setTimeout(resolve, 0));
      expect(storage.open).toHaveBeenCalledTimes(1);
      expect(writes).toEqual(["1"]);
    } finally {
      release.resolve();
      await old;
      await latest;
    }
    expect(writes).toEqual(["1", "30"]);
    expect(await (await config.match(RETENTION_KEY))?.text()).toBe("30");
    expect(await pruneCaches(30, storage)).toBe(0);
    expect(await getCacheStats(storage)).toEqual({ api: 1, images: 0 });
  });

  test("checks if retention changed before deleting a cache entry", async () => {
    const { storage, put } = memoryStorage();
    await put(API_CACHE, "/api/v1/older", 10);
    const api = await storage.open(API_CACHE);
    const release = Promise.withResolvers<void>();
    const entered = Promise.withResolvers<void>();
    let current = true;
    vi.spyOn(storage, "open").mockResolvedValue({
      ...api,
      match: async (key: Request | string) => {
        entered.resolve();
        await release.promise;
        return api.match(key);
      },
    } as Cache);
    const prune = pruneCaches(1, storage, Date.now(), () => current);
    try {
      await entered.promise;
      current = false;
    } finally {
      release.resolve();
    }
    expect(await prune).toBe(0);
    expect(await api.keys()).toHaveLength(1);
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

  test("refresh keeps the redacted item projection without replaying unrelated parameters", async () => {
    const { storage } = memoryStorage();
    const key = url("/api/v1/entities/1?__tenant=c2&__owner=u1");
    const snapshot = new Response("{}");
    const clone = () =>
      Object.defineProperty(new Response("{}"), "url", { value: url("/api/v1/entities/1?inventoryOnly=1&x=private") });
    snapshot.clone = clone;
    await (await storage.open(API_CACHE)).put(key, snapshot);
    const fetcher = vi.fn(async (input: string) => new Response(input));
    await refreshCachedData({
      apiBase: url("/api/v1"),
      owner: "u1",
      tenant: "c2",
      fetcher: fetcher as unknown as typeof fetch,
      storage,
    });
    expect(fetcher.mock.calls.map(([input]) => input).filter(input => input.includes("/entities/1"))).toEqual([
      url("/api/v1/entities/1?inventoryOnly=1"),
    ]);
  });

  test("stops a running download when cleared, without waiting for it", async () => {
    const { storage, put } = memoryStorage();
    await put(API_CACHE, "/api/v1/entities/1");
    let release = () => {};
    const held = new Promise<void>(resolve => (release = resolve));
    const fetcher = vi.fn(async () => {
      await held;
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
    expect(await clearInventoryCaches(storage)).toBe(true);
    release();

    expect(await download).toMatchObject({ cancelled: true });
    expect(fetcher).toHaveBeenCalledTimes(4);
  });

  test("has the worker turn down answers to requests sent before the clear", async () => {
    const { storage } = memoryStorage();
    vi.stubGlobal("caches", storage);
    const answer = () => new Response("{}", { headers: { "Content-Type": "application/json" } });
    const image = () => new Response("x", { headers: { "Content-Type": "image/webp" } });
    const early: { started?: number } = {};
    await noteStart({ request: new Request(url("/api/v1/tags")), state: early });

    await clearInventoryCaches(storage);
    expect(await jsonOnly({ response: answer(), state: early })).toBeNull();
    expect(await smallImagesOnly({ response: image(), state: early })).toBeNull();

    // However long it takes, only what was asked afterwards is kept.
    const late = { started: Date.now() + 1 };
    expect(await jsonOnly({ response: answer(), state: late })).not.toBeNull();
    expect(await smallImagesOnly({ response: image(), state: late })).not.toBeNull();
    vi.unstubAllGlobals();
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

test("offline preload uses both exact location list keys and follows later pages", async () => {
  const { storage } = memoryStorage();
  const calls: string[] = [];
  const fetcher = async (input: RequestInfo | URL) => {
    calls.push(String(input));
    return Response.json({ total: 501 });
  };
  await refreshCachedData({ apiBase: url("/api/v1"), owner: "owner", tenant: "home", fetcher, storage });
  for (const query of ["filterChildren=true", "filterChildren=false&includeArchived=true"]) {
    for (const page of [1, 2])
      expect(calls).toContain(url(`/api/v1/entities?${query}&isLocation=true&page=${page}&pageSize=500`));
  }
});

describe("authoritative offline invalidation", () => {
  const root = "/home/api/v1";
  const item = root + "/entities/11111111-1111-1111-1111-111111111111";
  const scope = "?__tenant=a&__owner=user";
  const headers = { "X-Tenant": "a", "X-HB-Owner": "user" };
  async function setup() {
    const { storage, caches, put } = memoryStorage();
    vi.stubGlobal("caches", storage);
    vi.stubGlobal("homeboxDownloads", undefined);
    await put(API_CACHE, item + scope);
    await put(API_CACHE, item + "/path" + scope);
    await put(API_CACHE, item + scope + "&mode=full");
    await put(API_CACHE, item + "?__tenant=b&__owner=user");
    await put(API_CACHE, item + "?__tenant=a&__owner=someone");
    await put(API_CACHE, root + "/tags" + scope);
    await put(IMAGE_CACHE, item + "/attachments/file?tenant=a&access_token=hash");
    await put(IMAGE_CACHE, item + "/attachments/file?tenant=b&access_token=hash");
    return caches;
  }
  test.each([403, 404, 410, 401, 500, 502, 504])("record response %i", async status => {
    const caches = await setup();
    try {
      const response = new Response(null, { status });
      const request = new Request(url(item + "/detail-context"), { headers });
      expect(await invalidateRefused({ request, response })).toBe(response);
      const refused = [403, 404, 410].includes(status);
      expect(caches.get(API_CACHE)?.size).toBe(refused ? 3 : 6);
      expect(caches.get(IMAGE_CACHE)?.size).toBe(refused ? 1 : 2);
      expect(caches.get(API_CACHE)?.has(url(root + "/tags" + scope))).toBe(true);
      expect(caches.get(API_CACHE)?.has(url(item + scope))).toBe(!refused);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  async function pending(request: Request) {
    const state = { started: Date.now() };
    await trackDownload({ request, state });
    return state;
  }

  test("a missing thumbnail preserves its pending parent and other collections", async () => {
    const caches = await setup();
    try {
      const request = new Request(url(item + "/attachments/file?tenant=a"));
      const parent = await pending(new Request(url(item), { headers }));
      const other = await pending(new Request(url(item), { headers: { ...headers, "X-Tenant": "b" } }));
      const photo = await pending(request);
      const response = Response.json({});
      await invalidateRefused({ request, response: new Response(null, { status: 404 }) });
      expect(caches.get(IMAGE_CACHE)?.size).toBe(1);
      expect(caches.get(API_CACHE)?.size).toBe(6);
      expect(await jsonOnly({ response, state: parent })).toBe(response);
      const image = new Response("x", { headers: { "Content-Type": "image/webp" } });
      expect(await smallImagesOnly({ response: image, state: photo })).toBeNull();
      caches.clear();
      await invalidateRefused({
        request: new Request(url(item), { headers }),
        response: new Response(null, { status: 410 }),
      });
      expect(await jsonOnly({ response, state: parent })).toBeNull();
      expect(await jsonOnly({ response, state: other })).toBe(response);
      const retry = await pending(new Request(url(item), { headers }));
      expect(await jsonOnly({ response, state: retry })).toBe(response);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  test("discards a write that was approved before the refusal but completed after it", async () => {
    const entries = await setup();
    try {
      entries.clear();
      const request = new Request(url(item), { headers });
      const state = await pending(request);
      const response = Response.json({});
      expect(await jsonOnly({ response, state })).toBe(response);
      await invalidateRefused({ request, response: new Response(null, { status: 403 }) });
      const key = new Request(url(item + scope));
      const cache = await caches.open(API_CACHE);
      await cache.put(key, response);
      await discardRefusedWrite({ cacheName: API_CACHE, request: key, state });
      await finishDownload({ state });
      expect(await cache.match(key)).toBeUndefined();
      expect(
        (globalThis as typeof globalThis & { homeboxDownloads: Map<unknown, unknown> }).homeboxDownloads.size
      ).toBe(0);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  test.each([200, 403])("membership status %i blocks revoked first downloads even with empty caches", async status => {
    const caches = await setup();
    try {
      caches.clear();
      const request = new Request(url(root + "/groups/all"), { headers });
      const state = await pending(request);
      const downloads = await Promise.all(
        ["a", "b"].map(async tenant => ({
          tenant,
          read: await pending(new Request(url(item), { headers: { ...headers, "X-Tenant": tenant } })),
          photo: await pending(new Request(url(item + "/attachments/file?tenant=" + tenant))),
        }))
      );
      const response =
        status === 200
          ? Response.json([{ id: "b" }])
          : new Response(null, { status, headers: { "X-HB-Tenant-Denied": "a" } });
      await invalidateRefused({ request, response });
      if (status === 200) expect(await jsonOnly({ response, state })).toBe(response);
      for (const { tenant, read, photo } of downloads) {
        const image = new Response("x", { headers: { "Content-Type": "image/webp" } });
        const data = Response.json({});
        expect(await jsonOnly({ response: data, state: read })).toBe(tenant === "a" ? null : data);
        expect(await smallImagesOnly({ response: image, state: photo })).toBe(tenant === "a" ? null : image);
      }
    } finally {
      vi.unstubAllGlobals();
    }
  });

  test.each([200, 403])("collection access lost with groups/all status %i", async status => {
    const caches = await setup();
    try {
      const response =
        status === 200
          ? Response.json([{ id: "b" }])
          : new Response(null, {
              status,
              headers: { "X-HB-Tenant-Denied": "a" },
            });
      const state = { started: 1 };
      await invalidateRefused({
        request: new Request(url(root + "/groups/all"), { headers }),
        response,
      });
      if (status === 200) expect(await jsonOnly({ response, state })).toBe(response);
      expect(caches.get(API_CACHE)?.size).toBe(2);
      expect(caches.get(IMAGE_CACHE)?.size).toBe(1);
      expect(caches.get(API_CACHE)?.has(url(root + "/tags" + scope))).toBe(false);
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
