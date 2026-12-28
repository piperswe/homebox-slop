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

const isolatedPackages = {
  xlsx: ["sheet"],
  fzstd: ["deb"],
  "xz-decompress": ["deb"],
  exifreader: ["photo"],
  "music-metadata": ["audio"],
  three: ["dxf", "obj", "stl", "glb", "3mf"],
  "markdown-it": ["markdown"],
  yaml: ["yaml"],
  "smol-toml": ["toml"],
  "ical.js": ["ics"],
  "postal-mime": ["eml"],
  "@kenjiuno/msgreader": ["msg"],
  "@jsquash/avif": ["avif"],
  "@jsquash/jxl": ["jxl"],
  "libheif-js": ["heif"],
  utif: ["tiff"],
};

async function bundle(entry, defines = {}) {
  const result = await build({
    absWorkingDir: frontend,
    entryPoints: [`decoders/${entry}`],
    bundle: true,
    platform: "browser",
    format: "iife",
    write: false,
    metafile: true,
    minify: true,
    target: "es2022",
    legalComments: "inline",
    define: { "import.meta.url": "self.location.href", ...defines },
    external: ["fs", "path"],
    plugins: [
      {
        name: "decoder-import-boundary",
        setup(builder) {
          builder.onResolve({ filter: /^[@A-Za-z]/ }, async args => {
            if (args.pluginData || !args.importer.startsWith(join(frontend, "decoders"))) return;
            const result = await builder.resolve(args.path, {
              importer: args.importer,
              resolveDir: args.resolveDir,
              kind: args.kind,
              pluginData: true,
            });
            return { ...result, sideEffects: false };
          });
        },
      },
    ],
  });
  const key = JSON.parse(defines.PARSER ?? defines.RASTER ?? defines.MEDIA_METADATA ?? "null");
  if (key) {
    for (const output of Object.values(result.metafile.outputs)) {
      for (const [input, { bytesInOutput }] of Object.entries(output.inputs)) {
        for (const [dependency, allowed] of Object.entries(isolatedPackages)) {
          if (bytesInOutput && input.includes(`/node_modules/${dependency}/`) && !allowed.includes(key)) {
            throw new Error(`${key} unexpectedly includes preview dependency ${dependency}`);
          }
        }
      }
    }
  }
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
  const [dwg, occt, raw] = await Promise.all([
    bundle("dwg-worker.ts"),
    bundle("occt-worker.ts"),
    readFile(join(frontend, "decoders/libraw/worker.js")),
  ]);
  for (const key of [
    "core",
    "deb",
    "rpm",
    "compound",
    "zip",
    "glb",
    "3mf",
    "obj",
    "stl",
    "office",
    "office-legacy",
    "sheet",
    "epub",
    "eml",
    "msg",
    "markdown",
    "yaml",
    "toml",
    "ics",
    "dxf",
  ]) {
    assets[key] = { worker: await emit(key, "js", await bundle("parser-worker.ts", { PARSER: JSON.stringify(key) })) };
  }
  for (const kind of ["photo", "audio"]) {
    const key = `${kind}-metadata`;
    assets[key] = {
      worker: await emit(
        key,
        "js",
        await bundle(`${kind}-metadata-worker.ts`, { MEDIA_METADATA: JSON.stringify(kind) })
      ),
    };
  }
  for (const [key, file] of Object.entries({
    tiff: null,
    avif: "@jsquash/avif/codec/dec/avif_dec.wasm",
    heif: "libheif-js/libheif-wasm/libheif.wasm",
    jxl: "@jsquash/jxl/codec/dec/jxl_dec.wasm",
  })) {
    assets[key] = { worker: await emit(key, "js", await bundle("raster-worker.ts", { RASTER: JSON.stringify(key) })) };
    if (file) assets[key].wasm = await emit(key, "wasm", await readFile(join(frontend, "node_modules", file)));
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
    "exifreader",
    "music-metadata",
    "fzstd",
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
  await writeFile(
    join(notices, "xz-decompress.txt"),
    await readFile(join(frontend, "decoders/licenses/xz-decompress.txt"))
  );
  const heifNotice = join(frontend, "node_modules/libheif-js/libheif-wasm/LICENSE");
  await writeFile(join(notices, "libheif-wasm.txt"), await readFile(heifNotice));
  await writeFile(join(notices, "README.md"), await readFile(join(frontend, "decoders/README.md")));
  await rm(destination, { recursive: true, force: true });
  await mkdir(dirname(destination), { recursive: true });
  await rename(stage, destination);
} finally {
  await rm(stage, { recursive: true, force: true });
}
