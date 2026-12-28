import { embeddedMetadata } from "./metadata";

const unicode = new TextDecoder("utf-16le");

function versionInformation(data: DataView) {
  const u16 = (at: number) => data.getUint16(at, true);
  const u32 = (at: number) => data.getUint32(at, true);
  const aligned = (at: number) => Math.ceil(at / 4) * 4;

  function block(start: number, limit: number) {
    if (start + 6 > limit) throw new Error("Truncated PE version block");
    const end = start + u16(start);
    if (end < start + 8 || end > limit) throw new Error("Invalid PE version block");
    let keyEnd = start + 6;
    while (keyEnd + 2 <= end && u16(keyEnd) !== 0) keyEnd += 2;
    if (keyEnd + 2 > end) throw new Error("Unterminated PE version key");
    const key = unicode.decode(new Uint8Array(data.buffer, data.byteOffset + start + 6, keyEnd - start - 6));
    const value = aligned(keyEnd + 2);
    const size = u16(start + 2) * (u16(start + 4) === 1 ? 2 : 1);
    if (size && value + size > end) throw new Error("Invalid PE version value");
    return { key, end, value, size, children: aligned(value + size) };
  }
  function* blocks(parent: ReturnType<typeof block>) {
    let at = parent.children;
    let count = 0;
    while (at + 6 <= parent.end && u16(at)) {
      if (++count > 256) throw new Error("Too many PE version blocks");
      const child = block(at, parent.end);
      yield child;
      at = aligned(child.end);
    }
  }

  const root = block(0, data.byteLength);
  if (root.key !== "VS_VERSION_INFO") return;
  const tables: { language: string; strings: Map<string, string> }[] = [];
  const tags = new Set([
    "FileDescription",
    "ProductName",
    "CompanyName",
    "ProductVersion",
    "FileVersion",
    "OriginalFilename",
  ]);
  for (const child of blocks(root)) {
    if (child.key !== "StringFileInfo") continue;
    for (const table of blocks(child)) {
      if (tables.length >= 32) break;
      const strings = new Map<string, string>();
      for (const entry of blocks(table)) {
        if (!tags.has(entry.key) || entry.size > 8192 || !entry.size) continue;
        const bytes = new Uint8Array(data.buffer, data.byteOffset + entry.value, entry.size);
        strings.set(entry.key, unicode.decode(bytes).replace(/\0.*$/s, "").trim());
      }
      if (strings.size) tables.push({ language: table.key.slice(0, 4), strings });
    }
  }
  const native = tables.find(table => table.language === "0409") ?? tables[0];
  const get = (tag: string) => native?.strings.get(tag);
  const fixed = root.size >= 52 && u32(root.value) === 0xfeef04bd;
  const version = (offset: number) => {
    if (!fixed) return;
    const majorMinor = u32(root.value + offset);
    const buildRevision = u32(root.value + offset + 4);
    const parts = [majorMinor >>> 16, majorMinor & 0xffff, buildRevision >>> 16, buildRevision & 0xffff];
    return parts.some(Boolean) ? parts.join(".") : undefined;
  };
  const product = get("ProductName");
  const title = get("FileDescription") || product;
  return embeddedMetadata({
    title,
    product: product !== title ? product : undefined,
    company: get("CompanyName"),
    version: get("ProductVersion") || version(16),
    fileVersion: get("FileVersion") || version(8),
    originalFilename: get("OriginalFilename"),
  });
}

export function peMetadata(data: DataView, optional: number, optionalSize: number, sections: number) {
  if (optionalSize < 2) return;
  const u16 = (at: number) => data.getUint16(at, true);
  const u32 = (at: number) => data.getUint32(at, true);
  const magic = u16(optional);
  if (magic !== 0x10b && magic !== 0x20b) return;
  const directory = magic === 0x10b ? 96 : 112;
  if (optionalSize < directory + 24 || u32(optional + directory - 4) < 3) return;
  const resourceRva = u32(optional + directory + 16);
  const resourceSize = u32(optional + directory + 20);
  if (!resourceRva || resourceSize < 16) return;
  const sectionTable = optional + optionalSize;
  function fileOffset(rva: number, length: number) {
    for (let i = 0; i < sections; i++) {
      const section = sectionTable + 40 * i;
      const address = u32(section + 12);
      const delta = rva - address;
      const pointer = u32(section + 20);
      if (delta >= 0 && delta + length <= u32(section + 16) && pointer + delta + length <= data.byteLength) {
        return pointer + delta;
      }
    }
    throw new Error("PE resource outside file-backed data");
  }
  const base = fileOffset(resourceRva, resourceSize);
  const read = (offset: number, length: number) => {
    if (offset < 0 || offset + length > resourceSize) throw new Error("PE resource outside its directory");
    return base + offset;
  };
  function entries(offset: number) {
    const start = read(offset, 16);
    const count = u16(start + 12) + u16(start + 14);
    if (count > 4096) throw new Error("Too many PE resources");
    const table = read(offset + 16, count * 8);
    return Array.from({ length: count }, (_, index) => ({
      id: u32(table + index * 8),
      target: u32(table + index * 8 + 4),
    }));
  }
  const version = entries(0).find(entry => entry.id === 16);
  if (!version || !(version.target >>> 31)) return;
  const typeDirectory = version.target & 0x7fffffff;
  if (!typeDirectory) return;
  let scanned = 0;
  for (const item of entries(typeDirectory)) {
    if (!(item.target >>> 31)) continue;
    const nameDirectory = item.target & 0x7fffffff;
    if (!nameDirectory || nameDirectory === typeDirectory) continue;
    const languages = entries(nameDirectory).sort((a, b) => Number(b.id === 0x409) - Number(a.id === 0x409));
    for (const language of languages) {
      if (++scanned > 64) return;
      if (language.target >>> 31) continue;
      try {
        const leaf = read(language.target, 16);
        const length = u32(leaf + 4);
        if (length < 6 || length > 64 * 1024) continue;
        const offset = fileOffset(u32(leaf), length);
        const result = versionInformation(new DataView(data.buffer, data.byteOffset + offset, length));
        if (result) return result;
      } catch {
        // Try another language when a version resource is damaged.
      }
    }
  }
}
