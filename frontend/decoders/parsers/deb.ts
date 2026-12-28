import { Decompress } from "fzstd";
import { XzReadableStream } from "xz-decompress";
import { debMember } from "../../lib/attachments/package-preview";
import { embeddedMetadata } from "./metadata";
import type { DecodedPreview } from "./types";

const text = new TextDecoder();
const maxArchive = 4 * 1024 * 1024;
const maxZstdWindow = 16 * 1024 * 1024;
const maxXzDictionary = 64 * 1024 * 1024;

function checkXZ(bytes: Uint8Array) {
  const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const footer = bytes.length - 12;
  if (footer < 12 || bytes[footer + 10] !== 0x59 || bytes[footer + 11] !== 0x5a) throw new Error("Invalid XZ footer");
  const index = footer - (data.getUint32(footer + 4, true) + 1) * 4;
  if (index < 12 || bytes[index] !== 0) throw new Error("Invalid XZ index");
  function number(cursor: { at: number }, limit: number) {
    let value = 0;
    for (let shift = 0; shift <= 28 && cursor.at < limit; shift += 7) {
      const byte = bytes[cursor.at++]!;
      value += (byte & 127) * 2 ** shift;
      if (byte < 128) return value;
    }
    throw new Error("Invalid XZ integer");
  }
  const checkType = bytes[7]!;
  const checkBytes = new Map([
    [0, 0],
    [1, 4],
    [4, 8],
  ]).get(checkType);
  if (
    bytes[0] !== 0xfd ||
    text.decode(bytes.subarray(1, 5)) !== "7zXZ" ||
    bytes[5] !== 0 ||
    bytes[6] !== 0 ||
    bytes[footer + 8] !== 0 ||
    bytes[footer + 9] !== checkType ||
    checkBytes === undefined
  ) {
    throw new Error("Invalid XZ stream header");
  }
  const check = { at: index + 1 };
  const count = number(check, footer - 4);
  if (!count || count > 128) throw new Error("Too many XZ blocks");
  let start = 12;
  let expanded = 0;
  for (let i = 0; i < count; i++) {
    const length = number(check, footer - 4);
    expanded += number(check, footer - 4);
    const next = start + Math.ceil(length / 4) * 4;
    if (!length || next > index || expanded > maxArchive) throw new Error("XZ block exceeds preview limit");
    const headerSize = (bytes[start]! + 1) * 4;
    const end = start + headerSize - 4;
    const flags = bytes[start + 1]!;
    if (headerSize < 8 || headerSize > length || flags & 0x3c) throw new Error("Invalid XZ block");
    const filter = { at: start + 2 };
    const declaredCompressed = flags & 0x40 ? number(filter, end) : undefined;
    if (flags & 0x80) number(filter, end);
    for (let j = 0; j <= (flags & 3); j++) {
      const id = number(filter, end);
      const size = number(filter, end);
      if (filter.at + size > end) throw new Error("Invalid XZ filter");
      if (j === (flags & 3)) {
        const prop = bytes[filter.at]!;
        const dictionary = (2 + (prop & 1)) * 2 ** ((prop >>> 1) + 11);
        if (id !== 0x21 || size !== 1 || dictionary > maxXzDictionary)
          throw new Error("XZ dictionary exceeds preview limit");
      }
      filter.at += size;
    }
    const compressed = length - headerSize - checkBytes;
    if (compressed < 1 || (declaredCompressed !== undefined && declaredCompressed !== compressed)) {
      throw new Error("Invalid XZ compressed block extent");
    }
    // Verify the LZMA2 packet boundaries before giving these bytes to the
    // streaming decoder. An index cannot conceal an additional real block.
    const dataEnd = start + headerSize + compressed;
    let packet = start + headerSize;
    while (packet < dataEnd - 1) {
      const kind = bytes[packet++]!;
      if (kind !== 1 && kind !== 2 && kind < 0x80) throw new Error("Invalid LZMA2 packet");
      const packed = kind >= 0x80 ? packet + 2 : packet;
      if (packed + 2 > dataEnd) throw new Error("Truncated LZMA2 packet");
      packet = packed + 3 + (kind >= 0xc0 ? 1 : 0) + data.getUint16(packed);
    }
    if (packet !== dataEnd - 1 || bytes[packet] !== 0) throw new Error("Invalid LZMA2 block terminator");
    start = next;
  }
  if (start !== index || footer - 4 - check.at > 3 || bytes.subarray(check.at, footer - 4).some(Boolean)) {
    throw new Error("Invalid XZ block extents");
  }
}

function checkZstd(bytes: Uint8Array) {
  const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (bytes.length < 6 || data.getUint32(0, true) !== 0xfd2fb528) throw new Error("Invalid Zstandard frame");
  const flags = bytes[4]!;
  const single = Boolean(flags & 32);
  if (flags & 0x1b) throw new Error("Unsupported Zstandard frame");
  let at = 5;
  if (!single) {
    const descriptor = bytes[at++]!;
    const base = 2 ** (10 + (descriptor >>> 3));
    if (base + (base / 8) * (descriptor & 7) > maxZstdWindow) throw new Error("Zstandard window exceeds preview limit");
  }
  const lengthFlag = flags >>> 6;
  const lengthSize = lengthFlag ? 2 ** lengthFlag : Number(single);
  if (at + lengthSize > bytes.length) throw new Error("Invalid Zstandard frame size");
  let length = 0;
  for (let i = 0; i < lengthSize; i++) length += bytes[at++]! * 256 ** i;
  if (lengthFlag === 1) length += 256;
  if (length > maxArchive) throw new Error("Zstandard frame exceeds preview limit");
  while (at + 3 <= bytes.length) {
    const header = bytes[at]! | (bytes[at + 1]! << 8) | (bytes[at + 2]! << 16);
    const type = (header >>> 1) & 3;
    const size = header >>> 3;
    if (type === 3 || size > 128 * 1024) throw new Error("Invalid Zstandard block");
    at += 3 + (type === 1 ? 1 : size);
    if (header & 1) {
      if (at + (flags & 4 ? 4 : 0) !== bytes.length) throw new Error("Unexpected Zstandard trailing data");
      return;
    }
  }
  throw new Error("Incomplete Zstandard frame");
}

async function expand(name: string, input: Uint8Array<ArrayBuffer>) {
  if (name === "control.tar") {
    if (input.length > maxArchive) throw new Error("Debian control archive too large");
    return input;
  }
  const output = new Uint8Array(maxArchive);
  let written = 0;
  const append = (block: Uint8Array) => {
    if (written + block.length > maxArchive) throw new Error("Debian control archive too large");
    output.set(block, written);
    written += block.length;
  };
  if (name.endsWith(".zst")) {
    checkZstd(input);
    new Decompress(append).push(input, true);
  } else {
    const source = new Blob([input]).stream();
    if (name.endsWith(".xz")) checkXZ(input);
    const stream = name.endsWith(".xz")
      ? new XzReadableStream(source)
      : source.pipeThrough(new DecompressionStream("gzip"));
    const reader = stream.getReader();
    try {
      for (;;) {
        const chunk = await reader.read();
        if (chunk.done) break;
        append(chunk.value);
      }
    } finally {
      await reader.cancel();
      reader.releaseLock();
    }
  }
  return output.subarray(0, written);
}

function control(archive: Uint8Array) {
  for (let at = 0; at + 512 <= archive.length;) {
    const rawName = text.decode(archive.subarray(at, at + 100)).split("\0")[0];
    if (!rawName) break;
    const name = rawName.replace(/^\.\//, "");
    const size = text
      .decode(archive.subarray(at + 124, at + 136))
      .replace(/\0/g, "")
      .trim();
    if (!/^[0-7]+$/.test(size)) throw new Error("Invalid Debian tar member");
    const length = Number.parseInt(size, 8);
    const start = at + 512;
    if (start + length > archive.length) throw new Error("Incomplete Debian tar member");
    if (name === "control" && [0, 48].includes(archive[at + 156]!) && length <= 256 * 1024) {
      const fields = new Map<string, string>();
      let key = "";
      for (const line of text.decode(archive.subarray(start, start + length)).split(/\r?\n/)) {
        if (!line) {
          if (fields.size) break;
          continue;
        }
        if (/^[ \t]/.test(line) && key === "description") {
          const value = fields.get(key) ?? "";
          if (value.length < 4096) fields.set(key, `${value}\n${line.trim() === "." ? "" : line.trim()}`);
          continue;
        }
        const separator = line.indexOf(":");
        key = separator > 0 && !/^\s/.test(line) ? line.slice(0, separator).toLowerCase() : "";
        if (["package", "version", "architecture", "maintainer", "description", "homepage"].includes(key)) {
          fields.set(key, line.slice(separator + 1).trim());
        }
      }
      return embeddedMetadata({
        title: fields.get("package"),
        version: fields.get("version"),
        architecture: fields.get("architecture"),
        author: fields.get("maintainer"),
        description: fields.get("description"),
        homepage: fields.get("homepage"),
      });
    }
    at = start + Math.ceil(length / 512) * 512;
  }
}

export async function debPreview(bytes: Uint8Array<ArrayBuffer>): Promise<DecodedPreview> {
  if (text.decode(bytes.subarray(0, 8)) !== "!<arch>\n") throw new Error("Invalid Debian archive");
  const version = debMember(bytes, 8);
  if (version.name !== "debian-binary" || text.decode(bytes.subarray(version.start, version.end)) !== "2.0\n") {
    throw new Error("Unsupported Debian archive version");
  }
  for (let at = version.end, count = 0; at < bytes.length && count < 32; count++) {
    const member = debMember(bytes, at);
    if (member.end > bytes.length) throw new Error("Incomplete Debian archive member");
    if (/^control\.tar(?:\.(?:gz|xz|zst))?$/.test(member.name)) {
      if (member.end - member.start > 2 * 1024 * 1024) throw new Error("Debian control member too large");
      return { format: "deb", metadata: control(await expand(member.name, bytes.subarray(member.start, member.end))) };
    }
    if (!member.name.startsWith("_")) break;
    at = member.end + (member.end % 2);
  }
  return { format: "deb" };
}
