import assert from "node:assert/strict";
import { gunzipSync } from "node:zlib";
import { readFile } from "node:fs/promises";
import { withDecoderBrowser } from "./probe-worker.mjs";

const base = new URL(process.argv[2]);
const manifest = await fetch(new URL("attachment-decoders/manifest.json", base)).then(response => response.json());

const cases = [
  ["structured", "doc", "simple-list.doc", result => result.sections[0].text.includes("First item")],
  ["structured", "sheet", "Simple.xls", result => result.sections[0].rows[0][0] === "replaceMe"],
  ["structured", "ppt", "basic_test_ppt_file.ppt", result => result.sections[1].text.includes("page two")],
  [
    "structured",
    "docx",
    "office.docx",
    result => result.sections[0].text === "Fixture paragraph" && Boolean(result.metadata?.title),
  ],
  [
    "structured",
    "odt",
    "office.odt",
    result => result.sections[0].text === "Fixture paragraph" && Boolean(result.metadata?.title),
  ],
  ["structured", "sheet", "cells.xlsx", result => result.sections[0].rows[0][0] === "Fixture cell"],
  ["structured", "sheet", "cells.ods", result => result.sections[1].rows[0][0] === "Second sheet"],
  ["structured", "pptx", "office.pptx", result => result.sections[0].text === "Fixture slide"],
  ["structured", "odp", "office.odp", result => result.sections[0].text === "Page body"],
  [
    "structured",
    "epub",
    "book.epub",
    result =>
      result.sections[0].html.includes("Chapter one") && result.metadata?.publisher === "Fixture EPUB publisher",
  ],
  ["structured", "zip", "listing.zip", result => result.sections[0].rows.some(row => row[0] === "folder/first.txt")],
  [
    "structured",
    "pcb",
    "board.kicad_pcb",
    result => result.paths.some(path => path.layer === "Edge.Cuts" && path.closed) && result.metadata?.revision === "C",
  ],
  ["structured", "schematic", "wires.kicad_sch", result => result.paths.length === 2],
  ["structured", "gerber", "plot.gbr", result => result.paths.length === 2],
  ["structured", "drill", "hole.drl", result => result.paths.length === 2],
  ["structured", "stl", "triangle.stl", result => result.mesh.indices === 3],
  ["structured", "obj", "triangle.obj", result => result.mesh.indices === 3],
  ["structured", "glb", "triangle.glb", result => result.mesh.indices === 3],
  [
    "structured",
    "3mf",
    "triangle.3mf",
    result => result.mesh.indices === 3 && result.metadata?.author === "Fixture 3MF designer",
  ],
  ["structured", "gpx", "route.gpx", result => result.paths[0].points.length === 2],
  ["structured", "kml", "route.kml", result => result.paths[0].points.length === 2],
  ["structured", "plist", "values.plist", result => result.sections[0].text.includes("Fixture plist")],
  ["structured", "pcap", "packet.pcap", result => result.sections[0].rows[0].includes("UDP")],
  ["structured", "pcap", "packet.pcapng", result => result.sections[0].rows[0].includes("UDP")],
  [
    "structured",
    "pkg",
    "index.pkg",
    result =>
      result.sections[0].rows[0].includes("PackageInfo") && result.metadata?.identifier === "invalid.example.fixture",
  ],
  ["structured", "ihex", "firmware.hex", result => result.sections[0].rows[0][2] === "01 02 03 04"],
  ["structured", "uf2", "firmware.uf2", result => result.sections[0].rows[0][1] === "0x10000000"],
  [
    "structured",
    "dmg",
    "metadata.dmg",
    result => result.sections[0].rows.some(row => row[0] === "UDIF version" && row[1] === "4"),
  ],
  ["structured", "msi", "metadata.msi", result => result.sections[0].rows.some(row => row[0] === "Property")],
  ["structured", "exe", "metadata.exe", result => result.sections[0].rows.some(row => row[1] === "x86-64")],
  ["structured", "exe", "version-pe32.exe", result => result.metadata?.fileVersion === "1.2.3.4"],
  ["structured", "exe", "version-pe64.exe", result => result.metadata?.title === "Fixture Windows app"],
  ["structured", "msi", "version.msi", result => result.metadata?.company === "Fixture installer vendor"],
  ...["gzip", "none", "xz", "zstd"].map(compression => [
    "deb",
    "deb",
    `fixture-${compression}.deb`,
    result => result.metadata?.title === "homebox-metadata-fixture",
  ]),
  ["rpm", "rpm", "metadata.rpm", result => result.metadata?.version === "2:3.4-7"],
  ["structured", "msg", "mail.msg", result => Boolean(result.sections[0].text || result.sections[0].html)],
  ["tiff", "tiff", "pages.tiff", result => result.pages === 2 && result.image.width === 32],
  ["occt-512", "step", "cube.step", result => result.mesh.indices === 36],
  ["occt-512", "iges", "cube.iges", result => result.mesh.indices === 36],
  ["dwg-512", "dwg", "circle-2018.dwg", result => result.paths.some(path => path.closed && path.points.length >= 24)],
  ["dwg-512", "dxf", "circle.dxf", result => result.paths.some(path => path.closed && path.points.length >= 24)],
  [
    "heif",
    "heif",
    "gradient.heic",
    result => result.image.width === 64 && result.image.first[0] < result.image.last[0],
  ],
  [
    "avif",
    "avif",
    "gradient.avif",
    result => result.image.width === 64 && result.image.first[0] < result.image.last[0],
  ],
  ["jxl", "jxl", "color-chart.jxl", result => result.image.width === 64 && result.image.bytes === 64 * 48 * 4],
  [
    "raw-512",
    "raw",
    "small.dng",
    result =>
      result.capabilities === 246 &&
      result.sourceWidth === 128 &&
      result.sourceHeight === 96 &&
      result.rawPixels.bytes === 128 * 96 * 3 &&
      result.rawPixels.last > result.rawPixels.first,
  ],
];

cases.push(
  [
    "raw-512",
    "raw",
    "matrix-linear.dng",
    result =>
      result.width === 48 &&
      result.height === 64 &&
      result.rawPixels.firstPixel.every((value, index) => Math.abs(value - [116, 84, 83][index]) <= 3),
    undefined,
    3072,
  ],
  ["avif", "avif", "oriented.avif", result => result.image.width === 64 && result.image.height === 96],
  [
    "structured",
    "msg",
    "binary-html.msg",
    result => {
      const message = result.sections[0];
      return (
        message.html.includes("Binary HTML message") &&
        message.rows.some(([label, value]) => label === "TO" && value === "reader@example.net") &&
        message.rows.some(([label, value]) => label === "Date" && value.includes("2030"))
      );
    },
  ],
  [
    "raw-512",
    "raw",
    "monochrome.dng",
    result =>
      result.rawPixels.firstPixel.every(channel => channel === result.rawPixels.first) &&
      result.rawPixels.last > result.rawPixels.first,
  ],
  [
    "raw-512",
    "raw",
    "rotated-linear.dng",
    result =>
      result.width === 48 &&
      result.height === 64 &&
      result.rawPixels.first !== result.rawPixels.last &&
      Math.max(...result.rawPixels.firstPixel) - Math.min(...result.rawPixels.firstPixel) <= 2,
    undefined,
    3072,
  ],
  [
    "raw-512",
    "raw",
    "raspberry-pi.jpg",
    result =>
      result.decoder.includes("rpi_load_raw8") &&
      result.rawPixels.bytes === 640 * 480 * 3 &&
      result.rawPixels.first !== result.rawPixels.last,
  ],
  [
    "heif",
    "heif",
    "phone-48mp.heic",
    result =>
      result.image.width * result.image.height <= 10e6 &&
      result.image.width > 3500 &&
      result.image.first[0] < result.image.last[0],
    undefined,
    10e6,
  ],
  ["structured", "3mf", "slicer-components.3mf", result => result.mesh.indices === 152550],
  [
    "structured",
    "gpx",
    "two-hour-track.gpx.gz",
    result =>
      !result.partial &&
      result.paths.some(path => path.points.length === 7201) &&
      result.paths.some(path => path.points.length === 1),
  ],
  [
    "structured",
    "docx",
    "structured-review.docx",
    result =>
      result.sections[0].text.split("\n")[1] === "Torque\t12 Nm" &&
      result.sections[0].text.endsWith("\nNext") &&
      result.sections[0].html.includes("<h1>Technical data</h1>"),
  ],
  ["structured", "odt", "headings-review.odt", result => result.sections[0].html.includes("<h2>Technical data</h2>")],
  [
    "structured",
    "epub",
    "large-chapter.epub",
    result => result.partial && result.sections[0].html.includes("Chapter one"),
  ]
);

const textCases = [
  [
    "markdown",
    "heading.md",
    result => result.sections[0].html.includes("<h1>Fixture heading</h1>"),
    "# Fixture heading",
  ],
  ["yaml", "values.yml", result => result.sections[0].text.includes('"count": 42'), "counts:\n  count: 42"],
  ["toml", "values.toml", result => result.sections[0].text.includes('"fixture": "sample"'), 'fixture = "sample"'],
  ["ini", "values.ini", result => result.sections[1].rows[0][1] === "sample", "[test]\nfixture=sample"],
  [
    "rtf",
    "document.rtf",
    result => result.sections[0].text === "Fixture document",
    String.raw`{\rtf1\ansi Fixture document}`,
  ],
  [
    "ics",
    "event.ics",
    result => result.sections[0].title === "Fixture event" && result.sections[0].rows[0][1].includes("2030-01-02"),
    "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nDTSTART:20300102T030405Z\r\nSUMMARY:Fixture event\r\nEND:VEVENT\r\nEND:VCALENDAR",
  ],
  [
    "vcf",
    "contact.vcf",
    result => result.sections[0].title === "Fixture Contact" && result.sections[0].rows[1][1] === "test@example.net",
    "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Fixture Contact\r\nEMAIL:test@example.net\r\nEND:VCARD",
  ],
  ["text", "app.log", result => result.sections[0].text.includes("INFO test fixture"), "INFO test fixture\n"],
];
cases.push(...textCases.map(([format, name, verify, source]) => ["structured", format, name, verify, source]));
cases.push(
  [
    "structured",
    "yaml",
    "multi-document.yaml",
    result => result.format === "text" && result.sections[0].text.includes("second: visible"),
    "first: visible\n---\nsecond: visible\n",
    undefined,
    "text",
  ],
  [
    "structured",
    "json",
    "oversized.json",
    result => result.format === "text" && result.partial && result.sections[0].text.startsWith('{"fixture"'),
    JSON.stringify({ fixture: "original line ".repeat(50000) }),
    undefined,
    "text",
  ],
  [
    "structured",
    "text",
    "literal-svg.txt",
    result => result.sections[0].text.startsWith("<svg"),
    '<svg xmlns="http://www.w3.org/2000/svg"><text>Literal text</text></svg>',
  ]
);

let failure = false;
await withDecoderBrowser(base.href, async inspect => {
  const workerBody = await readFile(new URL("security-worker.js", import.meta.url), "utf8");
  const httpURL = new URL("network-must-stay-blocked.js", base).href;
  const socketURL = httpURL.replace(/^http/, "ws");
  assert.deepEqual(await inspect(manifest.core.worker, { httpURL, socketURL }, undefined, workerBody), {
    fetch: true,
    xhr: true,
    webSocket: true,
    importScripts: true,
    eval: true,
    wasm: false,
  });
  console.log("PASS worker CSP");
  const renamed = await readFile(new URL("office.odt", import.meta.url));
  const classified = await inspect(manifest["3mf"].worker, {
    format: "3mf",
    input: renamed.toString("base64"),
    limits: { expansion: 48 * 1024 ** 2, triangles: 500000 },
  });
  assert.deepEqual(classified, { redirect: "odt" });
  const limited = await inspect(manifest["3mf"].worker, {
    format: "3mf",
    input: (await readFile(new URL("triangle.3mf", import.meta.url))).toString("base64"),
    limits: { expansion: 64, triangles: 500000 },
  });
  assert.equal(limited.format, "zip");
  console.log("PASS 3MF archive routing");

  for (const [format, suffix] of [
    ["tiff", "tiff"],
    ["heif", "heic"],
  ]) {
    const { worker, wasm } = manifest[format];
    for (const count of [100, 101]) {
      const bytes = await readFile(new URL(`page-limit-${count}.${suffix}`, import.meta.url));
      const input = bytes.toString("base64");
      for (const page of [0, 99, 100]) {
        const result = await inspect(
          worker,
          {
            format,
            input,
            page,
            limits: { pixels: 24e6, expansion: 128 * 1024 ** 2, triangles: 2e6 },
          },
          wasm
        );
        if (page === 100) assert.match(result.error ?? "", /page is unavailable|image is unavailable/);
        else {
          assert.equal(result.pages, 100);
          assert.equal(result.partial, count > 100);
          assert.ok(result.image.width > 0);
        }
      }
      console.log(`PASS ${format} ${count}-page navigation limit`);
    }
  }

  const boundary = 524288;
  for (const extra of [0, 1]) {
    const body = Buffer.from("x".repeat(boundary + extra)).toString("base64");
    const input = Buffer.from(
      "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + body
    ).toString("base64");
    const result = await inspect(manifest.eml.worker, { format: "eml", input });
    assert.equal(result.sections[0].text.length, boundary);
    assert.equal(result.partial, Boolean(extra));
    console.log(`PASS MIME body boundary +${extra}`);
  }

  for (const [key, file, field, expected] of [
    ["audio-metadata", "tagged-tone.mp3", "title", "Fixture audio title"],
    ["photo-metadata", "raspberry-pi.jpg", "camera", "RP_imx477"],
  ]) {
    const input = (await readFile(new URL(file, import.meta.url))).toString("base64");
    const result = await inspect(manifest[key].worker, { input });
    if (key === "photo-metadata") assert.match(result[field] ?? "", /imx477/i);
    else assert.equal(result[field], expected);
    console.log(`PASS ${file} embedded tags`);
  }

  for (const [key, format, fixture, verify, source, maxPixels = 24e6, resultFormat = format] of cases) {
    try {
      const parser = ["doc", "ppt"].includes(format)
        ? "office-legacy"
        : ["docx", "odt", "pptx", "odp"].includes(format)
          ? "office"
          : ["obj", "stl", "glb", "3mf"].includes(format)
            ? format
            : format === "msi"
              ? "compound"
              : ["sheet", "zip", "epub", "eml", "msg", "markdown", "yaml", "toml", "ics", "dxf"].includes(format)
                ? format
                : "core";
      const { worker, wasm } = manifest[key === "structured" ? parser : key];
      const file = source === undefined ? await readFile(new URL(fixture, import.meta.url)) : Buffer.from(source);
      const input = (fixture.endsWith(".gz") ? gunzipSync(file) : file).toString("base64");
      const result = await inspect(
        worker,
        {
          format,
          input,
          limits: {
            pixels: maxPixels,
            expansion: maxPixels === 10e6 ? 48 * 1024 ** 2 : 128 * 1024 ** 2,
            triangles: 2e6,
          },
          maxPixels,
          memoryMiB: 512,
        },
        wasm
      );
      assert.equal(result.error, undefined);
      if (format !== "raw") assert.equal(result.format, resultFormat);
      assert.ok(verify(result), `Unexpected preview output: ${JSON.stringify(result).slice(0, 200)}`);
      console.log(`PASS ${fixture}`);
    } catch (error) {
      failure = true;
      console.error(`FAIL ${fixture}: ${error.message}`);
    }
  }
});
if (failure) process.exitCode = 1;
