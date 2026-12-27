import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { expect, test } from "@playwright/test";
import { prepareZXingModule, readBarcodes } from "zxing-wasm/reader";

const require = createRequire(import.meta.url);
const readerWasm = readFileSync(require.resolve("zxing-wasm/reader/zxing_reader.wasm"));
prepareZXingModule({
  overrides: {
    wasmBinary: readerWasm.buffer.slice(readerWasm.byteOffset, readerWasm.byteOffset + readerWasm.byteLength),
  },
});

test("server-rendered asset labels decode to the original asset ID", async ({ request }) => {
  const login = await request.post("/api/v1/users/login", {
    data: {
      username: "demo@example.com",
      password: process.env.E2E_PASSWORD || "demodemo",
      stayLoggedIn: false,
    },
  });
  expect(login.ok()).toBeTruthy();
  const { token } = (await login.json()) as { token: string };
  const headers = {
    Authorization: token.startsWith("Bearer") ? token : `Bearer ${token}`,
  };

  for (const format of ["code39", "code128"] as const) {
    const created = await request.post("/api/v1/label-templates", {
      headers,
      data: {
        name: `e2e scan roundtrip ${format} ${Date.now()}`,
        description: "",
        width: 100,
        height: 32,
        dpi: 300,
        outputFormat: "png",
        isShared: false,
        canvasData: {
          version: "6.0.0",
          objects: [
            {
              type: "Group",
              originX: "left",
              originY: "top",
              left: 30,
              top: 15,
              width: 300,
              height: 90,
              data: { type: "barcode", format, contentSource: "asset_id" },
            },
          ],
        },
      },
    });
    expect(created.ok()).toBeTruthy();
    const { id } = (await created.json()) as { id: string };
    try {
      // The previous Code 39 writer emitted numeric check characters for 7
      // and 8, which our decoder retained and which resolved to 70 and 81.
      // For 42 the check character was nonnumeric and the scan was rejected.
      for (const asset of [7, 8, 42]) {
        const rendered = await request.post(`/api/v1/label-templates/${id}/render-assets`, {
          headers,
          data: { startAssetId: asset, endAssetId: asset, format: "png" },
        });
        expect(rendered.ok()).toBeTruthy();
        const decoded = (
          await readBarcodes(new Uint8Array(await rendered.body()), {
            formats: [],
            textMode: "Plain",
            tryHarder: true,
            tryRotate: true,
            tryInvert: true,
            tryDownscale: true,
            maxNumberOfSymbols: 10,
            eanAddOnSymbol: "Ignore",
          })
        ).filter(result => result.isValid && result.text);
        expect(decoded).toHaveLength(1);
        const expected = `000-${String(asset).padStart(3, "0")}`;
        expect(decoded[0]!.text).toBe(expected);
      }
    } finally {
      await request.delete(`/api/v1/label-templates/${id}`, { headers });
    }
  }
});
