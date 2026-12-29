import { parseScanResult } from "../../composables/utils";

/** Everything that identifies the container being looked for. */
export interface BoxTarget {
  /** Lower-cased entity UUIDs. */
  entityIds: string[];
  /** Asset IDs without dashes or leading zeros. */
  assetIds: string[];
}

export function emptyTarget(): BoxTarget {
  return { entityIds: [], assetIds: [] };
}

export function normalizeAssetId(value: string): string | null {
  const digits = value.trim().replace(/^#/, "").replace(/-/g, "");
  if (!/^\d+$/.test(digits)) return null;
  return digits.replace(/^0+/, "") || null;
}

/** Text on a label is only an asset ID when written the way HomeBox prints it. */
export function assetIdFromLabel(value: string): string | null {
  const text = value.trim();
  return /^#/.test(text) || /^\d{3}-\d{3,}$/.test(text) ? normalizeAssetId(text) : null;
}

const maxAssetId = "9223372036854775807";

function inAssetRange(digits: string | null): string | null {
  if (!digits || digits.length > maxAssetId.length || (digits.length === maxAssetId.length && digits > maxAssetId)) {
    return null;
  }
  return digits;
}

/** Typed input may also be the six digits without the dash. */
export function assetIdFromInput(value: string): string | null {
  const text = value.trim();
  return inAssetRange(/^\d{6,}$/.test(text) ? normalizeAssetId(text) : assetIdFromLabel(text));
}

/** The picker writes canonical decimal digits, including short asset IDs. */
export function assetIdFromQuery(value: string): string | null {
  return /^[1-9]\d*$/.test(value) ? inAssetRange(value) : assetIdFromInput(value);
}

export type ScannedUrl = {
  kind: "entity" | "asset";
  id: string;
  sameOrigin: boolean;
};

export function parseEntityUrl(raw: string): ScannedUrl | null {
  const text = raw.trim();
  let pathname: string;
  let sameOrigin: boolean;
  if (text.startsWith("/")) {
    const origin = globalThis.location?.origin ?? "http://localhost";
    if (
      text.includes("\\") ||
      Array.from(text).some(character => character.charCodeAt(0) < 32 || character.charCodeAt(0) === 127)
    ) {
      return null;
    }
    try {
      const url = new URL(text, origin);
      pathname = url.pathname;
      sameOrigin = url.origin === origin;
    } catch {
      return null;
    }
  } else {
    const url = parseScanResult(text);
    if (!url) return null;
    pathname = url.pathname;
    sameOrigin = url.origin === globalThis.location?.origin;
  }

  // Anchored at the end so installs under a subpath still match.
  const match = pathname.match(/\/(item|location|a)\/([a-z0-9-]+)\/?$/i);
  if (!match) return null;
  const kind = match[1]!.toLowerCase() === "a" ? "asset" : "entity";
  return { kind, id: match[2]!.toLowerCase(), sameOrigin };
}

export function matchesTarget(raw: string, target: BoxTarget): boolean {
  const text = raw.trim();
  if (!text) return false;

  const url = parseEntityUrl(text);
  if (url?.kind === "entity" && target.entityIds.includes(url.id)) return true;
  if (url?.kind === "asset" && (url.sameOrigin || /^\d{3}-\d{3,}$/.test(url.id))) {
    const assetId = normalizeAssetId(url.id);
    if (assetId && target.assetIds.includes(assetId)) return true;
  }

  const lower = text.toLowerCase();
  if (target.entityIds.includes(lower)) return true;
  const assetId = assetIdFromLabel(text);
  if (assetId && target.assetIds.includes(assetId)) return true;

  return false;
}
