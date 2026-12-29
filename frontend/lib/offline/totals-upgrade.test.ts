import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { expect, test, vi } from "vitest";

const base = "https://homebox.example/api/v1";
const script = readFileSync(new URL("../../public/totals-cache-upgrade.js", import.meta.url), "utf8");

type Key = string | { url: string };
const urlOf = (key: Key) => (typeof key === "string" ? key : key.url);

/** As much of CacheStorage as the script uses. */
function storage() {
  const stores = new Map<string, Map<string, Response>>();
  return {
    has: async (name: string) => stores.has(name),
    open: async (name: string) => {
      const entries = stores.get(name) ?? new Map<string, Response>();
      stores.set(name, entries);
      return {
        keys: async () => [...entries.keys()].map(url => ({ url })),
        match: async (key: Key) => entries.get(urlOf(key))?.clone(),
        put: async (key: Key, response: Response) => void entries.set(urlOf(key), response),
        delete: async (key: Key) => entries.delete(urlOf(key)),
      };
    },
  };
}

async function activate(caches: ReturnType<typeof storage>) {
  const addEventListener = vi.fn();
  runInNewContext(script, {
    URL,
    Response,
    ServiceWorkerGlobalScope: { [Symbol.hasInstance]: () => true },
    addEventListener,
    caches,
  });
  expect(addEventListener).toHaveBeenCalledExactlyOnceWith("activate", expect.any(Function));
  const waitUntil = vi.fn();
  addEventListener.mock.calls[0]![1]({ waitUntil });
  await waitUntil.mock.calls[0]![0];
}

const date = "Mon, 28 Dec 2026 10:00:00 GMT";
const json = (body: unknown) =>
  new Response(JSON.stringify(body), { headers: { "Content-Type": "application/json", Date: date } });

const value = `${base}/value?__owner=o&__tenant=t`;
const statistics = `${base}/groups/statistics?__owner=o&__tenant=t`;
const byLocation = `${base}/groups/statistics/locations?__tenant=t`;
const listing = `${base}/entities?parentIds=x&__tenant=t`;
const item = `${base}/entities/123?__tenant=t`;

test("old totals leave the offline cache once and the rest stays", async () => {
  const caches = storage();
  const cache = await caches.open("hb-api-v1");
  for (const url of [value, statistics, byLocation]) await cache.put(url, json({ total: 1 }));
  await cache.put(listing, json({ items: [{ id: "1" }], total: 1, totalPrice: 1100 }));
  await cache.put(item, json({ id: "123", totalPrice: 5 }));

  await activate(caches);

  expect((await cache.keys()).map(key => key.url)).toEqual([listing, item]);
  const kept = await cache.match(listing);
  expect(await kept!.json()).toEqual({ items: [{ id: "1" }], total: 1 });
  expect(kept!.headers.get("Date")).toBe(date);
  expect(await (await cache.match(item))!.json()).toEqual({ id: "123", totalPrice: 5 });

  // What was cached since then is right, so a later update must leave it alone.
  await cache.put(value, json({ items: [] }));
  await cache.put(listing, json({ items: [], total: 0, totalPrice: 0 }));
  await activate(caches);
  expect(await cache.match(value)).toBeDefined();
  expect(await (await cache.match(listing))!.json()).toHaveProperty("totalPrice", 0);
});

test("an entry that disappears meanwhile does not stop the rest", async () => {
  const caches = storage();
  const cache = await caches.open("hb-api-v1");
  await cache.put(listing, json({ items: [], totalPrice: 1100 }));
  await cache.put(statistics, json({ total: 1 }));
  const { open } = caches;
  caches.open = async name => {
    const store = await open(name);
    return { ...store, match: async key => (urlOf(key) === listing ? undefined : store.match(key)) };
  };

  await activate(caches);

  expect((await cache.keys()).map(key => key.url)).toEqual([listing]);
});

test("a browser that never cached anything gets no empty cache", async () => {
  const caches = storage();
  await activate(caches);
  expect(await caches.has("hb-api-v1")).toBe(false);
});
