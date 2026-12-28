import { Uint8ArrayReader, ZipReader, type FileEntry } from "@zip.js/zip.js";
import type { PreviewFormat } from "../../lib/attachments/preview-formats";
import { MAX_ROWS, type DecodedPreview } from "./types";

export async function openArchive(bytes: Uint8Array, maxExpansion: number) {
  const zip = new ZipReader(new Uint8ArrayReader(bytes), { useWebWorkers: false, useCompressionStream: true });
  const entries: FileEntry[] = [];
  const byName = new Map<string, FileEntry>();
  const verified = new Set<string>();
  let count = 0;
  let expanded = 0;
  let consumed = 0;
  let unsafe = false;
  try {
    for await (const entry of zip.getEntriesGenerator()) {
      if (++count > 5000) throw new Error("ZIP entry limit exceeded");
      if (entry.directory) continue;
      const { filename, compressedSize, uncompressedSize } = entry;
      if (byName.has(filename) || !Number.isSafeInteger(uncompressedSize) || !Number.isSafeInteger(compressedSize))
        unsafe = true;
      if (uncompressedSize > Math.max(1, compressedSize) * 100 || entry.encrypted) unsafe = true;
      expanded += uncompressedSize;
      entries.push(entry);
      byName.set(filename, entry);
    }
  } catch (error) {
    await zip.close();
    throw error;
  }

  async function read(name: string, limit = maxExpansion) {
    const entry = byName.get(name);
    if (!entry) throw new Error("Required ZIP member is missing");
    if (unsafe || expanded > maxExpansion || expanded > bytes.length * 100) {
      throw new Error("ZIP is encrypted or exceeds the expansion limits");
    }
    const bound = Math.min(limit, maxExpansion - consumed, entry.uncompressedSize);
    if (entry.uncompressedSize > bound) throw new Error("ZIP member exceeds the preview limit");
    const data = new Uint8Array(bound);
    let offset = 0;
    await entry.getData(
      new WritableStream<Uint8Array>({
        write(chunk) {
          if (offset + chunk.length > bound) throw new Error("ZIP exceeds its declared size");
          data.set(chunk, offset);
          offset += chunk.length;
        },
      }),
      { checkSignature: true, useWebWorkers: false, useCompressionStream: true }
    );
    if (offset !== bound) throw new Error("Incomplete ZIP entry");
    consumed += offset;
    verified.add(name);
    return data;
  }

  async function classify(): Promise<PreviewFormat> {
    if (unsafe || expanded > maxExpansion || expanded > bytes.length * 100) return "zip";
    if (byName.has("mimetype")) {
      const mime = new TextDecoder().decode(await read("mimetype", 256));
      if (mime === "application/epub+zip") return "epub";
      if (mime === "application/vnd.oasis.opendocument.text") return "odt";
      if (mime === "application/vnd.oasis.opendocument.spreadsheet") return "sheet";
      if (mime === "application/vnd.oasis.opendocument.presentation") return "odp";
    }
    if (byName.has("[Content_Types].xml")) {
      if (byName.has("word/document.xml")) return "docx";
      if (byName.has("xl/workbook.xml")) return "sheet";
      if (byName.has("ppt/presentation.xml")) return "pptx";
      if (entries.some(entry => /^3D\/.+\.model$/i.test(entry.filename))) return "3mf";
    }
    return "zip";
  }

  function list(): DecodedPreview {
    return {
      format: "zip",
      sections: [
        {
          title: "ZIP",
          columns: ["Name", "Size", "Compressed", "Encrypted"],
          rows: entries
            .slice(0, MAX_ROWS)
            .map(entry => [
              entry.filename,
              String(entry.uncompressedSize),
              String(entry.compressedSize),
              entry.encrypted ? "Yes" : "",
            ]),
        },
      ],
      partial: unsafe || entries.length > MAX_ROWS,
    };
  }

  return {
    entries,
    read,
    classify,
    list,
    text: async (name: string, limit = 8 * 1024 * 1024) => new TextDecoder().decode(await read(name, limit)),
    validate: async () => {
      // Validate actual inflation before handing the original package to a decoder
      // with a separate ZIP implementation.
      for (const entry of entries) if (!verified.has(entry.filename)) await read(entry.filename);
    },
    close: () => zip.close(),
  };
}

export type PreviewArchive = Awaited<ReturnType<typeof openArchive>>;
