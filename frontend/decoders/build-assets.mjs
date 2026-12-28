import { createHash } from "node:crypto";
import { mkdir, readFile, readdir, realpath, rename, rm, writeFile } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { build } from "esbuild";

const frontend = fileURLToPath(new URL("../", import.meta.url));
const native = resolve(process.env.HOMEBOX_DECODER_NATIVE ?? join(frontend, ".attachment-native"));
const destination = join(frontend, "public/attachment-decoders");
const stage = `${destination}.staging-${process.pid}`;
const assets = {};
const generated = new Set();

async function emit(name, extension, data) {
  const hash = createHash("sha256").update(data).digest("hex").slice(0, 20);
  const file = `${name}.${hash}.${extension}`;
  if (!generated.has(file)) {
    await writeFile(join(stage, file), data);
    generated.add(file);
  }
  return file;
}

async function bundle(entry) {
  const result = await build({
    absWorkingDir: frontend,
    entryPoints: [`decoders/${entry}`],
    bundle: true,
    platform: "browser",
    format: "iife",
    write: false,
    minify: true,
    target: "es2022",
    legalComments: "inline",
    define: { "import.meta.url": "self.location.href" },
    external: ["fs", "path"],
  });
  return result.outputFiles[0].contents;
}

async function withNative(key, worker, wasm) {
  const glue = await readFile(join(native, `${key}.js`));
  return {
    worker: await emit(key, "js", Buffer.concat([glue, Buffer.from("\n"), worker])),
    wasm: await emit(key, "wasm", await readFile(join(native, wasm))),
  };
}

await mkdir(stage, { recursive: true });
try {
  const [structured, raster, dwg, occt, raw] = await Promise.all([
    bundle("parser-worker.ts"),
    bundle("raster-worker.ts"),
    bundle("dwg-worker.ts"),
    bundle("occt-worker.ts"),
    readFile(join(frontend, "decoders/libraw/worker.js")),
  ]);
  assets.structured = { worker: await emit("structured", "js", structured) };
  const rasterWorker = await emit("raster", "js", raster);
  assets.tiff = { worker: rasterWorker };

  for (const [key, file] of Object.entries({
    avif: "@jsquash/avif/codec/dec/avif_dec.wasm",
    heif: "libheif-js/libheif-wasm/libheif.wasm",
    jxl: "@jsquash/jxl/codec/dec/jxl_dec.wasm",
  })) {
    const wasm = await readFile(join(frontend, "node_modules", file));
    assets[key] = { worker: rasterWorker, wasm: await emit(key, "wasm", wasm) };
  }

  for (const memory of [256, 512]) {
    for (const [key, content, filename] of [
      [`libraw-${memory}`, raw, `libraw-${memory}.wasm`],
      [`dwg-${memory}`, dwg, `dwg-${memory}.wasm`],
      [`occt-${memory}`, occt, `occt-${memory}.wasm`],
    ]) {
      assets[key.replace(/^libraw/, "raw")] = await withNative(key, content, filename);
    }
  }

  await writeFile(join(stage, "manifest.json"), JSON.stringify(assets, null, 2) + "\n");
  const notices = join(stage, "licenses");
  await mkdir(notices);
  for (const name of await readdir(native)) {
    if (/^(?:[\w.-]+\.txt|[\w.-]+\.tar\.gz)$/.test(name)) {
      await writeFile(join(notices, name), await readFile(join(native, name)));
    }
  }
  const previewPackages = [
    "libheif-js",
    "@jsquash/avif",
    "@jsquash/jxl",
    "@zip.js/zip.js",
    "cfb",
    "ical.js",
    "postal-mime",
    "@kenjiuno/msgreader",
    "@noble/hashes",
    "three",
    "utif",
    "smol-toml",
    "yaml",
    "saxes",
    "xlsx",
  ];
  const seen = new Set();
  async function copyNotices(directory) {
    const dir = await realpath(directory);
    if (seen.has(dir)) return;
    seen.add(dir);
    const { name, version, dependencies = {} } = JSON.parse(await readFile(join(dir, "package.json"), "utf8"));
    const file = (await readdir(dir)).find(entry => /^LICEN[CS]E(?:\.md|\.txt)?$/i.test(entry));
    if (file) {
      const notice = `${name.replaceAll("/", "-")}-${version}.txt`;
      await writeFile(join(notices, notice), await readFile(join(dir, file)));
    }
    for (const dependency of Object.keys(dependencies)) {
      for (let parent = dir; parent.startsWith(frontend) && parent !== dirname(parent); parent = dirname(parent)) {
        const candidate = join(parent, "node_modules", dependency);
        if (await realpath(candidate).catch(() => false)) {
          await copyNotices(candidate);
          break;
        }
      }
    }
  }
  for (const name of previewPackages) await copyNotices(join(frontend, "node_modules", name));
  const heifNotice = join(frontend, "node_modules/libheif-js/libheif-wasm/LICENSE");
  await writeFile(join(notices, "libheif-wasm.txt"), await readFile(heifNotice));
  await writeFile(join(notices, "README.md"), await readFile(join(frontend, "decoders/README.md")));
  await rm(destination, { recursive: true, force: true });
  await mkdir(dirname(destination), { recursive: true });
  await rename(stage, destination);
} finally {
  await rm(stage, { recursive: true, force: true });
}
