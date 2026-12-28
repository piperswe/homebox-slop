import { attachmentFilename } from "./organization";
import { isExternalURLAttachment } from "./media";

const extensions = {
  image: ["png", "jpeg", "jpg", "gif", "webp", "svg", "bmp", "ico"],
  video: ["mp4", "m4v", "mov", "webm", "3gp", "3g2", "ogv"],
  audio: ["mp3", "wav", "flac", "m4a", "ogg", "opus"],
  pdf: ["pdf"],
  text: ["txt", "log"],
  markdown: ["md"],
  html: ["html", "htm"],
  json: ["json"],
  yaml: ["yaml", "yml"],
  toml: ["toml"],
  ini: ["ini"],
  zip: ["zip"],
  doc: ["doc"],
  docx: ["docx"],
  odt: ["odt"],
  rtf: ["rtf"],
  sheet: ["xls", "xlsx", "ods"],
  ppt: ["ppt"],
  pptx: ["pptx"],
  odp: ["odp"],
  eml: ["eml"],
  msg: ["msg"],
  stl: ["stl"],
  "3mf": ["3mf"],
  obj: ["obj"],
  glb: ["glb"],
  step: ["step", "stp"],
  iges: ["iges", "igs"],
  dwg: ["dwg"],
  dxf: ["dxf"],
  schematic: ["kicad_sch"],
  pcb: ["kicad_pcb"],
  gerber: ["gbr"],
  drill: ["drl"],
  epub: ["epub"],
  heif: ["heic", "heif"],
  jxl: ["jxl"],
  avif: ["avif"],
  tiff: ["tiff", "tif"],
  ics: ["ics"],
  vcf: ["vcf"],
  gpx: ["gpx"],
  kml: ["kml"],
  plist: ["plist"],
  pcap: ["pcap", "pcapng"],
  exe: ["exe"],
  msi: ["msi"],
  deb: ["deb"],
  rpm: ["rpm"],
  dmg: ["dmg"],
  pkg: ["pkg"],
  binary: ["bin"],
  ihex: ["hex"],
  uf2: ["uf2"],
  // Hints only. Unknown extensions can still go through the LibRaw probe.
  raw: [
    "3fr",
    "ari",
    "arw",
    "bay",
    "braw",
    "cap",
    "cr2",
    "cr3",
    "crw",
    "dcr",
    "dcs",
    "dng",
    "drf",
    "eip",
    "erf",
    "fff",
    "gpr",
    "iiq",
    "k25",
    "kdc",
    "mdc",
    "mef",
    "mos",
    "mrw",
    "nef",
    "nrw",
    "obm",
    "orf",
    "pef",
    "ptx",
    "pxn",
    "qtk",
    "raf",
    "raw",
    "rdc",
    "rw2",
    "rwl",
    "rwz",
    "sr2",
    "srf",
    "srw",
    "sti",
    "x3f",
  ],
} as const;

export type PreviewFormat = keyof typeof extensions;

const byExtension = new Map<string, PreviewFormat>(
  Object.entries(extensions).flatMap(([format, aliases]) =>
    aliases.map(alias => [alias, format as PreviewFormat] as const)
  )
);

export function attachmentExtension(title = ""): string {
  return title.includes(".") ? title.slice(title.lastIndexOf(".") + 1).toLowerCase() : "";
}

export function initialAttachmentFormat(attachment: {
  title?: string;
  filename?: string | null;
  legacyFilename?: string | null;
  mimeType?: string;
  path?: string;
}) {
  if (isExternalURLAttachment(attachment)) return "external";
  const mime = attachment.mimeType?.split(";", 1)[0]?.toLowerCase().trim() ?? "";
  const extension = byExtension.get(attachmentExtension(attachmentFilename(attachment)));
  if (extension) return extension;
  if (mime === "application/pdf") return "pdf";
  if (mime === "application/vnd.debian.binary-package" || mime === "application/x-deb") return "deb";
  if (mime === "application/x-rpm") return "rpm";
  if (
    [
      "image/png",
      "image/apng",
      "image/jpeg",
      "image/jpg",
      "image/pjpeg",
      "image/gif",
      "image/webp",
      "image/svg+xml",
      "image/bmp",
      "image/x-icon",
      "image/vnd.microsoft.icon",
    ].includes(mime)
  )
    return "image";
  if (mime === "image/tiff") return "tiff";
  if (mime === "image/avif") return "avif";
  if (mime === "image/heif" || mime === "image/heic") return "heif";
  if (mime === "image/jxl") return "jxl";
  if (/^image\/(?:x-(?:adobe|canon|fuji|nikon|olympus|panasonic|pentax|sony|sigma)|x-raw|raw)/.test(mime)) return "raw";
  if (mime.startsWith("audio/")) return "audio";
  if (mime.startsWith("video/")) return "video";
  if (mime.startsWith("text/")) return "text";
  return "binary";
}

const ascii = (data: Uint8Array) => Array.from(data, byte => String.fromCharCode(byte)).join("");
const utf8 = new TextDecoder();

function oggMediaType(head: Uint8Array): "video" | "audio" | undefined {
  let audio = false;
  for (let offset = 0; offset + 27 < head.length;) {
    if (ascii(head.subarray(offset, offset + 5)) !== "OggS\0") break;
    const segments = head[offset + 26]!;
    const start = offset + 27 + segments;
    if (start > head.length) break;
    let size = 0;
    for (let i = offset + 27; i < start; i++) size += head[i]!;
    if (head[offset + 5]! & 2) {
      const packet = ascii(head.subarray(start, start + Math.min(size, 8)));
      if (packet.startsWith("\x80theora")) return "video";
      if (
        packet === "OpusHead" ||
        packet.startsWith("\x01vorbis") ||
        packet.startsWith("\x7fFLAC") ||
        packet.startsWith("Speex")
      ) {
        audio = true;
      }
    }
    offset = start + size;
  }
  return audio ? "audio" : undefined;
}

export function detectAttachmentSignature(
  head: Uint8Array,
  tail: Uint8Array = new Uint8Array()
): PreviewFormat | "cfb" | "zip-container" | "bmff" | undefined {
  const bytes = ascii(head.subarray(0, 64));
  const text = utf8.decode(head).trimStart();
  if (bytes.startsWith("%PDF-")) return "pdf";
  if (bytes.startsWith("PK\x03\x04") || bytes.startsWith("PK\x05\x06")) return "zip-container";
  if (head[0] === 0xd0 && bytes.slice(1, 8) === "Ï\x11à¡±\x1aá") return "cfb";
  if (bytes.startsWith("bplist00")) return "plist";
  if (bytes.startsWith("glTF")) return "glb";
  if (bytes.startsWith("xar!")) return "pkg";
  if (bytes.startsWith("!<arch>\n") && bytes.slice(8, 24).trim().replace(/\/$/, "") === "debian-binary") return "deb";
  if (head[0] === 0xed && head[1] === 0xab && head[2] === 0xee && head[3] === 0xdb) return "rpm";
  if (tail.length >= 512 && ascii(tail.subarray(tail.length - 512, tail.length - 508)) === "koly") return "dmg";
  if (bytes.startsWith("MZ")) return "exe";
  if (/^AC10\d\d/.test(bytes)) return "dwg";
  if (bytes.startsWith("AutoCAD Binary DXF") || /^0\s+SECTION\s+2\s+HEADER\b/i.test(text)) return "dxf";
  if (bytes.startsWith("UF2\nWQ]\x9e")) return "uf2";
  if (/^(?:ÔÃ²¡|¡²ÃÔ|M<²¡|¡²<M|\n\r\r\n)/.test(bytes)) return "pcap";
  if (bytes.startsWith("fLaC") || bytes.startsWith("ID3")) return "audio";
  if (bytes.startsWith("RIFF") && bytes.slice(8, 12) === "WAVE") return "audio";
  if (bytes.startsWith("OggS")) return oggMediaType(head);
  if (bytes.slice(4, 8) === "ftyp") {
    const brands: string[] = bytes.slice(8, 60).match(/.{4}/gs) ?? [];
    if (brands.some(brand => ["avif", "avis"].includes(brand))) return "avif";
    if (brands.some(brand => ["heic", "heix", "hevc", "hevx", "mif1", "msf1"].includes(brand))) return "heif";
    if (brands.includes("crx ")) return "raw";
    return "bmff";
  }
  if ((head[0] === 0xff && head[1] === 0x0a) || bytes.startsWith("\0\0\0\x0cJXL \r\n\x87\n")) return "jxl";
  if (bytes.startsWith("FUJIFILMCCD-RAW") || bytes.startsWith("FOVb") || bytes.startsWith("\0MRM")) return "raw";
  // eslint-disable-next-line no-control-regex -- TIFF byte-order and magic bytes
  if (/^(II[\x2a\x2b]\x00|MM\x00[\x2a\x2b])/.test(bytes)) return "tiff";
  if (
    (head[0] === 0xff && head[1] === 0xd8 && head[2] === 0xff) ||
    (head[0] === 0x89 && bytes.slice(1, 8) === "PNG\r\n\x1a\n") ||
    /^GIF8[79]a/.test(bytes) ||
    (bytes.startsWith("RIFF") && bytes.slice(8, 12) === "WEBP")
  )
    return "image";
  if (text.startsWith(":")) {
    const line = text.split(/\r?\n/, 1)[0] ?? "";
    if (/^:(?:[0-9a-f]{2}){5,260}$/i.test(line)) {
      const values = Array.from(line.slice(1).matchAll(/../g), match => parseInt(match[0], 16));
      if (values.length === (values[0] ?? -5) + 5 && values.reduce((sum, value) => sum + value, 0) % 256 === 0)
        return "ihex";
    }
  }
  if (text.startsWith("ISO-10303-21;")) return "step";
  if (/^\(kicad_sch\b/.test(text)) return "schematic";
  if (/^\(kicad_pcb\b/.test(text)) return "pcb";
  if (text.startsWith("{\\rtf")) return "rtf";
  if (/^BEGIN:VCALENDAR\b/i.test(text)) return "ics";
  if (/^BEGIN:VCARD\b/i.test(text)) return "vcf";
  const xml = text.replace(/^<\?xml[^?]*\?>\s*/, "").replace(/^(?:<!--[\s\S]*?-->\s*)+/, "");
  const root = /^<(?:[\w.-]+:)?(gpx|kml|plist|svg)(?:[\s/>])/.exec(xml)?.[1];
  if (root === "svg") return "image";
  if (root === "gpx" || root === "kml" || root === "plist") return root;
  if (/\n\s*v\s+[-+.\d]+\s+[-+.\d]+\s+[-+.\d]+/.test("\n" + text) && /\n\s*f\s+\d/.test(text)) return "obj";
}

export function isPreviewImage(format: ReturnType<typeof initialAttachmentFormat>) {
  return (
    format === "image" ||
    format === "raw" ||
    format === "tiff" ||
    format === "heif" ||
    format === "avif" ||
    format === "jxl"
  );
}

export function isGalleryPhoto(attachment: {
  type?: string;
  title?: string;
  filename?: string | null;
  legacyFilename?: string | null;
  mimeType?: string;
  path?: string;
}) {
  return attachment.type === "photo" && isPreviewImage(initialAttachmentFormat(attachment));
}

/** TIFF is also the container for several RAW families. Exclude conventional
 * image directories before asking LibRaw to interpret them as sensor data. */
export function isOrdinaryTiff(bytes: Uint8Array): boolean {
  if (bytes.length < 10) return false;
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const order = view.getUint16(0);
  const little = order === 0x4949;
  if ((!little && order !== 0x4d4d) || view.getUint16(2, little) !== 42) return false;
  if (view.getUint16(8, false) === 0x4352) return false; // Canon CR2 header
  const ifds = [view.getUint32(4, little)];
  const seen = new Set<number>();
  while (ifds.length) {
    const offset = ifds.pop()!;
    if (!offset) continue;
    if (seen.has(offset) || seen.size === 128 || offset + 2 > bytes.length) return false;
    seen.add(offset);
    const count = view.getUint16(offset, little);
    const end = offset + 2 + count * 12;
    if (count > 2048 || end + 4 > bytes.length) return false;
    for (let entry = offset + 2; entry < end; entry += 12) {
      const tag = view.getUint16(entry, little);
      const type = view.getUint16(entry + 2, little);
      const values = view.getUint32(entry + 4, little);
      const start = view.getUint32(entry + 8, little);
      if (tag === 50706 || tag === 33421 || tag === 33422) return false;
      if (tag === 262 && type === 3 && values === 1) {
        const interpretation = view.getUint16(entry + 8, little);
        if (interpretation === 32803 || interpretation === 34892) return false;
      }
      if (tag === 258 && type === 3 && values > 0) {
        const bitsOffset = values <= 2 ? entry + 8 : start;
        if (bitsOffset + 2 > bytes.length) return false;
        const bits = view.getUint16(bitsOffset, little);
        if (bits === 10 || bits === 12 || bits === 14) return false;
      }
      if (
        tag === 259 &&
        type === 3 &&
        values === 1 &&
        [32767, 34713, 65000, 65535].includes(view.getUint16(entry + 8, little))
      )
        return false;
      if (tag === 330 && (type === 4 || type === 13)) {
        const base = values > 1 ? start : entry + 8;
        if (values > 128 || base + values * 4 > bytes.length) return false;
        for (let index = 0; index < values; index++) ifds.push(view.getUint32(base + index * 4, little));
      }
    }
    ifds.push(view.getUint32(end, little));
  }
  return seen.size > 0;
}

// Raspberry Pi JPEG+RAW files have a Broadcom trailer at a sensor-specific
// offset from EOF. Checking those offsets avoids treating ordinary JPEGs as RAW.
export const broadcomTrailerLengths = [
  3375104, 4751360, 18711040, 1015808, 10270208, 2678784, 2628608, 1963008, 1233920, 445440, 6404096, 2717696, 1625600,
];

export function isRaspberryPiRawJpeg(bytes: Uint8Array): boolean {
  if (bytes[0] !== 0xff || bytes[1] !== 0xd8) return false;
  return broadcomTrailerLengths.some(
    length =>
      bytes.length > length + 2 && ascii(bytes.subarray(bytes.length - length, bytes.length - length + 4)) === "BRCM"
  );
}
