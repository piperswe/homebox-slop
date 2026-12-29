/*
 * Answers cached before total value had one definition hold other totals under
 * the same names. The first activation with this script removes them, so that
 * going offline right after the upgrade cannot show an old total as a new one.
 * Everything else that was cached for offline use stays.
 */
if (typeof ServiceWorkerGlobalScope !== "undefined" && globalThis instanceof ServiceWorkerGlobalScope) {
  const done = "/__hb-offline/totals-upgraded";

  const removeOldTotals = async () => {
    const config = await caches.open("hb-offline-config");
    if (await config.match(done)) return;

    if (await caches.has("hb-api-v1")) {
      const cache = await caches.open("hb-api-v1");
      for (const request of await cache.keys()) {
        const { pathname } = new URL(request.url);
        if (/\/api\/v1\/(?:value|groups\/statistics(?:\/[^/]+)*)\/?$/.test(pathname)) {
          await cache.delete(request);
        } else if (/\/api\/v1\/entities\/?$/.test(pathname)) {
          // The rows of a listing are as good as before; only its total goes.
          // The headers keep telling how old it is.
          const response = await cache.match(request);
          // The browser may have dropped it since the keys were listed.
          if (!response) continue;
          const list = await response.json().catch(() => null);
          if (list && list.totalPrice !== undefined) {
            delete list.totalPrice;
            const { status, statusText, headers } = response;
            await cache.put(request, new Response(JSON.stringify(list), { status, statusText, headers }));
          }
        }
      }
    }
    await config.put(done, new Response("1"));
  };

  globalThis.addEventListener("activate", event => {
    event.waitUntil(removeOldTotals());
  });
}
