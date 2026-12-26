/** Garage data is always fetched for the current session and collection. */
export const isGarageRequest = ({ url }: { url: URL }): boolean =>
  /\/api\/v1\/(?:garage|maintenance|entities\/[^/]+\/(?:vehicle|meters|maintenance|visits|service-history|service-operations|historical-services|equipment-roles|schedules|catalog|appointments|installations|components|tire-sets|wheel-item|wheel-measurements|garage-ownership|ownership-costs|buyer-history|capture|issues|inspections|inspection-checklists|restoration-projects|energy))(?:\/|$)/.test(
    url.pathname
  ) ||
  (/\/api\/v1\/entities\/[^/]+\/attachments\/[^/]+$/.test(url.pathname) &&
    (url.searchParams.has("garagePhoto") || url.searchParams.has("garageEvidence")));
