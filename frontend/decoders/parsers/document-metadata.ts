import type { PreviewArchive } from "./archive";
import { embeddedMetadata } from "./metadata";
import { elements, nodeText, parseXML, type XMLNode } from "./xml";

const MAX_PROPERTIES = 256 * 1024;

export const propertyText = (parent: XMLNode, name: string) => {
  const node = elements(parent, name)[0];
  return node && nodeText(node);
};

export async function officeMetadata(archive: PreviewArchive, openDocument: boolean) {
  try {
    let path = openDocument ? "meta.xml" : "docProps/core.xml";
    if (!openDocument && archive.entries.some(entry => entry.filename === "_rels/.rels")) {
      const relationships = parseXML(await archive.text("_rels/.rels", MAX_PROPERTIES));
      const property = elements(relationships, "Relationship").find(
        node => /\/metadata\/core-properties$/.test(node.attrs.Type ?? "") && node.attrs.TargetMode !== "External"
      );
      if (property) {
        const url = new URL(property.attrs.Target ?? "", "https://office.invalid/");
        if (url.origin !== "https://office.invalid" || url.search || url.hash) return;
        path = decodeURIComponent(url.pathname.slice(1));
      }
    }
    const root = parseXML(await archive.text(path, MAX_PROPERTIES));
    const meta = openDocument ? elements(root, "meta")[0] : root;
    if (!meta) return;
    return embeddedMetadata({
      title: propertyText(meta, "title"),
      subject: propertyText(meta, "subject"),
      description: propertyText(meta, "description"),
      author: propertyText(meta, openDocument ? "initial-creator" : "creator") ?? propertyText(meta, "creator"),
      language: propertyText(meta, "language"),
      created: propertyText(meta, openDocument ? "creation-date" : "created"),
      modified: propertyText(meta, openDocument ? "date" : "modified"),
      revision: propertyText(meta, openDocument ? "editing-cycles" : "revision"),
      keywords: elements(meta, "keyword").map(nodeText).join(", ") || propertyText(meta, "keywords"),
    });
  } catch {
    // The document content is still usable without its optional properties.
  }
}

const propertyFormat = "e0859ff2f94f6810ab9108002b27b3d9";

export function codePage(value: number) {
  if (value === 65001) return "utf-8";
  if (value === 1200) return "utf-16le";
  if (value === 932) return "shift_jis";
  if (value === 936) return "gbk";
  if (value === 949) return "euc-kr";
  if (value === 950) return "big5";
  return value >= 1250 && value <= 1258 ? `windows-${value}` : "windows-1252";
}

export function summaryInformation(read: (name: string, limit: number) => Uint8Array) {
  try {
    const bytes = read("\x05SummaryInformation", MAX_PROPERTIES);
    const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    const u32 = (offset: number) => data.getUint32(offset, true);
    if (data.getUint16(0, true) !== 0xfffe || u32(24) !== 1) return;
    const fmt = Array.from(bytes.subarray(28, 44), byte => byte.toString(16).padStart(2, "0")).join("");
    if (fmt !== propertyFormat) return;
    const start = u32(44);
    const end = start + u32(start);
    const count = u32(start + 4);
    if (end > bytes.length || count > 512 || start + 8 + 8 * count > end) return;
    const fields = new Map<number, number>();
    for (let i = 0; i < count; i++) {
      const entry = start + 8 + 8 * i;
      const offset = start + u32(entry + 4);
      if (offset >= start + 8 + 8 * count && offset + 8 <= end) fields.set(u32(entry), offset);
    }
    const cp = fields.get(1);
    const decoder = new TextDecoder(
      cp !== undefined && u32(cp) === 2 ? codePage(data.getUint16(cp + 4, true)) : "windows-1252"
    );
    const wide = new TextDecoder("utf-16le");
    const string = (id: number) => {
      const offset = fields.get(id);
      if (offset === undefined) return;
      const type = u32(offset);
      if (type !== 30 && type !== 31) return;
      const size = u32(offset + 4) * (type === 31 ? 2 : 1);
      if (size > 16 * 1024 || offset + 8 + size > end) return;
      return (type === 31 ? wide : decoder).decode(bytes.subarray(offset + 8, offset + 8 + size)).replace(/\0+$/, "");
    };
    const date = (id: number) => {
      const offset = fields.get(id);
      if (offset === undefined || u32(offset) !== 64 || offset + 12 > end) return;
      const timestamp = data.getBigUint64(offset + 4, true);
      if (!timestamp) return;
      const time = new Date(Number(timestamp / 10000n - 11644473600000n));
      return Number.isFinite(time.getTime()) ? time.toISOString() : undefined;
    };
    return embeddedMetadata({
      title: string(2),
      subject: string(3),
      author: string(4),
      keywords: string(5),
      description: string(6),
      revision: string(9),
      created: date(12),
      modified: date(13),
    });
  } catch {
    // Some older CFB documents have no SummaryInformation stream.
  }
}
