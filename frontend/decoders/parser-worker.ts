import { detectAttachmentSignature, type PreviewFormat } from "../lib/attachments/preview-formats";
import { openArchive } from "./parsers/archive";
import { dxf, excellon, gerber, kicad } from "./parsers/drawing";
import { compoundFile, legacyPresentation, legacyWord, officeArchive, sheets } from "./parsers/office";
import { capture, diskImage, executable, intelHex, macPackage, uf2 } from "./parsers/binary";
import { decodeText, ebook, mail, structured } from "./parsers/structured";
import { glb, loadTriangleFile, manufacturingModel } from "./parsers/mesh";
import type { DecodedPreview, PreviewLimits } from "./parsers/types";

async function decode(
  bytes: Uint8Array<ArrayBuffer>,
  hint: PreviewFormat,
  limits: PreviewLimits
): Promise<DecodedPreview> {
  if (hint === "text") return structured(hint, bytes);
  const detected = detectAttachmentSignature(bytes.subarray(0, 65536), bytes.subarray(-512));
  if (detected === "zip-container") {
    const archive = await openArchive(bytes, limits.expansion);
    try {
      const format = await archive.classify();
      if (format === "zip") return archive.list();
      if (format === "sheet") {
        await archive.validate();
        return sheets(bytes);
      }
      if (format === "3mf") return await manufacturingModel(archive, limits.triangles);
      if (format === "epub") return await ebook(archive);
      return await officeArchive(archive, format);
    } finally {
      await archive.close();
    }
  }
  if (detected === "cfb") {
    const compound = compoundFile(bytes);
    if (compound.format === "doc") return legacyWord(compound.stream);
    if (compound.format === "sheet") return sheets(bytes);
    if (compound.format === "ppt") return legacyPresentation(compound.stream("PowerPoint Document"));
    if (compound.format === "msg") return await mail("msg", bytes);
    if (compound.format === "msi" || hint === "msi") {
      const symbols = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._";
      const rows = compound.names.map(name => [
        name.replace(/[\u3800-\u4840]/g, value => {
          const code = value.charCodeAt(0) - 0x3800;
          if (code === 0x1040) return "";
          return (symbols[code % 64] ?? "") + (code < 0x1000 ? (symbols[code >> 6] ?? "") : "");
        }),
      ]);
      return {
        format: "msi",
        sections: [{ title: "Windows Installer", columns: ["Table or stream"], rows }],
      };
    }
    throw new Error("Compound file preview is unavailable");
  }

  const format = detected === "bmff" ? hint : (detected ?? hint);
  if (format === "glb") return glb(bytes, limits.triangles);
  if (format === "obj" || format === "stl") return loadTriangleFile(format, bytes, limits.triangles);
  if (format === "pcap") return capture(bytes);
  if (format === "exe") return executable(bytes);
  if (format === "uf2") return uf2(bytes);
  if (format === "ihex") return intelHex(bytes);
  if (format === "dmg") return diskImage(bytes);
  if (format === "pkg") return await macPackage(bytes, limits.expansion);
  if (format === "eml") return await mail("eml", bytes);
  if (
    ["text", "markdown", "html", "json", "yaml", "toml", "ini", "rtf", "ics", "vcf", "gpx", "kml", "plist"].includes(
      format
    )
  ) {
    try {
      return structured(format, bytes);
    } catch (error) {
      if (!["json", "yaml", "toml", "ini"].includes(format)) throw error;
      return structured("text", bytes);
    }
  }
  const text = ["pcb", "schematic", "gerber", "drill", "dxf"].includes(format)
    ? new TextDecoder().decode(bytes)
    : decodeText(bytes);
  if (format === "pcb" || format === "schematic") return kicad(text, format);
  if (format === "gerber") return gerber(text);
  if (format === "drill") return excellon(text);
  if (format === "dxf") return dxf(text);
  throw new Error("Preview is unavailable for this format");
}

self.onmessage = async ({
  data,
}: MessageEvent<{
  input: ArrayBuffer;
  format: PreviewFormat;
  limits: PreviewLimits;
}>) => {
  try {
    const result = await decode(new Uint8Array(data.input), data.format, data.limits);
    const transfer = result.mesh
      ? [result.mesh.positions.buffer, ...(result.mesh.indices ? [result.mesh.indices.buffer] : [])]
      : [];
    self.postMessage(result, { transfer });
  } catch (error) {
    self.postMessage({ error: String(error) });
  } finally {
    self.close();
  }
};
