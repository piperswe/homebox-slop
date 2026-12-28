import type { PreviewFormat } from "./preview-formats";
import { readAttachmentRange } from "./preview-bytes";

const utf8 = new TextDecoder();
const MAX_DIRECTORY = 4 * 1024 * 1024;

export async function zipDirectory(
  source: string,
  signal: AbortSignal,
  tail: { bytes: Uint8Array; offset: number; total?: number }
) {
  const data = new DataView(tail.bytes.buffer, tail.bytes.byteOffset, tail.bytes.byteLength);
  let end = data.byteLength - 22;
  for (; end >= 0; end--) {
    if (data.getUint32(end, true) === 0x06054b50 && end + 22 + data.getUint16(end + 20, true) === data.byteLength)
      break;
  }
  if (end < 0 || data.getUint32(end + 4, true) || tail.total === undefined) return;
  const count = data.getUint16(end + 10, true);
  const length = data.getUint32(end + 12, true);
  const start = data.getUint32(end + 16, true);
  if (!count || count > 5000 || !length || length > MAX_DIRECTORY || start + length > tail.offset + end) return;
  let directory: Uint8Array;
  if (start >= tail.offset) directory = tail.bytes.subarray(start - tail.offset, start - tail.offset + length);
  else {
    const range = await readAttachmentRange(source, signal, length, start);
    if (range.total !== tail.total || range.offset !== start) return;
    directory = range.bytes;
  }
  if (directory.byteLength !== length) return;
  const entries = new Set<string>();
  const view = new DataView(directory.buffer, directory.byteOffset, directory.byteLength);
  let offset = 0;
  for (let index = 0; index < count; index++) {
    if (offset + 46 > length || view.getUint32(offset, true) !== 0x02014b50) return;
    const nameLength = view.getUint16(offset + 28, true);
    const next = offset + 46 + nameLength + view.getUint16(offset + 30, true) + view.getUint16(offset + 32, true);
    if (next > length) return;
    entries.add(utf8.decode(directory.subarray(offset + 46, offset + 46 + nameLength)));
    offset = next;
  }
  return entries;
}

export function classifyZipDirectory(entries: Set<string>): PreviewFormat | undefined {
  if (entries.has("[Content_Types].xml")) {
    if (entries.has("word/document.xml")) return "docx";
    if (entries.has("xl/workbook.xml")) return "sheet";
    if (entries.has("ppt/presentation.xml")) return "pptx";
    if ([...entries].some(name => /^3D\/.+\.model$/i.test(name))) return "3mf";
  }
  if (entries.has("META-INF/container.xml") && entries.has("mimetype")) return "epub";
  if (entries.has("mimetype") && entries.has("content.xml")) return;
  return "zip";
}

export function isoMediaType(bytes: Uint8Array): "video" | "audio" | undefined {
  const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const length = bytes.byteLength;
  function follow(start: number, end: number, depth: number): number {
    let media = 0;
    for (let offset = start; offset + 8 <= end;) {
      const type = utf8.decode(bytes.subarray(offset + 4, offset + 8));
      let size = data.getUint32(offset);
      let prefix = 8;
      if (size === 1) {
        if (offset + 16 > end) break;
        size = Number(data.getBigUint64(offset + 8));
        prefix = 16;
      }
      if (size === 0) size = end - offset;
      if (size < prefix || offset + size > end) break;
      if (type === "hdlr" && depth === 3 && size >= prefix + 12) {
        const code = utf8.decode(bytes.subarray(offset + prefix + 8, offset + prefix + 12));
        if (code === "vide") media |= 2;
        if (code === "soun") media |= 1;
      } else if (
        (depth === 0 && type === "moov") ||
        (depth === 1 && type === "trak") ||
        (depth === 2 && type === "mdia")
      ) {
        media |= follow(offset + prefix, offset + size, depth + 1);
      }
      offset += size;
    }
    return media;
  }

  let media = follow(0, length, 0);
  // A suffix can start inside mdat. Find complete, structurally valid moov
  // boxes inside that suffix without treating arbitrary hdlr text as a track.
  if (!media)
    for (let index = 4; index + 4 <= length; index++) {
      if (data.getUint32(index) !== 0x6d6f6f76) continue;
      const start = index - 4;
      const end = start + data.getUint32(start);
      if (end <= length && end >= start + 8) media |= follow(start, end, 0);
    }
  return media & 2 ? "video" : media & 1 ? "audio" : undefined;
}

/** Keep a format hint only if the detected ZIP container could hold that format. */
export function zipPreviewFormat(hint: PreviewFormat): PreviewFormat {
  switch (hint) {
    case "sheet":
    case "docx":
    case "odt":
    case "pptx":
    case "odp":
    case "epub":
    case "3mf":
      return hint;
    default:
      return "zip";
  }
}
