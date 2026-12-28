import type { ConnectorGrantView } from "~/lib/api/types/data-contracts";

export function isConnectorGrantActive(grant: ConnectorGrantView, now = Date.now()) {
  return !grant.revokedAt && new Date(grant.expiresAt).valueOf() > now;
}

// Rotation can reuse the binding ID; a new expiration or scope indicates that
// the visible grant is no longer the issuance whose secret was returned.
export function sameActiveConnectorIssuance(current: ConnectorGrantView, issued: ConnectorGrantView, now = Date.now()) {
  return (
    isConnectorGrantActive(current, now) &&
    current.id === issued.id &&
    current.source === issued.source &&
    (current.meterId ?? null) === (issued.meterId ?? null) &&
    current.allowReadings === issued.allowReadings &&
    current.allowSummary === issued.allowSummary &&
    new Date(current.expiresAt).valueOf() === new Date(issued.expiresAt).valueOf()
  );
}
