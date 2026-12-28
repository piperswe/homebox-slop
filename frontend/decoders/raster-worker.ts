import decodeAvif, { init as initAvif } from "@jsquash/avif/decode.js";
import decodeJxl, { init as initJxl } from "@jsquash/jxl/decode.js";
import initHeif from "libheif-js/libheif-wasm/libheif.js";
// @ts-expect-error UTIF has no bundled declaration.
import UTIF from "utif";
import { orientAvif } from "./parsers/avif-orientation";
import { checkDimensions, scaleImage } from "./parsers/raster";
import type { DecodedPreview, PreviewLimits } from "./parsers/types";

interface HeifImage {
  get_width(): number;
  get_height(): number;
  display(
    image: { data: Uint8ClampedArray; width: number; height: number },
    callback: (result: { data: Uint8ClampedArray } | null) => void
  ): void;
  free(): void;
}

type PixelImage = NonNullable<DecodedPreview["image"]>;
declare const RASTER: "tiff" | "heif" | "avif" | "jxl";

type RasterFormat = "tiff" | "heif" | "avif" | "jxl";
interface RasterRequest {
  format: RasterFormat;
  input: ArrayBuffer;
  wasm?: ArrayBuffer;
  limits: PreviewLimits;
  page?: number;
}

async function decode({ format, input, wasm, limits, page = 0 }: RasterRequest) {
  const maxDecodePixels = format === "tiff" ? Math.floor(limits.expansion / 4) : 50_000_000;
  let source: PixelImage;
  const pageLimit = 100;
  let totalPages = 1;
  if (RASTER === "tiff") {
    const directories = UTIF.decode(input);
    totalPages = directories.length;
    const directory = directories[page];
    if (!directory || page >= pageLimit) throw new Error("TIFF page is unavailable");
    const width = Number(directory.t256?.[0]),
      height = Number(directory.t257?.[0]);
    checkDimensions(width, height, maxDecodePixels);
    UTIF.decodeImage(input, directory);
    source = {
      width,
      height,
      rgba: new Uint8ClampedArray(UTIF.toRGBA8(directory)),
    };
  } else {
    if (!wasm) throw new Error("The image decoder is unavailable");
    if (RASTER === "heif") {
      const heif = (await initHeif({ wasmBinary: wasm })) as unknown as {
        HeifDecoder: new () => { decode(bytes: Uint8Array): HeifImage[] };
      };
      const decoder = new heif.HeifDecoder();
      const images = decoder.decode(new Uint8Array(input));
      totalPages = images.length;
      const image = images[page];
      try {
        if (!image || page >= pageLimit) throw new Error("HEIF image is unavailable");
        const width = image.get_width(),
          height = image.get_height();
        checkDimensions(width, height, maxDecodePixels);
        source = await new Promise<PixelImage>((resolve, reject) => {
          const data = new Uint8ClampedArray(width * height * 4);
          image.display({ data, width, height }, (result: { data: Uint8ClampedArray } | null) => {
            if (result) resolve({ width, height, rgba: result.data });
            else reject(new Error("HEIF image could not be decoded"));
          });
        });
      } finally {
        for (const image of images) image.free();
      }
    } else {
      const init = RASTER === "avif" ? initAvif : initJxl;
      const decode = RASTER === "avif" ? decodeAvif : decodeJxl;
      await init(await WebAssembly.compile(wasm));
      const image = await decode(input);
      if (!image) throw new Error("Image decoding failed");
      source = {
        width: image.width,
        height: image.height,
        rgba: new Uint8ClampedArray(image.data),
      };
    }
  }

  checkDimensions(source.width, source.height, maxDecodePixels);
  const image = scaleImage(source, limits.pixels);
  return {
    format,
    pages: Math.min(totalPages, pageLimit),
    partial: totalPages > pageLimit,
    image: RASTER === "avif" ? orientAvif(input, image) : image,
  };
}

self.onmessage = async ({ data }: MessageEvent<RasterRequest>) => {
  try {
    const result = await decode(data);
    self.postMessage(result, { transfer: [result.image.rgba.buffer] });
  } catch (error) {
    self.postMessage({ error: String(error) });
  } finally {
    self.close();
  }
};
