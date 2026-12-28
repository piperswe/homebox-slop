import { readFileSync } from "node:fs";
import { describe, expect, it, vi } from "vitest";
import { executable } from "../../decoders/parsers/binary";
import { debPreview } from "../../decoders/parsers/deb";
import { rpmPreview } from "../../decoders/parsers/rpm";
import { readLinuxPackage } from "./package-preview";
import { detectAttachmentSignature } from "./preview-formats";

const fixture = (name: string) =>
  Uint8Array.from(readFileSync(new URL(`../../test/fixtures/attachment-previews/${name}`, import.meta.url)));

describe("Linux package metadata range reads", () => {
  it.each(["gzip", "none", "xz", "xz9", "zstd"])(
    "reads the %s control member and skips the payload",
    async compression => {
      const file = fixture(`fixture-${compression}.deb`);
      const read = vi.fn(async (length: number, offset: number) => file.slice(offset, offset + length));
      const prefix = await readLinuxPackage("deb", read);
      const preview = await debPreview(prefix);
      expect(detectAttachmentSignature(file)).toBe("deb");
      expect(preview.metadata).toMatchObject({ title: "homebox-metadata-fixture", version: "2.3-1" });
      expect(prefix.length).toBeLessThan(file.length);
      expect(read.mock.calls.at(-1)!.reduce((a, b) => a + b)).toBe(prefix.length);
    }
  );

  it("stops after the RPM header even when the payload is large", async () => {
    const header = fixture("metadata.rpm");
    const read = vi.fn(async (length: number, offset: number) => header.slice(offset, offset + length));
    const prefix = await readLinuxPackage("rpm", read);
    expect(detectAttachmentSignature(header)).toBe("rpm");
    expect(prefix.length).toBe(header.length);
    expect(rpmPreview(prefix).metadata).toMatchObject({
      title: "fixture-rpm",
      version: "2:3.4-7",
      architecture: "x86_64",
    });
  });

  it("rejects oversized headers without requesting their data", async () => {
    const header = fixture("metadata.rpm");
    new DataView(header.buffer).setUint32(112 + 12, 16 * 1024 * 1024);
    const read = vi.fn(async (length: number, offset: number) => header.slice(offset, offset + length));
    await expect(readLinuxPackage("rpm", read)).rejects.toThrow(/limit/);
    expect(read.mock.calls).toEqual([
      [112, 0],
      [16, 112],
    ]);
  });

  it("stops when the server ignores staged ranges", async () => {
    const header = fixture("metadata.rpm");
    const read = async (length: number, offset: number) => (offset ? new Uint8Array() : header.slice(0, length));
    await expect(readLinuxPackage("rpm", read)).rejects.toThrow(/unavailable/);
  });
});

describe("Windows executable version information", () => {
  it.each([32, 64])("reads the version resource in PE%d", bits => {
    const preview = executable(fixture(`version-pe${bits}.exe`));
    expect(preview.metadata).toMatchObject({
      title: "Fixture Windows app",
      company: "Fixture company",
      fileVersion: "1.2.3.4",
    });
  });

  it("keeps the architecture and sections when the version resource is invalid", () => {
    const file = fixture("version-pe64.exe");
    new DataView(file.buffer).setUint32(512 + 20, 0xffffffff, true);
    const preview = executable(file);
    expect(preview.metadata).toBeUndefined();
    expect(preview.sections?.[0]?.rows).toContainEqual(["Architecture", "x86-64"]);
  });
});
