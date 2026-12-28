import { readFileSync } from "node:fs";
import { describe, expect, test } from "vitest";
import { detectAttachmentSignature, initialAttachmentFormat, isGalleryPhoto, isOrdinaryTiff } from "./preview-formats";
import type { PreviewFormat } from "./preview-formats";

const aliases: [PreviewFormat, string][] = [
  ["markdown", "md"],
  ["json", "json"],
  ["yaml", "yaml yml"],
  ["toml", "toml"],
  ["ini", "ini"],
  ["sheet", "xls xlsx ods"],
  ["zip", "zip"],
  ["doc", "doc"],
  ["docx", "docx"],
  ["odt", "odt"],
  ["text", "txt log"],
  ["eml", "eml"],
  ["msg", "msg"],
  ["stl", "stl"],
  ["3mf", "3mf"],
  ["obj", "obj"],
  ["glb", "glb"],
  ["step", "step stp"],
  ["iges", "iges igs"],
  ["dxf", "dxf"],
  ["dwg", "dwg"],
  ["schematic", "kicad_sch"],
  ["pcb", "kicad_pcb"],
  ["gerber", "gbr"],
  ["drill", "drl"],
  ["audio", "mp3 wav flac m4a ogg"],
  ["epub", "epub"],
  ["heif", "heic heif"],
  ["jxl", "jxl"],
  ["avif", "avif"],
  ["raw", "dng nef cr3 gpr x3f"],
  ["tiff", "tif tiff"],
  ["rtf", "rtf"],
  ["html", "html htm"],
  ["ics", "ics"],
  ["vcf", "vcf"],
  ["gpx", "gpx"],
  ["kml", "kml"],
  ["plist", "plist"],
  ["pcap", "pcap pcapng"],
  ["exe", "exe"],
  ["msi", "msi"],
  ["dmg", "dmg"],
  ["pkg", "pkg"],
  ["binary", "bin"],
  ["ihex", "hex"],
  ["uf2", "uf2"],
  ["ppt", "ppt"],
  ["pptx", "pptx"],
  ["odp", "odp"],
  ["image", "png jpg jpeg gif webp svg"],
];

describe("attachment preview routing", () => {
  test.each(aliases)("uses the %s hint for %s", (format, variants) => {
    for (const variant of variants.split(" ")) {
      expect(
        initialAttachmentFormat({ title: `file.${variant.toUpperCase()}`, mimeType: "application/octet-stream" })
      ).toBe(format);
    }
  });

  test("recognizes images independently of the category and preserves the photo gallery", () => {
    const image = { title: "evidence.png", mimeType: "application/octet-stream" };
    expect(initialAttachmentFormat(image)).toBe("image");
    expect(isGalleryPhoto({ ...image, type: "provenance" })).toBe(false);
    expect(isGalleryPhoto({ ...image, type: "photo" })).toBe(true);
    expect(isGalleryPhoto({ title: "renamed", mimeType: "image/png", type: "photo" })).toBe(true);
    expect(isGalleryPhoto({ ...image, path: "https://example.test/image.png", type: "photo" })).toBe(false);
    expect(initialAttachmentFormat({ title: "audio.m4a", mimeType: "video/mp4" })).toBe("audio");
  });

  test("classifies only Ogg beginning-of-stream codec packets", () => {
    const packet = (codec: string) => {
      const page = new Uint8Array(28 + codec.length);
      page.set(Uint8Array.of(79, 103, 103, 83, 0, 2));
      page.set(Uint8Array.of(1, codec.length), 26);
      page.set(
        Uint8Array.from(codec, char => char.charCodeAt(0)),
        28
      );
      return page;
    };
    expect(detectAttachmentSignature(packet("OpusHead"))).toBe("audio");
    expect(detectAttachmentSignature(packet("\x80theora"))).toBe("video");
    expect(detectAttachmentSignature(packet("tailtheora"))).toBeUndefined();
  });

  test.each([
    ["\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1", "cfb"],
    ["PK\x03\x04", "zip-container"],
    ["\x89PNG\r\n\x1A\n", "image"],
    ["II\x2A\0", "tiff"],
    ["\xFF\x0A", "jxl"],
    ["bplist00", "plist"],
    ["\x0A\x0D\x0D\x0A", "pcap"],
    ["UF2\x0AWQ]\x9E", "uf2"],
    ["ISO-10303-21;", "step"],
    ["(kicad_pcb", "pcb"],
    ['<?xml version="1.0"?><kml xmlns="urn:test">', "kml"],
  ])("detects %j as %s from bytes", (magic, format) => {
    expect(detectAttachmentSignature(Uint8Array.from(magic, char => char.charCodeAt(0)))).toBe(format);
  });
});

test("keeps conventional TIFF pages distinct from TIFF-based RAW data", () => {
  const fixture = (name: string) =>
    new Uint8Array(readFileSync(new URL(`../../test/fixtures/attachment-previews/${name}`, import.meta.url)));
  expect(isOrdinaryTiff(fixture("pages.tiff"))).toBe(true);
  expect(isOrdinaryTiff(fixture("small.dng"))).toBe(false);
});
