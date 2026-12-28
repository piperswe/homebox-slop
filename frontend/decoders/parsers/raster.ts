import type { DecodedPreview } from "./types";

type PixelImage = NonNullable<DecodedPreview["image"]>;

export function checkDimensions(width: number, height: number, max: number) {
  if (
    !Number.isInteger(width) ||
    !Number.isInteger(height) ||
    width < 1 ||
    height < 1 ||
    width > 32768 ||
    height > 32768 ||
    width * height > max
  ) {
    throw new Error("Image dimensions exceed the preview limit");
  }
}

export function scaleImage(image: PixelImage, limit: number): PixelImage {
  const scale = Math.min(1, Math.sqrt(limit / (image.width * image.height)));
  if (scale === 1) return image;
  const width = Math.max(1, Math.floor(image.width * scale));
  const height = Math.max(1, Math.floor(image.height * scale));
  const rgba = new Uint8ClampedArray(width * height * 4);
  const input = new Uint32Array(image.rgba.buffer, image.rgba.byteOffset, image.rgba.length / 4);
  const output = new Uint32Array(rgba.buffer);
  for (let y = 0; y < height; y++) {
    const row = Math.floor((y * image.height) / height) * image.width;
    for (let x = 0; x < width; x++) output[y * width + x] = input[row + Math.floor((x * image.width) / width)]!;
  }
  return { width, height, rgba };
}
