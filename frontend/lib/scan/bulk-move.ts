import { parseScanResult } from "../../composables/utils";
import type { UserClient } from "../api/user";
import type { EntityOut } from "../api/types/data-contracts";
import type { TResponse } from "../requests";
import { findBoxEntities, type MatchingMode } from "../box-code/match";
import { matchRules, type LabelRule } from "../box-code/rules";
import { boxCandidates } from "../box-code/scan";
import { normalizeAssetId } from "../box-finder/target";
import { isProductFormat, parseAssetId, stripBase } from "./classify";

const REQUEST_TIMEOUT_MS = 10_000;
const ENTITY_PATH = /^\/(?:item|location)\/([\da-f]{8}(?:-[\da-f]{4}){3}-[\da-f]{12})\/?$/i;
const ASSET_PATH = /^\/a\/(\d+(?:-\d+)?)\/?$/i;

export const moveRequestSignal = () => AbortSignal.timeout(REQUEST_TIMEOUT_MS);

function liveData<T>(result: TResponse<T>): T {
  if (result.error || result.fromCache || result.refused) throw new Error("Live inventory lookup failed");
  return result.data;
}

function liveList<T>(result: TResponse<T[]>): T[] {
  const data = liveData(result);
  if (!Array.isArray(data)) throw new Error("Invalid inventory list");
  return data;
}

function liveEntries<T extends { id: string }>(result: TResponse<{ items: T[] }>): T[] {
  const data = liveData(result);
  if (!Array.isArray(data?.items) || data.items.some(entry => typeof entry?.id !== "string" || !entry.id)) {
    throw new Error("Invalid inventory entries");
  }
  return data.items;
}

export async function readMoveEntity(api: UserClient, id: string) {
  const entity = liveData(await api.items.getLive(id, undefined, moveRequestSignal()));
  if (entity?.id !== id || typeof entity.archived !== "boolean" || typeof entity.name !== "string") {
    throw new Error("Invalid inventory entity");
  }
  return entity;
}

type Label = { kind: "entity" | "asset" | "printedAsset"; id: string } | { kind: "foreign" | "other" };

export function bulkMoveLabel(raw: string, format: string, origin: string, base: string): Label {
  if (isProductFormat(format)) return { kind: "other" };
  const url = raw.startsWith("/") && !raw.startsWith("//") ? new URL(raw, origin) : parseScanResult(raw);
  if (url) {
    const path = stripBase(url.pathname, base);
    const entity = ENTITY_PATH.exec(path);
    const asset = ASSET_PATH.exec(path);
    if (url.origin !== origin) return { kind: "foreign" };
    if (entity) return { kind: "entity", id: entity[1]!.toLowerCase() };
    if (asset && normalizeAssetId(asset[1]!)) return { kind: "asset", id: asset[1]! };
    return { kind: "other" };
  }
  const asset = parseAssetId(raw, format);
  return asset ? { kind: "printedAsset", id: asset } : { kind: "other" };
}

type Resolution = { entity: EntityOut } | { reason: "invalid" | "ambiguous" | "foreign" };

export function validMoveEntity(entity: EntityOut, destination: boolean): boolean {
  return !entity.archived && Boolean(entity.entityType?.isLocation) === destination;
}

export async function resolveMoveLabel(
  api: UserClient,
  scan: { rawValue: string; format: string },
  options: {
    destination: boolean;
    origin: string;
    base: string;
    rules: LabelRule[];
    mode: MatchingMode;
  }
): Promise<Resolution> {
  const { rawValue: raw, format } = scan;
  const { destination, origin, base, rules, mode } = options;
  const label = bulkMoveLabel(raw, format, origin, base);
  const ids = new Set<string>();
  const isAsset = label.kind === "asset" || label.kind === "printedAsset";
  const matches = async (includeArchived: boolean) => {
    const result = await findBoxEntities(
      {
        getAll: async query => ({
          data: {
            items: liveEntries(
              await api.items.getAll(
                { ...query, live: 1, includeArchived, page: -1, pageSize: -1 },
                undefined,
                moveRequestSignal()
              )
            ),
          },
          error: false,
        }),
        get: async id => ({
          data: await readMoveEntity(api, id),
          error: false,
        }),
        fields: {
          getAllValues: async field => ({
            data: liveList(
              await api.items.fields.getAllValues(field, {
                live: 1,
                signal: moveRequestSignal(),
              })
            ),
            error: false,
          }),
        },
      },
      { raw, format, codes: boxCandidates(raw, rules) },
      includeArchived ? "compatible" : mode
    );
    return result.entries;
  };

  if (label.kind === "foreign" && (!destination || !matchRules(rules, raw).length)) return { reason: "foreign" };
  if (!destination && label.kind === "printedAsset") {
    if (matchRules(rules, raw).length || (await matches(true)).length) return { reason: "ambiguous" };
  }
  if (destination && label.kind !== "entity" && label.kind !== "asset") {
    for (const entry of await matches(false)) {
      if (entry.entityType?.isLocation && !entry.archived) ids.add(entry.id);
    }
  }
  if (label.kind === "entity") ids.add(label.id);
  let assetEntity: EntityOut | undefined;
  if (isAsset) {
    const entries = liveEntries(
      await api.assets.get(label.id, 1, 2, {
        live: 1,
        signal: moveRequestSignal(),
      })
    );
    if (entries.length > 1) return { reason: "ambiguous" };
    if (entries[0]) {
      ids.add(entries[0].id);
      assetEntity = await readMoveEntity(api, entries[0].id);
      if (normalizeAssetId(assetEntity.assetId) !== normalizeAssetId(label.id)) return { reason: "invalid" };
    }
  }
  if (ids.size !== 1) return { reason: ids.size ? "ambiguous" : "invalid" };
  const entity = assetEntity ?? (await readMoveEntity(api, [...ids][0]!));
  if (!validMoveEntity(entity, destination)) return { reason: "invalid" };
  return { entity };
}
