import * as CFB from "cfb";
import { read, utils } from "xlsx";
import type { PreviewArchive } from "./archive";
import { descendants, elements, nodeText, parseXML, type XMLNode } from "./xml";
import { MAX_PAGES, MAX_ROWS, MAX_TEXT, type DecodedPreview, type PreviewSection } from "./types";

const legacyText = new TextDecoder("windows-1252");
const utf16 = new TextDecoder("utf-16le");

export function compoundFile(bytes: Uint8Array) {
  const file = CFB.read(bytes, { type: "array" });
  const byName = new Map(file.FileIndex.map(entry => [entry.name, entry]));
  const stream = (name: string) => {
    const value = byName.get(name)?.content;
    if (!value) throw new Error("Required compound file stream is missing");
    return new Uint8Array(value as Uint8Array);
  };
  const format = byName.has("WordDocument")
    ? "doc"
    : byName.has("Workbook") || byName.has("Book")
      ? "sheet"
      : byName.has("PowerPoint Document")
        ? "ppt"
        : byName.has("__properties_version1.0")
          ? "msg"
          : file.FullPaths.some(path => /\u4840/.test(path))
            ? "msi"
            : "binary";
  return { stream, format, names: [...byName.keys()].slice(0, MAX_ROWS) };
}

export function sheets(bytes: Uint8Array): DecodedPreview {
  const workbook = read(bytes, {
    type: "array",
    sheetRows: MAX_ROWS,
    cellFormula: false,
    bookVBA: false,
    bookFiles: false,
  });
  let remainingRows = MAX_ROWS;
  let remainingText = MAX_TEXT;
  let partial = workbook.SheetNames.length > MAX_PAGES;
  const sections = workbook.SheetNames.slice(0, MAX_PAGES).map(title => {
    const sheet = workbook.Sheets[title]!;
    if (!sheet["!ref"]) return { title, rows: [] };
    if (!remainingRows || !remainingText) {
      partial = true;
      return { title, rows: [] };
    }
    const range = utils.decode_range(sheet["!ref"]);
    partial ||= range.e.r - range.s.r + 1 > remainingRows || range.e.c - range.s.c >= 80 || Boolean(sheet["!fullref"]);
    range.e.r = Math.min(range.e.r, range.s.r + remainingRows - 1);
    range.e.c = Math.min(range.e.c, range.s.c + 79);
    const values = utils.sheet_to_json<unknown[]>(sheet, { header: 1, range, raw: false, defval: "" });
    const rows: string[][] = [];
    for (const row of values) {
      if (!remainingText) {
        partial = true;
        break;
      }
      rows.push(
        row.map(value => {
          const text = String(value);
          const cell = text.slice(0, Math.min(2000, remainingText));
          partial ||= cell.length < text.length;
          remainingText -= cell.length;
          return cell;
        })
      );
    }
    remainingRows -= rows.length;
    return { title, rows };
  });
  return { format: "sheet", sections, partial };
}

const view = (data: Uint8Array) => new DataView(data.buffer, data.byteOffset, data.byteLength);

export function legacyWord(stream: (name: string) => Uint8Array): DecodedPreview {
  const doc = stream("WordDocument");
  const fib = view(doc);
  if (fib.getUint16(0, true) !== 0xa5ec) throw new Error("Unsupported Word document version");
  const flags = fib.getUint16(10, true);
  if (flags & 0x8100) throw new Error("Word document is encrypted");
  const table = stream(flags & 0x0200 ? "1Table" : "0Table");
  const clw = 34 + fib.getUint16(32, true) * 2;
  const pairs = clw + 2 + fib.getUint16(clw, true) * 4;
  if (fib.getUint16(pairs, true) < 34) throw new Error("Missing Word piece table");
  const end = pairs + 2 + 33 * 8;
  let offset = fib.getUint32(end, true);
  const clxEnd = offset + fib.getUint32(end + 4, true);
  const data = view(table);
  while (offset < clxEnd && data.getUint8(offset) === 1) offset += 3 + data.getUint16(offset + 1, true);
  if (offset >= clxEnd || data.getUint8(offset) !== 2) throw new Error("Invalid Word piece table");
  const length = data.getUint32(offset + 1, true);
  const count = (length - 4) / 12;
  offset += 5;
  if (!Number.isInteger(count) || count < 1 || count > 100_000 || offset + length > clxEnd || clxEnd > table.length) {
    throw new Error("Word piece table exceeds the preview limits");
  }
  const mainChars = fib.getUint32(clw + 2 + 3 * 4, true);
  let text = "";
  for (let index = 0; index < count && text.length < MAX_TEXT; index++) {
    const start = data.getUint32(offset + index * 4, true);
    const stop = Math.min(data.getUint32(offset + (index + 1) * 4, true), mainChars);
    if (start >= mainChars) break;
    const fc = data.getUint32(offset + (count + 1) * 4 + index * 8 + 2, true);
    const compressed = Boolean(fc & 0x40000000);
    const base = (fc & 0x3fffffff) / (compressed ? 2 : 1);
    const bytes = Math.min(stop - start, MAX_TEXT - text.length) * (compressed ? 1 : 2);
    if (bytes < 0 || base + bytes > doc.length) throw new Error("Invalid Word text range");
    text += (compressed ? legacyText : utf16).decode(doc.subarray(base, base + bytes));
  }
  return {
    format: "doc",
    sections: [{ title: "Word", text: normalizeOfficeText(text) }],
    partial: text.length >= MAX_TEXT,
  };
}

/* eslint-disable no-control-regex -- binary office field delimiters */
function normalizeOfficeText(text: string): string {
  return text
    .replace(/[\r\v]/g, "\n")
    .replace(/\x07/g, "\t")
    .replace(/[\x00-\x08\x0e-\x1f]/g, "");
}

/* eslint-enable no-control-regex */

export function legacyPresentation(bytes: Uint8Array): DecodedPreview {
  const data = view(bytes);
  const sections: PreviewSection[] = [];
  let outline: PreviewSection[] = [];
  let records = 0;
  let characters = 0;

  function walk(start: number, end: number, depth: number, chunks?: string[]) {
    if (depth > 64) throw new Error("PowerPoint record nesting limit exceeded");
    for (let offset = start; offset + 8 <= end && sections.length < MAX_PAGES;) {
      if (++records > 100_000) throw new Error("PowerPoint record limit exceeded");
      const container = (data.getUint16(offset, true) & 15) === 15;
      const kind = data.getUint16(offset + 2, true);
      const payload = offset + 8;
      const stop = payload + data.getUint32(offset + 4, true);
      if (stop > end) throw new Error("Truncated PowerPoint record");
      if (kind === 4080 && container && data.getUint16(offset, true) >> 4 === 0) {
        // The document's SlideListWithText keeps text runs in presentation
        // order, introduced by a SlidePersistAtom for each slide.
        const slides: string[][] = [];
        for (let current = payload; current + 8 <= stop && slides.length <= MAX_PAGES;) {
          if (++records > 100_000) throw new Error("PowerPoint record limit exceeded");
          const atom = data.getUint16(current + 2, true);
          const from = current + 8;
          const to = from + data.getUint32(current + 4, true);
          if (to > stop) throw new Error("Truncated PowerPoint slide list");
          if (atom === 1011) slides.push([]);
          if ((atom === 4000 || atom === 4008) && characters < MAX_TEXT) {
            const decoder = atom === 4000 ? utf16 : legacyText;
            const text = normalizeOfficeText(decoder.decode(bytes.subarray(from, Math.min(to, from + 2 * MAX_TEXT))));
            slides.at(-1)?.push(text.slice(0, MAX_TEXT - characters));
            characters += text.length;
          }
          current = to;
        }
        if (slides.length)
          outline = slides.slice(0, MAX_PAGES).map((chunks, index) => ({
            title: String(index + 1),
            text: chunks.join("\n"),
          }));
      } else if (kind === 1006 && container) {
        const slide: string[] = [];
        walk(payload, stop, depth + 1, slide);
        sections.push({ title: String(sections.length + 1), text: slide.join("\n") });
      } else if (container) {
        walk(payload, stop, depth + 1, chunks);
      } else if (chunks && (kind === 4000 || kind === 4008) && characters < MAX_TEXT) {
        const decoder = kind === 4000 ? utf16 : legacyText;
        const text = normalizeOfficeText(
          decoder.decode(bytes.subarray(payload, Math.min(stop, payload + 2 * MAX_TEXT)))
        );
        chunks.push(text.slice(0, MAX_TEXT - characters));
        characters += text.length;
      }
      offset = stop;
    }
  }

  walk(0, bytes.length, 0);
  const ordered = outline.length
    ? outline.map((slide, index) => ({
        ...slide,
        text: [slide.text, sections[index]?.text].filter(Boolean).join("\n"),
      }))
    : sections;
  if (!ordered.length) throw new Error("No readable PowerPoint slides");
  return { format: "ppt", sections: ordered, partial: ordered.length === MAX_PAGES || characters >= MAX_TEXT };
}

function paragraphs(node: XMLNode, word = false) {
  let text = "";
  for (const paragraph of descendants(node, "p")) {
    const content = word ? [...descendants(paragraph, "t")].map(nodeText).join("") : nodeText(paragraph);
    text += content.slice(0, MAX_TEXT - text.length) + "\n";
    if (text.length >= MAX_TEXT) break;
  }
  return text.trimEnd();
}

export async function officeArchive(archive: PreviewArchive, format: string): Promise<DecodedPreview> {
  if (format === "docx" || format === "odt") {
    const root = parseXML(await archive.text(format === "docx" ? "word/document.xml" : "content.xml"));
    return { format, sections: [{ title: format.toUpperCase(), text: paragraphs(root, format === "docx") }] };
  }
  if (format === "odp") {
    const root = parseXML(await archive.text("content.xml"));
    const sections = [];
    for (const slide of descendants(root, "page")) {
      if (sections.length === MAX_PAGES) break;
      sections.push({ title: slide.attrs["draw:name"] || String(sections.length + 1), text: paragraphs(slide) });
    }
    return { format, sections, partial: sections.length === MAX_PAGES };
  }
  const presentation = parseXML(await archive.text("ppt/presentation.xml"));
  const relationships = parseXML(await archive.text("ppt/_rels/presentation.xml.rels"));
  const targets = new Map(
    elements(relationships, "Relationship")
      .filter(node => node.attrs.TargetMode !== "External" && /\/slide$/.test(node.attrs.Type ?? ""))
      .map(node => [node.attrs.Id, node.attrs.Target])
  );
  const sections = [];
  for (const slide of descendants(presentation, "sldId")) {
    if (sections.length === MAX_PAGES) break;
    const target = targets.get(slide.attrs["r:id"]);
    if (!target || !/^(?:\/ppt\/)?slides\/[\w.-]+\.xml$/.test(target)) continue;
    const root = parseXML(await archive.text(target.startsWith("/") ? target.slice(1) : "ppt/" + target));
    sections.push({ title: String(sections.length + 1), text: paragraphs(root, true) });
  }
  return { format, sections, partial: sections.length === MAX_PAGES };
}
