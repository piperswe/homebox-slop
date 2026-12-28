import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "@playwright/test";

const [origin, workerPath, wasmPath, fixture, expectedWidth, expectedHeight, budget, requiredCaps] =
  process.argv.slice(2);
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  await page.goto(origin);
  const workerResponse = await page.request.get(new URL(workerPath, origin).href);
  assert.equal(workerResponse.status(), 200);
  assert.match(workerResponse.headers()["content-security-policy"], /connect-src 'none'/);
  const isURL = /^https?:/.test(fixture);
  const input = isURL ? fixture : new URL("fixture/raw", origin).href;
  if (!isURL) {
    const contents = await readFile(fixture);
    await page.route(input, route =>
      route.fulfill({
        status: 200,
        contentType: "application/octet-stream",
        body: contents,
      })
    );
  }
  const result = await page.evaluate(
    async ({ workerPath, wasmPath, input, budget }) => {
      const bytes = await fetch(input).then(response => response.arrayBuffer());
      const wasm = await fetch(wasmPath).then(response => response.arrayBuffer());
      const imports = WebAssembly.Module.imports(await WebAssembly.compile(wasm));
      const worker = new Worker(workerPath);
      try {
        return await new Promise((resolve, reject) => {
          const timer = setTimeout(() => reject(new Error("RAW decoder timed out")), 15000);
          worker.onmessage = ({ data: { rgb, ...info } }) => {
            clearTimeout(timer);
            resolve({
              ...info,
              bytes: rgb?.byteLength,
              first: rgb?.[0],
              firstPixel: rgb ? [...rgb.slice(0, 3)] : undefined,
              last: rgb?.[rgb.length - 1],
              imports,
            });
          };
          worker.onerror = error => {
            clearTimeout(timer);
            reject(error);
          };
          worker.postMessage(
            { wasm, input: bytes, maxPixels: budget === 256 ? 10_000_000 : 24_000_000, memoryMiB: budget },
            [wasm, bytes]
          );
        });
      } finally {
        worker.terminate();
      }
    },
    { workerPath, wasmPath, input, budget: Number(budget) }
  );
  console.log(JSON.stringify({ ...result, imports: result.imports.length }));
  assert.equal(result.error, undefined);
  if (Number(expectedWidth)) assert.equal(result.sourceWidth, Number(expectedWidth));
  if (Number(expectedHeight)) assert.equal(result.sourceHeight, Number(expectedHeight));
  assert.equal(result.bytes, result.width * result.height * 3);
  assert.ok(result.width >= 64 && result.height >= 64);
  if (fixture.endsWith("small.dng") || fixture.endsWith("45mp.dng") || fixture.endsWith("linear.dng")) {
    assert.ok(result.last > result.first);
  }
  if (/mono-(?:24|47)mp\.dng$/.test(fixture)) {
    assert.ok(result.firstPixel.every(channel => channel === result.first));
    assert.ok(result.last > result.first);
  }
  assert.equal(result.capabilities & Number(requiredCaps), Number(requiredCaps));
  assert.ok(result.decoder);
  assert.ok(result.imports.every(({ kind }) => kind !== "memory"));
} finally {
  await browser.close();
}
