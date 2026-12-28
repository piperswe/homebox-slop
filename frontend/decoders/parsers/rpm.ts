import { rpmHeader } from "../../lib/attachments/package-preview";
import { embeddedMetadata } from "./metadata";
import type { DecodedPreview } from "./types";

export function rpmPreview(bytes: Uint8Array): DecodedPreview {
  const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (data.getUint32(0) !== 0xedabeedb) throw new Error("Invalid RPM lead");
  const signature = rpmHeader(bytes, 96);
  const offset = Math.ceil(signature.end / 8) * 8;
  const { count, store, end } = rpmHeader(bytes, offset);
  if (end > bytes.length) throw new Error("Incomplete RPM metadata");
  const stringTags = new Set([1000, 1001, 1002, 1004, 1005, 1011, 1014, 1015, 1020, 1021, 1022]);
  const values = new Map<number, string>();
  const text = new TextDecoder();
  for (let i = 0; i < count; i++) {
    const entry = offset + 16 + i * 16;
    const tag = data.getUint32(entry);
    const kind = data.getUint32(entry + 4);
    if (!stringTags.has(tag) && tag !== 1003) continue;
    const start = store + data.getUint32(entry + 8);
    if (start >= end || !data.getUint32(entry + 12)) continue;
    if (tag === 1003 && kind === 4 && start + 4 <= end) {
      values.set(tag, String(data.getUint32(start)));
    } else if (stringTags.has(tag) && (kind === 6 || kind === 9)) {
      const buffer = bytes.subarray(start, Math.min(end, start + 4097));
      const terminator = buffer.indexOf(0);
      if (terminator >= 0) values.set(tag, text.decode(buffer.subarray(0, terminator)));
    }
  }
  const version = values.get(1001);
  const release = values.get(1002);
  const epoch = values.get(1003);
  return {
    format: "rpm",
    metadata: embeddedMetadata({
      title: values.get(1000),
      version: version && `${epoch && epoch !== "0" ? epoch + ":" : ""}${version}${release ? "-" + release : ""}`,
      subject: values.get(1004),
      description: values.get(1005),
      company: values.get(1011) ?? values.get(1015),
      license: values.get(1014),
      homepage: values.get(1020),
      operatingSystem: values.get(1021),
      architecture: values.get(1022),
    }),
  };
}
