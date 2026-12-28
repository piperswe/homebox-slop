import { describe, expect, it } from "vitest";
import { GarageConnectorSource, type ConnectorGrantView } from "./api/types/data-contracts";
import { isConnectorGrantActive, sameActiveConnectorIssuance } from "./garage-connector-state";

const now = Date.UTC(2026, 11, 27);
const grant: ConnectorGrantView = {
  id: "synthetic-grant",
  source: GarageConnectorSource.ConnectorBMW,
  meterId: "synthetic-meter",
  allowReadings: true,
  allowSummary: false,
  expiresAt: new Date(now + 1000).toISOString(),
};

describe("transient connector issuance", () => {
  it("keeps the secret for the same active issuance across a normal refresh", () => {
    expect(sameActiveConnectorIssuance({ ...grant, lastSyncAt: new Date(now).toISOString() }, grant, now)).toBe(true);
  });
  it("rejects revoked, expired, replaced, or changed-scope grants", () => {
    expect(sameActiveConnectorIssuance({ ...grant, revokedAt: new Date(now).toISOString() }, grant, now)).toBe(false);
    expect(sameActiveConnectorIssuance(grant, grant, now + 1000)).toBe(false);
    expect(isConnectorGrantActive({ ...grant, expiresAt: "invalid" }, now)).toBe(false);
    expect(sameActiveConnectorIssuance({ ...grant, id: "another" }, grant, now)).toBe(false);
    expect(sameActiveConnectorIssuance({ ...grant, expiresAt: new Date(now + 2000) }, grant, now)).toBe(false);
    expect(sameActiveConnectorIssuance({ ...grant, allowSummary: true }, grant, now)).toBe(false);
  });
});
