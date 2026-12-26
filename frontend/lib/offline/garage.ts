import "../../public/garage-cache-upgrade.js";

type GarageCacheWorker = typeof globalThis & { homeboxGarageRequest: (request: { url: URL }) => boolean };

// Workbox serializes this callback into the worker, which loads the same
// matcher used by the activation cleanup before registering its routes.
export const isGarageRequest = (request: { url: URL }): boolean =>
  (globalThis as GarageCacheWorker).homeboxGarageRequest(request);
