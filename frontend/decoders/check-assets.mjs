import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFile, readdir } from "node:fs/promises";
import { join } from "node:path";

const root = process.argv[2];
const directory = join(root, "attachment-decoders");
const manifest = JSON.parse(await readFile(join(directory, "manifest.json"), "utf8"));
assert.deepEqual(Object.keys(manifest).sort(), [
  "3mf",
  "audio-metadata",
  "avif",
  "compound",
  "core",
  "deb",
  "dwg-256",
  "dwg-512",
  "dxf",
  "eml",
  "epub",
  "glb",
  "heif",
  "ics",
  "jxl",
  "markdown",
  "msg",
  "obj",
  "occt-256",
  "occt-512",
  "office",
  "office-legacy",
  "photo-metadata",
  "raw-256",
  "raw-512",
  "rpm",
  "sheet",
  "stl",
  "tiff",
  "toml",
  "yaml",
  "zip",
]);
assert.equal(new Set(["avif", "heif", "jxl", "tiff"].map(key => manifest[key].worker)).size, 4);
assert.ok((await readFile(join(directory, manifest.core.worker))).length < 100_000);
const precache = await readFile(join(root, "sw.js"), "utf8");
assert.ok(!precache.includes("attachment-decoders/"), "Workbox precaches attachment decoder assets");
assert.ok(!precache.includes("/preview-"), "Workbox precaches viewer chunks");
assert.ok(!precache.includes("pdfjs/"), "Workbox precaches PDF decoder data");
const chunks = await readdir(join(root, "_nuxt"));
for (const name of ["AttachmentMarkup", "AttachmentMesh", "DecodedAttachment", "PdfViewer", "pdf.worker"]) {
  assert.ok(
    chunks.some(chunk => chunk.startsWith(`preview-${name}`)),
    `Missing deferred chunk: ${name}`
  );
}
const index = await readFile(join(root, "index.html"), "utf8");
assert.ok(!index.includes("/preview-"), "The production entry point eagerly loads viewer chunks");
function wasmMemoryLimits(bytes) {
  let offset = 8;
  function readVarUint() {
    let value = 0;
    for (let shift = 0; shift <= 28; shift += 7) {
      const byte = bytes[offset++];
      assert.ok(byte !== undefined, "Truncated WASM integer");
      value += (byte & 127) * 2 ** shift;
      if (!(byte & 128)) return value;
    }
    assert.fail("Invalid WASM integer");
  }
  while (offset < bytes.length) {
    const section = bytes[offset++];
    const length = readVarUint();
    const end = offset + length;
    assert.ok(end <= bytes.length, "Truncated WASM section");
    if (section === 5) {
      assert.equal(readVarUint(), 1, "Expected a single WASM memory");
      const flags = readVarUint();
      assert.equal(flags & 2, 0, "Expected an unshared WASM memory");
      return { initial: readVarUint(), maximum: flags & 1 ? readVarUint() : undefined };
    }
    offset = end;
  }
  assert.fail("WASM memory section is missing");
}

for (const name of new Set(Object.values(manifest).flatMap(entry => Object.values(entry)))) {
  const bytes = await readFile(join(directory, name));
  const hash = createHash("sha256").update(bytes).digest("hex").slice(0, 20);
  assert.ok(name.includes(`.${hash}.`), `Decoder asset hash mismatch: ${name}`);
  if (name.endsWith(".wasm")) {
    const module = await WebAssembly.compile(bytes);
    assert.ok(WebAssembly.Module.imports(module).every(item => item.kind !== "memory"));
    const limits = wasmMemoryLimits(bytes);
    const rebuilt = /^(?:libraw|dwg|occt)-(256|512)\./.exec(name);
    if (rebuilt) assert.deepEqual(limits, { initial: 32 * 16, maximum: Number(rebuilt[1]) * 16 });
  }
}
