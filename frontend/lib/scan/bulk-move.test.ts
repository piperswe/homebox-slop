import { describe, expect, it, vi } from "vitest";
import type { UserClient } from "../api/user";
import { bulkMoveLabel, readMoveEntity, resolveMoveLabel, validMoveEntity } from "./bulk-move";

const id = "a6de2c36-b2e3-452f-afa3-5acddd149135";
const options = {
  origin: "https://inventory.example",
  base: "/homebox/",
  destination: false,
};

const read = (rawValue: string) => ({ rawValue, format: "qr_code" });

function fixture({ cached = false, duplicate = false } = {}) {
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
    fromCache: cached,
  });
  const getAll = vi.fn(() => {
    throw new Error("Legacy lookup must not be used");
  });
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

  it("uses the native asset even when legacy custom fields exist", async () => {
    const { api, getAll } = fixture();
    await expect(resolveMoveLabel(api, read("12"), { ...options, destination: true })).resolves.toMatchObject({
      entity: { id },
    });
    expect(getAll).not.toHaveBeenCalled();
  });

  it("rejects duplicates and cached asset responses", async () => {
    const { api } = fixture({ duplicate: true });
    await expect(resolveMoveLabel(api, read("12"), options)).resolves.toEqual({
      reason: "ambiguous",
    });
    const cached = fixture({ cached: true });
    await expect(resolveMoveLabel(cached.api, read("12"), options)).rejects.toThrow("Live inventory lookup failed");
    expect(cached.get).toHaveBeenCalled();
  });
  it("fails closed when a successful lookup response has a truncated body", async () => {
    const { api, get, getLive } = fixture();
    get.mockResolvedValueOnce({ data: {} });
    await expect(resolveMoveLabel(api, read("12"), options)).rejects.toThrow("Invalid inventory entries");
    expect(get).toHaveBeenCalled();
    getLive.mockResolvedValueOnce({ data: {} });
    await expect(resolveMoveLabel(api, read(`/homebox/item/${id}`), options)).rejects.toThrow(
      "Invalid inventory entity"
    );
  });

  it.each([undefined, null, {}, { isLocation: null }, { isLocation: "false" }, { isLocation: 0 }])(
    "rejects an unverified entity type %j in both scan and pre-write lookups",
    async entityType => {
      const { api, getLive } = fixture();
      const response = {
        data: {
          id,
          name: "Unknown",
          archived: false,
          assetId: "000-012",
          entityType,
        },
      };
      getLive.mockResolvedValue(response);
      await expect(resolveMoveLabel(api, read(`/homebox/item/${id}`), options)).rejects.toThrow(
        "Invalid inventory entity"
      );
      await expect(resolveMoveLabel(api, read("12"), options)).rejects.toThrow("Invalid inventory entity");
      await expect(readMoveEntity(api, id)).rejects.toThrow("Invalid inventory entity");
      expect(validMoveEntity(response.data as unknown as Awaited<ReturnType<typeof readMoveEntity>>, false)).toBe(
        false
      );
      expect(validMoveEntity(response.data as unknown as Awaited<ReturnType<typeof readMoveEntity>>, true)).toBe(false);
    }
  );

  it("accepts an explicit item role and rejects an archived item", async () => {
    const { api, getLive } = fixture();
    const data = {
      id,
      name: "Cable",
      archived: false,
      assetId: "000-012",
      entityType: { isLocation: false },
    };
    getLive.mockResolvedValue({ data });
    await expect(resolveMoveLabel(api, read(`/homebox/location/${id}`), options)).resolves.toEqual({ entity: data });
    await expect(resolveMoveLabel(api, read("12"), options)).resolves.toEqual({
      entity: data,
    });
    await expect(resolveMoveLabel(api, read("12"), { ...options, destination: true })).resolves.toEqual({
      reason: "invalid",
    });
    getLive.mockResolvedValue({ data: { ...data, archived: true } });
    await expect(resolveMoveLabel(api, read("12"), options)).resolves.toEqual({
      reason: "invalid",
    });
  });

  it.each(["000-0070", "000-0081", "000-042%"])(
    "does not resolve a legacy checked Code 39 label %s",
    async rawValue => {
      const { api, get, getLive } = fixture();
      // Even if the binding for a wrong numeric asset exists, no lookup (and
      // thus no move) may happen for an ambiguous old payload.
      await expect(resolveMoveLabel(api, { rawValue, format: "Code39" }, options)).resolves.toEqual({
        reason: "invalid",
      });
      expect(get).not.toHaveBeenCalled();
      expect(getLive).not.toHaveBeenCalled();
    }
  );

  it.each(["000-007", "000-008", "000-042"])("looks up only the Code 39 asset %s", async rawValue => {
    const { api, get, getLive } = fixture();
    getLive.mockResolvedValueOnce({
      data: {
        id,
        name: "Cable",
        archived: false,
        assetId: rawValue,
        entityType: { isLocation: false },
      },
    });
    await expect(resolveMoveLabel(api, { rawValue, format: "Code39" }, options)).resolves.toMatchObject({
      entity: { id },
    });
    expect(get).toHaveBeenCalledExactlyOnceWith(rawValue, 1, 2, expect.objectContaining({ live: 1 }));
  });

  it("does not look up an unset asset ID from an asset URL", async () => {
    const { api, get } = fixture();
    await expect(resolveMoveLabel(api, read("/homebox/a/000-000"), options)).resolves.toEqual({ reason: "invalid" });
    expect(get).not.toHaveBeenCalled();
  });
});
