import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { PNG } from "pngjs";
import { prepareZXingModule, writeBarcode, type WriteInputBarcodeFormat } from "zxing-wasm/writer";

const require = createRequire(import.meta.url);
const writerWasm = readFileSync(require.resolve("zxing-wasm/writer/zxing_writer.wasm"));

prepareZXingModule({
  overrides: {
    wasmBinary: writerWasm.buffer.slice(writerWasm.byteOffset, writerWasm.byteOffset + writerWasm.byteLength),
  },
});

export interface RasterBarcode {
  width: number;
  height: number;
  /** Row-major 0 (black) / 255 (white) luminance bytes. */
  pixels: number[];
}

/** Generates a rendered 1D or 2D barcode using the local ZXing writer. */
export async function renderBarcode(
  text: string,
  format: WriteInputBarcodeFormat = "QRCode",
  { scale = 2, addQuietZones = true } = {}
): Promise<RasterBarcode> {
  const result = await writeBarcode(text, { format, scale, addQuietZones, addHRT: false });
  if (result.error || !result.image) {
    throw new Error(`Failed to generate ${format} barcode for ${JSON.stringify(text)}: ${result.error || "no image"}`);
  }
  const { width, height, data } = PNG.sync.read(Buffer.from(await result.image.arrayBuffer()));
  const pixels = Array.from({ length: width * height }, (_, i) => {
    const offset = i * 4;
    const alpha = data[offset + 3]! / 255;
    return Math.round(data[offset]! * alpha + 255 * (1 - alpha));
  });
  return { width, height, pixels };
}
