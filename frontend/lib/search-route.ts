import type { LocationQueryRaw } from "vue-router";

export const attachmentSearchDefaults = {
  attachmentQuery: "",
  attachmentCategory: "",
  attachmentDescription: "",
  attachmentDateFrom: "",
  attachmentDateTo: "",
  attachmentVersion: "",
  attachmentVendor: "",
  attachmentPlatform: "",
  attachmentOS: "",
  attachmentOSVersion: "",
  attachmentArchitecture: "",
};

export const searchRouteDefaults = {
  ...attachmentSearchDefaults,
  q: "",
  page: 1,
  archived: false,
  fieldSelector: false,
  negateTags: false,
  matchAllTags: false,
  insured: "all",
  onlyWithoutPhoto: false,
  onlyWithPhoto: false,
  orderBy: "relevance",
  orderDirection: "asc",
  loc: [] as string[],
  tag: [] as string[],
  entityTypeIds: [] as string[],
  fields: [] as string[],
};

export type SearchRouteState = typeof searchRouteDefaults;

function first(param: unknown): unknown {
  return Array.isArray(param) ? param[0] : param;
}

function text(param: unknown, fallback = ""): string {
  const value = first(param);
  return typeof value === "string" ? value : fallback;
}

function flag(param: unknown): boolean {
  const value = first(param);
  return value === true || value === "true";
}

function strings(param: unknown): string[] {
  return (Array.isArray(param) ? param : [param]).filter(
    (value): value is string => typeof value === "string" && value !== ""
  );
}

function oneOf(param: unknown, values: string[], fallback: string): string {
  const value = text(param);
  return values.includes(value) ? value : fallback;
}

/** Parse a complete URL state. Omitted filters are defaults, not previous values. */
export function readSearchRoute(query: Record<string, unknown>): SearchRouteState {
  const rawPage = first(query.page);
  const page = typeof rawPage === "number" || typeof rawPage === "string" ? Number(rawPage) : 1;
  const fields = strings(query.fields);
  const withPhoto = flag(query.onlyWithPhoto);
  return {
    attachmentQuery: text(query.attachmentQuery),
    attachmentCategory: text(query.attachmentCategory),
    attachmentDescription: text(query.attachmentDescription),
    attachmentDateFrom: text(query.attachmentDateFrom),
    attachmentDateTo: text(query.attachmentDateTo),
    attachmentVersion: text(query.attachmentVersion),
    attachmentVendor: text(query.attachmentVendor),
    attachmentPlatform: text(query.attachmentPlatform),
    attachmentOS: text(query.attachmentOS),
    attachmentOSVersion: text(query.attachmentOSVersion),
    attachmentArchitecture: text(query.attachmentArchitecture),
    q: text(query.q),
    page: Number.isSafeInteger(page) && page > 0 ? page : 1,
    archived: flag(query.archived),
    fieldSelector: flag(query.fieldSelector) || fields.length > 0,
    negateTags: flag(query.negateTags),
    matchAllTags: flag(query.matchAllTags),
    insured: oneOf(query.insured, ["all", "yes", "no"], "all"),
    onlyWithoutPhoto: !withPhoto && flag(query.onlyWithoutPhoto),
    onlyWithPhoto: withPhoto,
    orderBy: oneOf(
      query.orderBy,
      [
        "relevance",
        "name",
        "createdAt",
        "updatedAt",
        "assetId",
        "purchasePrice",
        "estimatedMarketValue",
        "location",
        "quantity",
        "insured",
        "archived",
      ],
      "relevance"
    ),
    orderDirection: oneOf(query.orderDirection, ["asc", "desc"], "asc"),
    loc: strings(query.loc),
    tag: strings(query.tag),
    entityTypeIds: strings(query.entityTypeIds),
    fields,
  };
}

/** Saved records may be malformed or from an older release. Only restore known URL query values. */
export function parseSavedSearchQuery(raw: string | undefined): LocationQueryRaw | null {
  if (!raw) return null;
  try {
    const decoded: unknown = JSON.parse(raw);
    if (!decoded || typeof decoded !== "object" || Array.isArray(decoded)) return null;
    const result: LocationQueryRaw = {};
    const validScalar = (value: unknown) =>
      value === null || typeof value === "string" || typeof value === "number" || typeof value === "boolean";
    for (const [key, value] of Object.entries(decoded)) {
      if (!Object.hasOwn(searchRouteDefaults, key)) continue;
      if (Array.isArray(value)) {
        if (!value.every(validScalar)) return null;
        result[key] = value.map(entry => (entry === null ? null : String(entry)));
      } else {
        if (!validScalar(value)) return null;
        result[key] = value === null ? null : String(value);
      }
    }
    return result;
  } catch {
    return null;
  }
}

/** Saved search IDs are local bookkeeping, not authentication tokens. HTTP can lack randomUUID. */
export function newSavedSearchId(randomUUID?: () => string): string {
  return randomUUID ? randomUUID() : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 14)}`;
}

/** Tree expansion URLs contain short UUID prefixes and boolean expanded flags. */
export function parseTreeState(param: unknown): Record<string, boolean> | null {
  if (typeof param !== "string") return null;
  try {
    const decoded: unknown = JSON.parse(param);
    if (!decoded || typeof decoded !== "object" || Array.isArray(decoded)) return null;
    return Object.fromEntries(
      Object.entries(decoded).filter(([key, value]) => /^[a-f0-9]{8}$/i.test(key) && typeof value === "boolean")
    );
  } catch {
    return null;
  }
}
