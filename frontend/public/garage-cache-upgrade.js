/* Shared by the worker's NetworkOnly route and activation cleanup. */
globalThis.homeboxGarageRequest = ({ url }) =>
  /\/api\/v1\/(?:garage|maintenance|entities\/[^/]+\/(?:detail-context|detail-edit|vehicle|meters|maintenance|visits|service-history|service-operations|historical-services|equipment-roles|schedules|catalog|appointments|installations|components|tire-sets|wheel-item|wheel-measurements|garage-ownership|ownership-costs|buyer-history|capture|issues|inspections|inspection-checklists|restoration-projects|energy|connectors|connector-drafts))(?:\/|$)/.test(
    url.pathname
  ) ||
  (/\/api\/v1\/entities\/[^/]+\/attachments\/[^/]+$/.test(url.pathname) &&
    (url.searchParams.has("garagePhoto") || url.searchParams.has("garageEvidence")));

if (typeof ServiceWorkerGlobalScope !== "undefined" && globalThis instanceof ServiceWorkerGlobalScope) {
  // Remove Garage data left by older workers without disturbing ordinary offline inventory.
  globalThis.addEventListener("activate", event => {
    event.waitUntil(
      caches.keys().then(names =>
        Promise.all(
          names.map(async name => {
            const cache = await caches.open(name);
            const requests = await cache.keys();
            await Promise.all(
              requests
                .filter(request => globalThis.homeboxGarageRequest({ url: new URL(request.url) }))
                .map(request => cache.delete(request))
            );
          })
        )
      )
    );
  });
}
