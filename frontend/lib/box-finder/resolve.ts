import type { ItemsQuery } from "../api/classes/items";
import type { EntityListResult, EntityOut, EntitySummary } from "../api/types/data-contracts";
import { emptyTarget, normalizeAssetId, type BoxTarget } from "./target";

/** What the user asked to find. */
export type TargetRef = { type: "entity"; id: string; name?: string } | { type: "asset"; assetId: string };

export interface ContainerRef {
  id: string;
  name: string;
  isLocation: boolean;
  assetId: string;
}

export interface ResolvedTarget {
  target: BoxTarget;
  containers: ContainerRef[];
  contents: EntitySummary[];
  /** Nothing in the inventory matches; only the label text can be matched. */
  notFound: boolean;
}

type Response<T> = Promise<{ data: T; error: unknown }>;

/** The part of the user API resolution needs. */
export interface BoxFinderApi {
  items: {
    get(id: string): Response<EntityOut>;
    getAll(query: ItemsQuery): Response<EntityListResult>;
  };
  assets: {
    get(id: string, page?: number, pageSize?: number): Response<{ items: EntitySummary[] }>;
  };
}

async function unwrap<T>(response: Response<T>): Promise<T> {
  const { data, error } = await response;
  if (error) throw new Error("box finder lookup failed");
  return data;
}

/** Identifiers that can be matched before, or without, asking the server. */
export function targetFromRef(ref: TargetRef): BoxTarget {
  const target = emptyTarget();
  if (ref.type === "entity") {
    target.entityIds.push(ref.id.toLowerCase());
  } else {
    const assetId = normalizeAssetId(ref.assetId);
    if (assetId) target.assetIds.push(assetId);
  }
  return target;
}

/** The places an item may be looked for, most likely first. */
export function originOptions(item: EntityOut, hasChildren: boolean): TargetRef[] {
  const options: TargetRef[] = [];
  const container = item.locationId ? item.location : (item.parent ?? item.location);
  if (container) options.push({ type: "entity", id: container.id, name: container.name });

  const self: TargetRef = { type: "entity", id: item.id, name: item.name };
  if (hasChildren) options.unshift(self);
  else options.push(self);
  return options;
}

// The server ignores an empty filter and returns the whole inventory, so none of
// these may be sent without a value.

async function inLocations(api: BoxFinderApi, ids: string[]): Promise<EntitySummary[]> {
  if (ids.length === 0) return [];
  return (await unwrap(api.items.getAll({ parentIds: ids }))).items;
}

async function childItems(api: BoxFinderApi, ids: string[]): Promise<EntitySummary[]> {
  if (ids.length === 0) return [];
  return (await unwrap(api.items.getAll({ parentItemIds: ids }))).items;
}

/** Lists ignore archived entries; children and asset lookups do not. */
function active(entities: EntitySummary[] | undefined): EntitySummary[] {
  return (entities ?? []).filter(entity => !entity.archived);
}

function unique(entities: EntitySummary[]): EntitySummary[] {
  return [...new Map(entities.map(e => [e.id, e])).values()];
}

function containerRef(entity: EntitySummary | EntityOut): ContainerRef {
  return {
    id: entity.id,
    name: entity.name,
    isLocation: !!entity.entityType?.isLocation,
    assetId: entity.assetId,
  };
}

function addIdentity(target: BoxTarget, entity: EntitySummary | EntityOut) {
  const id = entity.id.toLowerCase();
  if (!target.entityIds.includes(id)) target.entityIds.push(id);
  const assetId = normalizeAssetId(entity.assetId ?? "");
  if (assetId && !target.assetIds.includes(assetId)) target.assetIds.push(assetId);
}

/** Loads one entity used as a target: its identifiers and what it holds. */
async function expandEntity(api: BoxFinderApi, id: string, target: BoxTarget) {
  const entity = await unwrap(api.items.get(id));
  const isLocation = !!entity.entityType?.isLocation;
  addIdentity(target, entity);

  let contents: EntitySummary[];
  let hasChildren = false;
  if (isLocation) {
    contents = [...active(entity.children), ...(await inLocations(api, [entity.id]))];
  } else {
    const children = await childItems(api, [entity.id]);
    hasChildren = children.length > 0;
    // A child with its own location is stored somewhere else.
    contents = children.filter(child => !child.location);
  }

  return { entity, contents, isContainer: isLocation || hasChildren };
}

async function resolveAsset(api: BoxFinderApi, assetId: string, result: ResolvedTarget) {
  // -1 asks for every entity with the number; the default stops at 50.
  const items = active((await unwrap(api.assets.get(assetId, -1, -1))).items);
  for (const found of items) {
    const { entity, contents, isContainer } = await expandEntity(api, found.id, result.target);
    result.containers.push(containerRef(entity));
    result.contents.push(...(isContainer ? contents : [found]));
  }
  result.notFound = items.length === 0;
}

export async function resolveTarget(api: BoxFinderApi, ref: TargetRef): Promise<ResolvedTarget> {
  const result: ResolvedTarget = {
    target: targetFromRef(ref),
    containers: [],
    contents: [],
    notFound: false,
  };

  if (ref.type === "entity") {
    const { entity, contents } = await expandEntity(api, ref.id, result.target);
    result.containers.push(containerRef(entity));
    result.contents.push(...contents);
  } else {
    const assetId = normalizeAssetId(ref.assetId);
    if (assetId) await resolveAsset(api, assetId, result);
    else result.notFound = true;
  }

  result.contents = unique(result.contents);
  return result;
}
