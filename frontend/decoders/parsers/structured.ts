import { SaxesParser } from "saxes";
import MarkdownIt from "markdown-it";
import { parseDocument } from "yaml";
import { parse as parseToml } from "smol-toml";
import ICAL from "ical.js";
import PostalMime from "postal-mime";
import MsgReader from "@kenjiuno/msgreader";
import type { PreviewArchive } from "./archive";
import { descendants, elements, nodeText, parseXML, type XMLNode } from "./xml";
import { MAX_PAGES, MAX_ROWS, MAX_TEXT, type DecodedPreview, type PreviewPath, type PreviewSection } from "./types";

const markdown = new MarkdownIt({ html: false, linkify: false });
const utf8 = new TextDecoder();
const utf16 = new TextDecoder("utf-16le");

export function decodeText(bytes: Uint8Array) {
  const encoding =
    bytes[0] === 0xff && bytes[1] === 0xfe
      ? utf16
      : bytes[0] === 0xfe && bytes[1] === 0xff
        ? new TextDecoder("utf-16be")
        : utf8;
  return encoding.decode(bytes.subarray(0, MAX_TEXT), {
    stream: bytes.length > MAX_TEXT,
  });
}

function textResult(format: string, text: string, partial = false): DecodedPreview {
  return {
    format,
    sections: [{ title: format.toUpperCase(), text: text.slice(0, MAX_TEXT) }],
    partial: partial || text.length > MAX_TEXT,
  };
}

function jsonText(value: unknown) {
  let nodes = 0;
  function check(node: unknown, depth: number) {
    if (++nodes > 100_000 || depth > 64) throw new Error("Structured preview limit exceeded");
    if (typeof node === "object" && node !== null) {
      for (const value of Object.values(node)) check(value, depth + 1);
    }
  }
  check(value, 0);
  return JSON.stringify(value, (_key, item) => (typeof item === "bigint" ? item.toString() : item), 2);
}

export function structured(format: string, bytes: Uint8Array): DecodedPreview {
  if (format === "gpx" || format === "kml") {
    if (bytes.length > 8 * 1024 * 1024) throw new Error("Route exceeds the preview limit");
    const text = utf8.decode(bytes);
    return format === "gpx" ? streamGpx(text) : mapTrack(format, parseXML(text));
  }
  const text = decodeText(bytes);
  if (format === "markdown" || format === "html") {
    return {
      format,
      sections: [
        {
          title: format.toUpperCase(),
          html: format === "markdown" ? markdown.render(text) : text,
        },
      ],
      partial: bytes.length > MAX_TEXT,
    };
  }
  if (format === "text") return textResult(format, text, bytes.length > MAX_TEXT);
  if (format === "rtf") return textResult(format, rtf(text), bytes.length > MAX_TEXT);
  if (bytes.length > MAX_TEXT) throw new Error("Structured file exceeds the preview limit");
  if (format === "json") return textResult(format, jsonText(JSON.parse(text)));
  if (format === "yaml") {
    const doc = parseDocument(text, { schema: "core", customTags: [] });
    if (doc.errors.length) throw doc.errors[0];
    return textResult(format, jsonText(doc.toJS({ maxAliasCount: 20 })));
  }
  if (format === "toml") return textResult(format, jsonText(parseToml(text)));
  if (format === "ini") {
    const sections = [{ title: "INI", rows: [] as string[][] }];
    let section = sections[0]!;
    let rows = 0;
    for (const line of text.split(/\r?\n/)) {
      if (rows === MAX_ROWS || sections.length === MAX_PAGES) break;
      const heading = /^\s*\[([^\]]+)\]\s*$/.exec(line);
      const field = /^\s*([^;#=][^=]*?)\s*=\s*(.*)$/.exec(line);
      if (heading) {
        section = { title: heading[1]!, rows: [] };
        sections.push(section);
      } else if (field) {
        section.rows.push([field[1]!, field[2]!]);
        rows++;
      }
    }
    return {
      format,
      sections,
      partial: rows === MAX_ROWS || sections.length === MAX_PAGES,
    };
  }
  if (format === "ics" || format === "vcf") {
    const lines = format === "ics" ? calendar(text) : contacts(text);
    return { format, sections: lines, partial: lines.length === MAX_PAGES };
  }
  if (format === "plist") {
    const value = text.startsWith("bplist00") ? binaryPlist(bytes) : xmlPlist(elements(parseXML(text))[0]!);
    return textResult(format, jsonText(value));
  }
  throw new Error("Structured preview is unavailable");
}

export function rtf(text: string) {
  const stack: { skip: boolean; unicode: number }[] = [];
  let state = { skip: false, unicode: 1 };
  let fallback = 0;
  let output = "";
  const skipped = new Set([
    "fonttbl",
    "colortbl",
    "stylesheet",
    "info",
    "pict",
    "object",
    "header",
    "footer",
    "fldinst",
  ]);
  const windows = new TextDecoder("windows-1252");
  for (const match of text.matchAll(/\\(?:([a-z]+)(-?\d+)? ?|'([a-f\d]{2})|([^a-z]))|([{}])|([^{}\\]+)/gi)) {
    if (output.length >= MAX_TEXT) break;
    const [, control, value, hex, escaped, group, run] = match;
    if (group === "{") {
      if (stack.length >= 64) throw new Error("RTF nesting limit exceeded");
      stack.push(state);
      state = { ...state };
    } else if (group === "}") state = stack.pop() ?? state;
    else if (escaped === "*" || (control && skipped.has(control))) state.skip = true;
    else if (!state.skip) {
      if (control === "bin") throw new Error("Binary RTF destinations are unsupported");
      if (control === "uc") state.unicode = Math.min(8, Math.max(0, Number(value)));
      else if (control === "u") {
        output += String.fromCharCode(Number(value) & 0xffff);
        fallback = state.unicode;
      } else {
        let value = run?.replace(/[\r\n]/g, "") ?? "";
        if (control === "par" || control === "line") value = "\n";
        if (control === "tab" || control === "cell") value = "\t";
        if (hex) value = windows.decode(Uint8Array.of(Number.parseInt(hex, 16)));
        if (escaped && "\\{}~".includes(escaped)) value = escaped === "~" ? " " : escaped;
        output += value.slice(fallback);
        fallback = Math.max(0, fallback - value.length);
      }
    }
  }
  return output;
}

function calendar(text: string): PreviewSection[] {
  const root = new ICAL.Component(ICAL.parse(text));
  return root
    .getAllSubcomponents()
    .filter(component => ["vevent", "vtodo", "vjournal"].includes(component.name))
    .slice(0, MAX_PAGES)
    .map(component => ({
      title: String(component.getFirstPropertyValue("summary") ?? component.name),
      rows: ["dtstart", "dtend", "due", "location", "description", "rrule"].flatMap(key => {
        const value = component.getFirstPropertyValue(key);
        return value ? [[key.toUpperCase(), String(value).slice(0, 4000)]] : [];
      }),
    }));
}

function contacts(text: string): PreviewSection[] {
  const cards = text
    .replace(/\r?\n[ \t]/g, "")
    .split(/^BEGIN:VCARD\s*$/im)
    .slice(1, MAX_PAGES + 1);
  return cards.map((card, index) => {
    const rows = card
      .split(/\r?\n/)
      .flatMap(line => {
        const match = /^(?:[\w-]+\.)?(FN|N|EMAIL|TEL|ADR|ORG|TITLE|NOTE|BDAY)(?:;[^:]*)?:(.*)$/i.exec(line);
        return match
          ? [
              [
                match[1]!.toUpperCase(),
                match[2]!
                  .replace(/\\n/gi, "\n")
                  .replace(/\\([;,\\])/g, "$1")
                  .slice(0, 4000),
              ],
            ]
          : [];
      })
      .slice(0, MAX_ROWS);
    return {
      title: rows.find(row => row[0] === "FN")?.[1] ?? String(index + 1),
      rows,
    };
  });
}

const maxRoutePoints = 10_000;
type RoutePoint = [number, number];
const validRoutePoint = ([lon, lat]: RoutePoint) =>
  Number.isFinite(lon) && Number.isFinite(lat) && Math.abs(lon) <= 180 && Math.abs(lat) <= 90;

function streamGpx(text: string): DecodedPreview {
  const paths: PreviewPath[] = [];
  const stack: string[] = [];
  const parser = new SaxesParser({ xmlns: false });
  let path: RoutePoint[] | undefined;
  let partial = false;
  parser.on("doctype", () => {
    throw new Error("GPX document types are unsupported");
  });
  parser.on("opentag", ({ name: qualified, attributes }) => {
    const name = qualified.split(":").pop()!;
    const parent = stack.at(-1);
    const depth = stack.length;
    if (!parent && name !== "gpx") throw new Error("Invalid GPX root");
    if (depth >= 64) throw new Error("GPX nesting exceeds the preview limits");
    stack.push(name);
    if ((name === "trkseg" && parent === "trk" && depth === 2) || (name === "rte" && depth === 1)) path = [];
    if (
      (name === "trkpt" && parent === "trkseg" && depth === 3) ||
      (name === "rtept" && parent === "rte" && depth === 2) ||
      (name === "wpt" && depth === 1)
    ) {
      const point: RoutePoint = [Number(attributes.lon || NaN), Number(attributes.lat || NaN)];
      if (!validRoutePoint(point)) return;
      if (paths.length === MAX_PAGES || (path && path.length === maxRoutePoints)) partial = true;
      else if (name === "wpt") paths.push({ points: [point] });
      else path?.push(point);
    }
  });
  parser.on("closetag", () => {
    const name = stack.pop();
    if ((name === "trkseg" && stack.at(-1) === "trk" && stack.length === 2) || (name === "rte" && stack.length === 1)) {
      if (path?.length) paths.push({ points: path });
      path = undefined;
    }
  });
  parser.write(text).close();
  return { format: "gpx", paths, partial };
}

function mapTrack(format: "kml", root: XMLNode): DecodedPreview {
  const paths: PreviewPath[] = [];
  let partial = false;
  for (const list of descendants(root, "coordinates")) {
    const points: RoutePoint[] = [];
    for (const match of nodeText(list).matchAll(/\S+/g)) {
      const [lon, lat] = match[0].split(",", 2);
      const point: RoutePoint = [Number(lon || NaN), Number(lat || NaN)];
      if (!validRoutePoint(point)) continue;
      if (paths.length === MAX_PAGES || points.length === maxRoutePoints) {
        partial = true;
        break;
      }
      points.push(point);
    }
    if (points.length) paths.push({ points });
  }
  return { format, paths, partial };
}

function xmlPlist(node: XMLNode): unknown {
  if (!node) throw new Error("Empty plist");
  const values = elements(node);
  if (node.name === "dict") {
    const pairs: [string, unknown][] = [];
    for (let index = 0; index + 1 < values.length; index += 2)
      pairs.push([nodeText(values[index]!), xmlPlist(values[index + 1]!)]);
    return Object.fromEntries(pairs);
  }
  if (node.name === "array") return values.map(xmlPlist);
  if (node.name === "true" || node.name === "false") return node.name === "true";
  if (node.name === "integer" || node.name === "real") return Number(nodeText(node));
  return nodeText(node);
}

function binaryPlist(bytes: Uint8Array) {
  const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const end = bytes.length - 32;
  const number = (offset: number, length: number) => {
    let result = 0;
    if (length < 1 || length > 8 || offset < 0 || offset + length > bytes.length)
      throw new Error("Invalid plist range");
    for (let index = 0; index < length; index++) result = result * 256 + data.getUint8(offset + index);
    if (!Number.isSafeInteger(result)) throw new Error("Unsupported plist index");
    return result;
  };
  const offsetWidth = data.getUint8(end + 6);
  const referenceWidth = data.getUint8(end + 7);
  const count = number(end + 8, 8);
  const root = number(end + 16, 8);
  const table = number(end + 24, 8);
  if (count > 100_000 || root >= count || table + count * offsetWidth > end) throw new Error("Invalid plist table");
  let parsed = 0;
  function item(id: number, depth: number): unknown {
    if (++parsed > 100_000 || depth > 64 || id >= count) throw new Error("Binary plist nesting limit exceeded");
    const offset = number(table + id * offsetWidth, offsetWidth);
    if (offset < 8 || offset >= table) throw new Error("Invalid plist object");
    const marker = data.getUint8(offset);
    const type = marker >> 4;
    let length = marker & 15;
    let position = offset + 1;
    if (type === 0) return marker === 8 ? false : marker === 9 ? true : null;
    if (type === 1) {
      if (length > 3) throw new Error("Unsupported plist integer width");
      const width = 2 ** length;
      if (width === 8) return data.getBigInt64(position);
      return number(position, width);
    }
    if (type === 2) {
      if (length === 2) return data.getFloat32(position);
      if (length === 3) return data.getFloat64(position);
      throw new Error("Invalid plist real number");
    }
    if (marker === 0x33) return new Date(978307200000 + data.getFloat64(position) * 1000).toISOString();
    if (type === 8) return { UID: number(position, length + 1) };
    if (length === 15) {
      const sizeMarker = data.getUint8(position++);
      if (sizeMarker >> 4 !== 1) throw new Error("Invalid plist string length");
      const width = 2 ** (sizeMarker & 15);
      length = number(position, width);
      position += width;
    }
    const width = type === 6 ? 2 : type === 10 || type === 13 ? referenceWidth * (type === 13 ? 2 : 1) : 1;
    if (position + length * width > table || length > 100_000) throw new Error("Invalid plist object size");
    if (type === 4) return { bytes: length };
    if (type === 5 || type === 7) return utf8.decode(bytes.subarray(position, position + length));
    if (type === 6) return new TextDecoder("utf-16be").decode(bytes.subarray(position, position + length * 2));
    if (type === 10)
      return Array.from({ length }, (_, index) =>
        item(number(position + index * referenceWidth, referenceWidth), depth + 1)
      );
    if (type === 13)
      return Object.fromEntries(
        Array.from({ length }, (_, index) => [
          String(item(number(position + index * referenceWidth, referenceWidth), depth + 1)),
          item(number(position + (index + length) * referenceWidth, referenceWidth), depth + 1),
        ])
      );
    throw new Error("Unsupported binary plist object");
  }
  return item(root, 0);
}

export async function mail(format: "eml" | "msg", bytes: Uint8Array<ArrayBuffer>): Promise<DecodedPreview> {
  if (format === "eml") {
    const email = await new PostalMime({
      maxNestingDepth: 32,
      maxHeadersSize: 65536,
    }).parse(bytes);
    return {
      format,
      sections: [
        {
          title: email.subject ?? "EML",
          rows: [
            ["From", email.from?.address ?? ""],
            [
              "To",
              email.to
                ?.map(address => address.address)
                .filter(Boolean)
                .join(", ") ?? "",
            ],
            ["Date", email.date ?? ""],
            ...email.attachments.slice(0, 50).map(part => ["Attachment", part.filename ?? part.mimeType]),
          ],
          text: email.text?.slice(0, MAX_TEXT),
          html: email.html?.slice(0, MAX_TEXT),
        },
      ],
    };
  }
  // The published CJS entry wraps the class in a default property. Bundlers
  // reading the same module as ESM may expose that wrapper as their default.
  const Reader = typeof MsgReader === "function" ? MsgReader : (Reflect.get(MsgReader, "default") as typeof MsgReader);
  const message = new Reader(bytes.buffer).getFileData();
  if (message.error) throw new Error(message.error);
  const date = message.clientSubmitTime ?? message.messageDeliveryTime;
  const recipients = (message.recipients ?? [])
    .slice(0, 50)
    .map(recipient => [
      (recipient.recipType ?? "to").toUpperCase(),
      recipient.smtpAddress ?? recipient.email ?? recipient.name ?? "",
    ]);
  let html = message.bodyHtml;
  if (!html && message.html) {
    const encodings: Record<number, string> = {
      932: "shift_jis",
      1250: "windows-1250",
      1251: "windows-1251",
      1252: "windows-1252",
    };
    html = new TextDecoder(encodings[message.internetCodepage ?? 65001] ?? "utf-8").decode(
      message.html.subarray(0, MAX_TEXT)
    );
  }
  return {
    format,
    sections: [
      {
        title: message.subject ?? "MSG",
        rows: [
          ["From", message.senderEmail ?? message.senderName ?? ""],
          ...recipients,
          ...(date ? [["Date", date]] : []),
          ...(message.attachments ?? [])
            .slice(0, 50)
            .map(part => ["Attachment", part.fileName ?? part.fileNameShort ?? ""]),
        ],
        text: message.body?.slice(0, MAX_TEXT),
        html: html?.slice(0, MAX_TEXT),
      },
    ],
  };
}

export async function ebook(archive: PreviewArchive): Promise<DecodedPreview> {
  const container = parseXML(await archive.text("META-INF/container.xml"));
  const book = [...descendants(container, "rootfile")][0]?.attrs["full-path"];
  if (!book) throw new Error("EPUB package is missing");
  const root = parseXML(await archive.text(book));
  const files = new Map([...descendants(root, "item")].map(item => [item.attrs.id, item.attrs.href]));
  const base = new URL(book, "https://epub.invalid/");
  let size = 0;
  let partial = false;
  const sections: PreviewSection[] = [];
  for (const chapter of descendants(root, "itemref")) {
    if (sections.length === MAX_PAGES || size > MAX_TEXT * 4) break;
    const href = files.get(chapter.attrs.idref);
    if (!href) continue;
    const url = new URL(href, base);
    if (url.origin !== base.origin) continue;
    const path = decodeURIComponent(url.pathname.slice(1));
    const entry = archive.entries.find(candidate => candidate.filename === path);
    if (!entry || entry.uncompressedSize > 8 * 1024 * 1024) {
      partial = true;
      continue;
    }
    const content = await archive.text(path);
    const html = content.slice(0, MAX_TEXT);
    partial ||= content.length > html.length;
    size += html.length;
    sections.push({ title: String(sections.length + 1), html });
  }
  return {
    format: "epub",
    sections,
    partial: partial || sections.length === MAX_PAGES || size > MAX_TEXT * 4,
  };
}
