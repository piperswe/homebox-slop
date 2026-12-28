import { embeddedMetadata, optionalMetadata } from "./metadata";
import { peMetadata } from "./pe-metadata";
import type { DecodedPreview } from "./types";
import { MAX_ROWS } from "./types";
import { descendants, elements, nodeText, parseXML } from "./xml";

function summary(format: string, rows: string[][], title = format.toUpperCase()): DecodedPreview {
  return { format, sections: [{ title, rows }] };
}

const read = (bytes: Uint8Array) => new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
const text = new TextDecoder();
const hex = (number: number) => "0x" + number.toString(16).toUpperCase();

function packetProtocol(bytes: Uint8Array, link: number) {
  let offset = 0;
  if (link === 1 && bytes.length >= 14) {
    const ethernet = read(bytes);
    let type = ethernet.getUint16(12);
    offset = 14;
    for (let depth = 0; depth < 2 && (type === 0x8100 || type === 0x88a8) && offset + 4 <= bytes.length; depth++) {
      type = ethernet.getUint16(offset + 2);
      offset += 4;
    }
    if (type === 0x806) return ["ARP", "", ""];
    if (type !== 0x800 && type !== 0x86dd) return [hex(type), "", ""];
  } else if (link === 113) offset = 16;
  else if (link === 276) offset = 20;
  else if (![12, 101, 228, 229].includes(link)) return [String(link), "", ""];
  const ip = bytes[offset]! >> 4;
  const v4 = (from: number) => [...bytes.subarray(from, from + 4)].join(".");
  const v6 = (from: number) =>
    Array.from({ length: 8 }, (_, i) =>
      read(bytes)
        .getUint16(from + i * 2)
        .toString(16)
    ).join(":");
  const protocols: Record<number, string> = { 1: "ICMP", 6: "TCP", 17: "UDP", 58: "ICMPv6" };
  if (ip === 4 && offset + 20 <= bytes.length)
    return [protocols[bytes[offset + 9]!] ?? "IPv4", v4(offset + 12), v4(offset + 16)];
  if (ip === 6 && offset + 40 <= bytes.length)
    return [protocols[bytes[offset + 6]!] ?? "IPv6", v6(offset + 8), v6(offset + 24)];
  return ["", "", ""];
}

export function capture(bytes: Uint8Array): DecodedPreview {
  const data = read(bytes);
  const magic = data.getUint32(0);
  const nextgen = magic === 0x0a0d0d0a;
  const rows: string[][] = [];
  let offset = nextgen ? 0 : 24;
  let little = magic === 0xd4c3b2a1 || magic === 0x4d3cb2a1;
  const links: number[] = nextgen ? [] : [data.getUint32(20, little) & 0xffff];
  let blocks = 0;
  while (offset < bytes.length && rows.length < MAX_ROWS && ++blocks <= 100_000) {
    let link = links[0] ?? -1;
    let start: number;
    let end: number;
    let original: number;
    let time: string;
    if (nextgen) {
      if (offset + 12 > bytes.length) throw new Error("Incomplete PCAPNG block");
      if (data.getUint32(offset) === 0x0a0d0d0a) {
        const order = data.getUint32(offset + 8);
        if (order !== 0x1a2b3c4d && order !== 0x4d3c2b1a) throw new Error("Invalid PCAPNG byte order");
        little = order === 0x4d3c2b1a;
        links.length = 0;
      }
      const type = data.getUint32(offset, little);
      const length = data.getUint32(offset + 4, little);
      if (
        length < 12 ||
        length % 4 ||
        offset + length > bytes.length ||
        data.getUint32(offset + length - 4, little) !== length
      ) {
        throw new Error("Invalid PCAPNG block size");
      }
      const block = offset;
      offset += length;
      if (type === 1 && length >= 20) links.push(data.getUint16(block + 8, little));
      if (type === 3 && length >= 16) {
        start = block + 12;
        original = data.getUint32(block + 8, little);
        end = start + Math.min(original, offset - 4 - start);
        time = "";
      } else if (type === 6 && length >= 32) {
        link = links[data.getUint32(block + 8, little)] ?? -1;
        const ticks = (BigInt(data.getUint32(block + 12, little)) << 32n) | BigInt(data.getUint32(block + 16, little));
        time = ticks.toString();
        start = block + 28;
        end = start + data.getUint32(block + 20, little);
        original = data.getUint32(block + 24, little);
        if (end > offset - 4) throw new Error("Invalid PCAPNG packet length");
      } else continue;
    } else {
      if (offset + 16 > bytes.length) throw new Error("Incomplete PCAP packet");
      const precision = magic === 0xa1b23c4d || magic === 0x4d3cb2a1 ? 9 : 6;
      time = `${data.getUint32(offset, little)}.${String(data.getUint32(offset + 4, little)).padStart(precision, "0")}`;
      start = offset + 16;
      end = start + data.getUint32(offset + 8, little);
      original = data.getUint32(offset + 12, little);
      if (end > bytes.length) throw new Error("Invalid PCAP packet length");
      offset = end;
    }
    rows.push([
      String(rows.length + 1),
      time,
      String(end - start),
      String(original),
      ...packetProtocol(bytes.subarray(start, end), link),
    ]);
  }
  return {
    format: "pcap",
    sections: [
      {
        title: nextgen ? "PCAPNG" : "PCAP",
        columns: [
          "Packet",
          nextgen ? "Timestamp ticks" : "Timestamp",
          "Captured",
          "Length",
          "Protocol",
          "Source",
          "Destination",
        ],
        rows,
      },
    ],
    partial: offset < bytes.length,
  };
}

export function intelHex(bytes: Uint8Array): DecodedPreview {
  let base = 0;
  let records = 0;
  let covered = 0;
  let eof = false;
  const rows: string[][] = [];
  for (const raw of text.decode(bytes).split(/\r?\n/)) {
    const line = raw.trim();
    if (!line) continue;
    if (eof || !/^:(?:[\da-f]{2}){5,260}$/i.test(line)) throw new Error("Invalid Intel HEX record");
    const record = Uint8Array.from(line.slice(1).match(/../g)!, byte => Number.parseInt(byte, 16));
    const length = record[0]!;
    const address = record[1]! * 256 + record[2]!;
    const type = record[3]!;
    if (record.length !== length + 5 || record.reduce((sum, byte) => sum + byte, 0) % 256)
      throw new Error("Intel HEX checksum mismatch");
    if (type === 0) {
      covered += length;
      if (rows.length < MAX_ROWS)
        rows.push([
          hex(base + address),
          String(length),
          [...record.subarray(4, 4 + length)].map(byte => byte.toString(16).padStart(2, "0")).join(" "),
        ]);
    } else if (type === 1 && length === 0) eof = true;
    else if ((type === 2 || type === 4) && length === 2)
      base = (record[4]! * 256 + record[5]!) * (type === 2 ? 16 : 65536);
    else if (!((type === 3 || type === 5) && length === 4)) throw new Error("Unsupported Intel HEX record");
    records++;
    if (records > 1_000_000) throw new Error("Intel HEX record limit exceeded");
  }
  if (!eof) throw new Error("Intel HEX end record is missing");
  return {
    format: "ihex",
    sections: [{ title: `Intel HEX · ${covered} bytes`, columns: ["Address", "Length", "Data"], rows }],
    partial: rows.length === MAX_ROWS,
  };
}

export function uf2(bytes: Uint8Array): DecodedPreview {
  if (!bytes.length || bytes.length % 512) throw new Error("Invalid UF2 block count");
  const data = read(bytes);
  const rows: string[][] = [];
  for (let offset = 0; offset < bytes.length; offset += 512) {
    const block = (position: number) => data.getUint32(offset + position, true);
    if (block(0) !== 0x0a324655 || block(4) !== 0x9e5d5157 || block(508) !== 0x0ab16f30)
      throw new Error("Invalid UF2 block signature");
    const length = block(16);
    if (length > 476 || block(20) >= block(24)) throw new Error("Invalid UF2 payload");
    if (rows.length < MAX_ROWS)
      rows.push([String(block(20)), hex(block(12)), String(length), block(8) & 0x2000 ? hex(block(28)) : ""]);
  }
  return {
    format: "uf2",
    sections: [{ title: "UF2", columns: ["Block", "Address", "Length", "Family"], rows }],
    partial: bytes.length / 512 > rows.length,
  };
}

export function executable(bytes: Uint8Array): DecodedPreview {
  const data = read(bytes);
  if (data.getUint16(0, true) !== 0x5a4d) throw new Error("Invalid executable signature");
  const offset = data.getUint32(60, true);
  if (offset + 24 > bytes.length || data.getUint32(offset, true) !== 0x4550)
    return summary("exe", [["Type", "DOS MZ"]]);
  const machine = data.getUint16(offset + 4, true);
  const sections = data.getUint16(offset + 6, true);
  const header = data.getUint16(offset + 20, true);
  const start = offset + 24 + header;
  if (start + sections * 40 > bytes.length) throw new Error("Invalid PE section table");
  const architectures: Record<number, string> = { 0x14c: "x86", 0x8664: "x86-64", 0xaa64: "ARM64", 0x1c4: "ARM" };
  return {
    format: "exe",
    metadata: optionalMetadata(() => peMetadata(data, offset + 24, header, sections)),
    sections: [
      {
        title: "PE",
        rows: [
          ["Architecture", architectures[machine] ?? hex(machine)],
          ["Sections", String(sections)],
          ["Characteristics", hex(data.getUint16(offset + 22, true))],
        ],
      },
      {
        title: "Sections",
        columns: ["Name", "Address", "Stored bytes"],
        rows: Array.from({ length: Math.min(sections, MAX_ROWS) }, (_, index) => {
          const entry = start + index * 40;
          return [
            text.decode(bytes.subarray(entry, entry + 8)).replace(/\0.*$/, ""),
            hex(data.getUint32(entry + 12, true)),
            String(data.getUint32(entry + 16, true)),
          ];
        }),
      },
    ],
    partial: sections > MAX_ROWS,
  };
}

export function diskImage(bytes: Uint8Array): DecodedPreview {
  const offset = bytes.length - 512;
  const trailer = read(bytes.subarray(offset));
  if (trailer.getUint32(0) !== 0x6b6f6c79) throw new Error("Invalid UDIF trailer");
  return summary("dmg", [
    ["UDIF version", String(trailer.getUint32(4))],
    ["Sectors", String(trailer.getBigUint64(492))],
    ["Data size", String(trailer.getBigUint64(32))],
    ["Resource size", String(trailer.getBigUint64(48))],
    ["XML offset", String(trailer.getBigUint64(216))],
    ["XML size", String(trailer.getBigUint64(224))],
  ]);
}

export async function macPackage(bytes: Uint8Array<ArrayBuffer>, expansion: number): Promise<DecodedPreview> {
  const data = read(bytes);
  if (data.getUint32(0) !== 0x78617221) throw new Error("Invalid XAR signature");
  const header = data.getUint16(4);
  const length = Number(data.getBigUint64(8));
  const total = Number(data.getBigUint64(16));
  if (header < 28 || header + length > bytes.length || total > Math.min(expansion, length * 100, 8 * 1024 * 1024))
    throw new Error("XAR index exceeds the preview limit");
  const reader = new Blob([bytes.subarray(header, header + length)])
    .stream()
    .pipeThrough(new DecompressionStream("deflate"))
    .getReader();
  const xml = new Uint8Array(total);
  let offset = 0;
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      if (offset + value.length > total) throw new Error("XAR index exceeds its declared size");
      xml.set(value, offset);
      offset += value.length;
    }
  } finally {
    await reader.cancel();
    reader.releaseLock();
  }
  if (offset !== total) throw new Error("Incomplete XAR index");
  const root = parseXML(text.decode(xml));
  const rows: string[][] = [];
  const toc = [...descendants(root, "toc")][0];
  const heap = offset + length;
  const metadata = await (async () => {
    try {
      if (!toc) return;
      const members = elements(toc, "file");
      async function member(name: string) {
        const file = members.find(node => elements(node, "name").some(child => nodeText(child) === name));
        const entry = file && elements(file, "data")[0];
        if (!entry) return;
        function integer(key: string) {
          const raw = elements(entry!, key)[0];
          const value = raw && nodeText(raw);
          if (!value || !/^\d+$/.test(value) || !Number.isSafeInteger(Number(value)))
            throw new Error("Invalid XAR member extent");
          return Number(value);
        }
        const start = heap + integer("offset");
        const compressed = integer("length");
        const expanded = integer("size");
        const encoding = elements(entry, "encoding")[0]?.attrs.style;
        const cap = 256 * 1024;
        if (compressed > cap || expanded > cap || start + compressed > bytes.length) return;
        let payload: Uint8Array = bytes.subarray(start, start + compressed);
        if (encoding === "application/x-gzip") {
          const output = new Uint8Array(expanded);
          const reader = new Blob([bytes.subarray(start, start + compressed)])
            .stream()
            .pipeThrough(new DecompressionStream("deflate"))
            .getReader();
          let written = 0;
          try {
            for (;;) {
              const block = await reader.read();
              if (block.done) break;
              if (written + block.value.length > expanded) return;
              output.set(block.value, written);
              written += block.value.length;
            }
          } finally {
            await reader.cancel();
            reader.releaseLock();
          }
          if (written !== expanded) return;
          payload = output;
        } else if ((encoding && encoding !== "application/octet-stream") || compressed !== expanded) return;
        return parseXML(text.decode(payload));
      }
      const safe = (name: string) => member(name).catch(() => undefined);
      const [distribution, component] = await Promise.all([safe("Distribution"), safe("PackageInfo")]);
      const title = distribution && elements(distribution, "title")[0];
      const refs = distribution ? [...descendants(distribution, "pkg-ref")].slice(0, 64) : [];
      const supported = distribution ? [...descendants(distribution, "os-version")].slice(0, 16) : [];
      return embeddedMetadata({
        title: title && nodeText(title),
        identifier:
          component?.attrs.identifier ?? [...new Set(refs.map(ref => ref.attrs.id).filter(Boolean))].join(", "),
        version:
          component?.attrs.version ?? [...new Set(refs.map(ref => ref.attrs.version).filter(Boolean))].join(", "),
        operatingSystem: supported
          .map(node =>
            [node.attrs.min && `≥ ${node.attrs.min}`, node.attrs.before && `< ${node.attrs.before}`]
              .filter(Boolean)
              .join(" ")
          )
          .join(", "),
      });
    } catch {
      return;
    }
  })();
  for (const file of descendants(root, "file")) {
    if (rows.length === MAX_ROWS) break;
    const value = (key: string) => [...descendants(file, key)][0];
    const row = (key: string) => (value(key) ? nodeText(value(key)!) : "");
    rows.push([row("name"), row("type"), row("size")]);
  }
  return {
    format: "pkg",
    metadata,
    sections: [{ title: "XAR", columns: ["Name", "Type", "Size"], rows }],
    partial: rows.length === MAX_ROWS,
  };
}
