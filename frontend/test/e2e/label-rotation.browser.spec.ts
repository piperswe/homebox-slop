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

test("rotated Code 128 prints and decodes in all cardinal orientations", async ({ request }) => {
  const login = await request.post("/api/v1/users/login", {
    data: { username: "demo@example.com", password: process.env.E2E_PASSWORD || "demodemo", stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  const { token } = (await login.json()) as { token: string };
  const headers = { Authorization: token.startsWith("Bearer") ? token : `Bearer ${token}` };
  for (const angle of [0, 90, 180, 270]) {
    const template = await request.post("/api/v1/label-templates", {
      headers,
      data: {
        name: `rotation regression ${angle} ${Date.now()}`,
        width: 100,
        height: 100,
        dpi: 300,
        description: "",
        outputFormat: "png",
        isShared: false,
        canvasData: {
          version: "6.0.0",
          objects: [
            {
              type: "Group",
              originX: "center",
              originY: "center",
              left: 188,
              top: 188,
              width: 260,
              height: 54,
              angle,
              data: { type: "barcode", format: "code128", contentSource: "asset_id" },
            },
          ],
        },
      },
    });
    expect(template.ok()).toBeTruthy();
    const { id } = (await template.json()) as { id: string };
    try {
      const rendered = await request.post(`/api/v1/label-templates/${id}/render-assets`, {
        headers,
        data: { startAssetId: 123, endAssetId: 123, format: "png" },
      });
      expect(rendered.ok()).toBeTruthy();
      const decoded = (
        await readBarcodes(new Uint8Array(await rendered.body()), {
          formats: ["Code128"],
          textMode: "Plain",
          tryRotate: true,
          tryHarder: true,
        })
      ).filter(result => result.isValid);
      expect(decoded).toHaveLength(1);
      expect(decoded[0]!.text).toBe("000-123");
    } finally {
      await request.delete(`/api/v1/label-templates/${id}`, { headers });
    }
  }
});
