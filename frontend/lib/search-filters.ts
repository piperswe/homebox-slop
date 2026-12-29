/** The removable filters shown above the search results. */

export type InsuredFilter = "all" | "yes" | "no";

export type Named = { id: string; name: string };

export type SearchFilterState = {
  query: string;
  image: boolean;
  locations: Named[];
  tags: Named[];
  entityTypes: Named[];
  includeArchived: boolean;
  insured: string;
  onlyWithPhoto: boolean;
  onlyWithoutPhoto: boolean;
  negateTags: boolean;
  matchAllTags: boolean;
  fields: [string, string][];
};

export type ToggleFilter = "includeArchived" | "onlyWithPhoto" | "onlyWithoutPhoto" | "negateTags" | "matchAllTags";

export type FilterChip =
  | { key: string; type: "query"; text: string }
  | { key: string; type: "image" }
  | {
      key: string;
      type: "location" | "tag" | "entityType";
      id: string;
      text: string;
    }
  | { key: string; type: "insured"; insured: "yes" | "no" }
  | { key: string; type: "toggle"; toggle: ToggleFilter }
  | { key: string; type: "field"; index: number; name: string; value: string };

const TOGGLES: ToggleFilter[] = ["includeArchived", "onlyWithPhoto", "onlyWithoutPhoto", "negateTags", "matchAllTags"];

export function filterChips(state: SearchFilterState): FilterChip[] {
  const chips: FilterChip[] = [];

  if (state.image) {
    // An image search ignores the text query.
    chips.push({ key: "image", type: "image" });
  } else if (state.query) {
    chips.push({ key: "query", type: "query", text: state.query });
  }

  for (const [type, list] of [
    ["location", state.locations],
    ["tag", state.tags],
    ["entityType", state.entityTypes],
  ] as const) {
    for (const { id, name } of list) {
      chips.push({ key: `${type}:${id}`, type, id, text: name });
    }
  }

  if (state.insured === "yes" || state.insured === "no") {
    chips.push({ key: "insured", type: "insured", insured: state.insured });
  }

  for (const toggle of TOGGLES) {
    if (state[toggle]) {
      chips.push({ key: toggle, type: "toggle", toggle });
    }
  }

  state.fields.forEach(([name, value], index) => {
    if (name && value) {
      chips.push({ key: `field:${index}`, type: "field", index, name, value });
    }
  });

  return chips;
}

const maxAssetId = "9223372036854775807";

/** The number in a "#000-001" asset ID search, or null when the text is no such search. */
export function searchedAssetId(query: string): string | null {
  const match = /^#([0-9]+(?:-[0-9]+)?)$/.exec(query);
  if (!match) return null;
  const digits = match[1]!.replace("-", "").replace(/^0+(?=[0-9])/, "");
  const tooLarge = digits.length > maxAssetId.length || (digits.length === maxAssetId.length && digits > maxAssetId);
  return tooLarge ? null : digits;
}

/** The asset ID a search looks up, or null. An image search ignores the text. */
export function assetLookup(search: { query: string; image: boolean }): string | null {
  return search.image ? null : searchedAssetId(search.query);
}

/**
 * The entity types to search. None means items only, the server's default. An
 * asset ID can be on a location, so looking one up covers every type unless
 * some were chosen.
 */
export function searchedTypeIds(search: { chosen: Named[]; all: Named[]; query: string; image: boolean }): string[] {
  if (search.chosen.length > 0) return search.chosen.map(type => type.id);
  return assetLookup(search) === null ? [] : search.all.map(type => type.id);
}

/** One spelling for the ways the server accepts an ID; anything else is left as it is. */
function canonicalId(id: string): string {
  const match =
    /^(?:urn:uuid:)?([0-9a-f]{8})-([0-9a-f]{4})-([0-9a-f]{4})-([0-9a-f]{4})-([0-9a-f]{12})$/i.exec(
      id.replace(/^\{(.*)\}$/, "$1")
    ) ?? /^([0-9a-f]{8})([0-9a-f]{4})([0-9a-f]{4})([0-9a-f]{4})([0-9a-f]{12})$/i.exec(id);
  return match ? match.slice(1).join("-").toLowerCase() : id;
}

/**
 * The entity types a link or saved search names. One that was deleted stays in
 * the filter under `missingName`, so that it matches nothing instead of quietly
 * widening the search.
 */
export function restoredTypes<T extends Named>(ids: string[], all: T[], missingName: string): (T | Named)[] {
  return [...new Set(ids.map(canonicalId))].map(id => all.find(type => type.id === id) ?? { id, name: missingName });
}

/** The `insured` API parameter; undefined leaves it unfiltered. */
export function insuredParam(filter: string): boolean | undefined {
  return filter === "yes" ? true : filter === "no" ? false : undefined;
}

/** Reads the `fields` URL parameter, which holds "name=value" once or many times. */
export function parseFieldParams(param: unknown): [string, string][] {
  const list = Array.isArray(param) ? param : typeof param === "string" ? [param] : [];
  return list.map(entry => {
    const text = String(entry);
    const split = text.indexOf("=");
    return split === -1 ? [text, ""] : [text.slice(0, split), text.slice(split + 1)];
  });
}
