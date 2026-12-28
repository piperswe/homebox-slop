import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "@playwright/test";

export async function withDecoderBrowser(baseURL, run) {
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage();
    await page.goto(baseURL);
    const inspect = async (workerName, payload, wasmName, workerBody) => {
      const workerURL = new URL(`attachment-decoders/${workerName}`, baseURL).href;
      const wasmURL = wasmName ? new URL(`attachment-decoders/${wasmName}`, baseURL).href : null;
      const workerResponse = await page.request.get(workerURL);
      assert.equal(workerResponse.status(), 200);
      assert.equal(workerResponse.headers()["content-type"], "text/javascript; charset=utf-8");
      assert.equal(
        workerResponse.headers()["content-security-policy"],
        "default-src 'none'; connect-src 'none'; script-src 'wasm-unsafe-eval'; worker-src 'none'"
      );
      if (workerBody) {
        await page.route(workerURL, route => route.fulfill({ response: workerResponse, body: workerBody }), {
          times: 1,
        });
      }
      return await page.evaluate(
        async ({ workerURL, wasmURL, payload }) => {
          const transfer = [];
          if (payload.input) {
            payload.input = Uint8Array.fromBase64(payload.input).buffer;
            transfer.push(payload.input);
          }
          if (wasmURL) {
            const response = await fetch(wasmURL, { redirect: "error" });
            if (!response.ok || response.headers.get("Content-Type") !== "application/wasm") {
              throw new Error("WASM asset unavailable");
            }
            payload.wasm = await response.arrayBuffer();
            transfer.push(payload.wasm);
          }
          const worker = new Worker(workerURL);
          try {
            return await new Promise((resolve, reject) => {
              const timer = setTimeout(() => reject(new Error("Decoder timeout")), 15_000);
              worker.onmessage = ({ data }) => {
                clearTimeout(timer);
                if (data?.image) {
                  const { width, height, rgba } = data.image;
                  data.image = {
                    width,
                    height,
                    bytes: rgba.length,
                    first: [...rgba.slice(0, 4)],
                    last: [...rgba.slice(-4)],
                  };
                }
                if (data?.rgb) {
                  data.rawPixels = {
                    bytes: data.rgb.length,
                    first: data.rgb[0],
                    last: data.rgb.at(-1),
                    firstPixel: [...data.rgb.slice(0, 3)],
                    lastPixel: [...data.rgb.slice(-3)],
                  };
                  delete data.rgb;
                }
                if (data?.mesh)
                  data.mesh = { positions: data.mesh.positions.length, indices: data.mesh.indices?.length };
                resolve(data);
              };
              worker.onerror = ({ message }) => {
                clearTimeout(timer);
                reject(new Error(message));
              };
              worker.postMessage(payload, transfer);
            });
          } finally {
            worker.terminate();
          }
        },
        { workerURL, wasmURL, payload }
      );
    };
    await run(inspect);
  } finally {
    await browser.close();
  }
}

if (process.argv[1] === new URL(import.meta.url).pathname) {
  const [baseURL, workerName, format, fixture, wasmName] = process.argv.slice(2);
  await withDecoderBrowser(baseURL, async inspect => {
    if (format === "security") {
      const httpURL = new URL("network-must-stay-blocked.js", baseURL).href;
      const socketURL = httpURL.replace(/^http/, "ws");
      assert.deepEqual(await inspect(workerName, { httpURL, socketURL }), {
        fetch: true,
        xhr: true,
        webSocket: true,
        importScripts: true,
        eval: true,
        wasm: false,
      });
      return;
    }
    const input = (await readFile(fixture)).toString("base64");
    const result = await inspect(
      workerName,
      { format, input, limits: { pixels: 24e6, expansion: 128 * 1024 ** 2, triangles: 2e6 } },
      wasmName
    );
    assert.equal(result.error, undefined);
    assert.equal(result.format, format);
    assert.ok(result.image || result.mesh || result.paths?.length || result.sections?.length);
    console.log(JSON.stringify(result).slice(0, 1200));
  });
}
