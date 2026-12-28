import { detectAttachmentSignature, type PreviewFormat } from "../lib/attachments/preview-formats";
import { openArchive } from "./parsers/archive";
import { dxf, excellon, gerber, kicad } from "./parsers/drawing";
import { compoundFile, legacyPresentation, legacyWord, officeArchive, sheets } from "./parsers/office";
import { capture, diskImage, executable, intelHex, macPackage, uf2 } from "./parsers/binary";
import { calendar } from "./parsers/calendar";
import { decodeText, ebook, structured } from "./parsers/structured";
import { eml, msg } from "./parsers/mail";
import { glb, manufacturingModel, obj, stl } from "./parsers/mesh";
import { MAX_PAGES, MAX_TEXT, type DecodedPreview, type PreviewLimits } from "./parsers/types";
import MarkdownIt from "markdown-it";
import { parseDocument } from "yaml";
import { parse as parseToml } from "smol-toml";

declare const PARSER: string;

type RoutedPreview = DecodedPreview | { redirect: PreviewFormat };

async function decode(
  bytes: Uint8Array<ArrayBuffer>,
  hint: PreviewFormat,
  limits: PreviewLimits
): Promise<RoutedPreview> {
  if (PARSER === "core") return core(bytes, hint, limits);
  if (PARSER === "compound") return compoundRoute(bytes, hint);
  if (PARSER === "zip") return zipRoute(bytes, limits);
  if (PARSER === "glb") return glb(bytes, limits.triangles);
  if (PARSER === "3mf")
    return withArchive(bytes, limits, async archive => {
      const format = await archive.classify();
      return format === "3mf"
        ? manufacturingModel(archive, limits.triangles)
        : format === "zip"
          ? archive.list()
          : { redirect: format };
    });
  if (PARSER === "obj") return obj(bytes, limits.triangles);
  if (PARSER === "stl") return stl(bytes, limits.triangles);
  if (PARSER === "office-legacy") {
    const compound = compoundFile(bytes);
    if (compound.format !== hint) return compoundRoute(bytes, hint);
    return hint === "doc" ? legacyWord(compound.stream) : legacyPresentation(compound.stream("PowerPoint Document"));
  }
  if (PARSER === "office") {
    return withArchive(bytes, limits, async archive => {
      const format = await archive.classify();
      if (format !== hint) return format === "zip" ? archive.list() : { redirect: format };
      return officeArchive(archive, format);
    });
  }
  if (PARSER === "sheet") {
    if (detectAttachmentSignature(bytes.subarray(0, 65536)) === "cfb") {
      if (compoundFile(bytes).format !== "sheet") return compoundRoute(bytes, hint);
      return sheets(bytes);
    }
    return withArchive(bytes, limits, async archive => {
      const format = await archive.classify();
      if (format !== "sheet") return format === "zip" ? archive.list() : { redirect: format };
      await archive.validate();
      return sheets(bytes);
    });
  }
  if (PARSER === "epub")
    return withArchive(bytes, limits, async archive => {
      const format = await archive.classify();
      return format === "epub" ? ebook(archive) : format === "zip" ? archive.list() : { redirect: format };
    });
  if (PARSER === "eml") return eml(bytes);
  if (PARSER === "msg") {
    if (compoundFile(bytes).format !== "msg") return compoundRoute(bytes, hint);
    return msg(bytes);
  }
  if (PARSER === "ics") {
    if (bytes.length > MAX_TEXT) throw new Error("Calendar exceeds the preview limit");
    const sections = calendar(decodeText(bytes));
    return { format: "ics", sections, partial: sections.length === MAX_PAGES };
  }
  if (PARSER === "markdown")
    return structured("markdown", bytes, text => new MarkdownIt({ html: false, linkify: false }).render(text));
  if (PARSER === "yaml")
    return parseOrText(bytes, "yaml", text => {
      const doc = parseDocument(text, { schema: "core", customTags: [] });
      if (doc.errors.length) throw doc.errors[0];
      return doc.toJS({ maxAliasCount: 20 });
    });
  if (PARSER === "toml") return parseOrText(bytes, "toml", parseToml);
  if (PARSER === "dxf") return dxf(new TextDecoder().decode(bytes));
  throw new Error("Preview is unavailable for this format");
}

function parseOrText(bytes: Uint8Array, format: string, transform: (text: string) => unknown) {
  try {
    return structured(format, bytes, transform);
  } catch {
    return structured("text", bytes);
  }
}

async function withArchive(
  bytes: Uint8Array<ArrayBuffer>,
  limits: PreviewLimits,
  read: (archive: Awaited<ReturnType<typeof openArchive>>) => Promise<RoutedPreview>
) {
  const archive = await openArchive(bytes, limits.expansion);
  try {
    return await read(archive);
  } finally {
    await archive.close();
  }
}

function zipRoute(bytes: Uint8Array<ArrayBuffer>, limits: PreviewLimits) {
  return withArchive(bytes, limits, async archive => {
    const format = await archive.classify();
    return format === "zip" ? archive.list() : { redirect: format };
  });
}

function compoundRoute(bytes: Uint8Array, hint: PreviewFormat): RoutedPreview {
  const compound = compoundFile(bytes);
  if (["doc", "sheet", "ppt", "msg"].includes(compound.format)) return { redirect: compound.format as PreviewFormat };
  if (compound.format === "msi" || hint === "msi") {
    const symbols = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._";
    const rows = compound.names.map(name => [
      name.replace(/[\u3800-\u4840]/g, value => {
        const code = value.charCodeAt(0) - 0x3800;
        if (code === 0x1040) return "";
        return (symbols[code % 64] ?? "") + (code < 0x1000 ? (symbols[code >> 6] ?? "") : "");
      }),
    ]);
    return { format: "msi", sections: [{ title: "Windows Installer", columns: ["Table or stream"], rows }] };
  }
  throw new Error("Compound file preview is unavailable");
}

function core(bytes: Uint8Array<ArrayBuffer>, format: PreviewFormat, limits: PreviewLimits) {
  if (format === "pcap") return capture(bytes);
  if (format === "exe") return executable(bytes);
  if (format === "uf2") return uf2(bytes);
  if (format === "ihex") return intelHex(bytes);
  if (format === "dmg") return diskImage(bytes);
  if (format === "pkg") return macPackage(bytes, limits.expansion);
  if (format === "pcb" || format === "schematic" || format === "gerber" || format === "drill") {
    const text = new TextDecoder().decode(bytes);
    if (format === "pcb" || format === "schematic") return kicad(text, format);
    return format === "gerber" ? gerber(text) : excellon(text);
  }
  if (format === "json" || format === "ini") return parseOrText(bytes, format, () => undefined);
  return structured(format, bytes);
}

self.onmessage = async ({
  data,
}: MessageEvent<{ input: ArrayBuffer; format: PreviewFormat; limits: PreviewLimits }>) => {
  try {
    const result = await decode(new Uint8Array(data.input), data.format, data.limits);
    const mesh = "mesh" in result ? result.mesh : undefined;
    const transfer = mesh ? [mesh.positions.buffer, ...(mesh.indices ? [mesh.indices.buffer] : [])] : [];
    self.postMessage(result, { transfer });
  } catch (error) {
    self.postMessage({ error: String(error) });
  } finally {
    self.close();
  }
};
