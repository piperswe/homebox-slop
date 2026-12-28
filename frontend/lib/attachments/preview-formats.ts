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

export function initialAttachmentFormat(attachment: { title?: string; mimeType?: string; path?: string }) {
  if (isExternalURLAttachment(attachment)) return "external";
  const mime = attachment.mimeType?.split(";", 1)[0]?.toLowerCase().trim() ?? "";
  const extension = byExtension.get(attachmentExtension(attachment.title));
  if (extension) return extension;
  if (mime === "application/pdf") return "pdf";
  if (
    ["image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml", "image/bmp", "image/x-icon"].includes(mime)
  )
    return "image";
  if (mime === "image/tiff") return "tiff";
  if (mime === "image/avif") return "avif";
  if (mime === "image/heif" || mime === "image/heic") return "heif";
  if (mime === "image/jxl") return "jxl";
  if (mime.startsWith("audio/")) return "audio";
  if (mime.startsWith("video/")) return "video";
  if (mime.startsWith("text/")) return "text";
  return "binary";
}

const ascii = (data: Uint8Array) => Array.from(data, byte => String.fromCharCode(byte)).join("");
const utf8 = new TextDecoder();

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
  if (tail.length >= 512 && ascii(tail.subarray(tail.length - 512, tail.length - 508)) === "koly") return "dmg";
  if (bytes.startsWith("MZ")) return "exe";
  if (/^AC10\d\d/.test(bytes)) return "dwg";
  if (bytes.startsWith("AutoCAD Binary DXF") || /^0\s+SECTION\s+2\s+HEADER\b/i.test(text)) return "dxf";
  if (bytes.startsWith("UF2\nWQ]\x9e")) return "uf2";
  if (/^(?:ÔÃ²¡|¡²ÃÔ|M<²¡|¡²<M|\n\r\r\n)/.test(bytes)) return "pcap";
  if (bytes.startsWith("fLaC") || bytes.startsWith("ID3")) return "audio";
  if (bytes.startsWith("RIFF") && bytes.slice(8, 12) === "WAVE") return "audio";
  if (bytes.startsWith("OggS")) {
    const packets = ascii(head);
    if (packets.includes("\x80theora")) return "video";
    if (packets.includes("OpusHead") || packets.includes("\x01vorbis") || packets.includes("fLaC")) return "audio";
  }
  if (bytes.slice(4, 8) === "ftyp") {
    const brands = bytes.slice(8, 60).match(/.{4}/gs) ?? [];
    if (brands.some(brand => ["avif", "avis"].includes(brand))) return "avif";
    if (brands.some(brand => ["heic", "heix", "hevc", "hevx", "mif1", "msf1"].includes(brand))) return "heif";
    if (Array.from<string>(brands).includes("crx ")) return "raw";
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

export function isGalleryPhoto(attachment: { type?: string; title?: string; mimeType?: string; path?: string }) {
  return attachment.type === "photo" && isPreviewImage(initialAttachmentFormat(attachment));
}
