/** Decides what a scanned code means. Pure, so the scanner dialog and AR mode agree. */
import { parseScanResult } from "../../composables/utils";

export type ScanTarget = {
  entityType: "item" | "location" | "asset" | "tag";
  id: string;
};

const ENTITY_TYPES: Record<string, ScanTarget["entityType"]> = {
  a: "asset",
  item: "item",
  location: "location",
  tag: "tag",
};

/** Normalizes format names across engines ("DATA_MATRIX", "data_matrix", "DataMatrix", "Code 128"). */
export const normalizeFormat = (format: string) => format.toLowerCase().replace(/[-_\s]/g, "");

const PRODUCT_FORMATS = new Set(["ean13", "ean8", "upca", "upce", "upceanextension", "isbn"]);

const LINEAR_FORMATS = new Set([
  "codabar",
  "code39",
  "code39std",
  "code39ext",
  "code32",
  "pzn",
  "code93",
  "code128",
  "itf",
  "itf14",
  "databar",
  "databaromni",
  "databarstk",
  "databarstkomni",
  "databarltd",
  "databarexp",
  "databarexpstk",
  "databarexpanded",
  "databarlimited",
  "eanupc",
  "ean13",
  "ean8",
  "ean5",
  "ean2",
  "isbn",
  "upca",
  "upce",
  "upceanextension",
  "telepen",
  "telepenalpha",
  "telepennumeric",
  "dxfilmedge",
  "rss14",
  "rssexpanded",
]);

/** Symbologies without a mandatory check digit that can return partial reads when cropped. */
const UNCHECKED_LINEAR_FORMATS = new Set(["itf", "itf14", "codabar", "code39", "code39std", "code39ext", "dxfilmedge"]);

/** Symbologies with strong error correction or mandatory check digits trusted for bare numeric asset IDs. */
const CHECKED_ASSET_FORMATS = new Set([
  "qrcode",
  "qrcodemodel1",
  "qrcodemodel2",
  "microqrcode",
  "rmqrcode",
  "datamatrix",
  "aztec",
  "azteccode",
  "aztecrune",
  "pdf417",
  "compactpdf417",
  "micropdf417",
  "maxicode",
  "code128",
]);

const DASHED_ASSET_FORMATS = new Set(["code39", "code39std", "code39ext"]);
const CODE39_ALPHABET = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ-. $/+%";

/**
 * Historically our Code 39 writer appended an optional Mod-43 character,
 * but our readers returned it as data. A numeric check character may make
 * an old label look like a different asset (000-0070 is not asset 70).
 * Require the canonical printed form and reject a long payload that could
 * instead be an older label with its final checksum still attached. Even
 * when only one interpretation exists in inventory, never guess.
 */
function safeCode39Asset(text: string): boolean {
  if (!/^\d{3}-\d{3,}$/.test(text)) return false;
  if (text.length === 7) return true;
  if (text.startsWith("0")) return false; // Longer asset IDs cannot have redundant leading zeroes.
  const prefix = text.slice(0, -1);
  const sum = [...prefix].reduce((total, character) => total + CODE39_ALPHABET.indexOf(character), 0);
  return CODE39_ALPHABET[sum % 43] !== text.at(-1);
}

export function isProductFormat(format: string): boolean {
  return PRODUCT_FORMATS.has(normalizeFormat(format));
}

export function isLinearFormat(format: string): boolean {
  return LINEAR_FORMATS.has(normalizeFormat(format));
}

export function needsConfirmation(format: string): boolean {
  return UNCHECKED_LINEAR_FORMATS.has(normalizeFormat(format));
}

/**
 * A code holding nothing but an asset ID. Linear readers without mandatory
 * check digits (ITF especially) can produce partial numeric reads, so bare
 * digits are trusted only from symbologies that check their contents, and the
 * dashed form also from Code 39, which label templates can print.
 */
export function parseAssetId(raw: string, format: string): string | null {
  const text = raw.trim();
  const symbology = normalizeFormat(format);
  const checked = CHECKED_ASSET_FORMATS.has(symbology);
  const dashed =
    (/^\d{3}-\d{3,}$/.test(text) && checked) || (DASHED_ASSET_FORMATS.has(symbology) && safeCode39Asset(text));
  const bare = /^\d{1,6}$/.test(text) && checked;
  return (dashed || bare) && /[1-9]/.test(text) ? text : null;
}

export function stripBase(pathname: string, base: string): string {
  const prefix = base.replace(/\/+$/, "");
  if (!prefix || !pathname.toLowerCase().startsWith(prefix.toLowerCase())) return pathname;
  const rest = pathname.slice(prefix.length);
  if (rest === "") return "/";
  return rest.startsWith("/") ? rest : pathname;
}

// Only a relative path beginning with a single slash is local. Separate the
// query/fragment without rewriting any characters in the entity identifier.
function relativeScanPath(raw: string): string | null {
  if (!raw.startsWith("/") || raw.startsWith("//") || raw.includes("\\")) return null;
  return raw.split(/[?#]/, 1)[0] ?? null;
}

/** Case-insensitive so uppercase-encoded codes resolve to the right entity. */
function matchEntityPath(pathname: string): ScanTarget | null {
  const match = pathname.match(/^\/(a|item|location|tag)\/([a-zA-Z0-9_-]+)(?=\/|$)/i);
  return match ? { entityType: ENTITY_TYPES[match[1]!.toLowerCase()]!, id: match[2]! } : null;
}

/** The route the scanner dialog should open, or null when the code is not a place in the app. */
export function scanDestination(raw: string, format: string, base = "/"): string | null {
  if (isProductFormat(format)) return null;

  if (raw.startsWith("/")) {
    const pathname = relativeScanPath(raw);
    if (pathname === null) return null;
    const path = stripBase(pathname, base);
    return matchEntityPath(path) ? path : null;
  }

  const url = parseScanResult(raw);
  if (url) {
    const path = stripBase(url.pathname, base);
    return relativeScanPath(path);
  }

  const assetId = parseAssetId(raw, format);
  return assetId ? `/assets/${assetId}` : null;
}

/** The entity AR mode should overlay. URLs from other sites are ignored. */
export function parseHomeboxTarget(
  raw: string,
  format: string,
  { origin, base = "/" }: { origin?: string; base?: string }
): ScanTarget | null {
  let pathname: string;
  if (raw.startsWith("/")) {
    const path = relativeScanPath(raw);
    if (path === null) return null;
    pathname = path;
  } else {
    const url = parseScanResult(raw);
    if (!url) {
      const assetId = parseAssetId(raw, format);
      return assetId ? { entityType: "asset", id: assetId } : null;
    }
    if (url.origin !== origin) return null;
    pathname = url.pathname;
  }
  return matchEntityPath(stripBase(pathname, base));
}
