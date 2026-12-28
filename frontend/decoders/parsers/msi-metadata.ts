import { codePage, summaryInformation } from "./document-metadata";
import { embeddedMetadata } from "./metadata";

const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._";
const maxStream = 1024 * 1024;

function streamName(name: string) {
  let result = "\u4840";
  for (let index = 0; index < name.length; index += 2) {
    const first = alphabet.indexOf(name[index]!);
    const second = alphabet.indexOf(name[index + 1] ?? "");
    result += String.fromCharCode(index + 1 < name.length ? 0x3800 + first + 64 * second : 0x4800 + first);
  }
  return result;
}

export function msiMetadata(read: (name: string, limit: number) => Uint8Array) {
  const summary = summaryInformation(read);
  try {
    const pool = read(streamName("_StringPool"), maxStream);
    const data = read(streamName("_StringData"), maxStream);
    const properties = read(streamName("Property"), maxStream);
    const entries = new DataView(pool.buffer, pool.byteOffset, pool.byteLength);
    if (pool.length < 4 || pool.length % 4) return summary;
    const code = entries.getUint32(0, true);
    const decoder = new TextDecoder(codePage(code & 0x7fffffff));
    const width = code >>> 31 ? 3 : 2;
    const rows = properties.length / (2 * width);
    if (!Number.isInteger(rows) || rows > 4096) return summary;
    const locations: { offset: number; length: number }[] = [{ offset: 0, length: 0 }];
    let offset = 0;
    for (let at = 4; at < pool.length; at += 4) {
      let length = entries.getUint16(at, true);
      if (!length && entries.getUint16(at + 2, true)) {
        if (at + 8 > pool.length) return summary;
        length = 65536 * entries.getUint16(at + 2, true) + entries.getUint16(at + 4, true);
        at += 4;
      }
      if (offset + length > data.length) return summary;
      locations.push({ offset, length });
      offset += length;
    }
    const ref = (at: number) =>
      properties[at]! + 256 * properties[at + 1]! + (width === 3 ? 65536 * properties[at + 2]! : 0);
    const string = (id: number) => {
      const entry = locations[id];
      return entry && entry.length <= 8192
        ? decoder.decode(data.subarray(entry.offset, entry.offset + entry.length))
        : undefined;
    };
    const allowed = new Set([
      "ProductName",
      "Manufacturer",
      "ProductVersion",
      "ProductLanguage",
      "ProductCode",
      "ARPURLINFOABOUT",
    ]);
    const values = new Map<string, string>();
    for (let row = 0; row < rows; row++) {
      const key = string(ref(row * width));
      if (!key || !allowed.has(key)) continue;
      const value = string(ref((rows + row) * width));
      if (value) values.set(key, value);
    }
    return embeddedMetadata({
      title: values.get("ProductName") ?? summary?.title,
      company: values.get("Manufacturer") ?? summary?.author,
      version: values.get("ProductVersion"),
      language: values.get("ProductLanguage"),
      identifier: values.get("ProductCode"),
      homepage: values.get("ARPURLINFOABOUT"),
      description: summary?.description,
    });
  } catch {
    return summary;
  }
}
