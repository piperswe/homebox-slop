import { prepareZXingModule, readBarcodes, type ReaderOptions } from "zxing-wasm/reader";
import wasmUrl from "zxing-wasm/reader/zxing_reader.wasm?url";
import { createDeskewReader } from "../lib/scan/deskew";
import { DEFAULT_READER_OPTIONS, mapReadResults, mapUnreadableResults, type ScanFrame } from "../lib/scan/result";

interface DetectRequest {
  type: "detect";
  id: number;
  diagnoseMiss: boolean;
}

interface ConfigureRequest {
  type: "configure";
  options: Partial<ReaderOptions>;
}

interface ReadyMessage {
  type: "ready";
  hasOffscreenCanvas: boolean;
}

interface ConfiguredMessage {
  type: "configured";
}

type DetectResult = { type: "result"; id: number } & ({ frame: ScanFrame } | { error: string });

interface ErrorMessage {
  type: "error";
  message: string;
}

export type DetectMessage = DetectRequest & ({ bitmap: ImageBitmap } | { imageData: ImageData });
export type WorkerMessage = DetectMessage | ConfigureRequest;
export type WorkerResponse = ReadyMessage | ConfiguredMessage | DetectResult | ErrorMessage;

let ready = false;
let readerOptions: ReaderOptions = { ...DEFAULT_READER_OPTIONS };
const decodeFrame = createDeskewReader(async frame => {
  // ZXing accepts ImageData-shaped RGBA input; the fallback does not need a canvas.
  const results = await readBarcodes(frame as ImageData, readerOptions);
  return mapReadResults(results);
});

const diagnoseFrame = createDeskewReader(async frame =>
  mapUnreadableResults(await readBarcodes(frame as ImageData, { ...readerOptions, returnErrors: true }))
);

let canvas: OffscreenCanvas | null = null;
let ctx: OffscreenCanvasRenderingContext2D | null = null;
if (typeof OffscreenCanvas !== "undefined") {
  try {
    canvas = new OffscreenCanvas(1, 1);
    ctx = canvas.getContext("2d", { willReadFrequently: true });
  } catch {
    canvas = null;
    ctx = null;
  }
}
const hasOffscreenCanvas = Boolean(canvas && ctx);

function bitmapToImageData(frame: ImageBitmap): ImageData {
  if (!canvas || !ctx) {
    throw new Error("OffscreenCanvas 2D context is unavailable in barcode worker");
  }
  if (canvas.width !== frame.width || canvas.height !== frame.height) {
    canvas.width = frame.width;
    canvas.height = frame.height;
  }
  ctx.drawImage(frame, 0, 0);
  return ctx.getImageData(0, 0, frame.width, frame.height);
}

async function init() {
  try {
    await prepareZXingModule({
      overrides: {
        locateFile: (path, prefix) => (path.endsWith(".wasm") ? wasmUrl : prefix + path),
      },
      fireImmediately: true,
    });
    ready = true;
    self.postMessage({ type: "ready", hasOffscreenCanvas } satisfies ReadyMessage);
  } catch (e) {
    self.postMessage({ type: "error", message: `zxing-wasm init failed: ${e}` } satisfies ErrorMessage);
  }
}

self.onmessage = async (event: MessageEvent<WorkerMessage>) => {
  const msg = event.data;

  if (msg.type === "configure") {
    readerOptions = { ...DEFAULT_READER_OPTIONS, ...msg.options };
    self.postMessage({ type: "configured" } satisfies ConfiguredMessage);
    return;
  }

  if (msg.type === "detect") {
    const bitmap = "bitmap" in msg ? msg.bitmap : null;
    try {
      if (!ready) {
        self.postMessage({
          type: "result",
          id: msg.id,
          error: "barcode worker not ready",
        } satisfies DetectResult);
        return;
      }

      const imageData = "bitmap" in msg ? bitmapToImageData(msg.bitmap) : msg.imageData;
      const barcodes = await decodeFrame(imageData);
      const frame: ScanFrame = { width: imageData.width, height: imageData.height, barcodes, unreadable: [] };
      // Error candidates can crowd valid symbols out of a ZXing result. Keep the normal
      // read and deskew authoritative, then look for visual feedback on alternate misses.
      if (!barcodes.length && msg.diagnoseMiss) {
        try {
          frame.unreadable = await diagnoseFrame(imageData);
        } catch (error) {
          console.debug("[scanner] unreadable-code diagnostics skipped", error);
        }
      }
      self.postMessage({ type: "result", id: msg.id, frame } satisfies DetectResult);
    } catch (e) {
      self.postMessage({ type: "result", id: msg.id, error: String(e) } satisfies DetectResult);
    } finally {
      bitmap?.close();
    }
  }
};

void init();
