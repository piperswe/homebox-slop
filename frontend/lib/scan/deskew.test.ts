import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { describe, expect, it, vi } from "vitest";
import { prepareZXingModule, readBarcodes } from "zxing-wasm/reader";
import { renderBarcode } from "../../test/e2e/barcode";
import { createDeskewReader, DESKEW_ANGLES, rotateFrame, type PixelFrame } from "./deskew";
import {
  DEFAULT_READER_OPTIONS,
  mapReadResults,
  mapUnreadableResults,
  type BarcodeGeometry,
  type DetectedBarcode,
} from "./result";

const require = createRequire(import.meta.url);
const wasm = readFileSync(require.resolve("zxing-wasm/reader/zxing_reader.wasm"));
prepareZXingModule({
  overrides: {
    wasmBinary: wasm.buffer.slice(wasm.byteOffset, wasm.byteOffset + wasm.byteLength),
  },
});

const read = async (frame: PixelFrame) =>
  mapReadResults(await readBarcodes(frame as ImageData, DEFAULT_READER_OPTIONS));

/** A wide, short 1D tape label, with quiet zones, against a camera-sized backdrop. */
async function tapeLabel(): Promise<PixelFrame> {
  const symbol = await renderBarcode("123-456", "Code128");
  const start = Math.floor(symbol.height / 2) * symbol.width;
  const line = symbol.pixels.slice(start, start + symbol.width);
  const width = 640;
  const height = 480;
  const data = new Uint8ClampedArray(width * height * 4).fill(255);
  const labelWidth = 448;
  for (let y = 0; y < 34; y++) {
    for (let x = 0; x < labelWidth; x++) {
      const v = line[Math.floor((x * symbol.width) / labelWidth)]!;
      const i = 4 * ((180 + y) * width + 96 + x);
      data[i] = data[i + 1] = data[i + 2] = v;
    }
  }
  return { width, height, data };
}

/** A QR symbol whose finder pattern remains, but whose data has a missing block. */
async function damagedLabel(hole: number): Promise<PixelFrame> {
  const symbol = await renderBarcode("Damaged inventory code fixture", "QRCode", { scale: 1, addQuietZones: false });
  const width = 200;
  const height = 172;
  const scaled = 66;
  const data = new Uint8ClampedArray(width * height * 4).fill(255);
  for (let y = 0; y < scaled; y++) {
    for (let x = 0; x < scaled; x++) {
      if (x >= 16 && x < 16 + hole && y >= 22 && y < 22 + hole) continue;
      const source = Math.floor((y * symbol.height) / scaled) * symbol.width + Math.floor((x * symbol.width) / scaled);
      const destination = 4 * ((45 + y) * width + 55 + x);
      data[destination] = data[destination + 1] = data[destination + 2] = symbol.pixels[source]!;
    }
  }
  return { width, height, data };
}

describe("barcode deskew", () => {
  it.each([11, -11])("reads short Code 128 labels tilted %d degrees using the real WASM reader", async degrees => {
    const straight = await tapeLabel();
    const tilted = rotateFrame(straight, degrees)!.frame;
    expect(await read(tilted)).toEqual([]);
    const decode = createDeskewReader(read);
    let result: DetectedBarcode[] = [];
    for (let i = 0; i < DESKEW_ANGLES.length && !result.length; i++) result = await decode(tilted);
    expect(result).toHaveLength(1);
    expect(result[0]).toMatchObject({
      rawValue: "123-456",
      format: "Code128",
    });
    // Geometry is in the incoming tilted frame, not the extra-rotated canvas.
    expect(result[0]!.boundingBox.width).toBeGreaterThan(300);
    expect(result[0]!.boundingBox.height).toBeGreaterThan(45);
    for (const p of result[0]!.cornerPoints) {
      expect(p.x).toBeGreaterThan(0);
      expect(p.x).toBeLessThan(tilted.width);
      expect(p.y).toBeGreaterThan(0);
      expect(p.y).toBeLessThan(tilted.height);
    }
  });

  it.each([
    [11, 20],
    [-11, 32],
  ])("finds unreadable geometry on a damaged label tilted %d degrees", async (degrees, hole) => {
    const diagnose = async (frame: PixelFrame) =>
      mapUnreadableResults(await readBarcodes(frame as ImageData, { ...DEFAULT_READER_OPTIONS, returnErrors: true }));
    const tilted = rotateFrame(await damagedLabel(hole), degrees)!.frame;
    expect(await diagnose(tilted)).toEqual([]);
    const decode = createDeskewReader(read);
    const diagnoseWithDeskew = createDeskewReader(diagnose);
    let unreadable: BarcodeGeometry[] = [];
    for (let i = 0; i < DESKEW_ANGLES.length * 2; i++) {
      expect(await decode(tilted)).toEqual([]);
      if (i % 2 === 0) {
        const current = await diagnoseWithDeskew(tilted);
        if (current.length) unreadable = current;
      }
    }
    expect(unreadable).toHaveLength(1);
    expect(unreadable[0]!.boundingBox.width).toBeGreaterThan(60);
    for (const point of unreadable[0]!.cornerPoints) {
      expect(point.x).toBeGreaterThan(0);
      expect(point.x).toBeLessThan(tilted.width);
      expect(point.y).toBeGreaterThan(0);
      expect(point.y).toBeLessThan(tilted.height);
    }
    expect(await decode(await tapeLabel())).toMatchObject([{ rawValue: "123-456" }]);
  });

  it("returns ordinary detections directly without extra passes", async () => {
    const straight = await tapeLabel();
    const original = await read(straight);
    expect(original[0]?.rawValue).toBe("123-456");
    const reader = vi.fn(async () => original);
    expect(await createDeskewReader(reader)(straight)).toBe(original);
    expect(reader).toHaveBeenCalledOnce();
    expect(reader).toHaveBeenCalledWith(straight);
  });

  it("attempts only one extra angle per empty frame and cycles the four angles", async () => {
    const frame = { width: 24, height: 15, data: new Uint8ClampedArray(24 * 15 * 4).fill(255) };
    frame.data[40] = 0;
    const reader = vi.fn<(frame: PixelFrame) => Promise<DetectedBarcode[]>>(async () => []);
    const decode = createDeskewReader(reader);
    for (const angle of [...DESKEW_ANGLES, DESKEW_ANGLES[0]]) {
      reader.mockClear();
      expect(await decode(frame)).toEqual([]);
      expect(reader).toHaveBeenCalledTimes(2);
      expect(reader.mock.calls[0]![0]).toBe(frame);
      expect(reader.mock.calls[1]![0]).toEqual(rotateFrame(frame, angle)!.frame);
    }
  });

  it("skips expensive extra rotations of oversized camera frames", async () => {
    const frame = { width: 3840, height: 2160, data: new Uint8ClampedArray(0) };
    const reader = vi.fn(async (): Promise<DetectedBarcode[]> => []);
    expect(await createDeskewReader(reader)(frame)).toEqual([]);
    expect(reader).toHaveBeenCalledOnce();
  });
});
