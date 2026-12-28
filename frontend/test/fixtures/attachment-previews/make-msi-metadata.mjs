import { writeFile } from "node:fs/promises";
import * as CFB from "cfb";

const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._";
const name = value =>
  "\u4840" +
  (value.match(/.{1,2}/g) ?? [])
    .map(chunk =>
      String.fromCharCode(
        chunk.length === 1
          ? 0x4800 + alphabet.indexOf(chunk[0])
          : 0x3800 + alphabet.indexOf(chunk[0]) + 64 * alphabet.indexOf(chunk[1])
      )
    )
    .join("");
const pairs = [
  ["ProductName", "Fixture Windows installer"],
  ["Manufacturer", "Fixture installer vendor"],
  ["ProductVersion", "2.3.4"],
  ["ProductLanguage", "1033"],
];
const strings = pairs.flat();
const pool = Buffer.alloc(4 + 4 * strings.length);
pool.writeUInt32LE(1252);
for (const [index, value] of strings.entries()) {
  pool.writeUInt16LE(value.length, 4 + index * 4);
  pool.writeUInt16LE(1, 6 + index * 4);
}
const table = Buffer.alloc(4 * pairs.length);
for (let i = 0; i < pairs.length; i++) {
  table.writeUInt16LE(2 * i + 1, i * 2);
  table.writeUInt16LE(2 * i + 2, (pairs.length + i) * 2);
}
const cfb = CFB.utils.cfb_new();
CFB.utils.cfb_add(cfb, name("Property"), table);
CFB.utils.cfb_add(cfb, name("_StringPool"), pool);
CFB.utils.cfb_add(cfb, name("_StringData"), Buffer.from(strings.join("")));
await writeFile(new URL("version.msi", import.meta.url), CFB.write(cfb, { type: "buffer" }));
