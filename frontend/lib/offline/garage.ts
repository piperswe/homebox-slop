/** Garage data is always fetched for the current session and collection. */
export const isGarageRequest = ({ url }: { url: URL }): boolean =>
  /\/api\/v1\/(?:garage|entities\/[^/]+\/(?:vehicle|meters))(?:\/|$)/.test(url.pathname) ||
  (/\/api\/v1\/entities\/[^/]+\/attachments\/[^/]+$/.test(url.pathname) && url.searchParams.has("garagePhoto"));
