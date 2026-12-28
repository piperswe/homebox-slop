import type { DecodedPreview } from "./types";

type PixelImage = NonNullable<DecodedPreview["image"]>;
type Box = { type: string; start: number; end: number };

export function orientAvif(input: ArrayBuffer, decoded: PixelImage): PixelImage {
  const view = new DataView(input);
  function* boxes(start: number, end: number): Generator<Box> {
    let count = 0;
    while (start + 8 <= end) {
      if (++count > 8192) throw new Error("Too many AVIF boxes");
      let size = view.getUint32(start);
      const type = String.fromCharCode(...new Uint8Array(input, start + 4, 4));
      let header = 8;
      if (size === 1 && start + 16 <= end) {
        size = Number(view.getBigUint64(start + 8));
        header = 16;
      } else if (size === 0) size = end - start;
      if (size < header || size > end - start) return;
      yield { type, start: start + header, end: start + size };
      start += size;
    }
  }
  const meta = [...boxes(0, input.byteLength)].find(box => box.type === "meta");
  if (!meta) return decoded;
  const children = [...boxes(meta.start + 4, meta.end)];
  const primary = children.find(box => box.type === "pitm");
  const iprp = children.find(box => box.type === "iprp");
  if (!primary || primary.start + 6 > primary.end || !iprp) return decoded;
  const primaryVersion = view.getUint8(primary.start);
  if (primaryVersion && primary.start + 8 > primary.end) return decoded;
  const id = primaryVersion ? view.getUint32(primary.start + 4) : view.getUint16(primary.start + 4);
  const properties = [...boxes(iprp.start, iprp.end)];
  const container = properties.find(box => box.type === "ipco");
  if (!container) return decoded;
  const items = [...boxes(container.start, container.end)];
  let result = decoded;
  const applied = new Set<string>();
  for (const { start, end } of properties.filter(box => box.type === "ipma")) {
    if (start + 8 > end) continue;
    const idBytes = view.getUint8(start) ? 4 : 2;
    const indexBytes = (view.getUint8(start + 3) & 1) !== 0 ? 2 : 1;
    const count = view.getUint32(start + 4);
    let offset = start + 8;
    for (let entry = 0; entry < count && offset + idBytes + 1 <= end; entry++) {
      const itemId = idBytes === 4 ? view.getUint32(offset) : view.getUint16(offset);
      const associations = view.getUint8(offset + idBytes);
      offset += idBytes + 1;
      if (offset + associations * indexBytes > end) break;
      for (let index = 0; index < associations; index++, offset += indexBytes) {
        if (itemId !== id) continue;
        const propertyIndex = indexBytes === 2 ? view.getUint16(offset) & 0x7fff : view.getUint8(offset) & 0x7f;
        const property = items[propertyIndex - 1];
        if (!property || property.start >= property.end) continue;
        if (property.type === "irot" || property.type === "imir") {
          if (applied.has(property.type)) throw new Error("Duplicate AVIF transform");
          applied.add(property.type);
          result = transform(result, property.type, view.getUint8(property.start));
        }
      }
    }
  }
  return result;
}

function transform(source: PixelImage, type: "irot" | "imir", flags: number): PixelImage {
  const rotation = type === "irot" ? flags & 3 : 0;
  const swap = (rotation & 1) !== 0;
  const width = swap ? source.height : source.width;
  const height = swap ? source.width : source.height;
  const rgba = new Uint8ClampedArray(source.rgba.length);
  const input = new Uint32Array(source.rgba.buffer, source.rgba.byteOffset, source.rgba.length / 4);
  const output = new Uint32Array(rgba.buffer);
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      let sx = x,
        sy = y;
      if (type === "imir") {
        if (flags & 1) sx = width - 1 - x;
        else sy = height - 1 - y;
      } else if (rotation === 1) {
        sx = source.width - 1 - y;
        sy = x;
      } else if (rotation === 2) {
        sx = width - 1 - x;
        sy = height - 1 - y;
      } else if (rotation === 3) {
        sx = y;
        sy = source.height - 1 - x;
      }
      output[y * width + x] = input[sy * source.width + sx]!;
    }
  }
  return { width, height, rgba };
}
