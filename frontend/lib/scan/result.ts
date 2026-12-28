import type { ReaderOptions, ReadResult } from "zxing-wasm/reader";

export interface BarcodeGeometry {
  boundingBox: { x: number; y: number; width: number; height: number };
  cornerPoints: Array<{ x: number; y: number }>;
}

export interface DetectedBarcode extends BarcodeGeometry {
  rawValue: string;
  format: string;
}

export interface ScanFrame {
  width: number;
  height: number;
  barcodes: DetectedBarcode[];
  unreadable: BarcodeGeometry[];
}

function readGeometry({ topLeft, topRight, bottomRight, bottomLeft }: ReadResult["position"]): BarcodeGeometry {
  const cornerPoints = [topLeft, topRight, bottomRight, bottomLeft].map(({ x, y }) => ({ x, y }));
  const xs = cornerPoints.map(p => p.x);
  const ys = cornerPoints.map(p => p.y);
  const x = Math.min(...xs);
  const y = Math.min(...ys);
  return { cornerPoints, boundingBox: { x, y, width: Math.max(...xs) - x, height: Math.max(...ys) - y } };
}

export function hasBarcodeArea({ cornerPoints }: BarcodeGeometry): boolean {
  if (cornerPoints.length !== 4 || cornerPoints.some(({ x, y }) => !Number.isFinite(x) || !Number.isFinite(y))) {
    return false;
  }
  const doubleArea = cornerPoints.reduce((sum, point, i) => {
    const next = cornerPoints[(i + 1) % cornerPoints.length]!;
    return sum + point.x * next.y - point.y * next.x;
  }, 0);
  return Math.abs(doubleArea) > 0;
}

/** ZXing can return duplicates and phantom rMQR strips around damaged square QR symbols. */
export function mapUnreadableResults(results: ReadResult[]): BarcodeGeometry[] {
  const candidates = results
    .filter(result => !result.isValid)
    .map(result => ({ format: result.format, geometry: readGeometry(result.position) }))
    // Small error candidates commonly come from sensor noise. Thin linear codes
    // can still have good positions, so judge the longest side.
    .filter(({ geometry: { boundingBox } }) => Math.max(boundingBox.width, boundingBox.height) >= 64)
    .filter(({ geometry }) => hasBarcodeArea(geometry))
    .sort(
      (a, b) =>
        Number(a.format === "RMQRCode") - Number(b.format === "RMQRCode") ||
        boxArea(b.geometry.boundingBox) - boxArea(a.geometry.boundingBox)
    );
  const boxes: BarcodeGeometry[] = [];
  for (const { format, geometry } of candidates) {
    const box = geometry.boundingBox;
    const overlaps = boxes.some(({ boundingBox: other }) => {
      const width = Math.min(box.x + box.width, other.x + other.width) - Math.max(box.x, other.x);
      const height = Math.min(box.y + box.height, other.y + other.height) - Math.max(box.y, other.y);
      const overlap = Math.max(0, width) * Math.max(0, height);
      if (format === "RMQRCode") return overlap >= 0.2 * Math.min(boxArea(other), boxArea(box));
      return overlap >= 0.7 * boxArea(box);
    });
    if (!overlaps) boxes.push(geometry);
  }
  return boxes;
}

function boxArea({ width, height }: BarcodeGeometry["boundingBox"]): number {
  return width * height;
}

/**
 * Default ZXing-C++ reader options shared by all scanners:
 * - `formats: []` enables every readable 1D and 2D symbology.
 * - `textMode: "Plain"` preserves raw payloads (GS1, control chars) without HRI rewriting.
 * - `tryHarder`, `tryRotate`, `tryInvert`, and `tryDownscale` handle real-world camera frames
 *   including vertical/upside-down Code 128 and high-resolution sensors.
 */
export const DEFAULT_READER_OPTIONS: ReaderOptions = {
  formats: [],
  textMode: "Plain",
  tryHarder: true,
  tryRotate: true,
  tryInvert: true,
  tryDownscale: true,
  maxNumberOfSymbols: 10,
  eanAddOnSymbol: "Ignore",
};

/** Maps ZXing-C++ read results to our normalized barcode shape. */
export function mapReadResults(results: ReadResult[]): DetectedBarcode[] {
  const barcodes: DetectedBarcode[] = [];
  for (const r of results) {
    if (!r.isValid || !r.text) continue;
    let format: string = r.format;
    let rawValue = r.text;
    // ZXing-C++ reports 12-digit UPC-A codes as 13-digit leading-zero EAN13.
    // Normalize back to 12-digit UPCA so product barcode lookup uses consistent digits.
    if (format === "EAN13" && rawValue.length === 13 && rawValue.startsWith("0")) {
      format = "UPCA";
      rawValue = rawValue.slice(1);
    }
    barcodes.push({ rawValue, format, ...readGeometry(r.position) });
  }
  return barcodes;
}
