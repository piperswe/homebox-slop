import { describe, expect, it, vi } from "vitest";
import type { UserClient } from "../api/user";
import { bulkMoveLabel, resolveMoveLabel } from "./bulk-move";

const id = "a6de2c36-b2e3-452f-afa3-5acddd149135";
const options = {
  origin: "https://inventory.example",
  base: "/homebox/",
  mode: "compatible" as const,
  rules: [],
  destination: false,
};

const read = (rawValue: string) => ({ rawValue, format: "qr_code" });

function fixture({ archivedBox = false, cached = false, duplicate = false } = {}) {
  const getLive = vi.fn().mockResolvedValue({
    data: {
      id,
      name: "Garage",
      archived: false,
      assetId: "000-012",
      entityType: { isLocation: true },
    },
  });
  const get = vi.fn().mockResolvedValue({
    data: { items: duplicate ? [{ id }, { id: "duplicate" }] : [{ id }] },
  });
  const getAll = vi.fn().mockImplementation(async (query: { isLocation?: boolean; includeArchived?: boolean }) => ({
    data: {
      items: archivedBox && query.isLocation && query.includeArchived ? [{ id }] : [],
    },
    fromCache: cached,
  }));
  const api = {
    assets: { get },
    items: {
      getLive,
      getAll,
      fields: { getAllValues: vi.fn().mockResolvedValue({ data: [] }) },
    },
  } as unknown as UserClient;
  return { api, get, getLive, getAll };
}

describe("bulk move labels", () => {
  it("accepts complete local labels without interpreting an edit link or another server as an entity", () => {
    const classify = (raw: string) => bulkMoveLabel(raw, "qr_code", options.origin, options.base);
    expect(classify(`/HOMEBOX/ITEM/${id.toUpperCase()}/?print=1#label`)).toEqual({ kind: "entity", id });
    expect(classify(`/homebox/item/${id}/edit`)).toEqual({ kind: "other" });
    expect(classify(`https://other.example/homebox/item/${id}`)).toEqual({
      kind: "foreign",
    });
  });

  it("verifies the actual entity type for both UUID and asset labels", async () => {
    const { api, get } = fixture();
    const destination = { ...options, destination: true };
    await expect(resolveMoveLabel(api, read(`/homebox/item/${id}`), destination)).resolves.toMatchObject({
      entity: { id },
    });
    await expect(resolveMoveLabel(api, read("/homebox/a/000-012"), destination)).resolves.toMatchObject({
      entity: { id },
    });
    await expect(resolveMoveLabel(api, read(`/homebox/item/${id}`), options)).resolves.toEqual({ reason: "invalid" });
    expect(get).toHaveBeenCalledWith("000-012", 1, 2, expect.objectContaining({ live: 1 }));
  });

  it("rejects a numeric label already claimed by an archived box", async () => {
    const { api, get } = fixture({ archivedBox: true });
    await expect(resolveMoveLabel(api, read("12"), options)).resolves.toEqual({
      reason: "ambiguous",
    });
    expect(get).not.toHaveBeenCalled();
  });

  it("rejects duplicates and refuses to fall back to asset lookup after a cached box response", async () => {
    const { api } = fixture({ duplicate: true });
    await expect(resolveMoveLabel(api, read("12"), options)).resolves.toEqual({
      reason: "ambiguous",
    });
    const cached = fixture({ cached: true });
    await expect(resolveMoveLabel(cached.api, read("12"), options)).rejects.toThrow("Live inventory lookup failed");
    expect(cached.get).not.toHaveBeenCalled();
  });
  it("fails closed when a successful lookup response has a truncated body", async () => {
    const { api, get, getAll, getLive } = fixture();
    getAll.mockResolvedValueOnce({ data: {} });
    await expect(resolveMoveLabel(api, read("12"), options)).rejects.toThrow("Invalid inventory entries");
    expect(get).not.toHaveBeenCalled();
    getLive.mockResolvedValueOnce({ data: {} });
    await expect(resolveMoveLabel(api, read(`/homebox/item/${id}`), options)).rejects.toThrow(
      "Invalid inventory entity"
    );
  });

  it("does not look up an unset asset ID from an asset URL", async () => {
    const { api, get } = fixture();
    await expect(resolveMoveLabel(api, read("/homebox/a/000-000"), options)).resolves.toEqual({ reason: "invalid" });
    expect(get).not.toHaveBeenCalled();
  });
});
