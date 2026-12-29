import { LabelmakerContentType, type LabelmakerBarcodeFormatInfo } from "../../../lib/api/types/data-contracts";

/**
 * Content type compatibility between a barcode symbology and the data it encodes:
 * "any" = URLs and arbitrary text, "alphanumeric" = letters and digits, "numeric" = digits only.
 */
export type SourceContentType = "any" | "alphanumeric" | "numeric";

export interface BarcodeContentSource {
  value: string;
  labelKey: string;
  contentType: SourceContentType;
}

/** Sentinel used by the editor UI for a value typed by the user; the renderer prints it as is. */
export const FIXED_VALUE_SOURCE = "__fixed__";

// Items and locations are both entities and share every field. Only the page
// links differ, so they are listed separately.
export const entityBarcodeContentSources: BarcodeContentSource[] = [
  { value: "asset_id", labelKey: "asset_id", contentType: "numeric" },
  { value: "serial_number", labelKey: "serial_number", contentType: "alphanumeric" },
  { value: "model_number", labelKey: "model_number", contentType: "alphanumeric" },
  { value: "name", labelKey: "name", contentType: "alphanumeric" },
  { value: "location_name", labelKey: "location_name", contentType: "alphanumeric" },
  { value: "location_path", labelKey: "location_path", contentType: "any" },
  { value: "id", labelKey: "id", contentType: "any" },
];

export const linkBarcodeContentSources: BarcodeContentSource[] = [
  { value: "url", labelKey: "page_url", contentType: "any" },
  { value: "item_url", labelKey: "item_url", contentType: "any" },
  { value: "location_url", labelKey: "location_url", contentType: "any" },
  { value: "asset_url", labelKey: "asset_url", contentType: "any" },
];

const allSources = [...entityBarcodeContentSources, ...linkBarcodeContentSources];

// Names saved by templates from before the lists were merged; the renderer still resolves them
const legacySources: Record<string, string> = {
  item_name: "name",
  path: "location_path",
};

const knownSourceValues = new Set([...allSources.map(s => s.value), ...Object.keys(legacySources)]);

/** A contentSource that is not one of the named fields is a literal value the renderer encodes verbatim. */
export function isFixedValueSource(source: string | undefined | null): boolean {
  return !knownSourceValues.has(source ?? "");
}

export function isNumericFormat(format: LabelmakerBarcodeFormatInfo | undefined | null): boolean {
  return format?.contentType === LabelmakerContentType.ContentTypeNumeric;
}

export function isSourceCompatible(source: BarcodeContentSource, format: LabelmakerBarcodeFormatInfo): boolean {
  // A URL or a UUID is 36 to 80 characters: hundreds of modules in a linear
  // symbology, far more than a small label has printer dots. Only 2D codes get them.
  if (!format.is2D && source.contentType === "any") return false;
  if (format.contentType === LabelmakerContentType.ContentTypeAny) return true;
  if (format.contentType === LabelmakerContentType.ContentTypeAlphanumeric) {
    return source.contentType === "alphanumeric" || source.contentType === "numeric";
  }
  if (format.contentType === LabelmakerContentType.ContentTypeNumeric) {
    return source.contentType === "numeric";
  }
  return true;
}

export const compatibleEntitySources = (format: LabelmakerBarcodeFormatInfo) =>
  entityBarcodeContentSources.filter(s => isSourceCompatible(s, format));
export const compatibleLinkSources = (format: LabelmakerBarcodeFormatInfo) =>
  linkBarcodeContentSources.filter(s => isSourceCompatible(s, format));

/** The named source for a value (legacy names included), or undefined for a fixed value. */
export function findSource(source: string): BarcodeContentSource | undefined {
  const value = legacySources[source] ?? source;
  return allSources.find(s => s.value === value);
}

/**
 * Approximate number of modules (the narrowest bar) a linear symbology needs
 * for the content, including start, stop and check symbols. 2D codes grow in
 * both directions and are not estimated.
 */
export function estimateLinearModules(format: string, content: string): number | null {
  const n = content.length;
  if (n === 0) return null;
  switch (format) {
    case "code128": {
      // These are the printable characters accepted by the encoder's B table.
      if ([...content].some(char => char.charCodeAt(0) < 32 || char.charCodeAt(0) > 127)) return null;
      let symbols = 0;
      let inCodeC = false;
      // The renderer enters code C for four leading digits and stays there
      // for each subsequent pair. A trailing odd digit needs a switch to B.
      for (const run of content.match(/\d+|\D+/g) ?? []) {
        const usesCodeC = /^\d/.test(run) && run.length >= 4;
        if (usesCodeC) {
          if (symbols) symbols++;
          symbols += Math.floor(run.length / 2);
          if (run.length % 2) symbols += 2;
          inCodeC = run.length % 2 === 0;
        } else {
          if (inCodeC) symbols++;
          symbols += run.length;
          inCodeC = false;
        }
      }
      return 35 + 11 * symbols;
    }
    case "code39": {
      if ([...content].some(char => char.charCodeAt(0) > 127)) return null;
      // Full ASCII expands non-native characters. The renderer omits the
      // optional check symbol so scanners preserve asset IDs verbatim.
      const expanded = [...content].reduce((length, char) => length + (/^[A-Z0-9 .-]$/.test(char) ? 1 : 2), 0);
      return 13 * (expanded + 2) - 1;
    }
    case "ean13":
    case "upca":
      return 95;
    case "ean8":
      return 67;
    default:
      return null;
  }
}

/** Representative content for a data source, used to estimate barcode density before printing. */
export function sampleContentForSource(source: string): string {
  const origin = typeof window === "undefined" ? "https://homebox.example" : window.location.origin;
  const uuid = "00000000-0000-0000-0000-000000000000";
  switch (source) {
    case "item_url":
      return `${origin}/item/${uuid}`;
    case "url":
    case "location_url":
      return `${origin}/location/${uuid}`;
    case "asset_url":
      return `${origin}/a/000-001`;
    case "id":
      return uuid;
    case "asset_id":
      return "000-001";
    case "serial_number":
    case "model_number":
      return "ABC-12345678";
    case "name":
    case "item_name":
      return "Garage shelf";
    case "location_name":
      return "Garage";
    case "location_path":
    case "path":
      return "Garage > Shelf B > Box 3";
    default:
      // Fixed values are known exactly.
      return source;
  }
}

/** Printer dots are the only resolution that matters; below this many per module a 1D code will not scan. */
export const MIN_DOTS_PER_MODULE = 2;

/**
 * Printer dots per module for a linear barcode drawn `widthPx` CSS pixels wide
 * (96 dpi canvas) on a label printed at `dpi`. Null when not estimable.
 */
export function dotsPerModule(format: string, content: string, widthPx: number, dpi: number): number | null {
  const modules = estimateLinearModules(format, content);
  if (!modules || !Number.isFinite(widthPx) || !Number.isFinite(dpi) || widthPx <= 0 || dpi <= 0) return null;
  const dots = Math.trunc((widthPx * dpi) / 96);
  return dots / modules;
}
