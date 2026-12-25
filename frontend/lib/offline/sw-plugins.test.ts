import { afterEach, describe, expect, test, vi } from "vitest";
import * as plugins from "./sw-plugins";

afterEach(() => vi.unstubAllGlobals());

const req = (url: string, headers: Record<string, string> = {}, destination = "") =>
  Object.defineProperty(new Request(url, { headers }), "destination", { value: destination });
const api = "https://hb.example/homebox/api/v1";

describe("service worker plugins", () => {
  // workbox-build writes each function's source into sw.js and joins the lines.
  test.each(Object.entries(plugins))("%s still parses on one line", (_name, fn) => {
    const source = fn.toString().replace(/\n\s*/g, " ");
    expect(() => new Function(`return (${source});`)).not.toThrow();
  });

  test("partitions API data by collection and account, but not account data", async () => {
    const headers = { "X-Tenant": "c1", "X-HB-Owner": "u1" };
    expect(await plugins.apiCacheKey({ request: req(`${api}/tags`, headers) })).toBe(
      `${api}/tags?__tenant=c1&__owner=u1`
    );
    expect(await plugins.apiCacheKey({ request: req(`${api}/users/self`, headers) })).toBe(`${api}/users/self`);
  });

  test("keys images without the sign-in token", async () => {
    const request = req(`${api}/entities/1/attachments/2?access_token=secret&tenant=c1`);
    expect(await plugins.imageCacheKey({ request })).toBe(`${api}/entities/1/attachments/2?tenant=c1`);
  });

  test("never caches sign-in, secrets, probes or attachments", () => {
    const cached = (path: string, destination = "") => {
      const url = new URL(api + path);
      return plugins.isApiRequest({ url, request: req(url.href, {}, destination) });
    };
    expect(cached("/entities/1")).toBe(true);
    expect(cached("/users/self")).toBe(true);
    for (const path of [
      "/status",
      "/users/login/oidc",
      "/users/refresh",
      "/users/self/api-keys",
      "/users/self/passkeys",
      "/users/self/settings",
      "/notifiers",
      "/entities/export",
      "/entities/1/attachments/2",
      "/tags?_probe=1",
    ]) {
      expect(cached(path), path).toBe(false);
    }
    expect(cached("/entities/1/attachments/2", "image")).toBe(false);
  });

  test("stores only JSON answers and small images", async () => {
    const json = new Response("{}", { headers: { "Content-Type": "application/json" } });
    expect(await plugins.jsonOnly({ response: json })).toBe(json);
    expect(await plugins.jsonOnly({ response: new Response("<html>") })).toBeNull();
    const big = new Response("x".repeat(1_048_577));
    expect(await plugins.smallImagesOnly({ response: big })).toBeNull();
    expect(await plugins.smallImagesOnly({ response: new Response("x") })).not.toBeNull();
  });

  test("counts a gateway error and a known outage as no network", async () => {
    await expect(plugins.gatewayIsOffline({ response: new Response("", { status: 502 }) })).rejects.toThrow();
    await expect(plugins.skipNetworkWhenOffline({ request: req(api, { "X-HB-Offline": "1" }) })).rejects.toThrow();
  });

  describe("serving from the cache", () => {
    const stored = (daysOld: number) =>
      new Response("{}", { headers: { Date: new Date(Date.now() - daysOld * 86_400_000).toUTCString() } });
    const retention = (days?: number) =>
      vi.stubGlobal("caches", {
        open: async () => ({ match: async () => (days ? new Response(String(days)) : undefined) }),
      });

    test("marks the answer and honours the retention preference", async () => {
      retention(1);
      expect(await plugins.fromCache({ cachedResponse: stored(2) })).toBeNull();
      retention(30);
      expect((await plugins.fromCache({ cachedResponse: stored(2) }))?.headers.get("X-HB-Cache")).toBe("hit");
    });

    test("keeps seven days by default, and nothing when the server is demanded", async () => {
      retention();
      expect(await plugins.fromCache({ cachedResponse: stored(8) })).toBeNull();
      const event = Object.assign(new Event("fetch"), { request: req(api, { "X-HB-Network-Only": "1" }) });
      expect(await plugins.fromCache({ cachedResponse: stored(0), event })).toBeNull();
    });
  });
});
