import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { join } from "node:path";

const root = process.argv[2];
const directory = join(root, "attachment-decoders");
const manifest = JSON.parse(await readFile(join(directory, "manifest.json"), "utf8"));
assert.deepEqual(Object.keys(manifest).sort(), [
  "avif",
  "dwg-256",
  "dwg-512",
  "heif",
  "jxl",
  "occt-256",
  "occt-512",
  "raw-256",
  "raw-512",
  "structured",
  "tiff",
]);
const precache = await readFile(join(root, "sw.js"), "utf8");
assert.ok(!precache.includes("attachment-decoders/"), "Workbox precaches attachment decoder assets");
for (const name of new Set(Object.values(manifest).flatMap(entry => Object.values(entry)))) {
  const bytes = await readFile(join(directory, name));
  const hash = createHash("sha256").update(bytes).digest("hex").slice(0, 20);
  assert.ok(name.includes(`.${hash}.`), `Decoder asset hash mismatch: ${name}`);
  if (name.endsWith(".wasm")) {
    const module = await WebAssembly.compile(bytes);
    assert.ok(WebAssembly.Module.imports(module).every(item => item.kind !== "memory"));
  }
}
