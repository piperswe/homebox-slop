const maxPrefix = 8 * 1024 * 1024;
const maxControl = 2 * 1024 * 1024;
const text = new TextDecoder();

export type LinuxPackageFormat = "deb" | "rpm";

export function isLinuxPackage(format: string): format is LinuxPackageFormat {
  return format === "deb" || format === "rpm";
}

export function debMember(bytes: Uint8Array, offset: number) {
  if (offset + 60 > bytes.length || bytes[offset + 58] !== 0x60 || bytes[offset + 59] !== 10) {
    throw new Error("Invalid Debian archive member");
  }
  const raw = text.decode(bytes.subarray(offset + 48, offset + 58)).trim();
  if (!/^\d+$/.test(raw)) throw new Error("Invalid Debian archive member size");
  const length = Number(raw);
  const start = offset + 60;
  const end = start + length;
  if (!Number.isSafeInteger(end) || end > maxPrefix) throw new Error("Debian control data exceeds preview limit");
  return {
    name: text
      .decode(bytes.subarray(offset, offset + 16))
      .trim()
      .replace(/\/$/, ""),
    start,
    end,
  };
}

export function rpmHeader(bytes: Uint8Array, offset: number) {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (offset + 16 > bytes.length || view.getUint32(offset) !== 0x8eade801) throw new Error("Invalid RPM header");
  const count = view.getUint32(offset + 8);
  const store = offset + 16 + count * 16;
  const end = store + view.getUint32(offset + 12);
  if (count > 100_000 || end > maxPrefix) throw new Error("RPM metadata exceeds preview limit");
  return { count, store, end };
}

export async function readLinuxPackage(
  format: LinuxPackageFormat,
  read: (length: number, offset: number) => Promise<Uint8Array>,
  leading: Uint8Array = new Uint8Array()
) {
  async function range(start: number, end: number) {
    if (end > maxPrefix || end < start) throw new Error("Linux package exceeds preview limit");
    if (end <= leading.length) return leading.subarray(start, end);
    const bytes = await read(end - start, start);
    if (bytes.length !== end - start) throw new Error("Linux package header unavailable");
    return bytes;
  }
  if (format === "rpm") {
    const first = await range(0, 112);
    if (new DataView(first.buffer, first.byteOffset).getUint32(0) !== 0xedabeedb) throw new Error("Invalid RPM lead");
    const signature = rpmHeader(first, 96);
    const offset = Math.ceil(signature.end / 8) * 8;
    const header = await range(offset, offset + 16);
    const main = rpmHeader(header, 0);
    // The worker needs only the main header plus a verified lead and signature.
    if (offset + main.end > maxPrefix) throw new Error("RPM metadata exceeds preview limit");
    const payload = new Uint8Array(offset + main.end);
    payload.set(first);
    payload.set(header, offset);
    if (main.end > 16) payload.set(await range(offset + 16, offset + main.end), offset + 16);
    return payload;
  }
  const start = await range(0, 72);
  if (text.decode(start.subarray(0, 8)) !== "!<arch>\n") throw new Error("Invalid Debian package");
  const version = debMember(start, 8);
  if (
    version.name !== "debian-binary" ||
    version.end - version.start !== 4 ||
    text.decode(start.subarray(68)) !== "2.0\n"
  ) {
    throw new Error("Unsupported Debian package version");
  }
  let offset = version.end;
  const scanned: { at: number; header: Uint8Array }[] = [];
  for (let index = 0; index < 32; index++) {
    const header = await range(offset, offset + 60);
    const entry = debMember(header, 0);
    scanned.push({ at: offset, header });
    if (/^control\.tar(?:\.(?:gz|xz|zst))?$/.test(entry.name)) {
      if (entry.end - entry.start > maxControl || offset + entry.end > maxPrefix)
        throw new Error("Debian control exceeds preview limit");
      const input = new Uint8Array(offset + entry.end);
      input.set(start);
      for (const part of scanned) input.set(part.header, part.at);
      input.set(await range(offset + entry.start, offset + entry.end), offset + entry.start);
      return input;
    }
    if (!entry.name.startsWith("_")) break;
    offset += entry.end + (entry.end % 2);
  }
  throw new Error("Debian control archive unavailable");
}
